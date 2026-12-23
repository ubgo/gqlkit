package commands

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// modesSDL has a query with one positional argument and a mutation that
// asks first, for each way a command runs.
const modesSDL = `
type Item { id: ID! name: String }
type Query { item(id: ID!): Item }
type Mutation { removeItem(id: ID!): Boolean! }
`

// modesEnv mounts modesSDL with item get and item remove generated,
// wrapped or replaced (mode), and an added command item probe that takes
// one word and a required flag. ran records the Go code that ran and the
// words it saw.
func modesEnv(t *testing.T, mode string, ran *[]string) *env {
	t.Helper()
	list := genList(t, modesSDL, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		for _, f := range []string{"item", "removeItem"} {
			if err := pos(m, f, "id"); err != nil {
				return err
			}
			if mode != "generated" {
				m.Field(f).Custom = &commandspec.CustomSpec{Mode: mode}
			}
		}
		m.Field("removeItem").Confirm = &commandspec.Confirm{Message: "Remove {id}?"}
		m.Add(&commandspec.Command{Name: "item probe", Kind: commandspec.KindCustom, Summary: "Probe", Custom: &commandspec.CustomSpec{
			Mode: commandspec.ModeAdd, Positional: []string{"ID"},
			Flags: map[string]*commandspec.CustomFlag{"note": {Type: commandspec.CustomFlagString, Required: true}},
		}})
		return nil
	}))
	e := newEnv(t, list)
	e.fake.on("item", `{"id":"i1","name":"Gear"}`)
	e.fake.on("removeItem", `true`)
	e.setup = func(a *App) {
		record := func(c *Ctx) { *ran = append(*ran, c.Name()+" "+fmt.Sprint(c.Args)) }
		a.Handle("item probe", func(c *Ctx) error { record(c); return nil })
		for _, name := range []string{"item get", "item remove"} {
			switch mode {
			case commandspec.ModeWrap:
				a.Wrap(name, func(c *Ctx, next func() (*Result, error)) (*Result, error) {
					record(c)
					return next()
				})
			case commandspec.ModeReplace:
				a.Handle(name, func(c *Ctx) error {
					record(c)
					res, err := c.Call(name, nil) // the run's own arguments
					if err != nil || res == nil {
						return err
					}
					return c.Print(res)
				})
			}
		}
	}
	return e
}

// D2, D15 (blind test 3): a replaced command skipped the positional checks
// of the command it replaces (no word: the handler's c.Args[0] panicked;
// a word and its flag: the flag was dropped; extra words ran), and a
// wrapper ran before the generated command checked its words and asked
// its confirmation, so its "deleting" line showed for a refused run.
// Every way a list command runs (generated, wrapped, replaced, added) ×
// every way its words come (positional, flag, both, missing, extra, extra
// after --, a confirmation not given and given) is refused or run alike,
// before any Go code of the app runs; the Go code of a replaced or
// wrapped command sees a positional given as its flag in Args.
func TestEveryModeChecksArgumentsFirst(t *testing.T) {
	t.Parallel()
	type want struct {
		code int
		sent string // the id sent; "" nothing sent
		ran  string // what the Go code saw; "" it did not run
	}
	cases := []struct {
		name string
		args []string
		want map[string]want // by mode; "" is every mode but add
	}{
		{"positional", []string{"item", "get", "i1"}, map[string]want{"": {0, "i1", "item get [i1]"}}},
		{"flag", []string{"item", "get", "--id", "i1"}, map[string]want{"": {0, "i1", "item get [i1]"}}},
		{"both", []string{"item", "get", "i1", "--id", "i2"}, map[string]want{"": {2, "", ""}}},
		{"missing", []string{"item", "get"}, map[string]want{"": {2, "", ""}}},
		{"extra", []string{"item", "get", "i1", "x"}, map[string]want{"": {2, "", ""}}},
		{"extra after --", []string{"item", "get", "i1", "--", "x"}, map[string]want{"": {2, "", ""}}},
		{"not confirmed", []string{"item", "remove", "i1"}, map[string]want{"": {commandspec.ExitConfirmationRequired, "", ""}}},
		{"confirmed", []string{"item", "remove", "--id", "i1", "--yes"}, map[string]want{"": {0, "i1", "item remove [i1]"}}},
		{"dry run", []string{"item", "remove", "i1", "--dry-run"}, map[string]want{"": {0, "", "item remove [i1]"}}},
		{"dry run, both", []string{"item", "remove", "i1", "--id", "i2", "--dry-run"}, map[string]want{"": {2, "", ""}}},
		// An added command's words are its own: Positional names them,
		// more are refused, fewer reach the handler; its flags are checked.
		{"add positional", []string{"item", "probe", "i1", "--note", "n"}, map[string]want{"": {0, "", "item probe [i1]"}}},
		{"add missing word", []string{"item", "probe", "--note", "n"}, map[string]want{"": {0, "", "item probe []"}}},
		{"add missing flag", []string{"item", "probe", "i1"}, map[string]want{"": {2, "", ""}}},
		{"add extra", []string{"item", "probe", "i1", "x", "--note", "n"}, map[string]want{"": {2, "", ""}}},
		{"add extra after --", []string{"item", "probe", "i1", "--note", "n", "--", "x"}, map[string]want{"": {2, "", ""}}},
	}
	for _, mode := range []string{"generated", commandspec.ModeWrap, commandspec.ModeReplace} {
		for _, tc := range cases {
			w := tc.want[""]
			if x, ok := tc.want[mode]; ok {
				w = x
			}
			if mode == "generated" && !strings.HasPrefix(tc.name, "add") {
				w.ran = "" // no Go code of the app runs
			}
			var ran []string
			e := modesEnv(t, mode, &ran)
			r := e.run("", tc.args...)
			what := fmt.Sprintf("%s %s %q", mode, tc.name, tc.args)
			if r.code != w.code {
				t.Errorf("%s: exit %d, want %d: %s", what, r.code, w.code, r.stderr)
			}
			if r.code > 0 && r.code < 100 && !strings.HasPrefix(r.stderr, "{") {
				t.Errorf("%s: no JSON error line: %s", what, r.stderr)
			}
			reqs := e.fake.requests()
			switch {
			case w.sent == "" && len(reqs) > 0:
				t.Errorf("%s: sent %v, want nothing", what, reqs[0].Variables)
			case w.sent != "" && (len(reqs) != 1 || reqs[0].Variables["id"] != w.sent):
				t.Errorf("%s: sent %d requests %v, want id %s once", what, len(reqs), reqs, w.sent)
			}
			got := strings.Join(ran, "; ")
			if got != w.ran {
				t.Errorf("%s: Go code saw %q, want %q", what, got, w.ran)
			}
		}
	}
}

// The handler of a replaced command gets the run's checked arguments in
// Ctx.Call of its own name; vars it gives win, and a word it gives for
// one field of an object does not bring back the others.
func TestReplacedCallStartsFromTheRun(t *testing.T) {
	t.Parallel()
	var ran []string
	e := modesEnv(t, commandspec.ModeReplace, &ran)
	e.setup = func(a *App) {
		a.Handle("item probe", func(*Ctx) error { return nil })
		a.Handle("item remove", func(*Ctx) error { return nil })
		a.Handle("item get", func(c *Ctx) error {
			res, err := c.Call("item get", map[string]any{"id": "i9"})
			if err != nil {
				return err
			}
			return c.Print(res)
		})
	}
	if r := e.run("", "item", "get", "i1"); r.code != 0 {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	reqs := e.fake.requests()
	if len(reqs) != 1 || reqs[0].Variables["id"] != "i9" {
		t.Fatalf("sent %v, want the handler's id i9", reqs)
	}
	if !slices.Equal(ran, nil) {
		t.Fatalf("ran %v", ran)
	}
}
