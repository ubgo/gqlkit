package commands

import (
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const flagsFirstSDL = `
type Widget { id: ID! name: String! }
type Query { widget(id: ID!, force: Boolean): Widget widgets(force: String, name: String): [Widget!]! ping: String }
type Mutation { deleteWidget(id: ID!, dry: Boolean): Boolean }
`

// flagsFirstEnv is an app with a command at the root, in a group, two
// groups down, one of its own code, one added after Mount; --force is a
// switch on one command of a group and takes a word on the next.
func flagsFirstEnv(t *testing.T, traverse bool) *env {
	t.Helper()
	e := newEnv(t, genListWith(t, flagsFirstSDL, commandgen.Config{Naming: commandgen.Naming{Command: commandgen.GroupVerb()}}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Add(runCommand(map[string]*commandspec.CustomFlag{"loud": {Type: commandspec.CustomFlagBool, Short: "l"}, "size": {Type: commandspec.CustomFlagInt, Short: "s"}}))
		m.Field("deleteWidget").Confirm = &commandspec.Confirm{Message: "Delete?"}
		return do(m.Rename("deleteWidget", "shop widget delete"), m.Positional(m.Field("widget"), "id"))
	})))
	e.fake.on("widget", `{"id":"1","name":"a"}`)
	e.fake.on("widgets", `[{"id":"1","name":"a"}]`)
	e.fake.on("ping", `"pong"`)
	e.fake.on("deleteWidget", `true`)
	e.setup = func(a *App) {
		a.Handle("run", func(c *Ctx) error {
			return c.Print(map[string]any{"loud": c.Flags.Bool("loud"), "size": c.Flags.Int("size"), "args": c.Args})
		})
		addProfileGroup(a)
		show, _, _ := a.Root().Find([]string{"profile", "show"})
		show.Flags().Bool("wide", false, "")
		show.RunE = func(cc *cobra.Command, args []string) error {
			wide, _ := cc.Flags().GetBool("wide")
			cc.Println(wide, args)
			return nil
		}
		a.Root().TraverseChildren = traverse
	}
	return e
}

// TestAFlagMayStandBeforeTheCommand (blind test 7, I48): cobra looks for
// the command with the root's flags only, so a switch of the command in
// front of it took the command's first word, and the line was refused as an
// unknown command. Every flag every command takes (the runner's, its own,
// the app's), by both its names, as a switch and with a value in the same
// word and the next, in front of, between and behind the command's words,
// does what it does behind them; so do two of them, and one that is not
// there is named as such. The same for the words a shell completes.
func TestAFlagMayStandBeforeTheCommand(t *testing.T) {
	t.Parallel()
	matrix(t)
	commands := [][]string{{"ping", "get"}, {"widget", "get"}, {"widget", "list"}, {"widget"}, {"shop", "widget", "delete"}, {"run"}, {"profile", "show"}, {"api", "graphql"}, {"describe"}, {"help"}, {"completion", "bash"}}
	for _, traverse := range []bool{false, true} {
		e := flagsFirstEnv(t, traverse)
		var root *cobra.Command
		setup := e.setup
		e.setup = func(a *App) { setup(a); root = a.Root() }
		e.run("", "help")
		same := func(want result, args []string) {
			t.Helper()
			if got := e.run("", args...); got != want {
				t.Errorf("traverse %v: %v:\n exit %d %s%s\nbehind the words:\n exit %d %s%s", traverse, args, got.code, got.stdout, got.stderr, want.code, want.stdout, want.stderr)
			}
		}
		for _, words := range commands {
			cc, _, err := root.Find(words)
			if err != nil {
				t.Fatal(err)
			}
			forms := [][]string{{"--nope"}, {"--nope=x"}, {"-Z"}, {"--json", "--yes"}, {"-o", "json", "--no-headers"}}
			each := func(f *pflag.Flag) {
				names := []string{"--" + f.Name}
				if f.Shorthand != "" {
					names = append(names, "-"+f.Shorthand)
				}
				for _, n := range names {
					if f.NoOptDefVal != "" {
						forms = append(forms, []string{n}, []string{n, "--json"})
					} else {
						forms = append(forms, []string{n, "1"}, []string{n, "json", "--json"})
					}
				}
				forms = append(forms, []string{names[0] + "=1"}, []string{names[0] + "=widget"})
			}
			cc.InheritedFlags().VisitAll(each)
			cc.LocalFlags().VisitAll(each)
			for _, form := range forms {
				for _, rest := range [][]string{nil, {"7"}} {
					want := e.run("", slices.Concat(words, form, rest)...)
					if form[0] == "--nope" && (want.code != commandspec.ExitUsage || !strings.Contains(want.stderr, "unknown flag: --nope")) {
						t.Errorf("%v %v: exit %d %s", words, form, want.code, want.stderr)
					}
					for at := range words {
						same(want, slices.Concat(words[:at], form, words[at:], rest))
					}
				}
				want := e.run("", slices.Concat([]string{cobra.ShellCompRequestCmd}, words, form, []string{""})...)
				same(want, slices.Concat([]string{cobra.ShellCompRequestCmd}, form, words, []string{""}))
			}
		}
	}
}
