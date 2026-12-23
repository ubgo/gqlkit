package commands

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The eight bugs found while writing the command docs (2026-12-22), each
// rebuilt from nothing: a three-type schema, a generated list and a
// schema-checked fake server, no network.

const widgetsSDL = `
type Query {
  "Widgets"
  widgets: [Widget!]!
  "One widget"
  widget(id: ID!): Widget
}
type Mutation {
  "Delete a widget"
  deleteWidget(id: ID!): Boolean
  "Set the filter"
  setFilter(done: Boolean, mode: String): Boolean
}
"A widget"
type Widget { id: ID! name: String! owner: String }`

// widgetsList generates the widgets list with group-verb names ("widget
// list") and the hook, if any.
func widgetsList(t *testing.T, edit func(m *commandgen.Model) error) *commandspec.List {
	t.Helper()
	cfg := commandgen.Config{Naming: commandgen.Naming{Command: commandgen.GroupVerb()}}
	return decodeList(t, genListWith(t, widgetsSDL, cfg, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		if edit == nil {
			return nil
		}
		return edit(m)
	})))
}

// widgetsGen is widgetsList without the decoding: the hook's error, if any.
func widgetsGen(t *testing.T, edit func(m *commandgen.Model) error) error {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "schema.graphql")
	if err := os.WriteFile(path, []byte(widgetsSDL), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := commandgen.Build(commandgen.Config{Schema: []string{path}, Output: filepath.Join(dir, "cmdlist"), Package: "cmdlist",
		Naming: commandgen.Naming{Command: commandgen.GroupVerb()}}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		return edit(m)
	}))
	return err
}

// customWidget adds a custom command of that name.
func customWidget(name string) func(m *commandgen.Model) error {
	return func(m *commandgen.Model) error {
		m.Add(&commandspec.Command{Name: name, Kind: commandspec.KindCustom, Summary: "custom",
			Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		return nil
	}
}

// answerWith makes s answer every request with data.
func answerWith(s *modelServer, data string) {
	s.fail = func(int, Request, *Response) (*Response, error) { return &Response{Data: []byte(data)}, nil }
}

// 1. Model.Select changes the default table columns: a column for every
// selected scalar field, none for a field no longer fetched. Columns a
// hook set stay.
func TestSelectSetsDefaultColumns(t *testing.T) {
	t.Parallel()
	l := widgetsList(t, func(m *commandgen.Model) error {
		return m.Edit("widgets", func(c *commandspec.Command) error { return m.Select(c, "id owner") })
	})
	s := &modelServer{schema: modelSchema(t, widgetsSDL)}
	answerWith(s, `{"widgets":[{"id":"1","owner":"alice"}]}`)
	r := runModelApp(t, l, s, nil, func(o *Options) { o.Terminal = &Terminal{Out: true} }, "widget", "list")
	if r.code != 0 {
		t.Fatalf("exit %d %s", r.code, r.stderr)
	}
	head := strings.Fields(strings.SplitN(r.stdout, "\n", 2)[0])
	if strings.Join(head, " ") != "ID OWNER" {
		t.Errorf("header %q, want ID OWNER\n%s", head, r.stdout)
	}

	// --select on the line: the table shows the fields it asked for.
	r = runModelApp(t, widgetsList(t, nil), s, nil, func(o *Options) { o.Terminal = &Terminal{Out: true} }, "widget", "list", "--select", "id owner")
	if head := strings.Fields(strings.SplitN(r.stdout, "\n", 2)[0]); r.code != 0 || strings.Join(head, " ") != "ID OWNER" {
		t.Errorf("--select: exit %d header %q\n%s%s", r.code, head, r.stdout, r.stderr)
	}

	// A hook's own columns win over the selection, in either order.
	for _, columnsFirst := range []bool{false, true} {
		l := widgetsList(t, func(m *commandgen.Model) error {
			return m.Edit("widgets", func(c *commandspec.Command) error {
				set := func() { c.Output = &commandspec.CommandOutput{Columns: commandspec.Columns("name")} }
				if columnsFirst {
					set()
				}
				err := m.Select(c, "id name owner")
				if !columnsFirst {
					set()
				}
				return err
			})
		})
		if got := l.Command("widget list").Output.Columns; len(got) != 1 || got[0].Path != ".name" {
			t.Errorf("columnsFirst=%v: columns %+v, want the hook's NAME", columnsFirst, got)
		}
	}

	// "" goes back to the default selection and its columns; an alias
	// names the column it answers under.
	l = widgetsList(t, func(m *commandgen.Model) error {
		return m.Edit("widgets", func(c *commandspec.Command) error {
			return do(m.Select(c, "id"), m.Select(c, ""))
		})
	})
	if got := columnPaths(l.Command("widget list")); got != ".id .name .owner" {
		t.Errorf("after Select \"\": columns %s", got)
	}
	l = widgetsList(t, func(m *commandgen.Model) error {
		return m.Edit("widgets", func(c *commandspec.Command) error { return m.Select(c, "id who: owner") })
	})
	if got := columnPaths(l.Command("widget list")); got != ".id .who" {
		t.Errorf("aliased: columns %s", got)
	}
}

func columnPaths(c *commandspec.Command) string {
	var p []string
	for _, col := range c.Output.Columns {
		p = append(p, col.Path)
	}
	return strings.Join(p, " ")
}

// 2. A hook's own Document without the selection text fails generation
// (else --select would send the hook's selection and exit 0), and a list
// built by hand with one is refused by Mount.
func TestDocumentWithoutSelectionFails(t *testing.T) {
	t.Parallel()
	err := widgetsGen(t, func(m *commandgen.Model) error {
		return m.Edit("widget", func(c *commandspec.Command) error {
			c.Document = "query($id: ID!) { widget(id: $id) { id name } }"
			return nil
		})
	})
	if err == nil || !strings.Contains(err.Error(), "SelectPlaceholder") {
		t.Fatalf("generation: %v, want an error naming SelectPlaceholder", err)
	}
	// Built from the placeholder, it generates and --select works.
	l := widgetsList(t, func(m *commandgen.Model) error {
		return m.Edit("widget", func(c *commandspec.Command) error {
			c.Document = "query WidgetGet($id: ID!) { widget(id: $id) { " + c.SelectPlaceholder + " } }"
			return nil
		})
	})
	s := &modelServer{schema: modelSchema(t, widgetsSDL)}
	r := runModel(t, l, s, "widget", "get", "--id", "1", "--select", "owner")
	if r.code != 0 || len(s.requests) != 1 || !strings.Contains(s.requests[0].Document, "{ owner }") {
		t.Errorf("exit %d %s sent %v", r.code, r.stderr, s.requests)
	}
	// A hand-made list with such a document: Mount refuses it.
	l.Command("widget get").Document = "query($id: ID!) { widget(id: $id) { id name } }"
	if _, err := Mount(appRoot(), l, Options{Send: s.send}); err == nil || !strings.Contains(err.Error(), "SelectPlaceholder") {
		t.Errorf("Mount: %v, want an error naming SelectPlaceholder", err)
	}
}

// 3. Ctx.Query sends nothing under --dry-run: it prints the request, as
// Ctx.Call does, and leaves out untouched. A mutation never runs.
func TestCtxQueryDryRun(t *testing.T) {
	t.Parallel()
	l := widgetsList(t, customWidget("widget purge"))
	s := &modelServer{schema: modelSchema(t, widgetsSDL)}
	out := map[string]any{"before": true}
	r := runModelApp(t, l, s, func(a *App) {
		a.Handle("widget purge", func(c *Ctx) error {
			return c.Query(`mutation { deleteWidget(id: "1") }`, nil, &out)
		})
	}, nil, "widget", "purge", "--dry-run")
	if r.code != 0 {
		t.Fatalf("exit %d %s", r.code, r.stderr)
	}
	if len(s.requests) != 0 {
		t.Errorf("sent %d requests under --dry-run", len(s.requests))
	}
	if !strings.Contains(r.stdout, `"kind":"mutation"`) || !strings.Contains(r.stdout, "deleteWidget") {
		t.Errorf("dry run printed %q, want the request", r.stdout)
	}
	if len(out) != 1 || out["before"] != true {
		t.Errorf("out changed: %v", out)
	}
}

// 4. The no-terminal confirmation message names the flag the app really
// mounted: renamed, moved aside by a clash, or turned off.
func TestConfirmNamesTheYesFlag(t *testing.T) {
	t.Parallel()
	confirm := func(m *commandgen.Model) error {
		return m.Edit("deleteWidget", func(c *commandspec.Command) error { c.Confirm = &commandspec.Confirm{}; return nil })
	}
	cases := []struct {
		name  string
		flags map[string]FlagName
		want  string
	}{
		{"default", nil, "pass --yes to run it"},
		{"renamed", map[string]FlagName{commandspec.FlagYes: {Name: "force"}}, "pass --force to run it"},
		{"off", map[string]FlagName{commandspec.FlagYes: {Off: true}}, "run it on a terminal"},
	}
	for _, tc := range cases {
		l := widgetsList(t, confirm)
		s := &modelServer{schema: modelSchema(t, widgetsSDL)}
		r := runModelApp(t, l, s, nil, func(o *Options) { o.Flags = tc.flags }, "widget", "delete", "--id", "1")
		if r.code != commandspec.ExitConfirmationRequired || !strings.Contains(r.stderr, tc.want) {
			t.Errorf("%s: exit %d %q, want 10 and %q", tc.name, r.code, r.stderr, tc.want)
		}
		if tc.name != "default" && strings.Contains(r.stderr, "--yes") {
			t.Errorf("%s: still names --yes: %q", tc.name, r.stderr)
		}
	}
	// Ctx.Confirm in a custom command, with --yes renamed.
	l := widgetsList(t, customWidget("widget purge"))
	s := &modelServer{schema: modelSchema(t, widgetsSDL)}
	r := runModelApp(t, l, s, func(a *App) {
		a.Handle("widget purge", func(c *Ctx) error { return c.Confirm("Purge?") })
	}, func(o *Options) { o.Flags = map[string]FlagName{commandspec.FlagYes: {Name: "force"}} }, "widget", "purge")
	if r.code != commandspec.ExitConfirmationRequired || !strings.Contains(r.stderr, "pass --force") {
		t.Errorf("Ctx.Confirm: exit %d %q", r.code, r.stderr)
	}
}

// 5. Ctx.Call on a single-object query that answers null returns the same
// exit-5 not_found error as the generated command.
func TestCtxCallNullIsNotFound(t *testing.T) {
	t.Parallel()
	l := widgetsList(t, customWidget("widget peek"))
	s := &modelServer{schema: modelSchema(t, widgetsSDL)}
	answerWith(s, `{"widget":null}`)
	gen := runModel(t, widgetsList(t, nil), s, "widget", "get", "--id", "9")
	var callErr error
	r := runModelApp(t, l, s, func(a *App) {
		a.Handle("widget peek", func(c *Ctx) error {
			res, err := c.Call("widget get", map[string]any{"id": "9"})
			callErr = err
			if err != nil {
				return err
			}
			return c.Print(res)
		})
	}, nil, "widget", "peek")
	if gen.code != commandspec.ExitNotFound {
		t.Fatalf("generated: exit %d", gen.code)
	}
	if r.code != gen.code || r.stdout != "" {
		t.Errorf("Ctx.Call: exit %d out %q, want exit %d and nothing printed", r.code, r.stdout, gen.code)
	}
	var e *Error
	if !errors.As(callErr, &e) || e.Code != commandspec.CodeNotFound {
		t.Errorf("Ctx.Call error %v, want code not_found", callErr)
	}
}

// 6. --jq on a list on a terminal prints the jq results as JSON, as in a
// pipe; it does not push them through the table's columns.
func TestJQOnTerminalList(t *testing.T) {
	t.Parallel()
	l := widgetsList(t, nil)
	s := &modelServer{schema: modelSchema(t, widgetsSDL)}
	answerWith(s, `{"widgets":[{"id":"1","name":"a","owner":"alice"},{"id":"2","name":"b","owner":"bob"}]}`)
	tty := func(o *Options) { o.Terminal = &Terminal{In: true, Out: true, Err: true} }
	r := runModelApp(t, l, s, nil, tty, "widget", "list", "--jq", ".[] | .id")
	if r.code != 0 || r.stdout != "\"1\"\n\"2\"\n" {
		t.Errorf("terminal: exit %d out %q err %q", r.code, r.stdout, r.stderr)
	}
	pipe := runModel(t, l, s, "widget", "list", "--jq", ".[] | .id")
	if pipe.code != 0 || pipe.stdout != r.stdout {
		t.Errorf("pipe: exit %d out %q, want the terminal's %q", pipe.code, pipe.stdout, r.stdout)
	}
	// A table named on the line still uses the command's columns.
	r = runModelApp(t, l, s, nil, tty, "widget", "list", "-o", "table", "--jq", "map(select(.id == \"2\"))")
	if r.code != 0 || !strings.HasPrefix(r.stdout, "ID") || !strings.Contains(r.stdout, "bob") || strings.Contains(r.stdout, "alice") {
		t.Errorf("-o table: exit %d out %q err %q", r.code, r.stdout, r.stderr)
	}
}

// 7 and 8. Invert.Flag and BoolMap.Flag name the flag: --open sends
// done: false, --fast sends mode: "FAST", and the old names are gone.
func TestInvertAndBoolMapFlagNames(t *testing.T) {
	t.Parallel()
	l := widgetsList(t, func(m *commandgen.Model) error {
		return m.Edit("setFilter", func(c *commandspec.Command) error {
			c.Arg("done").Invert = &commandspec.Invert{Flag: "open"}
			c.Arg("mode").Bool = &commandspec.BoolMap{Flag: "fast", True: "FAST", False: "SLOW"}
			return nil
		})
	})
	s := &modelServer{schema: modelSchema(t, widgetsSDL)}
	r := runModel(t, l, s, "filter", "set", "--open", "--fast")
	if r.code != 0 {
		t.Fatalf("--open --fast: exit %d %s", r.code, r.stderr)
	}
	wantSent(t, s.requests, map[string]any{"done": false, "mode": "FAST"})
	for _, old := range []string{"--done", "--mode"} {
		if r := runModel(t, l, s, "filter", "set", old); r.code != commandspec.ExitUsage {
			t.Errorf("%s: exit %d, want 2 (unknown flag)", old, r.code)
		}
	}
	// A hand-made list whose Flag differs from Invert.Flag: Mount refuses it.
	l.Command("filter set").Arg("done").Flag = "done"
	if _, err := Mount(appRoot(), l, Options{Send: s.send}); err == nil || !strings.Contains(err.Error(), "Invert.Flag") {
		t.Errorf("Mount: %v, want an error naming Invert.Flag", err)
	}
}

// 4, the class: every message that names a translation flag names it as
// the app mounted it, not by its default name.
func TestMessagesNameRenamedFlags(t *testing.T) {
	t.Parallel()
	renamed := func(o *Options) {
		o.Flags = map[string]FlagName{commandspec.FlagJQ: {Name: "filter"}, commandspec.FlagSelect: {Name: "fields"}}
	}
	l := widgetsList(t, nil)
	s := &modelServer{schema: modelSchema(t, widgetsSDL)}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"widget", "list", "--filter", ".["}, "--filter: "},
		{[]string{"widget", "get", "--id", "1", "--fields", "{"}, "--fields is not a GraphQL selection"},
	} {
		r := runModelApp(t, l, s, nil, renamed, tc.args...)
		if r.code != commandspec.ExitUsage || !strings.Contains(r.stderr, tc.want) || strings.Contains(r.stderr, "--jq") || strings.Contains(r.stderr, "--select") {
			t.Errorf("%q: exit %d %q, want 2 and %q", tc.args, r.code, r.stderr, tc.want)
		}
	}
	if len(s.requests) != 0 {
		t.Errorf("sent %d requests", len(s.requests))
	}
}
