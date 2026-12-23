package commands

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// rowsSDL: a paged list whose page-size argument is named limit, with the
// API's own text on it.
const rowsSDL = `
type Row { id: ID! }
type Query {
  "Rows of a table."
  rows(
    "How many rows the page holds: 1 to 200."
    limit: Int
    offset: Int
  ): [Row!]!
}
`

// TestPageSizeLimitDescribed (B10): where the runner's --limit fills a
// paged command's page-size argument, help, describe --json and llms.txt
// say it is the page size and the stop, with the API argument's name,
// default and own text, and llms.txt lists it among the command's flags
// as describe does. v0.1.2 gave only the API's text in describe while
// help said "stop after N items"; then all three said only "stop after N
// items", so nobody could tell why a plain run stopped at the API's
// default page of 20.
func TestPageSizeLimitDescribed(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, sdl, want string
		flags           map[string]FlagName
		cfg             map[string]commandspec.FlagSetting
		flag            string
	}{
		{"no default", rowsSDL, "page size and stop: API argument limit: How many rows the page holds: 1 to 200.", nil, nil, "--limit"},
		{"default", strings.Replace(rowsSDL, "limit: Int", "limit: Int = 20", 1), "page size and stop: API argument limit, default 20: How many rows the page holds: 1 to 200.", nil, nil, "--limit"},
		{"renamed", rowsSDL, "page size and stop: API argument limit: How many rows the page holds: 1 to 200.", map[string]FlagName{commandspec.FlagLimit: {Name: "max"}}, map[string]commandspec.FlagSetting{commandspec.FlagLimit: {Name: "max"}}, "--max"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			list := genListWith(t, tc.sdl, commandgen.Config{Flags: tc.cfg, Naming: commandgen.Naming{Command: commandgen.GroupVerb()}}, commandgen.Hook(func(m *commandgen.Model) error {
				m.App.Name = "acme"
				return m.Page(m.Field("rows"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset"})
			}))
			e := newEnv(t, list)
			e.flags = tc.flags
			r := e.run("", "describe", "row", "list", "--json")
			if r.code != 0 {
				t.Fatalf("describe: exit %d %s", r.code, r.stderr)
			}
			if !strings.Contains(r.stdout, `"doc":"`+tc.want+`"`) {
				t.Errorf("describe --json does not describe %s as %q:\n%s", tc.flag, tc.want, r.stdout)
			}
			if h := e.run("", "row", "list", "--help"); !strings.Contains(h.stdout, tc.want) {
				t.Errorf("help of %s does not say %q:\n%s", tc.flag, tc.want, h.stdout)
			}
			page := llmsSection(e.run("", "describe", "--llms").stdout, "acme", "row list")
			for _, w := range []string{"- `" + tc.flag + "` int, " + tc.want, tc.flag + " N is the page size and stops after N items"} {
				if !strings.Contains(page, w) {
					t.Errorf("llms.txt section does not say %q:\n%s", w, page)
				}
			}
		})
	}
}

// A page-size argument named limit keeps its own flag where the runner's
// --limit is off for the command (NoFlags, or Config.Flags Off), so the
// page size can still be given and describe names a flag that exists.
// v0.1.2 gave it to the runner's --limit anyway: `--limit` was unknown,
// nothing could set the page size, and describe --json listed --limit.
// A list generated without the app's settings is refused at Mount.
func TestPageSizeKeepsItsFlagWhereLimitIsOff(t *testing.T) {
	t.Parallel()
	page := func(m *commandgen.Model) error {
		m.App.Name = "acme"
		return m.Page(m.Field("rows"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset"})
	}
	noFlags := genList(t, rowsSDL, commandgen.Hook(func(m *commandgen.Model) error {
		if err := page(m); err != nil {
			return err
		}
		m.Field("rows").NoFlags = []string{commandspec.FlagLimit}
		return nil
	}))
	off := map[string]FlagName{commandspec.FlagLimit: {Off: true}}
	offList := genListWith(t, rowsSDL, commandgen.Config{Flags: off, Naming: commandgen.Naming{Command: commandgen.GroupVerb()}}, commandgen.Hook(page))
	for name, tc := range map[string]struct {
		list  []byte
		flags map[string]FlagName
	}{"NoFlags": {noFlags, nil}, "Off": {offList, off}} {
		e := newEnv(t, tc.list)
		e.flags = tc.flags
		r := e.run("", "row", "list", "--limit", "5", "--dry-run")
		if dryVar(t, r, "limit") != float64(5) {
			t.Errorf("%s: --limit 5 did not send the page size 5: %s", name, r.stdout)
		}
		if d := e.run("", "describe", "row", "list", "--json"); !strings.Contains(d.stdout, `"flag":"limit","arg":"limit"`) || strings.Contains(d.stdout, "stop after N items") {
			t.Errorf("%s: describe does not show the argument's own --limit:\n%s", name, d.stdout)
		}
	}
	// The default list (runner's --limit fills the page size), mounted
	// with --limit off: refused, naming the fix.
	e := newEnv(t, genList(t, rowsSDL, commandgen.Hook(page)))
	e.flags = off
	if r := e.run("", "row", "list"); r.code != -1 || !strings.Contains(r.stderr, "regenerate the list with commandgen.Config.Flags") {
		t.Errorf("Mount of a list whose page size --limit fills, with --limit off: %d %s", r.code, r.stderr)
	}
}
