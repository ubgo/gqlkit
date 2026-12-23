package commands

import (
	"strings"
	"testing"
	"time"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// loadEnv has custom commands that declare their words and flags: whoami
// takes none, load takes a SOURCE, tag takes any number of ids, and load's
// flags are required, a choice, a duration and a comma list.
func loadEnv(t *testing.T, got *map[string]any) *env {
	t.Helper()
	list := genList(t, `type Query { ping: String }`, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Flags.Lists.Comma = commandspec.CommaAll
		add := func(name string, cu *commandspec.CustomSpec) {
			cu.Mode = commandspec.ModeAdd
			m.Add(&commandspec.Command{Name: name, Kind: commandspec.KindCustom, Summary: name, Custom: cu})
		}
		add("whoami", &commandspec.CustomSpec{})
		add("tag", &commandspec.CustomSpec{Positional: []string{"ID"}, MoreArgs: true})
		add("load", &commandspec.CustomSpec{Positional: []string{"SOURCE"}, Flags: map[string]*commandspec.CustomFlag{
			"table": {Type: commandspec.CustomFlagString, Required: true, Doc: "target table"},
			"mode":  {Type: commandspec.CustomFlagString, Choices: []string{"append", "replace"}},
			"every": {Type: commandspec.CustomFlagDuration},
			"cols":  {Type: commandspec.CustomFlagList},
		}})
		return nil
	}))
	e := newEnv(t, list)
	e.setup = func(a *App) {
		record := func(c *Ctx) error {
			*got = map[string]any{"args": c.Args, "every": c.Flags.Duration("every"), "cols": c.Flags.Strings("cols")}
			return nil
		}
		a.Handle("whoami", record)
		a.Handle("tag", record)
		a.Handle("load", record)
	}
	return e
}

// The runner checks what a custom command declares before its handler
// runs. v0.1.2 ran `whoami extra` and `load s` (no --table) with exit 0,
// and CustomFlag had no required, choices, duration or comma rule, so
// every app wrote the checks by hand.
func TestCustomCommandChecks(t *testing.T) {
	t.Parallel()
	var got map[string]any
	e := loadEnv(t, &got)
	for _, tc := range []struct {
		args []string
		want string // "" is exit 0
	}{
		{[]string{"whoami"}, ""},
		{[]string{"whoami", "extra"}, "whoami takes no arguments; got 1"},
		{[]string{"load", "s", "--table", "t", "extra"}, "load takes 1 argument(s): SOURCE; got 2"},
		{[]string{"tag", "a", "b", "c"}, ""},
		{[]string{"load", "s"}, "load: --table is required"},
		{[]string{"load", "s", "--table", "t", "--mode", "merge"}, "--mode must be one of append, replace"},
		{[]string{"load", "s", "--table", "t", "--every", "soon"}, "--every takes a length of time"},
		{[]string{"load", "s", "--table", "t", "--mode", "append", "--every", "2d", "--cols", "a,b", "--cols", "c"}, ""},
	} {
		got = nil
		r := e.run("", tc.args...)
		switch {
		case tc.want == "" && r.code != 0:
			t.Errorf("%v: exit %d %s", tc.args, r.code, r.stderr)
		case tc.want != "" && (r.code != commandspec.ExitUsage || !strings.Contains(r.stderr, tc.want) || got != nil):
			t.Errorf("%v: exit %d %s (handler ran: %v), want exit 2 %q", tc.args, r.code, r.stderr, got != nil, tc.want)
		}
	}
	if got["every"] != 48*time.Hour || strings.Join(got["cols"].([]string), " ") != "a b c" {
		t.Errorf("Duration and Strings: %v", got)
	}
	help := e.run("", "load", "--help").stdout
	for _, want := range []string{"target table (required)", "(one of append|replace)", "(90m, 1h30m, 7d or 2w)"} {
		if !strings.Contains(help, want) {
			t.Errorf("help of load lacks %q:\n%s", want, help)
		}
	}
	page := e.run("", "describe", "--llms").stdout
	if !strings.Contains(page, "`--table` (string, required): target table") || !strings.Contains(page, "`--mode` (string, one of append|replace)") {
		t.Errorf("llms.txt does not show the custom flags' notes:\n%s", llmsSection(page, "acme", "load"))
	}
	if d := e.run("", "describe", "load", "--json").stdout; !strings.Contains(d, `"required":true`) || !strings.Contains(d, `"choices":["append","replace"]`) {
		t.Errorf("describe --json does not show the custom flags' notes:\n%s", d)
	}
}
