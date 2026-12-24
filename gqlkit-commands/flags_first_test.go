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

const twoKindsSDL = `
type Crate { id: ID! }
type Query {
  crates(archived: String, json: String, all: String, dryRun: String, color: String): [Crate!]!
  users(state: String, archived: Boolean): [Crate!]!
  ping(text: String): String
}
type Mutation { createCrate(archived: Boolean, color: String, state: Boolean): Crate }
`

// TestASwitchBeforeTheCommandMayTakeAValueElsewhere (blind test 9, K54): a
// flag that is a switch on one command and takes a value on another, or on
// one is the runner's switch and on another an argument, in front of the
// command: every flag every command takes, alone and before and behind
// every other, gives what it gives behind the command's words.
func TestASwitchBeforeTheCommandMayTakeAValueElsewhere(t *testing.T) {
	t.Parallel()
	matrix(t)
	list := genListWith(t, twoKindsSDL, commandgen.Config{Naming: commandgen.Naming{Command: commandgen.GroupVerb()}}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		return nil
	}))
	for _, words := range [][]string{{"crate", "list"}, {"crate", "create"}, {"user", "list"}, {"ping", "get"}, {"describe"}} {
		t.Run(strings.Join(words, " "), func(t *testing.T) {
			t.Parallel()
			e := newEnv(t, slices.Clone(list))
			e.fake.on("crates", `[{"id":"1"}]`)
			e.fake.on("users", `[{"id":"2"}]`)
			e.fake.on("ping", `"pong"`)
			e.fake.on("createCrate", `{"id":"3"}`)
			var root *cobra.Command
			e.setup = func(a *App) { root = a.Root() }
			e.run("", "help")
			cc, _, err := root.Find(words)
			if err != nil {
				t.Fatal(err)
			}
			var flags [][]string
			each := func(f *pflag.Flag) {
				if f.NoOptDefVal != "" {
					flags = append(flags, []string{"--" + f.Name})
				} else {
					flags = append(flags, []string{"--" + f.Name, "RED"}, []string{"--" + f.Name + "=1"})
				}
			}
			cc.InheritedFlags().VisitAll(each)
			cc.LocalFlags().VisitAll(each)
			ran := 0
			for _, one := range flags {
				for _, two := range append([][]string{nil}, flags...) {
					form := slices.Concat(one, two)
					want := e.run("", slices.Concat(words, form)...)
					if want.code == commandspec.ExitOK {
						ran++
					}
					for at := range words {
						args := slices.Concat(words[:at], form, words[at:])
						if got := e.run("", args...); got != want {
							t.Errorf("%v: exit %d %s%s\nbehind the words: exit %d %s%s", args, got.code, got.stdout, got.stderr, want.code, want.stdout, want.stderr)
						}
					}
				}
			}
			if ran < 5 {
				t.Errorf("only %d lines ran", ran)
			}
		})
	}
}

// TestALineThatReadsTwoWaysNamesTheFlag (blind test 9, K54): where both
// readings of a flag before the command name a command that has it so, and
// where none names one, the error says how to write the flag; what it says
// runs.
func TestALineThatReadsTwoWaysNamesTheFlag(t *testing.T) {
	t.Parallel()
	e := newEnv(t, genListWith(t, `type Query { alpha(id: ID, force: Boolean, x: Boolean): String beta(force: String, x: String): String }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Field("alpha").Arg("x").Short = "x"
		m.Field("beta").Arg("x").Short = "x"
		return m.Positional(m.Field("alpha"), "id")
	})))
	e.fake.on("alpha", `"a"`)
	e.fake.on("beta", `"b"`)
	const both = "is a switch of `acme alpha` and takes a value on `acme beta`, and the line reads both ways"
	const none = "is a switch on some commands and takes a value on others"
	for _, tc := range []struct {
		line, says, out string // says "": it runs and prints out
	}{
		{"--force alpha beta", "--force " + both, ""},
		{"-x alpha beta", "-x " + both, ""},
		{"--force=true alpha beta", "", "a"},
		{"--force=alpha beta", "", "b"},
		{"alpha beta --force", "", "a"},
		{"--force alpha", "", "a"},
		{"--force word beta", "", "b"},
		{"--force word alhpa", "unknown command \"alhpa\" for acme; run `acme --help` to list them; --force " + none + ": write --force=true (or --force=VALUE), or put it after the command", ""},
		{"--force alhpa", "--force " + none, ""},
		{"-x alhpa", "-x " + none, ""},
		{"--force --x alhpa", "--force " + none, ""},
		{"alhpa --force", "unknown command \"alhpa\" for acme; run `acme --help` to list them\"", ""},
	} {
		r := e.run("", strings.Fields(tc.line)...)
		if tc.says == "" && (r.code != commandspec.ExitOK || strings.Trim(strings.TrimSpace(r.stdout), `"`) != tc.out) ||
			tc.says != "" && (r.code != commandspec.ExitUsage || !strings.Contains(strings.ReplaceAll(r.stderr, `\"`, `"`), tc.says)) {
			t.Errorf("%s: exit %d %s%s, want %s%s", tc.line, r.code, r.stdout, r.stderr, tc.says, tc.out)
		}
	}
	if r := e.run("", cobra.ShellCompRequestCmd, "--force", "alpha", "beta", ""); r.code != commandspec.ExitOK {
		t.Errorf("completion: exit %d %s", r.code, r.stderr)
	}
	// A line of many such flags is read in little time.
	many := slices.Repeat([]string{"--force", "--x"}, 200)
	if r := e.run("", append(many, "alpha")...); r.code != commandspec.ExitOK && r.code != commandspec.ExitUsage {
		t.Errorf("many: exit %d %s", r.code, r.stderr)
	}
}
