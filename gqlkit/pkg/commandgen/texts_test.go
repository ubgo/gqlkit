package commandgen

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Blind test 7, the rest of I7: a hook's default that is not UTF-8 was
// changed before anything checked it. It fails generation in every form a
// default has; a schema whose descriptions are Latin-1 still
// generates, as it did.
func TestADefaultThatIsNotUTF8FailsGeneration(t *testing.T) {
	t.Parallel()
	const bad = "caf\xe9"
	const sdl = `type Query { a(s: String, l: [String!], j: JSON, o: In): String }
scalar JSON
input In { s: String }`
	type named string
	for name, tc := range map[string]struct {
		arg string
		def any
	}{
		"text":          {"s", bad},
		"a named text":  {"s", named(bad)},
		"list":          {"l", []string{"x", bad}},
		"JSON text":     {"j", `{"a":"` + bad + `"}`},
		"map":           {"j", map[string]any{"a": map[string]any{"b": bad}}},
		"key":           {"j", map[string]any{bad: 1}},
		"a Go struct":   {"j", struct{ Doc string }{bad}},
		"input object":  {"o", map[string]any{"s": bad}},
		"object's text": {"o", `{"s":"` + bad + `"}`},
	} {
		_, err := generate(t, sdl, func(m *Model) error {
			c := m.Field("a")
			a := c.Arg(tc.arg)
			if tc.arg == "o" {
				a = c.Whole("o")
			}
			a.Default = tc.def
			return nil
		})
		if err == nil || !strings.Contains(err.Error(), "argument "+tc.arg+": Default ") || !strings.Contains(err.Error(), "is not UTF-8 text") || strings.Contains(err.Error(), "caf") {
			t.Errorf("%s: %v", name, err)
		}
	}
	for at, set := range map[string]func(m *Model){
		"Secrets.Mask":                  func(m *Model) { m.Secrets.Mask = bad },
		"command a: Confirm.Message":    func(m *Model) { m.Field("a").Confirm = &commandspec.Confirm{Message: bad} },
		"command a: Args[0].Choices[0]": func(m *Model) { m.Field("a").Arg("s").Choices = []string{bad} },
	} {
		if _, err := generate(t, sdl, func(m *Model) error { set(m); return nil }); err == nil || !strings.Contains(err.Error(), at+" is not UTF-8 text") {
			t.Errorf("%s: %v", at, err)
		}
	}
	for _, sdl := range []string{
		"\"\"\"" + bad + "\"\"\"\ntype Query { a(x: String): String }",
		"type Query { \"" + bad + "\" a(\"" + bad + "\" x: String): String }",
		"type Query { a(x: String): String @deprecated(reason: \"" + bad + "\") }",
		"enum E { \"" + bad + "\" A }\ninput I { \"" + bad + "\" x: String = \"" + bad + "\" e: E }\ntype Query { a(i: I, e: E): E }",
	} {
		if _, err := generate(t, sdl, nil); err != nil {
			t.Errorf("%q: %v", sdl, err)
		}
	}
}

// TestADefaultWithHalfACharacterFailsGeneration (blind test 8, J77): JSON of
// a hook's that escapes half of a surrogate pair was written as U+FFFD.
func TestADefaultWithHalfACharacterFailsGeneration(t *testing.T) {
	t.Parallel()
	const sdl = `type Query { a(j: JSON, l: [JSON!], o: In): String }
scalar JSON
input In { s: String j: JSON }`
	for text, bad := range map[string]bool{`"x\ud83d"`: true, `"\uDE00x"`: true, `{"\ud83d":1}`: true, `{"s":"\ud83d"}`: true, `"\ud83d\ude00"`: false, `"\\ud83d"`: false, `"\ufffd"`: false} {
		raw := json.RawMessage(text)
		for name, set := range map[string]func(m *Model) error{
			"JSON text": func(m *Model) error { m.Field("a").Arg("j").Default = text; return nil },
			"raw JSON":  func(m *Model) error { m.Field("a").Arg("j").Default = raw; return nil },
			"nested":    func(m *Model) error { m.Field("a").Arg("j").Default = map[string]any{"a": []any{raw}}; return nil },
			"list":      func(m *Model) error { m.Field("a").Arg("l").Default = []any{text}; return nil },
			"object":    func(m *Model) error { m.Field("a").Whole("o").Default = `{"j":` + text + `}`; return nil },
			"value": func(m *Model) error {
				if err := m.Fill(m.Field("a"), "j", "v"); err != nil {
					return err
				}
				m.Values["v"].Default = &text
				return nil
			},
		} {
			if name == "raw JSON" && !bad {
				continue // a text in raw JSON is read as a text default is
			}
			_, err := generate(t, sdl, func(m *Model) error {
				m.Field("a").Arg("j").Kind, m.Field("a").Arg("l").Kind = commandspec.ArgJSON, commandspec.ArgJSON
				return set(m)
			})
			if bad && (err == nil || !strings.Contains(err.Error(), "Default ") || !strings.Contains(err.Error(), "half of a character")) || !bad && err != nil {
				t.Errorf("%s %s: %v", name, text, err)
			}
		}
	}
}

func generate(t *testing.T, sdl string, hook func(m *Model) error) (*Summary, error) {
	t.Helper()
	dir := t.TempDir()
	schema := filepath.Join(dir, "s.graphql")
	if err := os.WriteFile(schema, []byte(sdl), 0o600); err != nil {
		t.Fatal(err)
	}
	return Generate(Config{Schema: []string{schema}, Output: filepath.Join(dir, "cmdlist"), Package: "cmdlist"}, Hook(func(m *Model) error {
		if hook == nil {
			return nil
		}
		return hook(m)
	}))
}
