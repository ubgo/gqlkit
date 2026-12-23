package output

import (
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The YAML writer. Its one rule: what it writes reads back as the value it
// was given, with a parser of YAML 1.1 (PyYAML and most older tools: yes
// and 12:30:45 are no text there) and of YAML 1.2 alike. So a text stands
// bare only when no version could read it as anything else, as a literal
// block only when a block can hold it, and in double quotes otherwise.

// yamlIndent is one level of nesting; the items of a list under a key are
// not indented.
const yamlIndent = 2

// yamlDocument starts a document after another one.
const yamlDocument = "---\n"

// writeYAML writes data (an ordered value or a plain one) as one document,
// next after one already written.
func writeYAML(w io.Writer, data any, next bool) error {
	y := &yamlWriter{}
	if next {
		y.b.WriteString(yamlDocument)
	}
	v, err := yamlTree(data)
	if err != nil {
		return err
	}
	y.value(v, 0, false)
	_, err = io.WriteString(w, y.b.String())
	return err
}

// yamlTree is v as *Object, []any, string, bool, nil and json.Number: any
// other Go value as its JSON says.
func yamlTree(v any) (any, error) {
	switch t := v.(type) {
	case *Object:
		out := &Object{Values: make(map[string]any, len(t.Keys))}
		for _, k := range t.Keys {
			x, err := yamlTree(t.Values[k])
			if err != nil {
				return nil, err
			}
			out.Set(k, x)
		}
		return out, nil
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			item, err := yamlTree(x)
			if err != nil {
				return nil, err
			}
			out[i] = item
		}
		return out, nil
	case nil, string, bool, json.Number:
		return v, nil
	}
	b, err := marshal(v)
	if err != nil {
		return nil, err
	}
	return Decode(b)
}

type yamlWriter struct{ b strings.Builder }

func (y *yamlWriter) pad(indent int) { y.b.WriteString(strings.Repeat(" ", indent)) }

// value writes v, with its line end, where the line already holds what
// comes before it: nothing, "key:" (after, so a scalar needs a space) or
// "- ". Its lines after the first are indented by indent.
func (y *yamlWriter) value(v any, indent int, after bool) {
	switch t := v.(type) {
	case *Object:
		if len(t.Keys) > 0 {
			y.lines(after, len(t.Keys), indent, func(i int) { y.member(t.Keys[i], t.Values[t.Keys[i]], indent) })
			return
		}
	case []any:
		if len(t) > 0 {
			y.lines(after, len(t), indent, func(i int) {
				y.b.WriteString("- ")
				y.value(t[i], indent+yamlIndent, false)
			})
			return
		}
	}
	if after {
		y.b.WriteByte(' ')
	}
	switch t := v.(type) {
	case *Object:
		y.b.WriteString("{}\n")
	case []any:
		y.b.WriteString("[]\n")
	case nil:
		y.b.WriteString("null\n")
	case string:
		if yamlBlock(t) {
			y.block(t, max(indent, yamlIndent))
			return
		}
		y.b.WriteString(yamlText(t) + "\n")
	case json.Number:
		y.b.WriteString(yamlNumber(t.String()) + "\n")
	default: // a bool
		y.b.WriteString(fmt.Sprint(t) + "\n")
	}
}

// lines writes n entries, the first on this line unless it holds a key.
func (y *yamlWriter) lines(after bool, n, indent int, entry func(i int)) {
	for i := range n {
		if i == 0 && after {
			y.b.WriteByte('\n')
		}
		if i > 0 || after {
			y.pad(indent)
		}
		entry(i)
	}
}

// longKey is the longest key a parser finds without the "? " mark.
const longKey = 1000

// yamlKey is a key with its colon, where indent spaces stand before it.
func yamlKey(key string, indent int) string {
	k := yamlText(key)
	if len(k) > longKey {
		return "? " + k + "\n" + strings.Repeat(" ", indent) + ":"
	}
	return k + ":"
}

// member writes a key and its value.
func (y *yamlWriter) member(key string, v any, indent int) {
	y.b.WriteString(yamlKey(key, indent))
	if _, list := v.([]any); !list {
		indent += yamlIndent
	}
	y.value(v, indent, true)
}

// block writes a text of several lines as a literal block.
func (y *yamlWriter) block(s string, indent int) {
	body, ends := strings.CutSuffix(s, "\n")
	y.b.WriteByte('|')
	if !ends {
		y.b.WriteByte('-')
	}
	y.b.WriteByte('\n')
	for _, line := range strings.Split(body, "\n") {
		if line != "" {
			y.pad(indent)
			y.b.WriteString(line)
		}
		y.b.WriteByte('\n')
	}
}

// yamlBlock reports whether a literal block holds s as it is: more than
// one line, the first one and the last one with text and no indent on the
// first, no line that ends with a space, and nothing a parser changes in a block (a
// carriage return, a tab, a control character).
func yamlBlock(s string) bool {
	body := strings.TrimSuffix(s, "\n")
	if !strings.Contains(s, "\n") || body == "" || strings.ContainsFunc(s, func(r rune) bool { return r != '\n' && !yamlPrintable(r) }) || !utf8.ValidString(s) {
		return false
	}
	lines := strings.Split(body, "\n")
	if lines[0] == "" || lines[0][0] == ' ' || lines[len(lines)-1] == "" {
		return false
	}
	for _, line := range lines {
		if strings.HasSuffix(line, " ") {
			return false
		}
	}
	return true
}

// yamlPrintable reports whether r may stand in YAML text as it is, outside
// quotes: no control character, no tab, no line break of any YAML version,
// no space but the plain one and no byte order mark.
func yamlPrintable(r rune) bool {
	return r == ' ' || unicode.IsPrint(r) && !unicode.IsSpace(r)
}

// yamlBare reports whether a text may start as s does without quotes: with
// a letter, a character outside ASCII or a sign no parser reads as syntax.
// A sign or a dot could start a number, and so could a digit, or a date or
// a time, unless a letter follows that none of them has.
func yamlBare(s string) bool {
	first, _ := utf8.DecodeRuneInString(s)
	if first >= '0' && first <= '9' {
		return noNumber.MatchString(s)
	}
	return unicode.IsLetter(first) || first >= utf8.RuneSelf || strings.ContainsRune("_/($<", first)
}

// noNumber finds a letter no number, date or time has: not one of a hex
// number, 0x, 0o, 0b, 1e5, or the T and Z of a time.
var noNumber = regexp.MustCompile(`(?i)[g-np-suvwy]`)

// yamlWords are the texts a parser of some version reads as true, false or
// null.
var yamlWords = regexp.MustCompile(`^(?i:y|n|yes|no|on|off|true|false|null)$`)

// yamlText is s on one line: bare when it is safe, else in double quotes.
func yamlText(s string) string {
	bare := s != "" && yamlBare(s) && !strings.HasPrefix(s, "<<") && utf8.ValidString(s) && !yamlWords.MatchString(s) &&
		!strings.ContainsFunc(s, func(r rune) bool { return !yamlPrintable(r) }) &&
		!strings.Contains(s, ": ") && !strings.Contains(s, " #") && !strings.HasSuffix(s, ":") && !strings.HasSuffix(s, " ")
	if bare {
		return s
	}
	return yamlQuoted(s)
}

// yamlQuoted is s in double quotes: JSON's, with every character YAML
// does not print written as an escape too.
func yamlQuoted(s string) string {
	b, _ := marshal(s)
	var out strings.Builder
	for _, r := range string(b) {
		switch {
		case yamlPrintable(r):
			out.WriteRune(r)
		case r > 0xFFFF:
			_, _ = fmt.Fprintf(&out, `\U%08x`, r)
		default:
			_, _ = fmt.Fprintf(&out, `\u%04x`, r)
		}
	}
	return out.String()
}

// yamlExponent is a JSON number with an exponent, in parts.
var yamlExponent = regexp.MustCompile(`^(-?[0-9]+)(\.[0-9]+)?([eE])([-+]?)([0-9]+)$`)

// yamlNumber is a number's JSON text as every version reads it: YAML 1.1
// takes 1e5 for text, 1.0e+5 for the number.
func yamlNumber(s string) string {
	m := yamlExponent.FindStringSubmatch(s)
	if m == nil {
		return s
	}
	if m[2] == "" {
		m[2] = ".0"
	}
	if m[4] == "" {
		m[4] = "+"
	}
	return strings.Join(m[1:], "")
}
