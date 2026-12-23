package commands

import (
	"context"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// verbLists are the lists of the unknown-verb guard: the shop list (bare
// groups that run a list command, one that does not: key) and one with
// nested groups (shop, a group of groups only).
func verbLists(t *testing.T) map[string][]byte {
	nested := func(m *commandgen.Model) error {
		return do(m.Rename("customers", "shop customer list"), m.Rename("products", "shop product list"))
	}
	return map[string][]byte{
		"shop":   genList(t, shopSDL, shop...),
		"nested": genList(t, shopSDL, append(append([]commandgen.Option{}, shop...), hook(nested))...),
	}
}

// addProfileGroup is an app's own group, added after Mount.
func addProfileGroup(a *App) {
	p := &cobra.Command{Use: "profile", Short: "Profiles (the app's own group)"}
	p.AddCommand(&cobra.Command{Use: "show", RunE: func(*cobra.Command, []string) error { return nil }})
	a.Root().AddCommand(p)
}

// groupPaths are the command paths (without the root) of every command
// of a mounted app that has commands under it, with the group command.
func groupPaths(t *testing.T, list []byte) map[string]*cobra.Command {
	t.Helper()
	a, err := Mount(appRoot(), decodeList(t, list), Options{Send: func(context.Context, *cobra.Command, Request) (*Response, error) { return &Response{}, nil }})
	if err != nil {
		t.Fatal(err)
	}
	addProfileGroup(a)
	a.Root().InitDefaultCompletionCmd()
	out := map[string]*cobra.Command{}
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			walk(sub)
		}
		if c.HasParent() && c.HasSubCommands() {
			out[strings.TrimPrefix(c.CommandPath(), "acme ")] = c
		}
	}
	walk(a.Root())
	return out
}

// TestUnknownVerbBeforeFlags: a word a group does not know is reported as
// an unknown command for that group, before any flag is read, in every
// group (the list's, nested ones, the runner's api, cobra's completion,
// the app's own), by its name and its aliases, with no flags, with the
// flags of the list command the bare group runs (before and after the
// word), with unknown flags and with flag values. Blind test 4, E7.
func TestUnknownVerbBeforeFlags(t *testing.T) {
	t.Parallel()
	const bad = "creat"
	for name, list := range verbLists(t) {
		groups := groupPaths(t, list)
		if len(groups) < 4 {
			t.Fatalf("%s: only %d groups", name, len(groups))
		}
		e := newEnv(t, list)
		e.setup = addProfileGroup
		aliased := 0
		for path, g := range groups {
			p := strings.Fields(path)
			tails := [][]string{
				{bad},
				{bad, "--nope", "x"},
				{bad, "--nope=x"},
				{bad, "-Z"},
				{"--nope", "x", bad},
				{bad, "--help"},
			}
			g.Flags().VisitAll(func(f *pflag.Flag) {
				long := "--" + f.Name
				if f.NoOptDefVal != "" {
					tails = append(tails, []string{bad, long}, []string{long, bad})
					return
				}
				tails = append(tails, []string{bad, long, "x"}, []string{long, "x", bad}, []string{bad, long + "=x"})
				if f.Shorthand != "" {
					tails = append(tails, []string{"-" + f.Shorthand, "x", bad})
				}
			})
			want := `unknown command "` + bad + `" for acme ` + path
			// The group by its name and by each of its aliases.
			ways := [][]string{p}
			for _, alias := range g.Aliases {
				ways = append(ways, append(append([]string{}, p[:len(p)-1]...), alias))
			}
			for _, way := range ways {
				for _, tail := range tails {
					args := append(append([]string{}, way...), tail...)
					r := e.run("", args...)
					if r.code != commandspec.ExitUsage || !strings.Contains(r.errLine(t).Message, want) {
						t.Errorf("%s: %v: exit %d %s; want exit 2, %s", name, args, r.code, r.stderr, want)
					}
				}
			}
			aliased += len(ways) - 1
		}
		if aliased == 0 {
			t.Errorf("%s: no group alias was tried", name)
		}
	}
}

// TestRealCommandsWithFlagsStillRun: the unknown-verb check leaves known
// commands alone, with their flags before and after their words, and a
// bare group that runs its list command with that command's flags.
func TestRealCommandsWithFlagsStillRun(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.fake.on("orders", `{"edges":[],"pageInfo":{"hasNextPage":false,"endCursor":null}}`)
	e.fake.on("order", `{"id":"5","number":"N5"}`)
	e.fake.on("variables", `[]`)
	for _, args := range [][]string{
		{"order", "--status", "PAID"},
		{"order", "-o", "json", "--status", "PAID"},
		{"order", "list", "--status", "PAID"},
		{"order", "--status", "PAID", "list"},
		{"order", "get", "5", "-o", "json"},
		{"order", "-o", "json", "get", "5"},
		{"var", "-e", "prod"},
		{"var", "-e", "prod", "list"},
		{"vars", "list", "-e", "prod"},
	} {
		if r := e.run("", args...); r.code != commandspec.ExitOK {
			t.Errorf("%v: exit %d: %s", args, r.code, r.stderr)
		}
	}
}
