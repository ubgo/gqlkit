package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

const fixedSDL = `
type Query { var(key: String): Var vars: [Var!]! }
type Mutation { setvar(key: String): Var }
type Var { key: String value: String secret: Boolean envs: [Env!]! }
type Env { id: ID name: String }
`

// fixedVar is what Go code with fixed fields reads of a variable: a pointer
// left nil is a field nobody fetched, which a plain struct prints as "".
type fixedVar struct {
	Key    *string `json:"key"`
	Secret *bool   `json:"secret"`
	Envs   []struct {
		Name *string `json:"name"`
	} `json:"envs"`
}

func (v fixedVar) whole() bool {
	return v.Key != nil && v.Secret != nil && len(v.Envs) == 1 && v.Envs[0].Name != nil
}

// fixedSelects are --select texts, and whether one asks for all that
// fixedVar reads.
var fixedSelects = map[string]bool{
	"key": false, "key secret": false, "secret envs { name }": false, "key envs { name }": false, "key secret envs { id }": false,
	"key secret envs { name }": true, "value envs { id name } secret key": true, "shown: key secret envs { name }": false,
}

func fixedList(t *testing.T, custom *commandspec.CustomSpec) []byte {
	t.Helper()
	return genListWith(t, fixedSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Output.Formats = map[string]*commandspec.Format{
			"md":    {Kind: commandspec.FormatGo, Columns: commandspec.Columns("key", "secret", ".envs[].name")},
			"plain": {Kind: commandspec.FormatGo},
		}
		m.Add(runCommand(map[string]*commandspec.CustomFlag{"value": {Type: commandspec.CustomFlagString, Doc: "JSON to print"}}))
		for _, f := range []string{"var", "vars", "setvar"} {
			if custom != nil {
				mine := *custom
				m.Field(f).Custom = &mine
			}
			if err := m.Select(m.Field(f), "key value secret envs { id name }"); err != nil {
				return err
			}
		}
		return nil
	}))
}

// fixedAnswer answers a request with the fields its document asks for.
func fixedAnswer(sent *int) Sender {
	values := map[string]any{"key": "K1", "value": "v1", "secret": true, "id": "e1", "name": "staging"}
	var object func(set ast.SelectionSet) map[string]any
	object = func(set ast.SelectionSet) map[string]any {
		out := map[string]any{}
		for _, s := range set {
			f := s.(*ast.Field)
			switch {
			case len(f.SelectionSet) == 0:
				out[f.Alias] = values[f.Name]
			case f.Name == "envs" || f.Name == "vars":
				out[f.Alias] = []any{object(f.SelectionSet)}
			default:
				out[f.Alias] = object(f.SelectionSet)
			}
		}
		return out
	}
	return func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
		*sent++
		doc, err := parser.ParseQuery(&ast.Source{Input: req.Document})
		if err != nil {
			return nil, err
		}
		b, err := json.Marshal(object(doc.Operations[0].SelectionSet))
		return &Response{Data: b}, err
	}
}

// K27: a handler that decodes an answer into its own type printed the fields
// nobody fetched as empty, since a replaced command kept --select. Every
// kind of generated command x every kind of answer x every --select: Go code
// with fixed fields gets them all, or the run ends with 2 before a request.
func TestAReplacedCommandGetsTheFieldsItReads(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		custom *commandspec.CustomSpec
		takes  bool // --select
	}{
		"generated":              {nil, true},
		"replaced":               {&commandspec.CustomSpec{Mode: commandspec.ModeReplace}, false},
		"replaced, with Select":  {&commandspec.CustomSpec{Mode: commandspec.ModeReplace, Select: true}, true},
		"wrapped, prints as run": {&commandspec.CustomSpec{Mode: commandspec.ModeWrap}, true},
	} {
		list := fixedList(t, tc.custom)
		for _, cmd := range []string{"var", "vars", "setvar"} {
			t.Run(name+"/"+cmd, func(t *testing.T) {
				t.Parallel()
				run := func(args ...string) (result, []fixedVar, int) {
					e := newEnv(t, list)
					var got []fixedVar
					sent := 0
					e.setup = func(a *App) {
						answersWith(a, fixedAnswer(&sent))
						a.Handle("run", func(*Ctx) error { return nil })
						a.Format("md", func(io.Writer, any) error { return nil })
						a.Format("plain", func(io.Writer, any) error { return nil })
						for _, n := range []string{"var", "vars", "setvar"} {
							switch {
							case tc.custom == nil:
							case tc.custom.Mode == commandspec.ModeReplace:
								a.Handle(n, func(c *Ctx) error {
									r, err := c.Call(n, nil)
									if err != nil || r == nil {
										return err
									}
									if n != "vars" {
										got = make([]fixedVar, 1)
										return r.Decode(&got[0])
									}
									return r.Decode(&got)
								})
							default:
								a.Wrap(n, func(_ *Ctx, next func() (*Result, error)) (*Result, error) { return next() })
							}
						}
					}
					return e.run("", args...), got, sent
				}
				replaced := tc.custom != nil && tc.custom.Mode == commandspec.ModeReplace
				r, got, sent := run(cmd)
				if r.code != 0 || sent != 1 || replaced && (len(got) != 1 || !got[0].whole()) {
					t.Errorf("a plain run: exit %d, %d sent, decoded %+v (%s)", r.code, sent, got, r.stderr)
				}
				for sel := range fixedSelects {
					r, got, sent := run(cmd, "--select", sel)
					switch {
					case tc.takes && (r.code != 0 || sent != 1):
						t.Errorf("--select %q: exit %d, %d sent (%s)", sel, r.code, sent, r.stderr)
					case !tc.takes && (r.code != commandspec.ExitUsage || sent != 0 || len(got) > 0):
						t.Errorf("--select %q reached a handler with fixed fields: exit %d, %d sent, decoded %+v (%s)", sel, r.code, sent, got, r.stderr)
					}
				}
				help, _, _ := run(cmd, "--help")
				page, _, _ := run("describe", cmd)
				if a, b := strings.Contains(help.stdout, "--select"), strings.Contains(page.stdout, `"select"`); a != tc.takes || b != tc.takes {
					t.Errorf("--select in help %v, in describe %v, want %v", a, b, tc.takes)
				}
			})
		}
	}
}

// K27: a renderer in Go printed a field the answer did not have as empty (a
// secret variable as no secret). Every way an answer comes to lack a field x
// the format with the fields it reads named and without: the renderer gets
// every named field of every row, or the run fails and says which is missing.
func TestAGoFormatGetsTheFieldsItNames(t *testing.T) {
	t.Parallel()
	list := fixedList(t, nil)
	const full = `{"key":"K1","secret":true,"envs":[{"name":"staging"}]}`
	type fixedRun struct {
		args  []string
		whole bool
		code  int // where not whole
	}
	runs := []fixedRun{{[]string{"vars"}, true, 0}, {[]string{"var"}, true, 0}, {[]string{"setvar"}, true, 0}}
	for _, cmd := range []string{"vars", "var", "setvar"} {
		for sel, whole := range fixedSelects {
			runs = append(runs, fixedRun{[]string{cmd, "--select", sel}, whole, commandspec.ExitUsage})
		}
	}
	runs = append(runs,
		fixedRun{[]string{"vars", "--jq", "map({key})"}, false, commandspec.ExitOutputFailed},
		fixedRun{[]string{"vars", "--jq", "map({key, secret})"}, false, commandspec.ExitOutputFailed},
		fixedRun{[]string{"vars", "--jq", "map(del(.envs[].name))"}, false, commandspec.ExitOutputFailed},
		fixedRun{[]string{"vars", "--jq", "map({key, secret, envs})"}, true, 0},
		fixedRun{[]string{"vars", "--jq", ".[0]"}, true, 0},
		fixedRun{[]string{"vars", "--jq", ". + [{key: 1}]"}, false, commandspec.ExitOutputFailed},
		fixedRun{[]string{"vars", "--jq", "[.[0].key]"}, false, commandspec.ExitOutputFailed},
		fixedRun{[]string{"var", "--jq", "{key}"}, false, commandspec.ExitOutputFailed},
	)
	for value, whole := range map[string]bool{
		full: true, "[" + full + "]": true, "[" + full + "," + full + "]": true, "[]": true, "null": true,
		`{"key":"K1","secret":false,"envs":[]}`:             true,
		`{"key":"K1","secret":false,"envs":null}`:           true,
		`{"key":"K1","secret":true,"envs":[{"id":"e1"}]}`:   false,
		`{"key":null,"secret":null,"envs":[{"name":null}]}`: true,
		`[{"key":"K1"}]`:              false,
		"[" + full + `,{"key":"K2"}]`: false,
		`[{"key":"K2"},` + full + "]": false,
		`{"key":"K1","secret":true}`:  false,
		`["K1"]`:                      false, `"K1"`: false, "7": false,
	} {
		runs = append(runs, fixedRun{[]string{"run", "--value", value}, whole, commandspec.ExitOutputFailed})
	}
	for _, format := range []string{"md", "plain"} {
		for _, rc := range runs {
			t.Run(format+"/"+strings.Join(rc.args, " "), func(t *testing.T) {
				t.Parallel()
				e := newEnv(t, list)
				sent, rendered := 0, 0
				e.setup = func(a *App) {
					answersWith(a, fixedAnswer(&sent))
					a.Handle("run", func(c *Ctx) error { return c.Print(json.RawMessage(c.Flags.String("value"))) })
					render := func(w io.Writer, data any) error {
						rendered++
						_, err := fmt.Fprintln(w, "rendered")
						return err
					}
					a.Format("md", render)
					a.Format("plain", render)
				}
				r := e.run("", append(slices.Clone(rc.args), "-o", format)...)
				if rc.whole || format == "plain" {
					if r.code != 0 || rendered != 1 {
						t.Errorf("exit %d, rendered %d times (%s)", r.code, rendered, r.stderr)
					}
					return
				}
				if r.code != rc.code || rendered != 0 || rc.code == commandspec.ExitUsage && sent != 0 {
					t.Errorf("exit %d, want %d; rendered %d times, %d sent (%s)", r.code, rc.code, rendered, sent, r.stderr)
				}
			})
		}
	}
}
