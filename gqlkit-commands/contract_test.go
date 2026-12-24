package commands_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// one runs a command written by hand, for what generated code never does.
func one(t *testing.T, args string, wire func(app *commands.App, cmd *cobra.Command)) (code int, stderr string, sent int) {
	t.Helper()
	var out, errs strings.Builder
	app, err := commands.New(&cobra.Command{Use: "acme"}, commands.Settings{Name: "acme"}, commands.Options{
		Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errs,
		Send: func(contextOf, cobraCommand, commands.Request) (*commands.Response, error) {
			sent++
			return &commands.Response{Data: []byte(`{"a":1}`)}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	cmd := &cobra.Command{Use: "do"}
	wire(app, cmd)
	if err := app.Add(cmd); err != nil {
		t.Fatal(err)
	}
	code = app.Execute(append([]string{"do"}, strings.Fields(args)...))
	return code, errs.String(), sent
}

type varsA struct {
	X *int `json:"x,omitzero"`
	Y int  `json:"y"`
}

var opA = &commands.Operation[varsA, int]{Command: "do", Field: "a", Kind: commands.KindMutation, Document: "mutation($x: Int, $y: Int!) { a(x: $x, y: $y) }"}

// A flag the generated code forgot is a loud refusal, and nothing is sent.
func TestUnreadFlagIsRefused(t *testing.T) {
	t.Parallel()
	none := func(*commands.Ctx, int) error { return nil }
	for name, end := range map[string]func(c *commands.Ctx) error{
		"Do":     func(c *commands.Ctx) error { _, err := commands.Do(c, opA, varsA{}); return err },
		"Run":    func(c *commands.Ctx) error { return commands.Run(c, nil, opA, varsA{}) },
		"Print":  func(c *commands.Ctx) error { return commands.Print(c, 1) },
		"Handle": func(c *commands.Ctx) error { return commands.Handle(c, none, 1) },
		"Wrap": func(c *commands.Ctx) error {
			return commands.Wrap(c, 1, func(*commands.Ctx, int, func() error) error { return nil }, nil)
		},
	} {
		code, stderr, sent := one(t, "--x 1", func(app *commands.App, cmd *cobra.Command) {
			commands.IntFlag(cmd, "x", "")
			app.Run(cmd, func(c *commands.Ctx, _ []string) error { return end(c) })
		})
		if code != 1 || sent > 0 || !strings.Contains(stderr, "--x was given, and the command does not read it") {
			t.Errorf("%s: exit %d, sent %d: %s", name, code, sent, stderr)
		}
	}
}

// A field that has a flag and is filled when nobody gives it, and a path the
// generator misspells.
func TestObjectOfAFill(t *testing.T) {
	t.Parallel()
	type input struct {
		S commands.ID `json:"s"`
	}
	check := func(o *commands.Object) error {
		return commands.CheckFields(o, commands.Fields{"s": commands.Required(commands.CheckID)})
	}
	for args, want := range map[string]commands.ID{"": "team", "--s=x": "x", `--in={"s":"y"}`: "y", "--wrong=1": ""} {
		var got input
		code, stderr, _ := one(t, args, func(app *commands.App, cmd *cobra.Command) {
			in, s, wrong := commands.JSONFlag(cmd, "in", ""), commands.IDFlag(cmd, "s", ""), commands.IDFlag(cmd, "wrong", "")
			app.Run(cmd, func(c *commands.Ctx, _ []string) error {
				o, err := in.Object("in")
				if err != nil {
					return err
				}
				if err := s.Into(o, "s"); err != nil {
					return err
				}
				o.MayLack("s")
				if err := o.Check(check); err != nil {
					return err
				}
				if err := wrong.Into(o, "nosuch"); err != nil {
					return err
				}
				if got, err = commands.Decode[input](o); err != nil {
					return err
				}
				if !o.Has("s") {
					got.S, err = commands.Fill(c, "in.s", func(*commands.Ctx) (commands.ID, error) { return "team", nil })
				}
				return err
			})
		})
		if want == "" {
			if code != 1 || !strings.Contains(stderr, "unknown field") {
				t.Errorf("a misspelt path: exit %d %s", code, stderr)
			}
			continue
		}
		if code != 0 || got.S != want {
			t.Errorf("%q: exit %d %s, s is %v", args, code, stderr, got)
		}
	}
}

// What Mount refuses, before any run.
func TestMountRefuses(t *testing.T) {
	t.Parallel()
	send := func(contextOf, cobraCommand, commands.Request) (*commands.Response, error) { return nil, nil }
	root := func() *cobra.Command {
		r := &cobra.Command{Use: "acme"}
		r.PersistentFlags().StringP("host", "H", "", "")
		r.AddCommand(&cobra.Command{Use: "mine", Aliases: []string{"my"}})
		return r
	}
	if _, err := commands.New(root(), commands.Settings{}, commands.Options{}); err == nil {
		t.Error("no Send is taken")
	}
	if _, err := commands.New(root(), commands.Settings{RootFlags: []string{"nope"}}, commands.Options{Send: send}); err == nil {
		t.Error("a root flag that is not there is taken")
	}
	for name, cmd := range map[string]*cobra.Command{"--host": {Use: "a"}, "--x": {Use: "b"}, "mine is called my": {Use: "my"}, "mine of its own": {Use: "mine"}} {
		app, err := commands.New(root(), commands.Settings{}, commands.Options{Send: send})
		if err != nil {
			t.Fatal(err)
		}
		switch name {
		case "--host":
			commands.StringFlag(cmd, "host", "")
		case "--x":
			commands.StringFlag(cmd, "x,H", "")
		}
		if err := app.Add(cmd); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
	}
	taken := root()
	taken.PersistentFlags().String("query", "", "")
	app, err := commands.New(taken, commands.Settings{RawAPI: true}, commands.Options{Send: send})
	if err == nil {
		err = app.Add()
	}
	if err == nil || !strings.Contains(err.Error(), "api graphql: --query") {
		t.Errorf("a root flag --query beside api graphql: %v", err)
	}
	type code struct{ A, B func() }
	if err := commands.CheckCode(code{A: func() {}}); err == nil || !strings.Contains(err.Error(), "lacks B") {
		t.Errorf("CheckCode: %v", err)
	}
}

func TestReaders(t *testing.T) {
	t.Parallel()
	for args, want := range map[string]string{
		"--f .5": "0.5", "--f 5.": "5", "--f=+1.50": "1.50", "--f 007": "7", "--f 1e21": "1e21", "--f 0": "0", "--f=-0.10": "-0.10", "--f 98765432109876543210.123": "98765432109876543210.123",
		"--w 98765432109876543210": "98765432109876543210", "--w=-007": "-7", "--d 2w": "336h0m0s", "--d 90m": "1h30m0s",
		"--f 0x10": "", "--f 1_000": "", "--f .": "", "--f e5": "", "--w 1.5": "", "--w 1e3": "", "--d 3": "",
	} {
		var got string
		code, stderr, _ := one(t, args, func(app *commands.App, cmd *cobra.Command) {
			f, w, d := commands.FloatFlag(cmd, "f", ""), commands.WholeFlag(cmd, "w", ""), commands.DurationFlag(cmd, "d", "")
			app.Run(cmd, func(*commands.Ctx, []string) error {
				x, is, err := f.Get()
				if err != nil {
					return err
				}
				if is {
					got = x.String()
				}
				y, is, err := w.Get()
				if err != nil {
					return err
				}
				if is {
					got = y.String()
				}
				z, is, err := d.Get()
				if is {
					got = z.String()
				}
				return err
			})
		})
		if want == "" && code != 2 || want != "" && (code != 0 || got != want) {
			t.Errorf("%s: exit %d %s, read %s, want %s", args, code, stderr, got, want)
		}
	}
}

// A runner's flag that the app names as a flag of `api graphql` steps aside
// there: two of one name panicked at mount.
func TestRunnerFlagNamedAsOneOfTheRawCommand(t *testing.T) {
	t.Parallel()
	for _, flag := range []string{"--cli-query", "-q"} {
		var out, errs strings.Builder
		app, err := commands.New(&cobra.Command{Use: "acme"}, commands.Settings{RawAPI: true, Flags: commands.FlagNames{commands.FlagJQ: {Name: "query", Short: "q"}}}, commands.Options{
			Stdout: &out, Stderr: &errs, Terminal: &commands.Terminal{},
			Send: func(context.Context, *cobra.Command, commands.Request) (*commands.Response, error) {
				return &commands.Response{Status: 200, Data: json.RawMessage(`{"x":7}`)}, nil
			},
		})
		if err == nil {
			err = app.Add()
		}
		if err != nil {
			t.Fatal(err)
		}
		if code := app.Execute([]string{"api", "graphql", "--query", "{ x }", flag, ".x"}); code != 0 || out.String() != "7\n" {
			t.Errorf("%s: exit %d, printed %q: %s", flag, code, out.String(), errs.String())
		}
	}
}

// A nil *Error returned as an error is no error, as an app's own function that
// has one makes it.
func TestNilErrorOfTheApp(t *testing.T) {
	t.Parallel()
	var none *commands.Error
	var other *exec.Error // one whose Error reads a field
	for name, err := range map[string]error{"alone": none, "joined": errors.Join(nil, none), "of another type": other} {
		code, stderr, _ := one(t, "", func(app *commands.App, cmd *cobra.Command) {
			app.Run(cmd, func(*commands.Ctx, []string) error { return err })
		})
		if code != 0 || stderr != "" {
			t.Errorf("%s: exit %d: %s", name, code, stderr)
		}
	}
}

// What an app returns and what it panics with, where the exit code or the text
// cannot stand as it is.
func TestOddEndsOfTheApp(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		run   func(*commands.Ctx, []string) error
		says  string
		never string
	}{
		"exit 300":        {func(*commands.Ctx, []string) error { return commands.Exit(300, "big", "too much") }, "too much (exit code 300 is none a program can have)", "zz"},
		"a panic's text":  {func(*commands.Ctx, []string) error { panic("the password is swordfish") }, "Go code panicked", "swordfish"},
		"a panic of Go's": {func(_ *commands.Ctx, words []string) error { return errors.New(words[5]) }, "index out of range", "zz"},
	} {
		code, stderr, _ := one(t, "", func(app *commands.App, cmd *cobra.Command) { app.Run(cmd, x.run) })
		if code != 1 || !strings.Contains(stderr, x.says) || strings.Contains(stderr, x.never) {
			t.Errorf("%s: exit %d: %s", name, code, stderr)
		}
	}
}

// The help of --json names the output flag as the app does.
func TestHelpNamesTheOutputFlag(t *testing.T) {
	t.Parallel()
	for want, flags := range map[string]commands.FlagNames{
		"(-o json on one line)": nil, "(-F json on one line)": {commands.FlagOutput: {Name: "format", Short: "F"}}, "compact JSON\n": {commands.FlagOutput: {Off: true}},
	} {
		app, err := commands.New(&cobra.Command{Use: "acme"}, commands.Settings{Flags: flags}, commands.Options{Send: func(context.Context, *cobra.Command, commands.Request) (*commands.Response, error) { return nil, nil }})
		if err != nil {
			t.Fatal(err)
		}
		cmd := &cobra.Command{Use: "x"}
		app.Output(cmd, commands.OutputSpec{Formats: []commands.Format{commands.JSON}})
		if help := cmd.Flags().FlagUsages(); !strings.Contains(help, want) {
			t.Errorf("no %q in\n%s", want, help)
		}
	}
}

// A flag given as "" is a script's variable that was not set.
func TestEmptyFlags(t *testing.T) {
	t.Parallel()
	for _, line := range []string{"widget get w1 -o", "widget get w1 --jq", "widget get w1 --select", "api graphql --query", "api graphql --file"} {
		for _, empty := range []string{"", " "} {
			s := &session{t: t}
			if code := s.run(append(strings.Fields(line), empty)...); code != 2 || len(s.sent()) > 0 || !strings.Contains(s.stderr.String(), "is empty") {
				t.Errorf("%s %q: exit %d: %s", line, empty, code, s.stderr.String())
			}
		}
	}
	s := &session{t: t}
	if code := s.run("api", "graphql", "--query", "query A { x } { y }"); code != 2 || !strings.Contains(s.stderr.String(), "2 operations (A, one without a name)") {
		t.Errorf("two operations: exit %d: %s", code, s.stderr.String())
	}
}

// The shell completes a flag of one letter, --x, by its own values.
func TestCompletesAFlagOfOneLetter(t *testing.T) {
	t.Parallel()
	for _, line := range [][]string{{"--o", ""}, {"--o="}, {"--o", "L"}} {
		var out strings.Builder
		app, err := commands.New(&cobra.Command{Use: "acme"}, commands.Settings{}, commands.Options{Stdout: &out, Send: func(context.Context, *cobra.Command, commands.Request) (*commands.Response, error) { return nil, nil }})
		if err != nil {
			t.Fatal(err)
		}
		cmd := &cobra.Command{Use: "items"}
		commands.EnumFlag(cmd, "o", "", "LOW", "HIGH")
		app.Output(cmd, commands.OutputSpec{Formats: []commands.Format{commands.JSON, commands.YAML}})
		app.Run(cmd, func(*commands.Ctx, []string) error { return nil })
		if err := app.Add(cmd); err != nil {
			t.Fatal(err)
		}
		if code := app.Execute(append([]string{"__complete", "items"}, line...)); code != 0 || out.String() != "LOW\nHIGH\n:4\n" {
			t.Errorf("%q: exit %d, offers %q", line, code, out.String())
		}
	}
}

// --select may not leave out what the table's rows are made from.
func TestSelectKeepsTheRowsOfATable(t *testing.T) {
	t.Parallel()
	for line, code := range map[string]int{
		"x --select id -o table": 2, "x --select live -o table": 0, "x --select id": 0, "x --select id -o yaml": 0, "x --select id -o table --jq .": 0, "x -o table": 0,
	} {
		op := &commands.Operation[noVars, []json.RawMessage]{Command: "x", Field: "x", Kind: commands.KindQuery, Document: "{ x { id live } }", Selection: "id live"}
		build := func(app *commands.App) *cobra.Command {
			cmd := &cobra.Command{Use: "x", Args: commands.Words(0)}
			out := app.Output(cmd, commands.OutputSpec{Select: true, Rows: "map(select(.live))", Formats: []commands.Format{commands.JSON, commands.Table(), commands.YAML}})
			app.Run(cmd, func(c *commands.Ctx, _ []string) error { return commands.Run(c, out, op, noVars{}) })
			return cmd
		}
		got, _, errs, sent := oneCommand(t, build, line, `{"x":[{"id":"1","live":true}]}`)
		if got != code || code == 2 && (len(sent) > 0 || !strings.Contains(errs, "leaves out live")) {
			t.Errorf("%s: exit %d, %d requests: %s", line, got, len(sent), errs)
		}
	}
}

// -u= is an empty value, and "=" only where it is one.
func TestAShortFlagGivenEmpty(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]string{"-u=": "", "-u =": "=", "-u -u=": "-u=", "-ux": "x", "-u=x": "x", "--user=": "", "-u= ": ""} {
		var got string
		code, stderr, _ := one(t, line, func(app *commands.App, cmd *cobra.Command) {
			user := commands.StringFlag(cmd, "user,u", "")
			app.Run(cmd, func(*commands.Ctx, []string) (err error) { got, _, err = user.Get(); return err })
		})
		if code != 0 || got != want {
			t.Errorf("%s: exit %d, %q, want %q: %s", line, code, got, want, stderr)
		}
	}
}

// A lookup whose answer came with an error found nothing for sure, and what
// needs it does not run.
func TestALookupInPart(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		errs string
		exit int
		code string
	}{"no code": {`{"message":"slow replica"}`, 1, "api_error"}, "the app's code": {`{"message":"slow replica","extensions":{"code":"AUTH_EXPIRED"}}`, 3, "AUTH_EXPIRED"}} {
		s := &session{t: t, answer: func(asked) string {
			return `{"data":{"workspace":{"id":"ws1","name":"W"}},"errors":[` + x.errs + `]}`
		}}
		code := s.run("widget", "delete", "draft-1", "-y")
		if e := s.failure(); code != x.exit || e.Code != x.code || len(s.sent()) != 0 || !strings.Contains(e.Message, "slow replica (the lookup WorkspaceInfo failed) (only lookups were sent)") {
			t.Errorf("%s: exit %d, %d requests: %s", name, code, len(s.sent()), s.stderr.String())
		}
	}
}

// ["a","b"] is two IDs written in one flag, not one with brackets in it.
func TestAJSONListIsNoItem(t *testing.T) {
	t.Parallel()
	for args, want := range map[string]string{`--id ["a","b"]`: "", `--id ["a"]`: "", `--id [] --id a`: "", "--id []": "[]", "--id [a] --id b": "[[a] b]", "--id a": "[a]"} {
		got := ""
		code, stderr, _ := one(t, args, func(app *commands.App, cmd *cobra.Command) {
			ids := commands.Repeat(commands.IDFlag(cmd, "id", ""))
			app.Run(cmd, func(*commands.Ctx, []string) error {
				v, _, err := ids.Get()
				got = fmt.Sprint(v)
				return err
			})
		})
		if want == "" && (code != 2 || !strings.Contains(stderr, "one item at a time")) || want != "" && (code != 0 || got != want) {
			t.Errorf("%s: exit %d, %s, want %s: %s", args, code, got, want, stderr)
		}
	}
}

// A flag the app's Go reads from the root, typed as "", ends the run before a
// lookup, a request or a handler: the app would use another workspace.
func TestEmptyRootFlags(t *testing.T) {
	t.Parallel()
	for _, line := range []string{"widget list", "widget delete draft-1", "variable list", "status", "init d --name x -y", "run -- ls", "api graphql --query {x}", "widget list --dry-run"} {
		for _, empty := range [][]string{{"--workspace", ""}, {"--workspace="}, {"--project", " "}} {
			s := &session{t: t}
			words := append(empty, strings.Fields(line)...)
			if code := s.run(words...); code != 2 || len(s.sent()) > 0 || s.stdout.String() != "" || !strings.Contains(s.stderr.String(), "is empty") {
				t.Errorf("%q: exit %d, %d requests, stdout %q: %s", words, code, len(s.sent()), s.stdout.String(), s.stderr.String())
			}
		}
	}
}

// --jq that is no jq is refused before anything is sent, on every kind of
// command.
func TestWrongJQSendsNothing(t *testing.T) {
	t.Parallel()
	for _, line := range []string{"widget get w1", "widget list", "widget list --all", "widget create --name A", "widget delete draft-1", "status", "whoami", "api graphql --query {x}", "widget get w1 --dry-run"} {
		for _, jq := range []string{".[", ".id |", "nosuch(1)", "@nosuch"} {
			s := &session{t: t}
			if code := s.run(append(strings.Fields(line), "--jq", jq)...); code != 2 || len(s.sent()) > 0 || s.stdout.String() != "" || !strings.Contains(s.stderr.String(), "--jq") {
				t.Errorf("%s --jq %s: exit %d, %d requests, stdout %q: %s", line, jq, code, len(s.sent()), s.stdout.String(), s.stderr.String())
			}
		}
	}
}
