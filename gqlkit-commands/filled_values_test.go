package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// filledSDL has an argument of each kind whose words may name a file, at
// the top level and inside an input object, and what a lookup answers.
const filledSDL = `scalar JSON
input Filter { a: String }
input Text { v: String! }
input Any { j: JSON! }
type Query { hint: String }
type Mutation {
  file(v: String!): Int
  files(v: [String!]!): Int
  json(v: JSON!): Int
  jsons(v: [JSON!]!): Int
  object(v: Filter!): Int
  secret(v: String!): Int
  secretJson(v: JSON!): Int
  inFile(w: Text!): Int
  inJson(w: Any!): Int
}`

// filledKinds are the commands of filledSDL and the argument filled; json
// says its text is read as JSON.
var filledKinds = map[string]struct {
	arg  string
	json bool
}{
	"file": {"v", false}, "files": {"v", false}, "json": {"v", true}, "jsons": {"v", true}, "object": {"v", true},
	"secret": {"v", false}, "secretJson": {"v", true}, "inFile": {"w.v", false}, "inJson": {"w.j", true},
}

// notTyped are the sources of a value no person types, each filling
// argument a of command field with text.
var notTyped = map[string]func(m *commandgen.Model, field, arg, text string) error{
	"a fallback": func(m *commandgen.Model, field, arg, _ string) error {
		m.Values["x"] = &commandspec.Value{Flag: commandspec.Ptr(""), Fallback: &commandspec.Fallback{Query: "{ hint }", Pick: ".hint"}}
		return m.Fill(m.Field(field), arg, "x")
	},
	"the app's setting": func(m *commandgen.Model, field, arg, _ string) error { return m.Fill(m.Field(field), arg, "set") },
	"the app's query":   func(m *commandgen.Model, field, arg, _ string) error { return m.Fill(m.Field(field), arg, "asked") },
	"a value's default": func(m *commandgen.Model, field, arg, text string) error {
		m.Values["x"] = &commandspec.Value{Flag: commandspec.Ptr(""), Default: &text}
		return m.Fill(m.Field(field), arg, "x")
	},
	"a lookup": func(m *commandgen.Model, field, arg, _ string) error {
		m.Arguments = map[string]*commandspec.ListBinding{"found": {Resolve: &commandspec.Resolve{Query: "{ hint }", Pick: ".hint"}}}
		a := argOf(m.Field(field), arg)
		a.Source, a.Flag = &commandspec.ArgSource{Resolve: "found"}, ""
		return nil
	},
	"an argument's default": func(m *commandgen.Model, field, arg, text string) error {
		a := argOf(m.Field(field), arg)
		a.Default, a.SendDefault = text, true
		return nil
	},
	"a Ctx.Call variable": func(*commandgen.Model, string, string, string) error { return nil },
	"a hook's change":     func(*commandgen.Model, string, string, string) error { return nil },
}

// Blind test 8 (J27): the text of a value was read as its flag's is,
// whoever gave it, so an answer of the server ("@t/priv.json", a path, "-")
// that filled a file or JSON argument chose a file of the person's
// machine, or stdin, and it was sent. Every source of a value no person
// types × every argument that can name a file × every spelling: the text
// is the value itself. Typed, the same words read the file.
func TestOnlyATypedWordNamesAFile(t *testing.T) {
	t.Parallel()
	const held = "local-file-31337"
	path := filepath.Join(t.TempDir(), "priv.json")
	if err := os.WriteFile(path, []byte(`{"a":"`+held+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	spellings := map[string]string{"@path": "@" + path, "a path": path, "stdin": "-", "a plain name": "go.mod"} // the last is a file where the test runs
	run := func(t *testing.T, source, field, text string, typed bool) (result, any, bool) {
		k := filledKinds[field]
		quoted, _ := json.Marshal(text)
		res, err := buildWith(t, filledSDL, commandgen.Config{Scalars: map[string]string{"JSON": commandspec.ArgJSON}}, hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			m.Field("secret").Arg("v").Secret = true
			m.Field("secretJson").Arg("v").Secret = true
			whole := m.Field("object") // filled whole: none of its fields has a flag
			whole.Args = slices.DeleteFunc(whole.Args, func(a *commandspec.Arg) bool { return a.Field != "" })
			for f, k := range filledKinds {
				if !k.json && f != "secret" {
					m.Field(f).Arg(k.arg).File = true
				}
			}
			m.Hooks.Before = []commandspec.HookRef{{Hook: "change", Commands: []string{"*"}}}
			m.Add(runCommand(nil))
			if typed {
				if err := m.Fill(m.Field(field), k.arg, "x"); err != nil {
					return err
				}
				m.Values["x"].Flag = commandspec.Ptr("x-value")
				return nil
			}
			return notTyped[source](m, field, k.arg, text)
		}))
		if err != nil {
			if source == "a lookup" && field == "object" && strings.Contains(err.Error(), "Pick") {
				return result{}, nil, false // a text is no object, whatever it says
			}
			if !strings.Contains(source, "default") {
				t.Fatalf("%s for %s: %v", source, field, err)
			}
			if !strings.Contains(err.Error(), "Default") {
				t.Errorf("%s for %s: the generation blames something else: %v", source, field, err)
			}
			return result{}, nil, false // refused where the author sees it
		}
		e := newEnv(t, listJSON(t, res.Model.List))
		e.fake.on("hint", string(quoted))
		e.fake.on(field, "1")
		e.value = func(ctx context.Context, _ *cobra.Command, name string) (string, bool, error) {
			switch name {
			case "set":
				return text, true, nil
			case "asked":
				data, err := Query(ctx, "{ hint }", nil)
				if err != nil {
					return "", false, err
				}
				var ans struct{ Hint string }
				err = json.Unmarshal(data, &ans)
				return ans.Hint, true, err
			}
			return "", false, nil
		}
		in := func(v any) map[string]any {
			if slices.Contains([]string{"files", "jsons"}, field) {
				v = []any{v}
			}
			head, rest, nested := strings.Cut(k.arg, ".")
			if nested {
				return map[string]any{head: map[string]any{rest: v}}
			}
			return map[string]any{head: v}
		}
		e.setup = func(a *App) {
			a.Hook("change", func(h *HookCtx) error {
				if source == "a hook's change" && !typed && h.Command != "lookup" {
					h.Variables = in(text)
				}
				return nil
			}, NeedsSecrets)
			a.Handle("run", func(c *Ctx) error { _, err := c.Call(commandspec.Kebab(field), in(text)); return err })
		}
		args := []string{commandspec.Kebab(field)}
		switch {
		case typed:
			args = append(args, "--x-value", text)
		case source == "a Ctx.Call variable":
			args = []string{"run"}
		case source == "a hook's change" && strings.HasPrefix(field, "secret"):
			args = append(args, "--v-stdin")
		case source == "a hook's change":
			flag := e.flagOf(args[0], k.arg)
			args = append(args, "--"+flag+"="+map[bool]string{true: `{}`, false: os.DevNull}[k.json])
		}
		r := e.run(`{"a":"`+held+`"}`, args...)
		for _, req := range e.fake.requests() {
			if strings.Contains(req.Query, field+"(") {
				v := req.Variables[strings.Split(k.arg, ".")[0]]
				if obj, ok := v.(map[string]any); ok && strings.Contains(k.arg, ".") {
					v = obj[strings.Split(k.arg, ".")[1]]
				}
				if l, ok := v.([]any); ok && len(l) == 1 {
					v = l[0]
				}
				return r, v, true
			}
		}
		return r, nil, false
	}
	for source := range notTyped {
		t.Run(source, func(t *testing.T) {
			t.Parallel()
			for field, k := range filledKinds {
				for name, text := range spellings {
					at := fmt.Sprintf("%s for %s, %s", source, field, name)
					r, v, sent := run(t, source, field, text, false)
					if shown, _ := json.Marshal(v); strings.Contains(string(shown)+r.stdout+r.stderr, held) {
						t.Errorf("%s: the file or stdin was read: %s %s %s", at, shown, r.stdout, r.stderr)
					}
					switch {
					case sent && v != any(text):
						t.Errorf("%s: sent %v, want the text itself", at, v)
					case !sent && r.code == 0 && name != "a plain name" && strings.Contains(source, "default"): // generation refused it
					case !sent && !k.json:
						t.Errorf("%s: nothing sent: %d %s", at, r.code, r.stderr)
					case !sent && r.code != 0 && (r.code != commandspec.ExitUsage || strings.Contains(r.stderr, path)):
						t.Errorf("%s: want exit 2 without the text: %d %s", at, r.code, r.stderr)
					}
				}
			}
		})
	}
	t.Run("typed", func(t *testing.T) {
		t.Parallel()
		for field, k := range filledKinds {
			if strings.HasPrefix(field, "secret") {
				continue // a value that fills a secret has no flag
			}
			for name, text := range spellings {
				if name == "a plain name" || name == "a path" && k.json && field != "object" {
					continue // a path without the sign is for a file argument and a whole object
				}
				if r, v, _ := run(t, "", field, text, true); !strings.Contains(fmt.Sprint(v), held) {
					t.Errorf("a value's flag for %s, %s: want the file's text, sent %v: %d %s", field, name, v, r.code, r.stderr)
				}
			}
		}
	})
}

// flagOf is the flag of a command's argument.
func (e *env) flagOf(command, arg string) string {
	return argOf(decodeList(e.t, e.list).Command(command), arg).Flag
}

// argOf is a command's argument, or the whole input object of that name.
func argOf(c *commandspec.Command, name string) *commandspec.Arg {
	if a := c.Arg(name); a != nil {
		return a
	}
	return c.Whole(name)
}
