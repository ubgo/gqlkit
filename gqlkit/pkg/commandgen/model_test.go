package commandgen

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// hookSDL invites every guess a generator could make from names (a
// connection, a delete, a token argument, a value field): none may
// happen without a hook.
const hookSDL = `
type Variable { key: String! value: String note: String updatedAt: String }
type VariableEdge { node: Variable! cursor: String! }
type PageInfo { hasNextPage: Boolean! endCursor: String }
type VariableConnection { edges: [VariableEdge!]! pageInfo: PageInfo! }
input Filter { prefix: String }
type Query {
  variables(workspaceId: ID!, first: Int, after: String, filter: Filter): VariableConnection!
  variable(workspaceId: ID!, key: String!): Variable
}
type Mutation {
  setVariable(workspaceId: ID!, key: String!, value: String, mode: String, token: String): Variable!
  deleteVariable(workspaceId: ID!, key: String!): Boolean!
}
`

// flat squeezes white space, so a snippet matches gofmt's aligned code.
func flat(s string) string { return strings.Join(strings.Fields(s), " ") }

// code generates hookSDL with the hooks and returns commands_gen.go.
func code(t *testing.T, hooks ...func(m *Model) error) string {
	t.Helper()
	opts := []Option{Hook(named)}
	for _, h := range hooks {
		opts = append(opts, Hook(h))
	}
	res, err := gen(t, hookSDL, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return flat(string(res.Files["commands_gen.go"]))
}

// on runs f on the command of a root field.
func on(field string, f func(m *Model, c *commandspec.Command) error) func(m *Model) error {
	return func(m *Model) error { return f(m, m.Field(field)) }
}

// TestNothingFromNames: with no hook, nothing is paged, confirmed, secret
// or filled, whatever the names say.
func TestNothingFromNames(t *testing.T) {
	t.Parallel()
	base := code(t)
	for _, never := range []string{"Paging: &", "Confirm:", "Secret: true", "Source:", "Positional:", "SecretPaths:", "Hidden: true", "NoFlags:"} {
		if strings.Contains(base, never) {
			t.Errorf("generated %q with no hook", never)
		}
	}
}

// TestHookFieldsReachTheCode changes one field per case in a hook and
// checks the change is in the generated code (and was not there before).
func TestHookFieldsReachTheCode(t *testing.T) {
	t.Parallel()
	set := func(field string, f func(c *commandspec.Command)) func(m *Model) error {
		return on(field, func(_ *Model, c *commandspec.Command) error { f(c); return nil })
	}
	for _, tc := range []struct {
		name string
		hook func(m *Model) error
		want []string
	}{
		{"name", set("setVariable", func(c *commandspec.Command) { c.Name = "var set" }), []string{`Name: "var set",`}},
		{"group", func(m *Model) error {
			m.Field("setVariable").Name = "vars set"
			m.Groups = map[string][]string{"vars": {"var", "v"}}
			return nil
		}, []string{`Name: "vars set",`, `Groups: map[string][]string{"vars": []string{"var", "v"}},`}},
		{"aliases", set("setVariable", func(c *commandspec.Command) { c.Aliases = []string{"put"} }), []string{`Aliases: []string{"put"},`}},
		{"summary", set("setVariable", func(c *commandspec.Command) { c.Summary = "Store a value" }), []string{`Summary: "Store a value",`}},
		{"doc", set("setVariable", func(c *commandspec.Command) { c.Doc = "Long text" }), []string{`Doc: "Long text",`}},
		{"examples", set("setVariable", func(c *commandspec.Command) { c.Examples = []string{"acme var set KEY"} }), []string{`Examples: []string{"acme var set KEY"},`}},
		{"hidden", set("setVariable", func(c *commandspec.Command) { c.Hidden = true }), []string{`Hidden: true,`}},
		{"sensitive", set("setVariable", func(c *commandspec.Command) { c.Sensitive = true }), []string{`Sensitive: true,`}},
		{"flag name and short", set("setVariable", func(c *commandspec.Command) { a := c.Arg("key"); a.Flag, a.Short = "name", "k" }), []string{`Flag: "name", Short: "k",`}},
		{"flag doc", set("setVariable", func(c *commandspec.Command) { c.Arg("key").Doc = "The key" }), []string{`Doc: "The key",`}},
		{"flag default", set("setVariable", func(c *commandspec.Command) { a := c.Arg("mode"); a.Default, a.SendDefault = "merge", true }), []string{`Default: "merge", SendDefault: true,`}},
		{"flag number default", set("variables", func(c *commandspec.Command) { a := c.Arg("first"); a.Default = 25 }), []string{`Default: float64(25),`}},
		{"flag required", set("setVariable", func(c *commandspec.Command) { c.Arg("value").Required = true }), []string{`Name: "value", Var: "value", Type: "String", Kind: "string", Required: true,`}},
		{"flag hidden", set("setVariable", func(c *commandspec.Command) { c.Arg("mode").HiddenFlag = true }), []string{`HiddenFlag: true,`}},
		{"flag choices", set("setVariable", func(c *commandspec.Command) { c.Arg("mode").Choices = []string{"merge", "replace"} }), []string{`Choices: []string{"merge", "replace"},`}},
		{"flag file", set("setVariable", func(c *commandspec.Command) { c.Arg("value").File = true }), []string{`File: true,`}},
		{"flag bool map", set("setVariable", func(c *commandspec.Command) {
			a := c.Arg("mode")
			a.Bool, a.Flag = &commandspec.BoolMap{Flag: "replace", True: "replace", False: "merge"}, "replace"
		}), []string{`Bool: &commandspec.BoolMap{Flag: "replace", True: "replace", False: "merge"},`}},
		{"secret", set("setVariable", func(c *commandspec.Command) { c.Arg("token").Secret = true }), []string{`Secret: true,`}},
		{"filled by the app", on("setVariable", func(m *Model, c *commandspec.Command) error { return m.Fill(c, "workspaceId", "workspaceId") }),
			[]string{`Source: &commandspec.ArgSource{Value: "workspaceId"},`, `Values: []string{"workspaceId"},`, `Values: map[string]*commandspec.Value{"workspaceId": &commandspec.Value{Flag: commandspec.Ptr("")}},`}},
		{"positional", on("setVariable", func(m *Model, c *commandspec.Command) error { return m.Positional(c, "key") }), []string{`Positional: 1,`}},
		{"document", set("deleteVariable", func(c *commandspec.Command) {
			c.Document = "mutation($workspaceId: ID!, $key: String!) { deleted: deleteVariable(workspaceId: $workspaceId, key: $key) }"
		}), []string{`Document: "mutation($workspaceId: ID!, $key: String!) { deleted: deleteVariable(workspaceId: $workspaceId, key: $key) }",`}},
		{"selection", on("variable", func(m *Model, c *commandspec.Command) error { return m.Select(c, "key note") }),
			[]string{`SelectPlaceholder: "key note",`, `{ variable(workspaceId: $workspaceId, key: $key) { key note } }`}},
		{"output columns", set("variable", func(c *commandspec.Command) {
			c.Output = &commandspec.CommandOutput{Columns: []commandspec.Column{{Title: "K", Path: ".key"}}}
		}), []string{`Output: &commandspec.CommandOutput{Columns: []commandspec.Column{commandspec.Column{Title: "K", Path: ".key"}}},`}},
		{"output format", set("variable", func(c *commandspec.Command) {
			c.Output = &commandspec.CommandOutput{Default: "yaml", FormatFlag: "format", FormatShort: "f"}
		}), []string{`Output: &commandspec.CommandOutput{Default: "yaml", FormatFlag: "format", FormatShort: "f"},`}},
		{"paging", on("variables", func(m *Model, c *commandspec.Command) error {
			return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingRelay, Max: 50})
		}), []string{`Paging: &commandspec.PagingSpec{Style: "relay", Limit: "first", Cursor: "after", Next: ".pageInfo.endCursor", HasNext: ".pageInfo.hasNextPage", Items: "[.edges[].node]", Max: 50},`}},
		{"confirm", set("deleteVariable", func(c *commandspec.Command) { c.Confirm = &commandspec.Confirm{Message: "Sure?"} }), []string{`Confirm: &commandspec.Confirm{Message: "Sure?"},`}},
		{"masking", func(m *Model) error {
			m.Secrets.Fields = []string{"Variable.value"}
			m.Field("variable").Secrets = commandspec.SecretsShow
			return nil
		}, []string{`SecretPaths: []string{".value"},`, `Secrets: "show",`, `Secrets: commandspec.Secrets{Fields: []string{"Variable.value"}`}},
		{"runner flags", set("variable", func(c *commandspec.Command) { c.NoFlags = []string{commandspec.FlagJQ} }), []string{`NoFlags: []string{"jq"},`}},
		{"add a command", func(m *Model) error {
			m.Add(&commandspec.Command{Name: "whoami", Kind: commandspec.KindCustom, Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}, Summary: "Show the key"})
			return nil
		}, []string{`Name: "whoami", Aliases: []string{}, Kind: "custom", Custom: &commandspec.CustomSpec{Mode: "add"}, Summary: "Show the key",`}},
		{"list-wide settings", func(m *Model) error {
			m.Errors.Exact = map[string]int{"record.not_found": 5}
			m.App.Summary = "Acme's CLI"
			return nil
		}, []string{`Exact: map[string]int{"record.not_found": 5}`, `App: commandspec.App{Name: "a", Summary: "Acme's CLI"},`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := code(t, tc.hook)
			base := code(t)
			for _, w := range tc.want {
				w = flat(w)
				if !strings.Contains(got, w) {
					t.Errorf("generated code lacks %s", w)
				}
				if strings.Contains(base, w) {
					t.Errorf("%s is there with no hook", w)
				}
			}
		})
	}
}

// TestHookRemovesACommand: a removed command is not in the code.
func TestHookRemovesACommand(t *testing.T) {
	t.Parallel()
	got := code(t, func(m *Model) error { m.Remove(m.Field("deleteVariable")); return nil })
	if strings.Contains(got, `Field: "deleteVariable"`) || !strings.Contains(code(t), `Field: "deleteVariable"`) {
		t.Fatal("Remove did not take the command out")
	}
}

// TestHookChecks: what a hook sets is checked after the hooks, naming the
// command.
func TestHookChecks(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		hook func(m *Model) error
		want string
	}{
		{"two flags one name", on("setVariable", func(_ *Model, c *commandspec.Command) error { c.Arg("mode").Flag = "key"; return nil }), ""},
		{"long short", on("setVariable", func(_ *Model, c *commandspec.Command) error { c.Arg("key").Short = "kk"; return nil }), "must be one letter"},
		{"bad document", on("variable", func(_ *Model, c *commandspec.Command) error { c.Document = "query { nope }"; return nil }), "invalid document"},
		{"unknown runner flag", on("variable", func(_ *Model, c *commandspec.Command) error { c.NoFlags = []string{"verbose"}; return nil }), "NoFlags"},
		{"fill a missing argument", on("variable", func(m *Model, c *commandspec.Command) error { return m.Fill(c, "nope", "x") }), `no argument "nope"`},
		{"secret list", on("setVariable", func(_ *Model, c *commandspec.Command) error {
			c.Arg("token").Secret, c.Arg("token").List = true, true
			return nil
		}), "single string"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			res, err := gen(t, hookSDL, Hook(named), Hook(tc.hook))
			if tc.want == "" {
				// A flag clash a hook makes is renamed, with a note.
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(strings.Join(res.Summary.Notes, "\n"), "--key (argument mode) clashes") {
					t.Fatalf("no clash note: %v", res.Summary.Notes)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

// TestFilters: Filter drops operations, FilterArgs optional arguments
// (not sent), FilterFields fields of generated selections.
func TestFilters(t *testing.T) {
	t.Parallel()
	res, err := gen(t, hookSDL, Hook(named),
		Filter(func(op *Operation) bool { return op.Kind == commandspec.KindQuery }),
		FilterArgs(func(op *Operation, a *ast.ArgumentDefinition) bool { return a.Name != "filter" }),
		FilterFields(func(_ *ast.Definition, f *ast.FieldDefinition) bool { return f.Name != "note" }),
	)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range res.Model.Commands {
		names = append(names, c.Name)
	}
	if strings.Join(names, ",") != "variable get,variable list" {
		t.Fatalf("commands = %v", names)
	}
	l := res.Model.Command("variable list")
	if strings.Contains(l.Document, "filter") || l.Arg("filter.prefix") != nil {
		t.Errorf("filtered argument kept: %s", l.Document)
	}
	if g := res.Model.Command("variable get"); strings.Contains(g.Document, "note") {
		t.Errorf("filtered field selected: %s", g.Document)
	}
	// The operation a filter sees has its shape.
	var seen *Operation
	if _, err := gen(t, hookSDL, Hook(named), Filter(func(op *Operation) bool {
		if op.Name == "variables" {
			seen = op
		}
		return true
	})); err != nil {
		t.Fatal(err)
	}
	if seen == nil || seen.Paging != commandspec.PagingRelay || !seen.ListLike || seen.Kind != commandspec.KindQuery {
		t.Fatalf("operation = %+v", seen)
	}
}

// TestTemplates: a define of a built-in block replaces it, and a define
// named like a file adds that file, rendered with the model.
func TestTemplates(t *testing.T) {
	t.Parallel()
	res, err := gen(t, hookSDL, Hook(named), Templates(
		`{{define "header"}}// Code generated by gqlkit commandgen. DO NOT EDIT.

// Package {{.Package}} is acme's command list.
package {{.Package}}

import "github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
{{end}}`,
		`{{define "names_gen.go"}}// Code generated by gqlkit commandgen. DO NOT EDIT.

package {{.Package}}

// Names lists every command.
var Names = []string{ {{range .Commands}}{{printf "%q" .Name}}, {{end}} }
{{end}}`,
		`{{define "commands.md"}}{{range .Commands}}- {{.Name}}: {{.Summary}}
{{end}}{{end}}`,
	))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(res.Files["commands_gen.go"]), "// Package cmdlist is acme's command list.") {
		t.Error("header override not applied")
	}
	if got := string(res.Files["names_gen.go"]); !strings.Contains(got, `var Names = []string{"variable list", "variable get", "variable set", "variable delete"}`) && !strings.Contains(got, `"variable delete", "variable get", "variable list", "variable set"`) {
		t.Errorf("extra Go file:\n%s", got)
	}
	if got := string(res.Files["commands.md"]); !strings.Contains(got, "- variable set: Set a variable") {
		t.Errorf("extra file:\n%s", got)
	}
	for _, tc := range []struct{ name, text, want string }{
		{"no generated line", `{{define "x_gen.go"}}package {{.Package}}{{end}}`, "must start with"},
		{"not Go", `{{define "x_gen.go"}}// Code generated by gqlkit commandgen. DO NOT EDIT.
package {{.Package}} func {{end}}`, "does not parse"},
		{"bad field", `{{define "x.txt"}}{{.Nope}}{{end}}`, "template x.txt"},
		{"bad text", `{{define "x.txt"}}{{end`, "Templates text 1"},
	} {
		if _, err := gen(t, hookSDL, Hook(named), Templates(tc.text)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", tc.name, err, tc.want)
		}
	}
}

// TestFillAll: FillAll fills the argument on every command that has it,
// and leaves the others alone.
func TestFillAll(t *testing.T) {
	var model *Model
	if _, err := gen(t, hookSDL, Hook(named), Hook(func(m *Model) error {
		model = m
		return m.FillAll("workspaceId", "ws")
	})); err != nil {
		t.Fatal(err)
	}
	for _, c := range model.Commands {
		a := c.Arg("workspaceId")
		if a == nil {
			continue
		}
		if a.Source == nil || a.Source.Value != "ws" || a.Flag != "" {
			t.Errorf("%s: workspaceId not filled: %+v", c.Name, a)
		}
	}
	if model.Values["ws"] == nil {
		t.Error("value ws not added to the list")
	}
}

// TestEditNamesAMissingField: a hook that touches a field the schema does
// not have (renamed, filtered out) fails generation with that field's name.
// Changing the nil m.Field gives panicked with no hint.
func TestEditNamesAMissingField(t *testing.T) {
	t.Parallel()
	const sdl = `type T { id: ID! } type Query { thing(id: ID!): T }`
	for _, tc := range []struct {
		name string
		hook func(m *Model) error
		want string
	}{
		{"Edit", func(m *Model) error { return m.Edit("thng", func(*commandspec.Command) error { return nil }) }, `no command for the field "thng"`},
		{"Rename", func(m *Model) error { return m.Rename("thng", "x") }, `no command for the field "thng"`},
		{"Edit's own error", func(m *Model) error {
			return m.Edit("thing", func(c *commandspec.Command) error { return m.Positional(c, "nope") })
		}, `Edit thing: Positional thing get: "nope"`},
		{"Page", func(m *Model) error { return m.Page(m.Field("thng"), commandspec.PagingSpec{}) }, "Page: no such command"},
		{"Positional", func(m *Model) error { return m.Positional(m.Field("thng"), "id") }, "Positional: no such command"},
		{"Fill", func(m *Model) error { return m.Fill(m.Field("thng"), "id", "id") }, "Fill: no such command"},
		{"Select", func(m *Model) error { return m.Select(m.Command("thng"), "id") }, "Select: no such command"},
	} {
		_, err := gen(t, sdl, Hook(named), Hook(tc.hook))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", tc.name, err, tc.want)
		}
	}
}

// TestPageFromZero: an API whose first page is 0 keeps 0 through the
// defaults and the generated code (it became 1, so page 0 was skipped).
func TestPageFromZero(t *testing.T) {
	t.Parallel()
	const sdl = `type T { id: ID! } type P { rows: [T!]! more: Boolean! } type Query { things(page: Int): P! }`
	for name, start := range map[string]*int{"Start: commandspec.Ptr(0)": commandspec.Ptr(0), "Start: commandspec.Ptr(1)": nil} {
		res, err := gen(t, sdl, Hook(named), Hook(func(m *Model) error {
			return m.Page(m.Field("things"), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", HasNext: ".more", Items: ".rows", Start: start})
		}))
		if err != nil {
			t.Fatal(err)
		}
		if code := string(res.Files["commands_gen.go"]); !strings.Contains(code, name) {
			t.Errorf("generated code has no %s:\n%s", name, code)
		}
	}
}

// A query and a mutation of one name are told apart with Model.Query and
// Model.Mutation. Before, Field returned whichever came first, so a hook
// that wanted the mutation looped over m.Commands itself.
func TestModelQueryAndMutationOfOneName(t *testing.T) {
	t.Parallel()
	sdl := `type Query { ping: String } type Mutation { ping(note: String): String }`
	out, err := genWith(t, sdl, Config{}, Hook(func(m *Model) error {
		q, mu := m.Query("ping"), m.Mutation("ping")
		if q == nil || mu == nil || q == mu || q.Kind != commandspec.KindQuery || mu.Kind != commandspec.KindMutation {
			return fmt.Errorf("Query %v, Mutation %v", q, mu)
		}
		mu.Summary = "Ping with a note"
		if m.Query("nope") != nil || m.Mutation("nope") != nil {
			return fmt.Errorf("a field that does not exist gave a command")
		}
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range out.Model.Commands {
		if c.Kind == commandspec.KindMutation && c.Summary != "Ping with a note" {
			t.Errorf("the mutation's summary is %q", c.Summary)
		}
	}
}
