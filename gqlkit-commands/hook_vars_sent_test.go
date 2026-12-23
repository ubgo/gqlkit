package commands

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const hookVarsSDL = `
input Part { name: String token: String }
input In { title: String! force: Boolean parts: [Part!] pin: String }
type Row { id: ID! }
type Page { items: [Row!]! next: String }
type Query { rows(kind: String, limit: Int, cursor: String): Page! box(id: ID!): Row shelf(name: String!): Row }
type Mutation { drop(boxId: ID!, force: Boolean, input: In): Int }
`

// hookVarsList is an app whose every request passes the before hook "edit".
func hookVarsList(t *testing.T) []byte {
	t.Helper()
	return genListWith(t, hookVarsSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name, m.Paging.PageSize = "acme", 1
		m.Hooks.Before = []commandspec.HookRef{{Hook: "edit", Commands: []string{"*"}}}
		m.Values = map[string]*commandspec.Value{"shelf": {Flag: commandspec.Ptr("shelf")}}
		m.Secrets.Fields = nil
		resolveAll(m, "boxId", &commandspec.Resolve{Uses: []string{"shelf"}, Query: "query($shelf: String!) { shelf(name: $shelf) { id } }", Pick: ".shelf.id"})
		m.Field("drop").Arg("input.pin").Secret = true
		for _, name := range []string{"call", "callall", "query"} {
			m.Add(&commandspec.Command{Name: name, Kind: commandspec.KindCustom, Summary: "Send by " + name, Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		}
		return m.Page(m.Field("rows"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "limit", Cursor: "cursor", Next: ".next", Items: ".items"})
	}))
}

// hookVarsPaths are the ways the runner sends a request, and how many
// requests each run sends.
var hookVarsPaths = []struct {
	name  string
	args  []string
	stdin string
	sends int
}{
	{"command", []string{"drop", "--box-id", "1", "--force", "--title", "a", "--input-json", `{"force":true,"parts":[{"name":"x"},{"name":"y"}]}`}, "", 1},
	{"command with a secret", []string{"drop", "--box-id", "1", "--title", "a", "--pin-stdin"}, "heron-4411", 1},
	{"lookup and command", []string{"drop", "--shelf", "s1", "--force"}, "", 2},
	{"every page", []string{"rows", "--all", "--kind", "k"}, "", 3},
	{"first items", []string{"rows", "--limit", "2", "--kind", "k"}, "", 2},
	{"Ctx.Call", []string{"call"}, "", 1},
	{"Ctx.CallAll", []string{"callall"}, "", 3},
	{"Ctx.Query", []string{"query"}, "", 1},
	{"api graphql", []string{"api", "graphql", "--query", "query($id: ID!, $kind: String) { box(id: $id) { id } }", "--var", "id=1", "--var", "kind=k"}, "", 1},
}

// firstKey is the first key of a map, in order.
func firstKey(m map[string]any) string {
	keys := slices.Sorted(maps.Keys(m))
	if len(keys) == 0 {
		return ""
	}
	return keys[0]
}

// inside is the first object in the variables, else the variables.
func inside(vars map[string]any) map[string]any {
	for _, k := range slices.Sorted(maps.Keys(vars)) {
		if m, ok := vars[k].(map[string]any); ok {
			return m
		}
	}
	return vars
}

// hookVarsEdits are what a before hook may do to the variables.
var hookVarsEdits = map[string]func(h *HookCtx){
	"nothing":        func(*HookCtx) {},
	"remove one":     func(h *HookCtx) { delete(h.Variables, firstKey(h.Variables)) },
	"remove all":     func(h *HookCtx) { clear(h.Variables) },
	"add one":        func(h *HookCtx) { h.Variables["extra"] = "x" },
	"add an object":  func(h *HookCtx) { h.Variables["extra"] = map[string]any{"a": []any{"b", nil}} },
	"change one":     func(h *HookCtx) { h.Variables[firstKey(h.Variables)] = "changed" },
	"another map":    func(h *HookCtx) { h.Variables = map[string]any{"only": "this"} },
	"nil map":        func(h *HookCtx) { h.Variables = nil },
	"remove a field": func(h *HookCtx) { in := inside(h.Variables); delete(in, firstKey(in)) },
	"add a field":    func(h *HookCtx) { inside(h.Variables)["extra"] = true },
	"change a field": func(h *HookCtx) {
		in := inside(h.Variables)
		for _, k := range slices.Sorted(maps.Keys(in)) {
			if k != "pin" { // writing over a secret it did not see is refused (TestABeforeHookKeepsSecretsInTheirItems)
				in[k] = "changed"
				return
			}
		}
	},
	"another object": func(h *HookCtx) { h.Variables["input"] = map[string]any{"title": "b"} },
	"drop list items": func(h *HookCtx) {
		if parts, ok := inside(h.Variables)["parts"].([]any); ok {
			inside(h.Variables)["parts"] = parts[1:]
		}
	},
}

// TestWhatABeforeHookLeavesIsSent (class guard, I28 of blind test 7): every
// edit a before hook can make × every way the runner sends a request × with
// and without NeedsSecrets: the variables sent are the ones the hook left. A
// removed variable, and every one of a map the hook replaced, was still sent.
func TestWhatABeforeHookLeavesIsSent(t *testing.T) {
	t.Parallel()
	list := hookVarsList(t)
	for edit, change := range hookVarsEdits {
		for _, path := range hookVarsPaths {
			for _, sees := range []bool{false, true} {
				what := fmt.Sprintf("%s, %s, NeedsSecrets %v", edit, path.name, sees)
				e := newEnv(t, list)
				page := 0
				e.fake.handlers["rows"] = func(gqlReq) (int, string, map[string]string) {
					page++
					next := fmt.Sprintf(`"c%d"`, page)
					if page == 3 {
						next = "null"
					}
					return 200, fmt.Sprintf(`{"data":{"rows":{"items":[{"id":"%d"}],"next":%s}}}`, page, next), nil
				}
				e.fake.on("box", `{"id":"1"}`)
				e.fake.on("shelf", `{"id":"7"}`)
				e.fake.on("drop", `1`)
				var left []map[string]any
				e.setup = func(a *App) {
					var opts []HookOption
					if sees {
						opts = append(opts, NeedsSecrets)
					}
					a.Hook("edit", func(h *HookCtx) error {
						change(h)
						b, _ := json.Marshal(h.Variables)
						got := map[string]any{}
						_ = json.Unmarshal([]byte(strings.ReplaceAll(string(b), redacted, "heron-4411")), &got)
						if got == nil {
							got = map[string]any{}
						}
						left = append(left, got)
						return nil
					}, opts...)
					a.Handle("call", func(c *Ctx) error {
						_, err := c.Call("drop", map[string]any{"boxId": "1", "force": true, "input": map[string]any{"title": "a", "force": true, "pin": "heron-4411"}})
						return err
					})
					a.Handle("callall", func(c *Ctx) error {
						_, err := c.CallAll("rows", map[string]any{"kind": "k"})
						return err
					})
					a.Handle("query", func(c *Ctx) error {
						return c.Query("query($id: ID!, $kind: String) { box(id: $id) { id } }", map[string]any{"id": "1", "kind": "k"}, nil)
					})
				}
				r := e.run(path.stdin, path.args...)
				reqs := e.fake.requests()
				if r.code != 0 || len(reqs) != path.sends || len(left) != path.sends {
					t.Errorf("%s: exit %d, %d requests, the hook ran %d times, want %d: %s", what, r.code, len(reqs), len(left), path.sends, r.stderr)
					continue
				}
				for i, req := range reqs {
					sent := req.Variables
					if sent == nil {
						sent = map[string]any{}
					}
					if !reflect.DeepEqual(sent, left[i]) {
						t.Errorf("%s: request %d sent %v, the hook left %v", what, i+1, sent, left[i])
					}
				}
			}
		}
	}
}

// A dry run runs no hook, by every way: it shows the request before one.
func TestADryRunRunsNoBeforeHook(t *testing.T) {
	t.Parallel()
	list := hookVarsList(t)
	for _, path := range hookVarsPaths {
		if path.name == "Ctx.Call" || path.name == "Ctx.CallAll" || path.name == "Ctx.Query" {
			continue // their handlers send what the first path sends
		}
		e := newEnv(t, list)
		ran := 0
		e.setup = func(a *App) {
			a.Hook("edit", func(h *HookCtx) error { ran++; h.Variables = nil; return nil })
			for _, name := range []string{"call", "callall", "query"} {
				a.Handle(name, func(*Ctx) error { return nil })
			}
		}
		r := e.run(path.stdin, append(path.args, "--dry-run")...)
		if r.code != 0 || ran != 0 || len(e.fake.requests()) != 0 || strings.Contains(r.stdout, `"variables":{}}`) {
			t.Errorf("%s: exit %d, the hook ran %d times, printed %s %s", path.name, r.code, ran, r.stdout, r.stderr)
		}
	}
}

// A hook that did not see the secrets of a list drops, moves, adds and
// rebuilds its items: each secret stays with its item, one it removed is
// not sent, a [redacted] that stands for none is never sent, and neither is a
// request whose secret it wrote over (I75 of blind test 7: that was dropped
// without a word).
func TestABeforeHookKeepsSecretsInTheirItems(t *testing.T) {
	t.Parallel()
	list := genListWith(t, hookVarsSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Hooks.Before = []commandspec.HookRef{{Hook: "edit", Commands: []string{"*"}}}
		send := runCommand(map[string]*commandspec.CustomFlag{"key-stdin": {Type: commandspec.CustomFlagBool}})
		m.Add(send)
		return nil
	}))
	rebuild := func(items []any) []any {
		b, _ := json.Marshal(items)
		var out []any
		_ = json.Unmarshal(b, &out)
		return out
	}
	const x, y = `{"name":"x","token":"x tok-55501"}`, `{"name":"y","token":"y tok-55501"}`
	for name, c := range map[string]struct {
		edit func(parts []any) []any
		want string // "" refused
	}{
		"kept":                   {func(p []any) []any { return p }, x + "," + y},
		"first dropped":          {func(p []any) []any { return p[1:] }, y},
		"swapped":                {func(p []any) []any { return []any{p[1], p[0]} }, y + "," + x},
		"one put before":         {func(p []any) []any { return append([]any{map[string]any{"name": "new"}}, p...) }, `{"name":"new"},` + x + "," + y},
		"one put after":          {func(p []any) []any { return append(p, map[string]any{"name": "new", "token": "mine"}) }, x + "," + y + `,{"name":"new","token":"mine"}`},
		"token removed":          {func(p []any) []any { delete(p[0].(map[string]any), "token"); return p }, `{"name":"x"},` + y},
		"token written":          {func(p []any) []any { p[0].(map[string]any)["token"] = "mine"; return p }, ""},
		"token set to null":      {func(p []any) []any { p[0].(map[string]any)["token"] = nil; return p }, ""},
		"token an object":        {func(p []any) []any { p[1].(map[string]any)["token"] = map[string]any{"a": 1}; return p }, ""},
		"rebuilt":                {rebuild, x + "," + y},
		"rebuilt, first dropped": {func(p []any) []any { return rebuild(p[1:]) }, y},
		"moved to a name":        {func(p []any) []any { m := p[0].(map[string]any); m["name"] = m["token"]; return p }, `{"name":"x tok-55501","token":"x tok-55501"},` + y},
	} {
		e := newEnv(t, list)
		e.fake.on("drop", `1`)
		e.setup = func(a *App) {
			a.Hook("edit", func(h *HookCtx) error {
				h.Variables["parts"] = c.edit(h.Variables["parts"].([]any))
				return nil
			})
			a.Handle("run", func(ctx *Ctx) error {
				key, err := ctx.ReadSecret("Key:", "key-stdin")
				if err != nil {
					return err
				}
				parts := []any{map[string]any{"name": "x", "token": "x " + key}, map[string]any{"name": "y", "token": "y " + key}}
				return ctx.Query("mutation($parts: [Part!]) { drop(boxId: 1, input: {title: \"a\", parts: $parts}) }", map[string]any{"parts": parts}, nil)
			})
		}
		r := e.run("tok-55501", "run", "--key-stdin")
		reqs := e.fake.requests()
		if c.want == "" {
			if r.code != commandspec.ExitAPIError || len(reqs) != 0 || r.errLine(t).Code != commandspec.CodeHook || strings.Contains(r.stderr, "tok-") {
				t.Errorf("%s: exit %d, %d requests: %s", name, r.code, len(reqs), r.stderr)
			}
			continue
		}
		if r.code != 0 || len(reqs) != 1 {
			t.Errorf("%s: exit %d, %d requests: %s", name, r.code, len(reqs), r.stderr)
			continue
		}
		got, _ := json.Marshal(reqs[0].Variables["parts"])
		if string(got) != "["+c.want+"]" {
			t.Errorf("%s: sent %s, want [%s]", name, got, c.want)
		}
	}
}
