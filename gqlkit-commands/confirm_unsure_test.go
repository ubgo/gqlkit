package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestADryRunSaysWhatOnlyARunKnows (class guard; K14 of blind test 9): what a
// dry run says of the confirmation holds for the run, whatever its lookups
// find, or it says that it cannot tell. Conditions over a field that a value
// or a lookup fills, over what holds it, over another field, a Go function ×
// a plain question, one that shows the field, one that asks for it typed back
// × where the field comes from (typed, the app, its Query, a default, a
// fallback, a list lookup) × what the lookup finds × --confirm.
func TestADryRunSaysWhatOnlyARunKnows(t *testing.T) {
	t.Parallel()
	matrix(t)
	conditions := []string{"", `.i.org == "one"`, `.i.org != "one"`, `.i | .org == "one"`, `.i.org | length > 3`, `.i == null`, `.i.n == 1`, `.i.n > 1`, `.id == "x"`, `.i.n == 1 or .i.org == "one"`, "Go"}
	unsure := map[string]int{}
	t.Run("conditions", func(t *testing.T) {
		counts := make([]map[string]int, len(conditions))
		for n, when := range conditions {
			counts[n] = map[string]int{}
			t.Run(fmt.Sprint(n), func(t *testing.T) {
				t.Parallel()
				for _, source := range []string{"typed", "app", "app query", "default", "fallback", "lookup"} {
					for _, kind := range []string{"plain", "shown", "match"} {
						checkUnsure(t, when, source, kind, counts[n])
					}
				}
			})
		}
		t.Cleanup(func() {
			for _, c := range counts {
				for k, v := range c {
					unsure[k] += v
				}
			}
		})
	})
	for _, k := range []string{unsureAsks, unsureText, unsureMatch, "sure"} {
		if unsure[k] == 0 {
			t.Errorf("no dry run was %s: %v", k, unsure)
		}
	}
}

func checkUnsure(t *testing.T, when, source, kind string, counts map[string]int) {
	t.Helper()
	list := genListWith(t, `
type P { id: ID }
input I { org: ID n: Int }
type Query { me: P find: P }
type Mutation { rm(id: ID!, i: I): Boolean }`, commandgen.Config{InputObjects: commandgen.InputObjects{Flatten: commandspec.Ptr(2)}}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		v := &commandspec.Value{Flag: commandspec.Ptr("org")}
		switch source {
		case "default":
			v.Default = commandspec.Ptr("one")
		case "fallback":
			v.Fallback = &commandspec.Fallback{Query: "{ me { id } }", Pick: ".me.id"}
		}
		m.Values = map[string]*commandspec.Value{"org": v}
		c := m.Field("rm")
		a := c.Arg("i.org")
		a.Source, a.Flag = &commandspec.ArgSource{Value: "org"}, "org-id"
		if source == "lookup" {
			m.Arguments = map[string]*commandspec.ListBinding{"find": {Resolve: &commandspec.Resolve{Query: "{ find { id } }", Pick: ".find.id"}}}
			a.Source = &commandspec.ArgSource{Resolve: "find"}
		}
		c.Confirm = &commandspec.Confirm{}
		if when != "Go" {
			c.Confirm.When = when
		}
		switch kind {
		case "shown":
			c.Confirm.Message = "Drop {id} in {i.org}?"
		case "match":
			c.Confirm.Match = "i.org"
		}
		return m.Rename("rm", "rm")
	}))
	run := func(found string, args ...string) result {
		e := newEnv(t, list)
		if when == "Go" {
			e.edit = func(l *commandspec.List) {
				l.Command("rm").Confirm.If = func(vars map[string]any) bool {
					i, _ := vars["i"].(map[string]any)
					return i["org"] == "one"
				}
			}
		}
		e.fake.on("me", `{"id":"`+found+`"}`)
		e.fake.on("find", `{"id":"`+found+`"}`)
		e.fake.on("rm", "true")
		switch source {
		case "app":
			e.appValues["org"] = "one"
		case "app query":
			e.value = func(ctx context.Context, _ *cobra.Command, _ string) (string, bool, error) {
				data, err := Query(ctx, "{ me { id } }", nil)
				var out struct{ Me struct{ ID string } }
				if err == nil {
					err = json.Unmarshal(data, &out)
				}
				return out.Me.ID, err == nil, err
			}
		}
		return e.run("", args...)
	}
	base := []string{"rm", "--id", "x", "--n", "1"}
	if source == "typed" {
		base = append(base, "--org", "one")
	}
	llms := run("", "describe", "--llms").stdout
	for _, confirm := range []string{"", "one", "three"} {
		args := slices.Clone(base)
		if confirm != "" {
			if kind != "match" {
				continue
			}
			args = append(args, "--confirm", confirm)
		}
		at := fmt.Sprintf("when %q, org from %s, %s, %v", when, source, kind, args)
		dry := run("one", append(slices.Clone(args), "--dry-run")...)
		var said struct {
			Confirm       string
			ConfirmUnsure []string
		}
		if dry.code == 0 {
			if err := json.Unmarshal([]byte(dry.stdout), &said); err != nil {
				t.Fatal(err)
			}
		}
		has := func(what string) bool { return slices.Contains(said.ConfirmUnsure, what) }
		if len(said.ConfirmUnsure) == 0 {
			counts["sure"]++
		}
		for _, what := range said.ConfirmUnsure {
			counts[what]++
		}
		if has(unsureText) != strings.Contains(said.Confirm, "$") || has(unsureAsks) && said.Confirm == "" {
			t.Errorf("%s: %+v", at, said)
		}
		if looked := source == "app query" || source == "fallback" || source == "lookup"; !looked && len(said.ConfirmUnsure) > 0 {
			t.Errorf("%s: unsure, though nothing is looked up: %+v", at, said)
		}
		if has(unsureAsks) && !strings.Contains(llms, "With `asks` in its `confirmUnsure`") {
			t.Errorf("%s: llms.txt does not say that a dry run may be unsure", at)
		}
		if when == "" && has(unsureAsks) || strings.HasPrefix(when, ".id") && has(unsureAsks) || when == ".i.n > 1" && has(unsureAsks) {
			t.Errorf("%s: the condition reads nothing looked up: %+v", at, said)
		}
		for _, found := range []string{"one", "two"} {
			r := run(found, args...)
			if confirm == "" && !has(unsureAsks) && (said.Confirm != "") != (r.code == commandspec.ExitConfirmationRequired) {
				t.Errorf("%s: the dry run says %+v, and finding %s the run ends with exit %d: %s", at, said, found, r.code, r.stderr)
			}
			if confirm != "" && !has(unsureMatch) && dry.code != r.code {
				t.Errorf("%s: the dry run ends with exit %d %+v, and finding %s the run with %d: %s", at, dry.code, said, found, r.code, r.stderr)
			}
		}
	}
}
