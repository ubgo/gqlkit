package output

import (
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// field reads a key-value item's key or value: a field name, or a jq path
// when it starts with a dot.
func field(item any, name string) (string, error) {
	var v any
	if strings.HasPrefix(name, ".") {
		res, err := jqx.Run(name, Exact(item), nil)
		if err != nil {
			return "", err
		}
		if len(res) > 0 {
			v = res[0]
		}
	} else {
		v = fieldOf(item, name)
	}
	switch t := v.(type) {
	case nil:
		return "", nil
	case string:
		return t, nil
	case json.Number:
		return t.String(), nil
	}
	b, err := marshal(v)
	return string(b), err
}

// source names where a key-value format reads a key or value: a field or
// a jq path of the format's settings.
func source(name string) string {
	if strings.HasPrefix(name, ".") {
		return "path " + name
	}
	return "field " + name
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

func writeKeyValue(w io.Writer, data any, o Options) error {
	f := o.Format
	rows, err := Items(data, f.From)
	if err != nil {
		return err
	}
	type kv struct{ k, v string }
	pairs := make([]kv, 0, len(rows))
	for _, r := range rows {
		k, err := field(r, f.Key)
		if err != nil {
			return err
		}
		v, err := field(r, f.Value)
		if err != nil {
			return err
		}
		pairs = append(pairs, kv{k, v})
	}
	for _, p := range pairs {
		if err := checkKey(f.Style, p.k, f.Key); err != nil {
			return err
		}
	}
	for _, p := range pairs {
		if (f.Style == commandspec.KVShell || f.Style == commandspec.KVDotenv || f.Style == "") && strings.ContainsRune(p.v, 0) {
			return &Reason{Kind: ErrUsage, Text: fmt.Sprintf("a row's value (%s) has a zero byte, which no environment variable can hold; use the json style", source(f.Value))}
		}
	}
	var b strings.Builder
	switch f.Style {
	case commandspec.KVJSON:
		obj := &Object{Values: map[string]any{}}
		for _, p := range pairs {
			obj.Set(p.k, p.v)
		}
		return writeJSON(w, obj, false)
	case commandspec.KVPlain:
		for _, p := range pairs {
			if strings.ContainsAny(p.v, "\r\n") {
				return &Reason{Kind: ErrUsage, Text: fmt.Sprintf("a row's value (%s) has a line break, which the plain style cannot hold; use the dotenv style", source(f.Value))}
			}
			b.WriteString(p.k + "=" + p.v + "\n")
		}
	case commandspec.KVYAML:
		if o.Next {
			b.WriteString(yamlDocument)
		}
		for _, p := range pairs {
			b.WriteString(yamlKey(p.k, 0) + " " + yamlQuoted(p.v) + "\n")
		}
	case commandspec.KVShell:
		for _, p := range pairs {
			b.WriteString("export " + p.k + "='" + strings.ReplaceAll(p.v, "'", `'\''`) + "'\n")
		}
	default: // dotenv
		for _, p := range pairs {
			b.WriteString(p.k + "=" + QuoteDotenv(p.v) + "\n")
		}
	}
	_, err = io.WriteString(w, b.String())
	return err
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
