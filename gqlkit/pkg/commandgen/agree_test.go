package commandgen

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const agreeSDL = `
enum Dir { ASC DESC }
type Query { jobs(filter: Filter, dir: Dir): Jobs! must(filter: Filter!): Jobs! }
type Jobs { rows: [String!]! }
input Filter { text: String page: PageIn }
input PageIn { size: Int offset: Int }
`

// P21: two hooks that give one setting two values fail, whatever the setting.
func TestTwoHooksAgree(t *testing.T) {
	t.Parallel()
	jobs := func(f func(m *Model, c *commandspec.Command) error) func(*Model) error {
		return func(m *Model) error { return f(m, m.Field("jobs")) }
	}
	set := func(value any) func(*Model) error {
		return jobs(func(m *Model, c *commandspec.Command) error { return m.Set(c, "dir", value) })
	}
	rename := func(name string) func(*Model) error {
		return func(m *Model) error { return m.Rename("jobs", name) }
	}
	flag := func(name string) func(*Model) error {
		return arg("jobs", "dir", func(a *commandspec.Arg) { a.Flag = name })
	}
	change := func(f func(c *commandspec.Command)) func(*Model) error {
		return jobs(func(_ *Model, c *commandspec.Command) error { f(c); return nil })
	}
	confirm := func(q commandspec.Confirm) func(*Model) error {
		return change(func(c *commandspec.Command) { c.Confirm = &q })
	}
	columns := func(to ...string) func(*Model) error {
		return change(func(c *commandspec.Command) {
			if c.Output == nil {
				c.Output = &commandspec.CommandOutput{}
			}
			for _, name := range to {
				c.Output.Columns = append(c.Output.Columns, commandspec.Column{Title: name, Path: name})
			}
		})
	}
	page := func(max int) func(*Model) error {
		return func(m *Model) error {
			return m.Page(m.Field("must"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "filter.page.size", Offset: "filter.page.offset", Items: "rows", Max: max})
		}
	}
	copied := func(m *Model) error {
		_, err := m.Copy(m.Field("jobs"), "jobs again")
		return err
	}
	again := func(name string) func(*Model) error {
		return func(m *Model) error {
			m.Commands[len(m.Commands)-1].Name = name
			return nil
		}
	}
	list := func(f func(m *Model)) func(*Model) error { return func(m *Model) error { f(m); return nil } }
	for name, tc := range map[string]struct {
		one, two func(*Model) error
		fails    string // "" where they agree
	}{
		"Set":                {set("ASC"), set("DESC"), "argument dir is set already"},
		"Set, the same":      {set("ASC"), set("ASC"), ""},
		"Rename":             {rename("job a"), rename("job b"), "renamed twice"},
		"Rename, the same":   {rename("job a"), rename("job a"), ""},
		"Rename and Name":    {rename("job a"), change(func(c *commandspec.Command) { c.Name = "job b" }), "command job b: Name: hook 2 ("},
		"Select":             {func(m *Model) error { return m.Select(m.Field("jobs"), "rows") }, func(m *Model) error { return m.Select(m.Field("jobs"), "rows more: rows") }, "another selection"},
		"Page":               {page(5), page(6), "paged already"},
		"Page, the same":     {page(5), page(5), ""},
		"Flag":               {flag("a"), flag("b"), "command jobs: argument dir: Flag: hook 2 ("},
		"Flag and a fill":    {func(m *Model) error { return m.Fill(m.Field("jobs"), "dir", "Dir") }, flag("dir"), ""},
		"a flag taken away":  {flag("a"), flag(""), "Flag: hook 2 ("},
		"Secret":             {arg("jobs", "filter.text", func(a *commandspec.Arg) { a.Secret = true }), arg("jobs", "filter.text", func(a *commandspec.Arg) { a.Secret = false }), "Secret: hook 2 ("},
		"Default":            {arg("jobs", "dir", func(a *commandspec.Arg) { a.Default = "ASC" }), arg("jobs", "dir", func(a *commandspec.Arg) { a.Default = "DESC" }), "Default: hook 2 ("},
		"Choices":            {arg("jobs", "dir", func(a *commandspec.Arg) { a.Choices = []string{"ASC"} }), arg("jobs", "dir", func(a *commandspec.Arg) { a.Choices = []string{"ASC", "DESC"} }), "Choices: hook 2 ("},
		"Doc":                {arg("jobs", "dir", func(a *commandspec.Arg) { a.Doc = "one" }), arg("jobs", "dir", func(a *commandspec.Arg) { a.Doc = "two" }), "Doc: hook 2 ("},
		"Confirm, replaced":  {confirm(commandspec.Confirm{Message: "Go?"}), confirm(commandspec.Confirm{If: "Asks"}), "Confirm.Message: hook 2 ("},
		"Confirm, taken off": {confirm(commandspec.Confirm{}), change(func(c *commandspec.Command) { c.Confirm = nil }), "Confirm: hook 2 ("},
		"Confirm, more":      {confirm(commandspec.Confirm{Message: "Go?"}), change(func(c *commandspec.Command) { c.Confirm.If = "Asks" }), ""},
		"columns, more":      {columns("a"), columns("b"), ""},
		"columns, others":    {columns("a"), change(func(c *commandspec.Command) { c.Output.Columns = []commandspec.Column{{Title: "b"}} }), "Output.Columns: hook 2 ("},
		"the list":           {list(func(m *Model) { m.App.Name = "acme" }), list(func(m *Model) { m.App.Name = "other" }), "m.App.Name: hook 2 ("},
		"a map":              {list(func(m *Model) { m.GroupSummaries = map[string]string{"a": "one"} }), list(func(m *Model) { m.GroupSummaries["a"] = "two" }), "m.GroupSummaries.a: hook 2 ("},
		"a map, more":        {list(func(m *Model) { m.GroupSummaries = map[string]string{"a": "one"} }), list(func(m *Model) { m.GroupSummaries["b"] = "two" }), ""},
		"the package":        {list(func(m *Model) { m.Package = "one" }), list(func(m *Model) { m.Package = "two" }), "m.Package: hook 2 ("},
		"a copy":             {copied, again("jobs third"), "command jobs third: Name: hook 2 ("},
	} {
		// The first hook says nothing: the numbers count all of them.
		_, err := front(t, agreeSDL, Config{InputObjects: InputObjects{Flatten: commandspec.Ptr(2)}}, Hook(func(*Model) error { return nil }), Hook(tc.one), Hook(tc.two))
		if tc.fails == "" {
			if err != nil && strings.Contains(err.Error(), "hook 2") {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), tc.fails) || strings.Contains(tc.fails, "hook 2") && !strings.Contains(err.Error(), "and hook 3 (") {
			t.Errorf("%s: %v does not say %q", name, err, tc.fails)
		}
	}
	// In one hook the last assignment counts, as in any Go; a helper called
	// twice still has to agree.
	if _, err := front(t, agreeSDL, Config{}, Hook(both(flag("a"), flag("b")))); err != nil {
		t.Errorf("two assignments in one hook: %v", err)
	}
	if _, err := front(t, agreeSDL, Config{}, Hook(both(set("ASC"), set("DESC")))); err == nil {
		t.Error("two values of Set in one hook pass")
	}
}
