package commands

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// parityLeaves are the types a value ends in, each with values of it as
// JSON and what is sent for them as JSON ("" is refused).
var parityLeaves = []struct {
	name   string
	values map[string]string
}{
	{"String", map[string]string{`"a"`: `"a"`, `""`: `""`, `5`: "", `{"x":1}`: ""}},
	{"ID", map[string]string{`"a"`: `"a"`, `7`: `"7"`, `1.5`: ""}},
	{"Int", map[string]string{`5`: `5`, `"6"`: `6`, `2147483648`: "", `"x"`: "", `1.5`: ""}},
	{"Float", map[string]string{`1.5`: `1.5`, `"2"`: `2`, `"x"`: "", `true`: ""}},
	{"Boolean", map[string]string{`true`: `true`, `"maybe"`: "", `1`: ""}},
	{"Genre", map[string]string{`"fiction"`: `"FICTION"`, `"nope"`: "", `1`: ""}},
	{"Big", map[string]string{`5`: `5`, `"007"`: `7`, `2147483648`: `2147483648`, `"x"`: "", `1.5`: ""}},
	{"Dec", map[string]string{`1.5`: `1.5`, `"2"`: `2`, `"x"`: "", `true`: ""}},
	{"When", map[string]string{`"2030-01-02T03:04:05Z"`: `"2030-01-02T03:04:05Z"`, `"x"`: "", `5`: ""}},
	{"Day", map[string]string{`"2030-01-02"`: `"2030-01-02"`, `"x"`: "", `5`: ""}},
	{"JSON", map[string]string{`{"a":[null]}`: `{"a":[null]}`, `5`: `5`}},
	{"Size", map[string]string{ // keys in order, as JSON writes them
		`{"tag":"a","w":1}`:               `{"tag":"a","w":1}`,
		`{"h":null,"w":1}`:                `{"h":null,"w":1}`,
		`{"in":[{"w":2}],"w":1}`:          `{"in":[{"w":2}],"w":1}`,
		`{}`:                              "", // w: Int! is missing
		`{"w":null}`:                      "",
		`{"w":"x"}`:                       "",
		`{"tag":null,"w":1}`:              "", // String! with a default takes no null
		`{"w":1,"zz":2}`:                  "",
		`{"in":[null],"w":1}`:             "",
		`{"in":[{"in":[]}],"w":1}`:        "",
		`{"in":[{"w":2147483648}],"w":1}`: "",
		`"x"`:                             "",
	}},
}

// parityShapes are the types around a leaf (%s).
var parityShapes = []string{"%s", "%s!", "[%s]", "[%s!]!", "[[%s!]!]", "[[%s]]", "[[%s!]]!"}

// parityWant is what a value of a type sends, by the rules of GraphQL and
// the leaf's table; ok is false where it is refused. A blank ID is refused
// where the type takes no null.
func parityWant(typ string, v any, leaf map[string]string) (any, bool) {
	inner, required := strings.CutSuffix(typ, "!")
	if v == nil {
		return nil, !required
	}
	if strings.HasPrefix(inner, "[") {
		out := []any{}
		for _, x := range v.([]any) {
			n, ok := parityWant(inner[1:len(inner)-1], x, leaf)
			if !ok {
				return nil, false
			}
			out = append(out, n)
		}
		return out, true
	}
	if s, ok := v.(string); ok && inner == "ID" && strings.TrimSpace(s) == "" {
		return s, !required
	}
	b, _ := json.Marshal(v)
	want := leaf[string(b)]
	if want == "" {
		return nil, false
	}
	return parityJSON(want), true
}

func parityJSON(s string) any {
	v, err := decodeInput([]byte(s))
	if err != nil {
		panic(err)
	}
	return v
}

// parityValues are the values tried of a type: each of the leaf's inside
// each list level, null at each level, an empty list and, for an ID, a
// blank one.
func parityValues(typ string, leaf map[string]string) []any {
	inner := strings.TrimSuffix(typ, "!")
	out := []any{nil}
	if !strings.HasPrefix(inner, "[") {
		for _, s := range sortedKeys(leaf) {
			out = append(out, parityJSON(s))
		}
		if inner == "ID" {
			out = append(out, "", " ")
		}
		return out
	}
	out = append(out, []any{})
	var good any
	items := parityValues(inner[1:len(inner)-1], leaf)
	for _, x := range items {
		if _, ok := parityWant(inner[1:len(inner)-1], x, leaf); ok && x != nil {
			good = x
		}
	}
	for _, x := range items {
		out = append(out, []any{x}, []any{good, x})
	}
	return out
}

// parityWords is a value as an argument's or a field's flag takes it (a
// list's items one by one); ok is false where text cannot say it (null for
// a string, a number for a String or a Boolean, whose text "1" is true).
func parityWords(typ, leaf string, v any) (words []string, ok bool) {
	inner := strings.TrimSuffix(typ, "!")
	list := strings.HasPrefix(inner, "[")
	isJSON := strings.HasPrefix(inner, "[[") || leaf == "JSON" || leaf == "Size"
	items := []any{v}
	if list {
		if items, ok = v.([]any); !ok || len(items) == 0 {
			return nil, false
		}
	}
	for _, x := range items {
		s, text := x.(string)
		b, _ := json.Marshal(x)
		switch _, num := x.(json.Number); {
		case isJSON:
			words = append(words, string(b))
		case text:
			words = append(words, s)
		case x == nil || leaf == "String" || leaf == "ID" || num == (leaf == "Boolean"):
			return nil, false
		default:
			words = append(words, string(b))
		}
	}
	return words, true
}

// TestArgumentAndFieldChecksAlike (blind test 5, F11, F54, F55, F56, F73):
// an argument and an input field of one type take and refuse the same
// values and send the same, by every way in: the argument's flag, its
// words, Ctx.Call, api graphql's --var; the field's flag, the object's
// JSON (inline, @file, stdin) and Ctx.Call by object and by field. It
// walks every built-in scalar, an enum, custom scalars of each kind and an input object
// through every shape of parityShapes, with a good and a bad value, null
// and a blank ID at every level: a list of lists was sent unchecked where
// it was an argument, a list of objects did not say which fields it must
// hold, null went out where the type takes none, and an empty ID in a
// list of required ones.
func TestArgumentAndFieldChecksAlike(t *testing.T) {
	t.Parallel()
	for _, l := range parityLeaves {
		for _, s := range parityShapes {
			typ := fmt.Sprintf(s, l.name)
			t.Run(typ, func(t *testing.T) {
				t.Parallel()
				parityOfType(t, l.name, typ, l.values)
			})
		}
	}
}

// parityOfType runs every value of one type by every way in.
func parityOfType(t *testing.T, leaf, typ string, values map[string]string) {
	t.Helper()
	list := decodeList(t, parityList(t, leaf, typ))
	run := func(stdin, command string, vars map[string]any, args ...string) jsonRun {
		t.Helper()
		return runJSONList(t, list, stdin, command, vars, args...)
	}
	file := filepath.Join(t.TempDir(), "in.json")
	for _, v := range parityValues(typ, values) {
		b, _ := json.Marshal(v)
		obj := `{"v":` + string(b) + `}`
		if err := os.WriteFile(file, []byte(obj), 0o600); err != nil {
			t.Fatal(err)
		}
		want, ok := parityWant(typ, v, values)
		check := func(way string, inField bool, r jsonRun) {
			t.Helper()
			what := fmt.Sprintf("%s %s via %s", typ, b, way)
			if !ok {
				if r.code != commandspec.ExitUsage || r.sent != nil {
					t.Errorf("%s: exit %d, sent %v; want exit 2, nothing sent: %s", what, r.code, r.sent, r.stderr)
				}
				return
			}
			got := r.sent["v"]
			if inField {
				in, _ := r.sent["input"].(map[string]any)
				got = in["v"]
			}
			g, _ := json.Marshal(got)
			w, _ := json.Marshal(want)
			if r.code != 0 || r.sent == nil || string(g) != string(w) {
				t.Errorf("%s: exit %d, sent %s; want %s: %s", what, r.code, g, w, r.stderr)
			}
		}
		call := []string{"probe", "call"}
		check("Call", false, run("", "arg", map[string]any{"v": v}, call...))
		check("Call object", true, run("", "field", map[string]any{"input": map[string]any{"v": v}}, call...))
		if leaf != "Size" { // an input object inside one is no argument
			check("Call field", true, run("", "field", map[string]any{"input.v": v}, call...))
		}
		check("--input-json", true, run("", "", nil, "field", "--input-json", obj))
		check("--input-json @file", true, run("", "", nil, "field", "--input-json", "@"+file))
		check("--input-json -", true, run(obj, "", nil, "field", "--input-json", "-"))
		if text, can := parityVar(typ, leaf, v); can {
			doc := "mutation($v: " + typ + ") { arg(v: $v) { id } }"
			check("api --var", false, run("", "", nil, "api", "graphql", "--query", doc, "--var", "v="+text))
			check("api --var-stdin", false, run(text, "", nil, "api", "graphql", "--query", doc, "--var-stdin", "v"))
		}
		words, can := parityWords(typ, leaf, v)
		if !can {
			continue
		}
		whole := list.Command("arg").Whole("v") != nil && leaf == "Size" && !strings.HasPrefix(typ, "[")
		name := "--v="
		if whole {
			name = "--v-json="
		}
		var flags []string
		for _, w := range words {
			flags = append(flags, name+w)
		}
		check("flag", false, run("", "", nil, append([]string{"arg"}, flags...)...))
		if !whole {
			check("words", false, run("", "", nil, append([]string{"word", "--"}, words...)...))
		}
		if leaf != "Size" { // an input object inside one has no flag
			check("field flag", true, run("", "", nil, append([]string{"field"}, flags...)...))
		}
	}
}

// parityVar is a value as api graphql's --var takes it; ok is false where
// text cannot say it.
func parityVar(typ, leaf string, v any) (string, bool) {
	s, isText := v.(string)
	b, _ := json.Marshal(v)
	_, num := v.(json.Number)
	switch one := !strings.HasPrefix(typ, "["); {
	case one && leaf == "Boolean" && num:
		return "", false // its text "1" is true, as the flag's
	case one && isText && strings.TrimSpace(s) == "":
		return "", false
	case one && (leaf == "String" || leaf == "ID"):
		return s, isText
	}
	return string(b), true
}

// parityList is a list whose commands take v of one type: arg by its flag,
// word as words, field as a field of an input object.
func parityList(t *testing.T, leaf, typ string) []byte {
	t.Helper()
	sdl := `
scalar JSON
scalar Big
scalar Dec
scalar When
scalar Day
enum Genre { FICTION HISTORY }
input Size { w: Int! h: Int = 1 tag: String! = "x" in: [Size!] }
input In { v: ` + typ + ` other: String }
type Out { id: ID! }
type Query { ping: String }
type Mutation { arg(v: ` + typ + `): Out! word(v: ` + typ + `): Out! field(input: In!): Out! }
`
	return genListWith(t, sdl, commandgen.Config{Scalars: map[string]string{"JSON": commandspec.ArgJSON, "Big": commandspec.ArgInt, "Dec": commandspec.ArgFloat, "When": commandspec.ArgTime, "Day": commandspec.ArgDate}}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Add(&commandspec.Command{Name: "probe call", Kind: commandspec.KindCustom, Summary: "Send through Ctx.Call", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		switch {
		case strings.HasPrefix(typ, "["):
			return pos(m, "word", "v...")
		case leaf == "Size":
			return nil // one input object is flags, never a word
		}
		return pos(m, "word", "v")
	}))
}
