package commands_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/confirm"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/fill"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/paging"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/secret"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/table"
	"github.com/ubgo/gqlkit/gqlkit/pkg/cligen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/templater"
)

const sdl = `
enum Kind { APP GROUP }
input ListQuery { offset: Int limit: Int }
type Page { total: Int! }
type Project { id: ID! name: String! output: String owner: Project }
type ProjectPage { rows: [Project!]! page: Page! }
type Query {
  run(id: ID!): Project
  projects(kind: Kind, output: String, help: Boolean): [Project!]!
  pages(list: ListQuery): ProjectPage!
}
type Mutation { deleteProject(id: ID!, force: Boolean): Project! }
`

// render generates in this module, so that the Go is checked, and writes
// nothing. files are extra files of a temporary folder: "x.graphql" a query.
func render(t *testing.T, opts ...cligen.Option) (cligen.Files, error) {
	t.Helper()
	return renderSDL(t, sdl, opts...)
}

func renderSDL(t *testing.T, sdl string, opts ...cligen.Option) (cligen.Files, error) {
	t.Helper()
	schema := filepath.Join(t.TempDir(), "schema.graphql")
	if err := os.WriteFile(schema, []byte(sdl), 0o600); err != nil {
		t.Fatal(err)
	}
	return cligen.Render(cligen.Config{Schema: []string{schema}, Output: "none/cmdlist"}, opts...)
}

func edit(f func(g *cligen.Graph)) cligen.Option {
	return cligen.Hooks(cligen.Edit(func(g *cligen.Graph) error { f(g); return nil }))
}

func blocks(text string) cligen.Option {
	return cligen.Templates(templater.MustParse(cligen.NewTemplate("own").Parse(text)))
}

// note is an annotation of the project's own.
type note struct{ Text string }

func (note) AnnotationName() string { return "Note" }

// TestOverride: every way to change what is generated.
func TestOverride(t *testing.T) {
	const del, list = "mutation_delete_project_gen.go", "query_projects_gen.go"
	queries := t.TempDir()
	if err := os.WriteFile(filepath.Join(queries, "p.graphql"), []byte("query Mine($kind: Kind, $output: String, $help: Boolean) { mine: projects(kind: $kind, output: $output, help: $help) { ...P } } fragment P on Project { owner { name } }"), 0o600); err != nil {
		t.Fatal(err)
	}
	noHelp := edit(func(g *cligen.Graph) { g.Op("projects").Arg("help").Flag = "with-help" })
	for _, c := range []struct {
		name string
		opts []cligen.Option
		file string
		want string
		gone string
	}{
		{"a block for every command", []cligen.Option{noHelp, blocks(`{{ define "command/print" }}return {{ import "fmt" }}.Errorf("%s", data){{ end }}`)}, del, `return fmt.Errorf("%s", data)`, "app.Print"},
		{"a block for one operation", []cligen.Option{noHelp, blocks(`{{ define "command/before/deleteProject" }}println("mine"){{ end }}`)}, del, `println("mine")`, ""},
		{"a block for one argument", []cligen.Option{noHelp, blocks(`{{ define "arg/flag/deleteProject.id" }}
			argID := flags.StringP("id", "i", "me", "mine"){{ end }}`), edit(func(g *cligen.Graph) {
			g.Op("deleteProject").Query = `mutation($id: ID! = "me", $force: Boolean) { deleteProject(id: $id, force: $force) { id } }`
			g.Op("deleteProject").Arg("id").Required = false
		})}, del, `flags.StringP("id", "i", "me", "mine")`, "MarkFlagRequired"},
		{"a whole command", []cligen.Option{noHelp, blocks(`{{ define "command/deleteProject" }}func (c *cli) {{ camel .GoName }}() *{{ import "github.com/spf13/cobra" }}.Command { return nil }{{ end }}`)}, del, "return nil", "RunE"},
		{"the query, by template", []cligen.Option{noHelp, blocks(`{{ define "query/deleteProject" }}mutation($id: ID!, $force: Boolean) { gone: deleteProject(id: $id, force: $force) { owner { id } } }{{ end }}`)}, del, `Answer: "gone"`, ""},
		{"the query, by file", []cligen.Option{noHelp, cligen.QueryFiles(filepath.Join(queries, "*.graphql"))}, list, `Answer: "mine"`, "query Projects"},
		{"the fields, by hook", []cligen.Option{noHelp, edit(func(g *cligen.Graph) { g.Op("deleteProject").Select("owner { id }") })}, del, "owner { id }", "name"},
		{"an annotation of its own", []cligen.Option{noHelp, edit(func(g *cligen.Graph) { g.Op("deleteProject").Annotate(note{"hello"}) }),
			blocks(`{{ define "command/before+Note" }}println({{ go .Annotations.Note.Text }}){{ end }}`)}, del, `println("hello")`, ""},
		{"a file of its own", []cligen.Option{noHelp, blocks(`{{ define "file/extra" }}const Count = {{ len .Operations }}{{ end }}`)}, "extra_gen.go", "const Count = 4", ""},
		{"an argument without a flag", []cligen.Option{noHelp, edit(func(g *cligen.Graph) { op := g.Op("deleteProject"); op.Args = op.Args[:1] })}, del, `"id"`, `"force"`},
		{"a hook that changes the files", []cligen.Option{noHelp, cligen.Hooks(func(next cligen.Generator) cligen.Generator {
			return cligen.GenerateFunc(func(g *cligen.Graph) (cligen.Files, error) {
				files, err := next.Generate(g)
				files["late_gen.go"] = []byte("// Code generated by gqlkit. DO NOT EDIT.\n\npackage " + g.Package + "\n\nconst Late = true\n")
				return files, err
			})
		})}, "late_gen.go", "Late", ""},
		{"two extensions on one command", []cligen.Option{noHelp, cligen.Extensions(paging.Extension(), table.Extension()),
			edit(func(g *cligen.Graph) { g.Op("pages").Annotate(paging.All(10), table.Rows("rows", "id")) })}, "query_pages_gen.go", "tablerun.Print(c.app, *output, data, \"rows\"", "app.Send"},
	} {
		t.Run(c.name, func(t *testing.T) {
			files, err := render(t, c.opts...)
			if err != nil {
				t.Fatal(err)
			}
			if got := string(files[c.file]); !strings.Contains(got, c.want) || c.gone != "" && strings.Contains(got, c.gone) {
				t.Errorf("%s:\n%s", c.file, got)
			}
		})
	}
}

// TestRefused: what would go wrong later, or be ignored in silence, ends the
// generation.
func TestRefused(t *testing.T) {
	noHelp := func(g *cligen.Graph) { g.Op("projects").Arg("help").Flag = "with-help" }
	on := func(ext cligen.Extension, f func(g *cligen.Graph)) []cligen.Option {
		return []cligen.Option{edit(noHelp), edit(f), cligen.Extensions(ext)}
	}
	for _, c := range []struct {
		name string
		opts []cligen.Option
		want string
	}{
		{"a flag called help", nil, "two flags --help"},
		{"a flag of an argument and of an extension", on(table.Extension(), func(g *cligen.Graph) { g.Op("projects").Annotate(table.Columns("id")) }), "two flags --output"},
		{"an operation that is not there", []cligen.Option{edit(func(g *cligen.Graph) { g.Op("deleteProjekt") })}, `no operation "deleteProjekt"`},
		{"an argument that is not there", []cligen.Option{edit(func(g *cligen.Graph) { g.Op("deleteProject").Arg("ID") })}, `no argument "ID"`},
		{"one name for two commands", []cligen.Option{edit(func(g *cligen.Graph) { g.Op("run").Command = "projects list" })}, "both the command"},
		{"a command that is a group", []cligen.Option{edit(func(g *cligen.Graph) { g.Op("run").Command = "projects" })}, "and the group of"},
		{"a query without the argument's variable", []cligen.Option{edit(func(g *cligen.Graph) {
			g.Op("deleteProject").Query = `mutation($id: ID!) { deleteProject(id: $id) { id } }`
		})}, "--force would do nothing"},
		{"a query of another field", []cligen.Option{edit(func(g *cligen.Graph) { g.Op("run").Query = `{ projects { id } }` })}, "the one root field run"},
		{"a field the schema has not", []cligen.Option{edit(func(g *cligen.Graph) { g.Op("run").Select("nome") })}, "nome"},
		{"a required argument taken out", []cligen.Option{edit(func(g *cligen.Graph) { g.Op("run").Args = nil })}, "needs $id"},
		{"an extension that was not added", []cligen.Option{edit(noHelp), edit(func(g *cligen.Graph) { g.Op("run").Annotate(confirm.Ask("Run?")) })}, "add its extension"},
		{"a block for nothing", []cligen.Option{edit(noHelp), blocks(`{{ define "command/run/deleteProjekt" }}{{ end }}`)}, `"deleteProjekt", which the graph does not have`},
		{"Go that does not compile", []cligen.Option{edit(noHelp), blocks(`{{ define "command/print/run" }}return data{{ end }}`)}, "does not compile"},
		{"no Go", []cligen.Option{edit(noHelp), blocks(`{{ define "command/print/run" }}return ){{ end }}`)}, "renders no valid Go"},
		{"two extensions for one argument", []cligen.Option{edit(noHelp), edit(func(g *cligen.Graph) {
			g.Op("run").Arg("id").Annotate(fill.With("ID"), secret.Stdin())
		}), cligen.Extensions(fill.Extension(), secret.Extension())}, "define \"arg/flag/run.id\""},
		{"an extension added twice", []cligen.Option{cligen.Extensions(table.Extension(), table.Extension())}, "two extensions define"},
		{"confirm: a name that is no argument", on(confirm.Extension(), func(g *cligen.Graph) { g.Op("run").Annotate(confirm.Ask("Run {name}?")) }), "{name}"},
		{"confirm: a condition that is no Go", on(confirm.Extension(), func(g *cligen.Graph) { g.Op("run").Annotate(confirm.Ask("Run?").If("argForce")) }), "undefined: argForce"},
		{"table: a column not asked for", on(table.Extension(), func(g *cligen.Graph) { g.Op("run").Annotate(table.Columns("owner.id")) }), `does not ask for "owner"`},
		{"table: no columns", on(table.Extension(), func(g *cligen.Graph) { g.Op("run").Annotate(table.Columns()) }), "no columns"},
		{"secret: a field not asked for", on(secret.Extension(), func(g *cligen.Graph) { g.Op("run").Annotate(secret.Fields("nam")) }), `"nam"`},
		{"secret: a flag that is no text", on(secret.Extension(), func(g *cligen.Graph) { g.Op("projects").Arg("kind").Annotate(secret.Stdin()) }), "only a text"},
		{"paging: not paged", on(paging.Extension(), func(g *cligen.Graph) { g.Op("projects").Annotate(paging.All(10)) }), "no input argument"},
		{"paging: the rows not asked for", on(paging.Extension(), func(g *cligen.Graph) { g.Op("pages").Select("page { total }").Annotate(paging.All(10)) }), "no list called rows"},
		{"fill: no such argument", []cligen.Option{cligen.Extensions(fill.Extension(fill.Every("workspaceId", "W")))}, `no operation has an argument "workspaceId"`},
		{"fill: one function for two types", on(fill.Extension(), func(g *cligen.Graph) {
			g.Op("run").Arg("id").Annotate(fill.With("X"))
			g.Op("deleteProject").Arg("force").Annotate(fill.With("X"))
		}), "use two methods"},
	} {
		t.Run(c.name, func(t *testing.T) {
			files, err := render(t, c.opts...)
			if err == nil || !strings.Contains(err.Error(), c.want) || files != nil {
				t.Errorf("%v", err)
			}
		})
	}
}

// TestProgramLinksNoGenerator: a generated program carries none of what only
// the generator needs.
func TestProgramLinksNoGenerator(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "./contrib/confirm/example", "./contrib/fill/example", "./contrib/paging/example", "./contrib/secret/example", "./contrib/table/example").CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, out)
	}
	for _, not := range []string{"cligen", "templater", "gqlparser"} {
		if strings.Contains(string(out), not) {
			t.Errorf("a generated program links %s", not)
		}
	}
}
