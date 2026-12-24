package output

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// field reads a key-value item's key or value: a field by its name, or jq
// (commandspec.FieldPath tells them apart). null: the item has none there.
// jq that gives several values is refused: one alone would drop the others.
func field(item any, name string) (text string, null bool, err error) {
	var v any
	if commandspec.IsFieldName(name) && !strings.Contains(name, ".") {
		v = fieldOf(item, name)
	} else {
		res, err := jqx.Run(commandspec.FieldPath(name), Exact(item), nil)
		switch {
		case err != nil:
			return "", false, err
		case len(res) > 1:
			return "", false, &Reason{Kind: ErrUsage, Text: fmt.Sprintf("a row has several values at %s, and a key or its value is one", source(name))}
		case len(res) == 1:
			v = res[0]
		}
	}
	text, err = lineText(v)
	return text, v == nil, err
}

// lineText is a value as one piece of text: a text as it is, anything else
// as JSON (a number in the server's digits), null as nothing.
func lineText(v any) (string, error) {
	switch t := v.(type) {
	case nil:
		return "", nil
	case string:
		return ShownText(t), nil
	case json.Number:
		return t.String(), nil
	}
	b, err := marshal(v)
	return string(b), err
}

// source names where a key-value format reads a key or value: a field or
// a jq path of the format's settings.
func source(name string) string {
	if commandspec.IsFieldName(name) {
		return "field " + name
	}
	return "path " + name
}

// Names a key may have. A shell runs what an export prints
// (eval "$(acme env export --format shell)"), so any other name could be a
// command.
var (
	shellKey  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	dotenvKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)
)

// checkKey refuses a key the style cannot write so that it is read back as
// the same key and nothing else. The key is a value of the answer, so the
// error names where it was read from (from), not the key.
func checkKey(style, key, from string) error {
	ok := true
	switch style {
	case commandspec.KVJSON, commandspec.KVYAML:
	case commandspec.KVShell:
		ok = shellKey.MatchString(key)
	case commandspec.KVPlain:
		ok = key != "" && !strings.ContainsAny(key, "=\r\n")
	default:
		ok = dotenvKey.MatchString(key)
	}
	if !ok {
		what := "a row's key"
		if key == "" {
			what = "a row's empty key"
		}
		return &Reason{Kind: ErrUsage, Text: fmt.Sprintf("%s (%s) is not a name the %s style can write; use the json style", what, source(from), style)}
	}
	return nil
}

// kvPair is one key and its value; null says the value is null, not "".
type kvPair struct {
	k, v string
	null bool
}

// kvPairs reads the pairs of the rows. A row that is null or has no key
// holds no setting: in a partial answer the server's error says why, so it
// is left out, in a whole one it is refused.
func kvPairs(rows []any, o Options) ([]kvPair, error) {
	f := o.Format
	pairs := make([]kvPair, 0, len(rows))
	for _, r := range rows {
		if r == nil {
			return nil, &Reason{Kind: ErrUsage, Text: "a row is null, so it has no key"}
		}
		k, none, err := field(r, f.Key)
		if isMask(r, o.Mask) && (err != nil || none) {
			return nil, &Reason{Kind: ErrUsage, Text: "a row is masked whole, so it has no key"}
		}
		if err != nil {
			return nil, err
		}
		if none {
			if o.Partial {
				continue
			}
			return nil, &Reason{Kind: ErrUsage, Text: fmt.Sprintf("a row's key (%s) is null or missing", source(f.Key))}
		}
		v, null, err := field(r, f.Value)
		if err != nil && HoldsMask(r, o.Mask) && !errors.Is(err, ErrUsage) {
			v, null, err = o.Mask, false, nil
		}
		if err != nil {
			return nil, err
		}
		pairs = append(pairs, kvPair{k, v, null})
	}
	return pairs, nil
}

// checkPairs refuses pairs the style cannot hold. JSON and YAML have one
// value for a key (YAML's readers refuse a second one); in the line styles
// the reader takes the last, as with any env file.
func checkPairs(pairs []kvPair, f commandspec.Format) error {
	oneEach := f.Style == commandspec.KVJSON || f.Style == commandspec.KVYAML
	seen := map[string]bool{}
	for _, p := range pairs {
		if err := checkKey(f.Style, p.k, f.Key); err != nil {
			return err
		}
		if oneEach && seen[p.k] {
			return &Reason{Kind: ErrUsage, Text: fmt.Sprintf("two rows have one key (%s), and the %s style holds one value for each; use the dotenv style", source(f.Key), f.Style)}
		}
		seen[p.k] = true
		switch {
		case !oneEach && f.Style != commandspec.KVPlain && strings.ContainsRune(p.v, 0):
			return &Reason{Kind: ErrUsage, Text: fmt.Sprintf("a row's value (%s) has a zero byte, which no environment variable can hold; use the json style", source(f.Value))}
		case f.Style == commandspec.KVPlain && strings.ContainsAny(p.v, "\r\n"):
			return &Reason{Kind: ErrUsage, Text: fmt.Sprintf("a row's value (%s) has a line break, which the plain style cannot hold; use the dotenv style", source(f.Value))}
		}
	}
	return nil
}

func writeKeyValue(w io.Writer, data any, o Options) error {
	f := o.Format
	rows, err := rowsOf(data, f.From, o)
	if err != nil {
		return err
	}
	pairs, err := kvPairs(rows, o)
	if err != nil {
		return err
	}
	if err := checkPairs(pairs, f); err != nil {
		return err
	}
	if f.Style == commandspec.KVJSON {
		obj := &Object{Values: map[string]any{}}
		for _, p := range pairs {
			obj.Set(p.k, p.value())
		}
		return writeJSON(w, obj, false)
	}
	var b strings.Builder
	if f.Style == commandspec.KVYAML && o.Next {
		b.WriteString(yamlDocument)
	}
	nulls := 0
	for _, p := range pairs {
		if p.null {
			nulls++
		}
		b.WriteString(p.line(f.Style))
	}
	if nulls > 0 && f.Style != commandspec.KVYAML && o.NullsAsEmpty != nil {
		o.NullsAsEmpty(nulls)
	}
	_, err = io.WriteString(w, b.String())
	return err
}

// value is the pair's value where null can be written.
func (p kvPair) value() any {
	if p.null {
		return nil
	}
	return p.v
}

// line is the pair in a style that writes one after another.
func (p kvPair) line(style string) string {
	switch style {
	case commandspec.KVPlain:
		return p.k + "=" + p.v + "\n"
	case commandspec.KVYAML:
		if p.null {
			return yamlKey(p.k, 0) + " null\n"
		}
		return yamlKey(p.k, 0) + " " + yamlQuoted(p.v) + "\n"
	case commandspec.KVShell:
		return "export " + p.k + "='" + strings.ReplaceAll(p.v, "'", `'\''`) + "'\n"
	}
	return p.k + "=" + QuoteDotenv(p.v) + "\n" // dotenv
}

// safeBare reports whether r may appear in a dotenv value written bare.
func safeBare(r rune) bool {
	switch {
	case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		return true
	}
	return strings.ContainsRune("_-.,:/@+=%^~", r)
}

// QuoteDotenv writes a value so docker compose (env_file) and the common
// dotenv libraries read it back exactly and never expand it: bare when it
// holds only safe characters, in single quotes (literal everywhere, line
// breaks included) where they can hold it, else in double quotes with \ "
// $ and line breaks escaped, so compose does not expand a $. Single quotes
// cannot hold one of their own, a carriage return (compose drops it before
// a line break) or a backslash at the end (compose reads \' as a quote
// inside the text and the rest of the file with it), unless it is one of a
// pair.
func QuoteDotenv(v string) string {
	if v == "" {
		return "''"
	}
	if strings.IndexFunc(v, func(r rune) bool { return !safeBare(r) }) < 0 {
		return v
	}
	if !strings.Contains(v, "'") && !strings.Contains(v, "\r") && endSlashes(v)%2 == 0 {
		return "'" + v + "'"
	}
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "\r", `\r`, "\n", `\n`)
	return `"` + r.Replace(v) + `"`
}

// endSlashes is how many backslashes v ends with.
func endSlashes(v string) int { return len(v) - len(strings.TrimRight(v, `\`)) }
