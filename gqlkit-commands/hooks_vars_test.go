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

const movedSDL = `
scalar JSON
input In { email: String password: String again: String roles: [String!] extra: JSON }
type Query { ok: Int }
type Mutation { save(in: In, logins: [In!], key: String, note: JSON): Int }`

func movedList(t *testing.T) *commandspec.List {
	t.Helper()
	return decodeList(t, genListWith(t, movedSDL, commandgen.Config{Scalars: map[string]string{"JSON": commandspec.ArgJSON}}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Field("save").Arg("in.password").Secret = true
		m.Field("save").Arg("key").Secret = true
		m.Hooks.Before = []commandspec.HookRef{{Hook: "audit", Commands: []string{"*"}}}
		m.Add(runCommand(nil))
		return nil
	})))
}

// runMoved sends doc's variables through the before hook edit and gives
// what the API got.
func runMoved(t *testing.T, l *commandspec.List, vars map[string]any, edit Hook) (r result, sent string) {
	t.Helper()
	r = runModelApp(t, l, &modelServer{}, func(a *App) {
		a.Hook("audit", edit)
		a.Handle("run", func(c *Ctx) error {
			MarkSecret(c.Context, "marked-one", "marked-two", "4815162342")
			return c.Query("mutation($in: In, $logins: [In!], $key: String, $note: JSON) { save(in: $in, logins: $logins, key: $key, note: $note) }", vars, nil)
		})
	}, func(o *Options) {
		o.Send = func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
			b, err := json.Marshal(req.Variables)
			sent = string(b)
			return &Response{Data: json.RawMessage(`{"save":1}`)}, err
		}
	}, "run")
	return r, sent
}

// I74 (class guard): a before hook without NeedsSecrets that moves or
// copies a secret it did not see × every kind of place: another field, a
// list, a longer text, a key, a Go type, another item of a list it sorts,
// cuts or repeats × each way a secret is hidden (by name, for its value,
// two at once). The API gets the real value there, never the mark.
func TestAMovedSecretKeepsItsValue(t *testing.T) {
	t.Parallel()
	l := movedList(t)
	type m = map[string]any
	logins := func() m {
		return m{"logins": []any{m{"email": "a", "password": "marked-one"}, m{"email": "b", "password": "marked-two"}, m{"email": "c"}}}
	}
	byName := func() m {
		return m{"in": []any{m{"email": "a", "password": "pw-a"}, m{"email": "b", "password": "pw-b"}, m{"email": "c"}}}
	}
	in := func(h *HookCtx) m { return h.Variables["in"].(m) }
	list := func(h *HookCtx) []any { return h.Variables["logins"].([]any) }
	named := func(h *HookCtx) []any { return h.Variables["in"].([]any) }
	for _, tc := range []struct {
		name string
		vars m
		edit func(h *HookCtx)
		want string
	}{
		{"left", m{"in": m{"password": "pw-a"}}, func(h *HookCtx) { in(h)["email"] = "x" }, `{"in":{"email":"x","password":"pw-a"}}`},
		{"another field", m{"in": m{"password": "pw-a"}}, func(h *HookCtx) { in(h)["again"] = in(h)["password"] }, `{"in":{"again":"pw-a","password":"pw-a"}}`},
		{"moved", m{"in": m{"password": "pw-a"}}, func(h *HookCtx) { in(h)["again"] = in(h)["password"]; delete(in(h), "password") }, `{"in":{"again":"pw-a"}}`},
		{"a list", m{"in": m{"password": "pw-a"}}, func(h *HookCtx) { in(h)["roles"] = []any{"r", in(h)["password"]} }, `{"in":{"password":"pw-a","roles":["r","pw-a"]}}`},
		{"a Go list", m{"in": m{"password": "pw-a"}}, func(h *HookCtx) { in(h)["roles"] = []string{in(h)["password"].(string)} }, `{"in":{"password":"pw-a","roles":["pw-a"]}}`},
		{"a Go map", m{"key": "pw-a"}, func(h *HookCtx) { h.Variables["note"] = map[string]string{"k": h.Variables["key"].(string)} }, `{"key":"pw-a","note":{"k":"pw-a"}}`},
		{"a struct", m{"key": "pw-a"}, func(h *HookCtx) { h.Variables["note"] = struct{ K any }{h.Variables["key"]} }, `{"key":"pw-a","note":{"K":"pw-a"}}`},
		{"a longer text", m{"key": "pw-a"}, func(h *HookCtx) { h.Variables["note"] = "Bearer " + h.Variables["key"].(string) + "." }, `{"key":"pw-a","note":"Bearer pw-a."}`},
		{"a key", m{"key": "pw-a"}, func(h *HookCtx) { h.Variables["note"] = m{h.Variables["key"].(string): 1} }, `{"key":"pw-a","note":{"pw-a":1}}`},
		{"a longer key", m{"key": "pw-a"}, func(h *HookCtx) { h.Variables["note"] = m{"k:" + h.Variables["key"].(string): 1} }, `{"key":"pw-a","note":{"k:pw-a":1}}`},
		{"a JSON text", m{"key": "pw-a"}, func(h *HookCtx) { h.Variables["note"] = `{"k":"` + h.Variables["key"].(string) + `"}` }, `{"key":"pw-a","note":"{\"k\":\"pw-a\"}"}`},
		{"a list of longer texts", m{"key": "pw-a"}, func(h *HookCtx) { h.Variables["note"] = []any{"x", "Bearer " + h.Variables["key"].(string)} }, `{"key":"pw-a","note":["x","Bearer pw-a"]}`},
		{"a variable to a field", m{"key": "pw-a", "in": m{"email": "e"}}, func(h *HookCtx) { in(h)["password"] = h.Variables["key"] }, `{"in":{"email":"e","password":"pw-a"},"key":"pw-a"}`},
		{"two swapped", m{"in": m{"password": "pw-a"}, "key": "pw-b"}, func(h *HookCtx) { in(h)["password"], h.Variables["key"] = h.Variables["key"], in(h)["password"] }, `{"in":{"password":"pw-b"},"key":"pw-a"}`},
		{"marked ones", m{"note": []any{"marked-one", "x marked-two"}}, func(h *HookCtx) { n := h.Variables["note"].([]any); n[0], n[1] = n[1], n[0] }, `{"note":["x marked-two","marked-one"]}`},
		{"a marked key", m{"note": m{"marked-one": 1, "marked-two": 2}}, func(h *HookCtx) {
			n, keys := h.Variables["note"].(m), []any{}
			for _, k := range sortedKeys(n) {
				keys = append(keys, k)
			}
			n["all"] = keys
		}, `{"note":{"all":["marked-one","marked-two"],"marked-one":1,"marked-two":2}}`},
		{"a number", m{"note": m{"n": 4815162342}}, func(h *HookCtx) { n := h.Variables["note"].(m); n["m"], n["t"] = n["n"], "no. "+n["n"].(string) }, `{"note":{"m":4815162342,"n":4815162342,"t":"no. 4815162342"}}`},
		{"a list sorted", logins(), func(h *HookCtx) { x := list(h); x[0], x[1], x[2] = x[2], x[0], x[1] }, `{"logins":[{"email":"c"},{"email":"a","password":"marked-one"},{"email":"b","password":"marked-two"}]}`},
		{"a list cut", logins(), func(h *HookCtx) { h.Variables["logins"] = list(h)[1:] }, `{"logins":[{"email":"b","password":"marked-two"},{"email":"c"}]}`},
		{"a list repeated", logins(), func(h *HookCtx) { h.Variables["logins"] = append(list(h)[:2:2], list(h)[1]) }, `{"logins":[{"email":"a","password":"marked-one"},{"email":"b","password":"marked-two"},{"email":"b","password":"marked-two"}]}`},
		{"a list by name, sorted", byName(), func(h *HookCtx) { x := named(h); x[0], x[1], x[2] = x[2], x[0], x[1] }, `{"in":[{"email":"c"},{"email":"a","password":"pw-a"},{"email":"b","password":"pw-b"}]}`},
		{"a list by name, cut", byName(), func(h *HookCtx) { h.Variables["in"] = named(h)[1:] }, `{"in":[{"email":"b","password":"pw-b"},{"email":"c"}]}`},
		{"a list by name, repeated", byName(), func(h *HookCtx) { h.Variables["in"] = append(named(h)[:2:2], named(h)[1]) }, `{"in":[{"email":"a","password":"pw-a"},{"email":"b","password":"pw-b"},{"email":"b","password":"pw-b"}]}`},
		{"the app's own [redacted]", m{"key": "pw-a", "note": "[redacted] and [redacted:2]"}, func(h *HookCtx) { h.Variables["in"] = m{"again": h.Variables["key"]} }, `{"in":{"again":"pw-a"},"key":"pw-a","note":"[redacted] and [redacted:2]"}`},
		{"removed", m{"key": "pw-a", "in": m{"password": "pw-b", "email": "e"}}, func(h *HookCtx) { delete(h.Variables, "key"); delete(in(h), "password") }, `{"in":{"email":"e"}}`},
		{"one of its own", m{"in": m{"email": "e"}}, func(h *HookCtx) { in(h)["password"] = "mine" }, `{"in":{"email":"e","password":"mine"}}`},
	} {
		saw := ""
		r, sent := runMoved(t, l, tc.vars, func(h *HookCtx) error {
			b, _ := json.Marshal(h.Variables)
			saw = string(b)
			tc.edit(h)
			return nil
		})
		if r.code != 0 || sent != tc.want {
			t.Errorf("%s: exit %d %s\nsent %s\nwant %s", tc.name, r.code, r.stderr, sent, tc.want)
		}
		if strings.Contains(saw, "pw-") || strings.Contains(saw, "marked-") || strings.Contains(saw, "4815") {
			t.Errorf("%s: the hook saw %s", tc.name, saw)
		}
	}
}

// A mark nothing stands for, or a secret written over, ends the run before anything is sent, and the
// error names the way out.
func TestAMarkOfNothingIsNeverSent(t *testing.T) {
	t.Parallel()
	l := movedList(t)
	for name, tc := range map[string]struct {
		vars map[string]any
		edit func(h *HookCtx)
	}{
		"no secret here":            {nil, func(h *HookCtx) { h.Variables["note"] = "[redacted]" }},
		"a mark of another request": {map[string]any{"key": "pw-a"}, func(h *HookCtx) { h.Variables["note"] = map[string]any{"x": []string{"was [redacted:9]"}} }},
		"a secret written over":     {map[string]any{"key": "pw-a"}, func(h *HookCtx) { h.Variables["key"] = "mine" }},
		"one in a map made anew":    {map[string]any{"in": map[string]any{"password": "pw-a"}}, func(h *HookCtx) { h.Variables["in"] = map[string]any{"password": "mine"} }},
		"one in a list":             {map[string]any{"note": []any{"marked-one", "b"}}, func(h *HookCtx) { h.Variables["note"].([]any)[0] = "mine" }},
		"a key":                     {nil, func(h *HookCtx) { h.Variables["note"] = map[string]any{"[redacted:1]": 1} }},
		"no text in a longer one":   {map[string]any{"key": map[string]any{"a": 1}}, func(h *HookCtx) { h.Variables["note"] = "key " + h.Variables["key"].(string) }},
	} {
		r, sent := runMoved(t, l, tc.vars, func(h *HookCtx) error { tc.edit(h); return nil })
		if e := r.errLine(t); r.code != commandspec.ExitAPIError || e.Code != commandspec.CodeHook || !strings.Contains(e.Message, "NeedsSecrets") || sent != "" {
			t.Errorf("%s: exit %d %s, sent %q", name, r.code, r.stderr, sent)
		}
	}
}
