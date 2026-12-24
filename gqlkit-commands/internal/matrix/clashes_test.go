package matrix

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// part is one named part of a page.
type part struct {
	name string // as in PagingSpec
	at   func(*commandspec.PagingSpec) *string
}

var arguments = []part{
	{"Limit", func(p *commandspec.PagingSpec) *string { return &p.Limit }},
	{"Offset", func(p *commandspec.PagingSpec) *string { return &p.Offset }},
	{"Cursor", func(p *commandspec.PagingSpec) *string { return &p.Cursor }},
	{"Page", func(p *commandspec.PagingSpec) *string { return &p.Page }},
}

// onPaged is a setting on an argument the paging writes (C6, C24).
type onPaged struct {
	names []string // what the message names of it
	do    func(m *commandgen.Model, c *commandspec.Command, arg string) error
}

func paged(arg string) any {
	if arg == "after" || arg == "token" {
		return "x"
	}
	return 5
}

var onPages = []onPaged{
	{[]string{"Default"}, func(_ *commandgen.Model, c *commandspec.Command, arg string) error {
		c.Arg(arg).Default = paged(arg)
		return nil
	}},
	{[]string{"Set"}, func(m *commandgen.Model, c *commandspec.Command, arg string) error { return m.Set(c, arg, paged(arg)) }},
	{[]string{"Fill"}, func(m *commandgen.Model, c *commandspec.Command, arg string) error { return m.Fill(c, arg, "Fill") }},
	{[]string{"Positional"}, func(m *commandgen.Model, c *commandspec.Command, arg string) error { return m.Positional(c, arg) }},
	{[]string{"Secret"}, func(_ *commandgen.Model, c *commandspec.Command, arg string) error {
		c.Arg(arg).Secret = true
		return nil
	}},
	{[]string{"Confirm"}, func(_ *commandgen.Model, c *commandspec.Command, arg string) error {
		c.Confirm = &commandspec.Confirm{Message: "Read {" + arg + "}?"}
		return nil
	}},
}

// build runs one hook on a schema.
func build(t *testing.T, sdl string, change func(*commandgen.Config), hook func(*commandgen.Model) error) error {
	t.Helper()
	schema := filepath.Join(t.TempDir(), "schema.graphql")
	if err := os.WriteFile(schema, []byte(sdl), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config(schema)
	if !strings.Contains(sdl, "scalar DateTime") {
		cfg.Scalars = nil
	}
	if change != nil {
		change(&cfg)
	}
	_, err := commandgen.Build(cfg, commandgen.Hook(hook))
	return err
}

// TestPagingClashes holds every part of every style against the settings of
// its argument, in both orders, and against the other parts.
func TestPagingClashes(t *testing.T) {
	t.Parallel()
	report := newReport(t)
	for _, s := range styles {
		for _, p := range arguments {
			arg := *p.at(&s.spec)
			if arg == "" {
				continue
			}
			for _, set := range onPages {
				for _, first := range []bool{true, false} {
					err := build(t, pagingSDL, nil, func(m *commandgen.Model) error {
						c := m.Field(s.field)
						steps := []func() error{func() error { return m.Page(c, s.spec) }, func() error { return set.do(m, c, arg) }}
						if first {
							slices.Reverse(steps)
						}
						for _, step := range steps {
							if err := step(); err != nil {
								return err
							}
						}
						return nil
					})
					report.verdict(s.field+": "+set.names[0]+" on "+arg+", which is Paging."+p.name, "Paging."+p.name+" with "+set.names[0], err,
						[]clash{append([]string{arg, "Paging"}, set.names...)}, nil)
				}
			}
			for _, q := range arguments { // C23: one argument for two parts
				spec := s.spec
				if q.name == p.name || *q.at(&spec) == "" {
					continue
				}
				*q.at(&spec) = arg
				err := build(t, pagingSDL, nil, func(m *commandgen.Model) error { return m.Page(m.Field(s.field), spec) })
				report.verdict(s.field+": Paging."+p.name+" and Paging."+q.name+" both "+arg, "one argument for two parts of a page", err,
					// A cursor is no size: that is reason enough, too.
					[]clash{{arg, p.name, q.name}, {arg, "Paging." + q.name, "cannot be"}}, nil)
			}
		}
	}
}

// TestAPageSwitchesOn holds a page in an object whose other field has a default,
// which would filter a list that nobody asked to filter.
func TestAPageSwitchesOn(t *testing.T) {
	t.Parallel()
	report := newReport(t)
	for _, decided := range []bool{false, true} {
		err := build(t, pagingSDL, nil, func(m *commandgen.Model) error {
			c := m.Field("filtered")
			if decided {
				c.Arg("window.state").Default = "any"
			}
			return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "window.limit", Offset: "window.offset", Items: "rows", Total: "total"})
		})
		must := []clash{{"Paging.", "window.state"}}
		if decided {
			must = nil
		}
		report.verdict(fmt.Sprintf("filtered: a page beside a default, decided %t", decided), "a page beside a default", err, must, nil)
	}
}

// TestListClashes holds the settings of the whole list, and of a whole
// object, against those of a command (C1, C2, C25).
func TestListClashes(t *testing.T) {
	t.Parallel()
	report := newReport(t)
	asks := func(m *commandgen.Model) error {
		m.Field("both").Confirm = &commandspec.Confirm{}
		return nil
	}
	off := func(c *commandgen.Config) { c.Flags = map[string]commandspec.FlagSetting{"yes": {Off: true}} }
	report.verdict(`Config.Flags["yes"].Off, and a command with Confirm`, "--yes", build(t, siblingSDL, off, asks), []clash{{"yes", "Confirm"}}, nil)
	report.verdict(`NoFlags "yes" on a command with Confirm`, "--yes", build(t, siblingSDL, nil, func(m *commandgen.Model) error {
		m.Field("both").NoFlags = []string{"yes"}
		return asks(m)
	}), []clash{{"yes", "Confirm"}}, nil)
	report.verdict(`Config.Flags["yes"].Off where nothing asks`, "--yes", build(t, siblingSDL, off, func(*commandgen.Model) error { return nil }), nil, nil)

	object := map[string]any{"w": "OBJ"}
	whole := map[string]func(*commandgen.Model, *commandspec.Command) error{
		"Default": func(_ *commandgen.Model, c *commandspec.Command) error { c.Whole("x").Default = object; return nil },
		"Set":     func(m *commandgen.Model, c *commandspec.Command) error { return m.Set(c, "x", object) },
		"Fill":    func(m *commandgen.Model, c *commandspec.Command) error { return m.Fill(c, "x", "FillX") },
	}
	for _, name := range sorted(whole) {
		for _, s := range fieldSettings {
			p := pair{family: families[0], v: s}
			err := build(t, siblingSDL, nil, func(m *commandgen.Model) error {
				c := m.Field("both")
				if err := whole[name](m, c); err != nil {
					return err
				}
				return p.apply(m, c)
			})
			report.verdict("both: "+name+" on x, "+orNothing(s)+" on x.v", name+" on an object whose fields have flags", err, []clash{{name, "x"}}, nil)
		}
	}
}
