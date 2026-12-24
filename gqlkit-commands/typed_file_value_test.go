package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestATypedFileIsOneValue (class guard; K22 of blind test 9): a value typed
// as a file is what the file holds for every reader of the run: the argument
// it fills, a list lookup (its Uses, its variable, its Pick), another value's
// fallback, and the Go code of the command. A file, a JSON and an object
// argument, a list of files × each way to name the text × the readers.
func TestATypedFileIsOneValue(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	const obj = `{"n":7}`
	note, second, data := write("note.txt", "KEPT, whole"), write("second.txt", "TWO"), write("in.json", obj)
	kinds := map[string]struct {
		typed [][]string // the texts of the flag
		stdin string
		want  string // what every reader gets
	}{
		"body":  {typed: [][]string{{note}, {"@" + note}, {"-"}}, stdin: "KEPT, whole", want: "KEPT, whole"},
		"data":  {typed: [][]string{{"@" + data}, {"-"}, {obj}}, stdin: obj, want: obj},
		"in":    {typed: [][]string{{"@" + data}, {data}, {"-"}, {obj}}, stdin: obj, want: obj},
		"notes": {typed: [][]string{{"@" + note, second}}, want: "KEPT, whole,TWO"},
	}
	for _, arg := range sortedKeys(kinds) {
		for _, reader := range []string{"variable", "pick", "fallback"} {
			for _, mode := range []string{"", commandspec.ModeWrap, commandspec.ModeReplace} {
				k := kinds[arg]
				list := genListWith(t, `
scalar JSON
input In { n: Int }
type P { id: ID }
type Query { find(text: String): P }
type Mutation { put(owner: ID!, `+arg+`: `+map[string]string{"body": "String", "data": "JSON", "in": "In", "notes": "[String!]"}[arg]+`): Boolean }`, commandgen.Config{Scalars: map[string]string{"JSON": "json"}}, hook(func(m *commandgen.Model) error {
					m.App.Name = "acme"
					m.Flags.Lists.Comma = commandspec.CommaAll // a file's commas are its own
					m.Values = map[string]*commandspec.Value{"text": {Flag: commandspec.Ptr("text")}, "who": {}}
					doc, pick := "query($text: String) { find(text: $text) { id } }", ".find.id"
					if reader == "pick" {
						doc, pick = "{ find { id } }", ".find.id + $text"
					}
					c := m.Field("put")
					if arg == "in" { // the object whole, without its fields' flags
						c.Args = slices.DeleteFunc(c.Args, func(a *commandspec.Arg) bool { return a.Field != "" })
						c.Whole("in").Source, c.Whole("in").Flag = &commandspec.ArgSource{Value: "text"}, ""
					} else if err := m.Fill(c, arg, "text"); err != nil {
						return err
					} else if arg != "data" {
						c.Arg(arg).File = true
					}
					if reader == "fallback" {
						m.Values["who"].Fallback = &commandspec.Fallback{Query: doc, Pick: pick}
						if err := m.Fill(c, "owner", "who"); err != nil {
							return err
						}
					} else {
						m.Arguments = map[string]*commandspec.ListBinding{"find": {Resolve: &commandspec.Resolve{Uses: []string{"text"}, Query: doc, Pick: pick}}}
						c.Arg("owner").Source, c.Arg("owner").Flag = &commandspec.ArgSource{Resolve: "find"}, ""
					}
					if mode != "" {
						c.Custom = &commandspec.CustomSpec{Mode: mode}
					}
					return m.Rename("put", "put")
				}))
				for _, typed := range k.typed {
					e := newEnv(t, list)
					e.fake.on("find", `{"id":"f-"}`)
					e.fake.on("put", "true")
					code := k.want
					e.setup = func(a *App) {
						own := func(c *Ctx) error {
							v, _, err := c.Value("text")
							code = v
							return err
						}
						switch mode {
						case commandspec.ModeWrap:
							a.Wrap("put", func(c *Ctx, next func() (*Result, error)) (*Result, error) {
								if err := own(c); err != nil {
									return nil, err
								}
								return next()
							})
						case commandspec.ModeReplace:
							a.Handle("put", func(c *Ctx) error {
								if err := own(c); err != nil {
									return err
								}
								_, err := c.Call("put", nil)
								return err
							})
						}
					}
					args := []string{"put"}
					for _, s := range typed {
						args = append(args, "--text", s)
					}
					at := fmt.Sprintf("%s, read by %s, mode %q, %v", arg, reader, mode, args)
					r := e.run(k.stdin, args...)
					reqs := e.fake.requests()
					if r.code != 0 || len(reqs) != 2 {
						t.Errorf("%s: exit %d, %d requests: %s", at, r.code, len(reqs), r.stderr)
						continue
					}
					got := reqs[0].Variables["text"]
					if reader == "pick" {
						got = strings.TrimPrefix(fmt.Sprint(reqs[1].Variables["owner"]), "f-")
					}
					if got != k.want || code != k.want {
						t.Errorf("%s: the lookup gets %v and Go code %v, want %q", at, got, code, k.want)
					}
					if sent := sentJSON(map[string]any{"v": reqs[1].Variables[arg]}); arg == "notes" && sent != `{"v":["KEPT, whole","TWO"]}` || arg == "body" && sent != `{"v":"KEPT, whole"}` || (arg == "in" || arg == "data") && sent != `{"v":{"n":7}}` {
						t.Errorf("%s: the argument is %s", at, sent)
					}
				}
			}
		}
	}
}
