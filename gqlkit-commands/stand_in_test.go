package commands

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestNoStandInIsSent (class guard; K24 of blind test 9): the stand-ins a dry
// run shows are in no request that is sent, whatever the app returns:
// ErrDryRun from Options.Value (as it is, wrapped, joined, with a text), kept
// from a dry run before, from a hook or a handler × what reads the value (an
// argument, a list lookup, another value's fallback, Go code). Outside a dry
// run it is exit 1, code internal, with nothing sent.
func TestNoStandInIsSent(t *testing.T) {
	t.Parallel()
	list := genListWith(t, `
type P { id: ID }
type Query { me: P find(org: ID): P ls(org: ID): P }
type Mutation { mk(org: ID): Boolean by(it: ID): Boolean far(team: ID): Boolean }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Hooks.Before = []commandspec.HookRef{{Hook: "deny", Commands: []string{"*"}}}
		m.Values = map[string]*commandspec.Value{
			"org":  {Flag: commandspec.Ptr("org"), Default: commandspec.Ptr("main")},
			"team": {Fallback: &commandspec.Fallback{Query: "query($org: ID!) { find(org: $org) { id } }", Pick: ".find.id"}},
		}
		m.Arguments = map[string]*commandspec.ListBinding{"find": {Resolve: &commandspec.Resolve{Uses: []string{"org"}, Query: "query($org: ID!) { find(org: $org) { id } }", Pick: ".find.id"}}}
		for _, f := range []string{"ls", "mk", "by", "far"} {
			if err := m.Rename(f, f); err != nil {
				return err
			}
		}
		m.Field("by").Arg("it").Source, m.Field("by").Arg("it").Flag = &commandspec.ArgSource{Resolve: "find"}, ""
		m.Add(&commandspec.Command{Name: "own", Kind: commandspec.KindCustom, Summary: "Own", Values: []string{"org"}, Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		if err := m.Fill(m.Field("far"), "team", "team"); err != nil {
			return err
		}
		return m.FillAll("org", "org")
	}))
	answers := map[string]func() (string, bool, error){
		"as it is":    func() (string, bool, error) { return "", false, ErrDryRun },
		"with a text": func() (string, bool, error) { return "acme-org", true, ErrDryRun },
		"wrapped":     func() (string, bool, error) { return "", false, fmt.Errorf("offline: %w", ErrDryRun) },
		"joined":      func() (string, bool, error) { return "", true, errors.Join(errors.New("x"), ErrDryRun) },
	}
	for _, how := range append(sortedKeys(answers), "a hook", "a handler") {
		for _, command := range []string{"mk", "ls", "by", "far", "own"} {
			for _, dry := range []bool{false, true} {
				e := newEnv(t, list)
				for _, f := range []string{"me", "find", "ls"} {
					e.fake.on(f, `{"id":"x-1"}`)
				}
				for _, f := range []string{"mk", "by", "far"} {
					e.fake.on(f, "true")
				}
				if answer := answers[how]; answer != nil {
					e.value = func(_ context.Context, _ *cobra.Command, name string) (string, bool, error) {
						if name != "org" {
							return "", false, nil
						}
						return answer()
					}
				}
				e.setup = func(a *App) {
					a.Handle("own", func(c *Ctx) error {
						v, _, err := c.Value("org")
						if how == "a handler" {
							err = ErrDryRun
						}
						if err != nil {
							return err
						}
						return c.Query("query($org: ID) { ls(org: $org) { id } }", map[string]any{"org": v}, nil)
					})
					a.Hook("deny", func(*HookCtx) error {
						if how == "a hook" {
							return ErrDryRun
						}
						return nil
					})
				}
				args := []string{command}
				if dry {
					args = append(args, "--dry-run")
				}
				r := e.run("", args...)
				at := fmt.Sprintf("%s, %v", how, args)
				for _, q := range e.fake.requests() {
					if s := sentJSON(q.Variables) + q.Query; strings.Contains(s, `"$lookup:`) || strings.Contains(s, `"$fallback:`) || strings.Contains(s, `"$resolved:`) || dry {
						t.Errorf("%s: sent %s", at, s)
					}
				}
				if answers[how] == nil {
					continue
				}
				if !dry && (r.code != commandspec.ExitAPIError || !strings.Contains(r.stderr, `"code":"internal"`) || !strings.Contains(r.stderr, "ErrDryRun") || len(e.fake.requests()) > 0) {
					t.Errorf("%s: exit %d after %d requests, want an internal error that names ErrDryRun: %s", at, r.code, len(e.fake.requests()), r.stderr)
				}
				if dry && r.code != 0 {
					t.Errorf("%s: exit %d: %s", at, r.code, r.stderr)
				}
			}
		}
	}
}
