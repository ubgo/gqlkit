package commands

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const pairsSDL = `
type Owner { name: String! }
type Pair { key: String! val: String owner: Owner! }
type Box { pairs: [Pair!]! }
type Query { pair: Pair pairs: [Pair!]! box: Box! }
type Mutation { setPairs: [Pair!]! setBox: Box! }`

// TestAFieldNameOrJQIsReadAlike (class guard, I10 of blind test 7): where a
// setting takes a field's name or jq, the text is a name where it is one
// (letters, digits, "_", names joined with dots) and jq in every other
// form, whether or not it starts with a dot. Every form × every such
// setting × a list's format, a command's own and one with a From × a query
// and a mutation gives what the jq gives, over a list from the generator;
// one whose field is not there fails generation; and one that is no jq
// fails that and App.Check of a list made by hand.
//
// TestEveryExpressionAndGlobFailsGenerationWhenBroken missed this: its
// broken Key and Value started with a dot, and only those were checked.
func TestAFieldNameOrJQIsReadAlike(t *testing.T) {
	t.Parallel()
	const row = `{"key":"A","val":"v","owner":{"name":"bob"}}`
	forms := map[string]string{ // what each gives of the row
		"key": "A", ".key": "A", "(.key)": "A", `."key"`: "A", `.["key"]`: "A", ". | .key": "A", "[.key] | .[0]": "A", "def f: .key; f": "A", ".key as $k | $k": "A", "first(.key)": "A",
		"owner.name": "bob", ".owner.name": "bob", `.owner["name"]`: "bob", ".owner | .name": "bob",
		`"P_" + .key`: "P_A", `. | "P_" + .key`: "P_A", `"P_\(.key)"`: "P_A", `@text "P_\(.key)"`: "P_A", `("P_" + .key) | ascii_downcase`: "p_a", `[.key, .owner.name] | join("_")`: "A_bob",
		`if .val then .key else "none" end`: "A", `try .key catch "x"`: "A", `reduce .key as $k (""; . + $k)`: "A", `{key} | .key`: "A", `.val // .key`: "v", `"lit"`: "lit", `. + {a: "="} | .a + .key | ltrimstr("=")`: "A",
	}
	bad := []string{ // not jq
		`"P_" + `, `P_ .key`, `.key ===`, `"P_`, `.key | nosuch`, `if .key`, `$nosuch`, `key val`, "key.",
	}
	absent := []string{"zork", ".zork", "owner.zork", `"P_" + .zork.a`, `if .zork then .zork else .zork end`, `"\(.owner.zork)"`}
	type field struct {
		name string
		of   func(text string) *commandspec.Format
		want func(v string) string
	}
	const kv = commandspec.FormatKeyValue
	fields := []field{
		{"Key", func(s string) *commandspec.Format { return &commandspec.Format{Kind: kv, Key: s, Value: "val"} }, func(v string) string { return v + "=v\n" }},
		{"Value", func(s string) *commandspec.Format { return &commandspec.Format{Kind: kv, Key: "key", Value: s} }, func(v string) string { return "A=" + v + "\n" }},
		{"Columns", func(s string) *commandspec.Format {
			return &commandspec.Format{Kind: commandspec.FormatTable, Columns: commandspec.Columns("T=" + s)}
		}, func(v string) string { return "T\n" + v + "\n" }},
		{"ColumnFromPath", func(s string) *commandspec.Format {
			c := commandspec.ColumnFromPath(s)
			c.Title = "T"
			return &commandspec.Format{Kind: commandspec.FormatTable, Columns: []commandspec.Column{c}}
		}, func(v string) string { return "T\n" + v + "\n" }},
	}
	build := func(f *commandspec.Format, place string) ([]byte, error) {
		res, err := buildWith(t, pairsSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			if place == "list" {
				m.Output.Formats = map[string]*commandspec.Format{"x": f}
				return nil
			}
			own := *f
			if place == "from" {
				own.From = ".pairs"
			}
			var errs []error
			for _, name := range map[string][]string{"command": {"pairs", "setPairs"}, "from": {"box", "setBox"}}[place] {
				errs = append(errs, m.Edit(name, func(c *commandspec.Command) error {
					c.Output = &commandspec.CommandOutput{Define: map[string]*commandspec.Format{"x": &own}}
					return nil
				}))
			}
			return errors.Join(errs...)
		}))
		if err != nil {
			return nil, err
		}
		return listJSON(t, res.Model.List), nil
	}
	for _, f := range fields {
		for _, place := range []string{"list", "command", "from"} {
			for text, want := range forms {
				list, err := build(f.of(text), place)
				if err != nil {
					t.Errorf("%s %s of a %s's format fails generation: %v", f.name, text, place, err)
					continue
				}
				cmds := []string{"pairs", "set-pairs"}
				if place == "from" {
					cmds = []string{"box", "set-box"}
				}
				for _, cmd := range cmds {
					s := &modelServer{schema: modelSchema(t, pairsSDL)}
					s.fail = func(_ int, req Request, _ *Response) (*Response, error) {
						rows := `[` + row + `]`
						return &Response{Data: picked(req.Document, json.RawMessage(`{"pairs":`+rows+`,"setPairs":`+rows+`,"box":{"pairs":`+rows+`},"setBox":{"pairs":`+rows+`}}`))}, nil
					}
					r := runModelApp(t, decodeList(t, list), s, nil, nil, cmd, "-o", "x")
					if r.code != 0 || r.stdout != f.want(want) {
						t.Errorf("%s %s of a %s's format, %s: exit %d %q %s, want %q", f.name, text, place, cmd, r.code, r.stdout, r.stderr, f.want(want))
					}
				}
			}
			for _, text := range bad {
				if _, err := build(f.of(text), place); err == nil {
					t.Errorf("%s %q of a %s's format is no jq and passes generation", f.name, text, place)
				}
			}
			for _, text := range absent {
				if _, err := build(f.of(text), place); err == nil || !strings.Contains(err.Error(), "zork") {
					t.Errorf("%s %s of a %s's format reads no field and passes generation: %v", f.name, text, place, err)
				}
			}
		}
		list, err := build(f.of("key"), "list")
		if err != nil {
			t.Fatal(err)
		}
		for _, text := range bad {
			l := decodeList(t, list)
			l.Output.Formats["x"] = f.of(text)
			runModelApp(t, l, &modelServer{schema: modelSchema(t, pairsSDL)}, func(a *App) {
				if err := a.Check(); err == nil || !strings.Contains(err.Error(), "format x") {
					t.Errorf("%s %q of a list made by hand passes Check: %v", f.name, text, err)
				}
			}, nil, "--help")
		}
	}
}
