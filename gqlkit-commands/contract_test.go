package commands_test

import (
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

var opA = &commands.Operation{Command: "do", Field: "a", Kind: commands.KindMutation, Document: "mutation($x: Int, $y: Int!) { a(x: $x, y: $y) }"}

// A flag the generated code forgot is a loud refusal, and nothing is sent.
func TestUnreadFlagIsRefused(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(c *commands.Ctx) error{
		"Do":    func(c *commands.Ctx) error { _, err := c.Do(opA, map[string]any{"y": 1}); return err },
		"Query": func(c *commands.Ctx) error { return c.Query("{ a }", nil, nil) },
		"Print": func(c *commands.Ctx) error { return c.Print(1) },
		"Handle": func(c *commands.Ctx) error {
			return commands.Handle(c, func(*commands.Ctx, int) error { return nil }, 1)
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

// Variables the document lacks, and one it needs, are refused.
func TestVariablesFitTheDocument(t *testing.T) {
	t.Parallel()
	for want, vars := range map[string]map[string]any{
		"no variable $z":         {"y": 1, "z": 1},
		"needs the variable $y":  {"x": 1},
		"needs the variable  $y": {"y": nil},
	} {
		code, stderr, sent := one(t, "", func(app *commands.App, cmd *cobra.Command) {
			app.Run(cmd, func(c *commands.Ctx, _ []string) error { _, err := c.Do(opA, vars); return err })
		})
		if code != 1 || sent > 0 || !strings.Contains(stderr, strings.ReplaceAll(want, "  ", " ")) {
			t.Errorf("exit %d, sent %d: %s; want %q", code, sent, stderr, want)
		}
	}
}

// A field that has a flag and is filled when nobody gives it.
func TestMayLack(t *testing.T) {
	t.Parallel()
	check := func(o map[string]any, at string) error {
		return commands.CheckFields(o, at, commands.Fields{"s": commands.Required(commands.CheckID)})
	}
	for args, want := range map[string]string{"": "team", "--s=x": "x", `--in={"s":"y"}`: "y"} {
		var got any
		code, stderr, _ := one(t, args, func(app *commands.App, cmd *cobra.Command) {
			in, s := commands.JSONFlag(cmd, "in", ""), commands.StringFlag(cmd, "s", "")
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
				if !o.Has("s") {
					if err := commands.Fill(c, o, "s", func(*commands.Ctx) (string, error) { return "team", nil }); err != nil {
						return err
					}
				}
				got = o.Map()["s"]
				return nil
			})
		})
		if code != 0 || got != want {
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
	for name, cmd := range map[string]*cobra.Command{"--host": {Use: "a"}, "--x": {Use: "b"}, "my": {Use: "my"}} {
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
