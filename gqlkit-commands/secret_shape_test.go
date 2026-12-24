package commands

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// K62 (class guard): a secret list keeps its shape in every way out that
// masks by name too, and a secret custom scalar that holds a list stays one
// mask: the command, its --select, api graphql with the same document and
// with aliases, a c.Query print and its bytes, a hook's added copy, and what
// a hook without NeedsSecrets sees × each type a secret can have × nulls and
// an empty list. TestSecretListStaysAList walked a handler's c.Call alone.
func TestSecretShapeIsTheSameByName(t *testing.T) {
	t.Parallel()
	const sdl = `
scalar JSON
type Key { id: ID! token: String! }
type Contract { id: ID! codes: [String] pins: [Int!] keys: [Key!] grid: [[String!]!] blob: JSON word: String }
type Query { contract: Contract! }`
	const mask = "••••••"
	one := map[string]string{"blob": `"` + mask + `"`, "word": `"` + mask + `"`}
	for _, tc := range []struct{ field, sel, value, want string }{
		{"codes", "codes", `["code-1a",null,"code-2b"]`, `["` + mask + `",null,"` + mask + `"]`},
		{"codes", "codes", `[]`, `[]`},
		{"codes", "codes", `null`, `null`},
		{"pins", "pins", `[481516,234299]`, `["` + mask + `","` + mask + `"]`},
		{"keys", "keys { id token }", `[{"id":"k1","token":"tk-1"}]`, `["` + mask + `"]`},
		{"grid", "grid", `[["g-1","g-2"],["g-3"]]`, `["` + mask + `","` + mask + `"]`},
		{"blob", "blob", `["code-1a","code-2b"]`, one["blob"]},
		{"blob", "blob", `{"a":["code-1a"]}`, one["blob"]},
		{"word", "word", `"code-1a"`, one["word"]},
	} {
		alias := strings.Replace(tc.sel, tc.field, "other: "+tc.field, 1)
		doc := "query { contract { id " + tc.sel + " } }"
		for way, args := range map[string][]string{
			"command":  {"contract"},
			"select":   {"contract", "--select", "id " + tc.sel},
			"api":      {"api", "graphql", "--query", doc},
			"alias":    {"api", "graphql", "--query", "query { contract { id " + alias + " } }"},
			"query":    {"ask", doc},
			"raw":      {"ask", doc, "raw"},
			"hook":     {"contract"},
			"hook api": {"api", "graphql", "--query", doc},
			"seen":     {"api", "graphql", "--query", doc},
			"seen own": {"contract"},
		} {
			hooked := strings.HasPrefix(way, "hook") || strings.HasPrefix(way, "seen")
			l := decodeList(t, genListWith(t, sdl, commandgen.Config{Scalars: map[string]string{"JSON": commandspec.ArgJSON}}, hook(func(m *commandgen.Model) error {
				m.App.Name, m.Secrets.Fields = "acme", []string{"Contract." + tc.field}
				if hooked {
					m.Hooks.After = []commandspec.HookRef{{Hook: "adds", Commands: []string{"*"}}}
				}
				ask := runCommand(nil)
				ask.Name, ask.Custom.Positional = "ask", []string{"document"}
				ask.Custom.MoreArgs = true
				m.Add(ask)
				return m.Select(m.Field("contract"), "id "+tc.sel)
			})))
			seen, key := "", tc.field
			if way == "alias" {
				key = "other"
			}
			r := runModelApp(t, l, &modelServer{}, func(a *App) {
				if hooked {
					a.Hook("adds", func(h *HookCtx) error {
						seen = string(h.Data)
						if strings.HasPrefix(way, "hook") {
							h.Data = json.RawMessage(strings.Replace(seen, `"id":"c1"`, `"id":"c1","extra":{"`+tc.field+`":`+tc.value+`}`, 1))
						}
						return nil
					}, AddsFields)
				}
				a.Handle("ask", func(c *Ctx) error {
					var v any
					var b json.RawMessage
					if len(c.Args) > 1 {
						if err := c.Query(c.Args[0], nil, &b); err != nil {
							return err
						}
						return c.Print(b)
					}
					if err := c.Query(c.Args[0], nil, &v); err != nil {
						return err
					}
					return c.Print(v)
				})
			}, func(o *Options) {
				o.Send = func(context.Context, *cobra.Command, Request) (*Response, error) {
					return &Response{Data: json.RawMessage(`{"contract":{"id":"c1","` + key + `":` + tc.value + `}}`)}, nil
				}
			}, append(args, "-o", "json")...)
			out := r.stdout
			if strings.HasPrefix(way, "seen") {
				out = markShape.ReplaceAllString(seen, mask)
			}
			var v any
			if err := json.Unmarshal([]byte(out), &v); err != nil {
				t.Fatalf("%s %s: %v: exit %d %q %s", way, tc.field, err, r.code, out, r.stderr)
			}
			for _, at := range []string{"data", "contract"} {
				if m, ok := v.(map[string]any); ok && m[at] != nil {
					v = m[at]
				}
			}
			obj, _ := v.(map[string]any)
			got, _ := json.Marshal(obj[key])
			if extra, ok := obj["extra"].(map[string]any); ok {
				b, _ := json.Marshal(extra[tc.field])
				got = append(append(got, ' '), b...)
			}
			want := tc.want
			if strings.HasPrefix(way, "hook") {
				want += " " + want
			}
			if string(got) != want || r.code != 0 {
				t.Errorf("%s: %s of %s: exit %d\n got %s\nwant %s\n%s", way, tc.field, tc.value, r.code, got, want, r.stderr)
			}
		}
	}
}
