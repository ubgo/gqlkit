package commands

import (
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// After hooks see the variables that were sent, as the before hooks left
// them. v0.1.2 gave them the variables from before the before hooks ran:
// the request sent id 99, the after hook was told id 1.
func TestAfterHooksSeeTheSentVariables(t *testing.T) {
	t.Parallel()
	list := genList(t, `type W { id: ID! } type Query { widget(id: ID!): W }`, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Hooks.Before = []commandspec.HookRef{{Hook: "bump", Commands: []string{"*"}}}
		m.Hooks.After = []commandspec.HookRef{{Hook: "seen", Commands: []string{"*"}}}
		return nil
	}))
	e := newEnv(t, list)
	e.fake.on("widget", `{"id":"99"}`)
	var seen any
	e.setup = func(a *App) {
		a.Hook("bump", func(h *HookCtx) error { h.Variables["id"] = "99"; return nil })
		a.Hook("seen", func(h *HookCtx) error { seen = h.Variables["id"]; return nil })
	}
	if r := e.run("", "widget", "get", "--id", "1"); r.code != 0 {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	if seen != "99" {
		t.Errorf("the after hook saw id %v, the request sent 99", seen)
	}
}
