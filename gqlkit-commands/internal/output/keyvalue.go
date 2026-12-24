package output

import (
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Names a key may have. A shell runs what an export prints
// (eval "$(acme variable export -f shell)"), so any other name could be a
// command.
var (
	shellKey  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	dotenvKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)
)

type pair struct {
	key, value string
	null       bool
}

// writeKeyValue writes one line, or one member of an object, per row. What a
// style cannot hold is refused before anything is written, and no pair is left
// out but that of a row the server could not give.
func writeKeyValue(w io.Writer, data any, f Format, o Options) error {
	var pairs []pair
	seen := map[string]bool{}
	oneEach := f.Style == commandspec.KVJSON || f.Style == commandspec.KVYAML
	nulls := 0
	for _, r := range rowsOf(data) {
		if r == nil && o.Holes {
			continue
		}
		p, err := readPair(r, f, o)
		if err != nil {
			return err
		}
		if oneEach && seen[p.key] {
			return fmt.Errorf("two rows have one key (%s), and the %s style holds one value for each; use the dotenv style", f.Key, f.Style)
		}
		seen[p.key] = true
		if p.null {
			nulls++
		}
		pairs = append(pairs, p)
	}
	if f.Style == commandspec.KVJSON {
		obj := &Object{}
		for _, p := range pairs {
			obj.Set(p.key, p.orNull())
		}
		return writeJSON(w, obj, false)
	}
	if f.Style == commandspec.KVYAML && o.Next {
		if _, err := io.WriteString(w, yamlDocument); err != nil {
			return err
		}
	}
	if !oneEach {
		o.noteNulls(nulls)
	}
	for _, p := range pairs {
		if _, err := io.WriteString(w, p.line(f.Style)); err != nil {
			return err
		}
	}
	return nil
}

// noteNulls says that a format wrote nulls as empty text.
func (o Options) noteNulls(n int) {
	if n > 0 && o.Note != nil {
		o.Note(fmt.Sprintf("%d value(s) are null, written as empty text", n))
	}
}

func readPair(row any, f Format, o Options) (pair, error) {
	key, null, err := readField(row, f.Key, o)
	switch {
	case err != nil:
		return pair{}, err
	case null:
		return pair{}, fmt.Errorf("a row's key (%s) is null or missing", f.Key)
	case o.Mask != "" && key == o.Mask:
		return pair{}, fmt.Errorf("a row's key (%s) is secret and masked", f.Key)
	}
	p := pair{key: key}
	if p.value, p.null, err = readField(row, f.Value, o); err != nil {
		return pair{}, err
	}
	return p, checkPair(p, f)
}

// readField is the field at a path ("owner.name") in a row, as text. One that
// is not there is no empty value. Where a masked object stands in the way it is
// the mask.
func readField(row any, path string, o Options) (text string, null bool, err error) {
	v := row
	for _, name := range strings.Split(path, ".") {
		if v == nil {
			return "", true, nil
		}
		if o.Mask != "" && v == o.Mask {
			return o.Mask, false, nil
		}
		obj, ok := asObject(v)
		if !ok {
			return "", false, fmt.Errorf("a row has no object to read %s from", path)
		}
		if v, ok = obj.Values[name]; !ok {
			return "", false, fmt.Errorf("a row has no field %s", path)
		}
	}
	return Text(v), v == nil, nil
}

func checkPair(p pair, f Format) error {
	var ok bool
	switch f.Style {
	case commandspec.KVJSON, commandspec.KVYAML:
		return nil
	case commandspec.KVShell:
		ok = shellKey.MatchString(p.key)
	case commandspec.KVPlain:
		ok = p.key != "" && !strings.ContainsAny(p.key, "=\r\n\x00")
	default:
		ok = dotenvKey.MatchString(p.key)
	}
	switch {
	case !ok:
		return fmt.Errorf("a row's key (%s) is not a name the %s style can write; use the json style", f.Key, f.Style)
	case strings.ContainsRune(p.value, 0):
		return fmt.Errorf("the value of %s has a zero byte, which no environment variable can hold; use the json style", p.key)
	case f.Style == commandspec.KVPlain && strings.ContainsAny(p.value, "\r\n"):
		return fmt.Errorf("the value of %s has a line break, which the plain style cannot hold; use the dotenv style", p.key)
	}
	return nil
}

// orNull is the value where null can be written.
func (p pair) orNull() any {
	if p.null {
		return nil
	}
	return p.value
}

func (p pair) line(style string) string {
	switch style {
	case commandspec.KVYAML:
		if p.null {
			return yamlKey(p.key, 0) + " null\n"
		}
		return yamlKey(p.key, 0) + " " + yamlQuoted(p.value) + "\n"
	case commandspec.KVPlain:
		return p.key + "=" + p.value + "\n"
	case commandspec.KVShell:
		return "export " + p.key + "='" + strings.ReplaceAll(p.value, "'", `'\''`) + "'\n"
	}
	return p.key + "=" + quoteDotenv(p.value) + "\n"
}

// bareDotenv is a value no reader of env files changes.
var bareDotenv = regexp.MustCompile(`^[A-Za-z0-9_.,:/@+=%^~-]+$`)

// quoteDotenv writes a value so docker compose (env_file) and the common dotenv
// libraries read it back exactly and never expand it. Single quotes are literal
// everywhere, but cannot hold one of their own, a carriage return (compose
// drops it) or an odd backslash at the end (compose takes the quote after it as
// text). Then it is double quotes, with a $ escaped so nothing expands it.
func quoteDotenv(v string) string {
	endSlashes := len(v) - len(strings.TrimRight(v, `\`))
	switch {
	case v == "":
		return "''"
	case bareDotenv.MatchString(v):
		return v
	case !strings.ContainsAny(v, "'\r") && endSlashes%2 == 0:
		return "'" + v + "'"
	}
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "\r", `\r`, "\n", `\n`)
	return `"` + r.Replace(v) + `"`
}
