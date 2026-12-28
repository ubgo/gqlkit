package commands_test

import (
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/confirm"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/describe"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/dryrun"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/fill"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/paging"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/secret"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/table"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/textfile"
	"github.com/ubgo/gqlkit/gqlkit/pkg/cligen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/templater"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

// What is generated: the defaults, the contribs, and the ways to change them.
// What a hook or a block of a project's does is the project's to test.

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

const portSDL = `
input List { offset: Int limit: Int }
type Total { total: Int! }
type Boat { id: ID! key: String }
type Boats { rows: [Boat!]! page: Total! }
type Query { boat(id: ID!, ids: [Int!]): Boat fleet(list: List): Boats! ping(port: String): String! }
type Mutation { sink(id: ID!, port: String, key: String): Boat! }`

var allExtensions = cligen.Extensions(confirm.Extension(), secret.Extension(), table.Extension(), fill.Extension(), paging.Extension(), dryrun.Extension(), textfile.Extension(), describe.Extension())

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

// folder is a new folder inside this module, with the schema in it.
func folder(t *testing.T, files map[string]string) cligen.Config {
	t.Helper()
	dir, err := os.MkdirTemp(".", "owntest")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	files["s.graphql"] = portSDL
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return cligen.Config{Schema: []string{filepath.Join(dir, "s.graphql")}, Output: dir, Package: "port"}
}

// inOrder reports whether the texts stand in src one after another.
func inOrder(src string, texts ...string) bool {
	for _, text := range texts {
		_, after, found := strings.Cut(src, text)
		if !found {
			return false
		}
		src = after
	}
	return true
}

// note is an annotation of the project's own.
type note struct{ Text string }

func (note) AnnotationName() string { return "Note" }

// TestChange: every way to change what is generated.
func TestChange(t *testing.T) {
	const del, list = "mutation_delete_project_gen.go", "query_projects_gen.go"
	noHelp := edit(func(g *cligen.Graph) { g.Op("projects").Arg("help").Flag = "with-help" })
	for _, c := range []struct {
		name string
		opts []cligen.Option
		file string
		want []string // in this order
		gone string
	}{
		{"a block for every command", []cligen.Option{blocks(`{{ define "command/print" }}return {{ import "fmt" }}.Errorf("%s", body){{ end }}`)}, del, []string{`return fmt.Errorf("%s", body)`}, "app.Print"},
		{"a block for one operation", []cligen.Option{blocks(`{{ define "command/print/deleteProject" }}println("mine", body)
			return nil{{ end }}`)}, del, []string{`println("mine", body)`}, "app.Print"},
		{"and not for the others", []cligen.Option{blocks(`{{ define "command/print/deleteProject" }}return json(body){{ end }}{{ define "file/json" }}func json(any) error { return nil }{{ end }}`)}, list, []string{"app.Print"}, ""},
		{"a block for one argument", []cligen.Option{blocks(`{{ define "arg/flag/deleteProject.id" }}
			argID := flags.StringP("id", "i", "me", "mine"){{ end }}`)}, del, []string{`flags.StringP("id", "i", "me", "mine")`}, "MarkFlagRequired"},
		{"a block by annotation", []cligen.Option{edit(func(g *cligen.Graph) { g.Op("deleteProject").Annotate(note{"hello"}) }),
			blocks(`{{ define "command/print/Note" }}_ = body
			return {{ import "errors" }}.New({{ go .Annotations.Note.Text }}){{ end }}`)}, del, []string{`errors.New("hello")`}, "app.Print"},
		{"a whole command", []cligen.Option{blocks(`{{ define "command/deleteProject" }}func (c *cli) {{ camel .GoName }}() *{{ import "github.com/spf13/cobra" }}.Command { return nil }{{ end }}`)}, del, []string{"return nil"}, "RunE"},
		{"the query, by template", []cligen.Option{blocks(`{{ define "query/deleteProject" }}mutation($id: ID!) { deleteProject(id: $id) { owner { id } } }{{ end }}`)}, del, []string{"owner { id }"}, "query DeleteProject"},
		{"the fields, by hook", []cligen.Option{edit(func(g *cligen.Graph) { g.Op("deleteProject").Select("owner { id }") })}, del, []string{"owner { id }"}, "name"},
		{"the additional points, in order", []cligen.Option{edit(func(g *cligen.Graph) { g.Op("deleteProject").Annotate(confirm.Ask("Sure?")) }), allExtensions,
			blocks(`{{ define "command/flags/additional/x" }}println("flags") // a comment{{ end }}{{ define "command/start/additional/x" }}println("start"){{ end }}
				{{ define "command/before/additional/x" }}println("before") // a comment{{ end }}{{ define "command/after/additional/x" }}println("after"){{ end }}`)},
			del, []string{`println("flags")`, `println("start")`, `Variables["id"]`, "dryrunrun.Print", "confirmrun.Ask", `println("before")`, "app.Send", `println("after")`, "app.Print"}, ""},
		{"a file of its own", []cligen.Option{blocks(`{{ define "file/extra" }}const Count = {{ len .Operations }}{{ end }}`)}, "extra_gen.go", []string{"const Count = 4"}, "import"},
		{"of two blocks the later", []cligen.Option{edit(func(g *cligen.Graph) { g.Op("deleteProject").Annotate(table.Columns("id")) }), allExtensions, blocks(`{{ define "command/print/Table" }}_, _ = output, body
			return nil{{ end }}`)}, del, []string{"_, _ = output, body"}, "tablerun.Print"},
		{"an operation called as a block", nil, "query_run_gen.go", []string{`Variables["id"]`, "app.Send"}, ""},
		{"an argument without a flag", []cligen.Option{edit(func(g *cligen.Graph) { op := g.Op("deleteProject"); op.Args = op.Args[:1] })}, del, []string{`"id"`}, `"force"`},
		{"an annotation again", []cligen.Option{edit(func(g *cligen.Graph) { g.Op("deleteProject").Annotate(confirm.Ask("One?"), confirm.Ask("Two?")) }), allExtensions}, del, []string{`"Two?"`}, "One?"},
		{"a hook that changes the files", []cligen.Option{cligen.Hooks(func(next cligen.Generator) cligen.Generator {
			return cligen.GenerateFunc(func(g *cligen.Graph) (cligen.Files, error) {
				files, err := next.Generate(g)
				if err == nil {
					files["late_gen.go"] = []byte("package " + g.Package + "\n\nconst Late = true\n")
				}
				return files, err
			})
		})}, "late_gen.go", []string{"Late"}, ""},
		{"two extensions on one command", []cligen.Option{edit(func(g *cligen.Graph) { g.Op("pages").Annotate(paging.All(10), table.Rows("rows", "id")) }), allExtensions}, "query_pages_gen.go", []string{"pagingrun.First", "pagingrun.Send", `tablerun.Print(c.app, *output, body, "pages", "rows"`}, ""},
		{"fill: With wins over Every", []cligen.Option{edit(func(g *cligen.Graph) { g.Op("run").Arg("id").Annotate(fill.With("Mine")) }), cligen.Extensions(fill.Extension(fill.Every("id", "ID")))}, "query_run_gen.go", []string{"c.fill.Mine(cmd)"}, ""},
		{"fill: Every takes the rest", []cligen.Option{edit(func(g *cligen.Graph) { g.Op("run").Arg("id").Annotate(fill.With("Mine")) }), cligen.Extensions(fill.Extension(fill.Every("id", "ID")))}, del, []string{"c.fill.ID(cmd)"}, ""},
		{"gqlkit's names", []cligen.Option{blocks(`{{ define "file/extra" }}const {{ pascalCase "hivePage" }}, {{ camelCase "HivePage" }} = 1, 2{{ end }}`)}, "extra_gen.go", []string{"HivePage, hivePage"}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			files, err := renderSDL(t, sdl, append([]cligen.Option{noHelp}, c.opts...)...)
			if err != nil {
				t.Fatal(err)
			}
			if got := string(files[c.file]); !inOrder(got, c.want...) || c.gone != "" && strings.Contains(got, c.gone) {
				t.Errorf("%s:\n%s", c.file, got)
			}
		})
	}
}

// TestSchemas: names that need care in Go and on the command line.
func TestSchemas(t *testing.T) {
	for _, c := range []struct {
		name, sdl, file string
		want            []string
	}{
		{"a name that starts with _", `type Query { _under(_id: ID!): Int }`, "query__under_gen.go", []string{`flags, "id"`, `Variables["_id"]`}},
		{"a filled list", `type Query { l(ids: [ID!], n: Int): Int }`, "query_l_gen.go", []string{`c.fill.IDs(cmd)`, `fillrun.Check("ids", value)`}},
		{"a filled object", `input In { a: Int } type Query { l(ids: In): Int }`, "query_l_gen.go", []string{`c.fill.IDs(cmd)`, `fillrun.Check("ids", value)`}},
		{"two arguments of one Go name", `type Query { f(fooBar: Int, foo_Bar: Int): Int }`, "query_f_gen.go", []string{`Variables["fooBar"]`, `Variables["foo_Bar"]`}},
	} {
		files, err := renderSDL(t, c.sdl, edit(func(g *cligen.Graph) {
			if g.Operations[0].Name == "f" {
				g.Op("f").Arg("foo_Bar").Flag = "other"
			}
			if g.Operations[0].Name == "l" {
				g.Op("l").Arg("ids").Annotate(fill.With("IDs"))
			}
		}), cligen.Extensions(fill.Extension()))
		if err != nil || !inOrder(string(files[c.file]), c.want...) {
			t.Errorf("%s: %v\n%s", c.name, err, files[c.file])
		}
	}
}

// TestNamedAsAnnotation: an operation may have the name of an annotation. It
// then has what every command has, the project's own block for all too.
func TestNamedAsAnnotation(t *testing.T) {
	const names = `type Row { id: ID! } type Query { Table(id: ID!): Row Paged: Row Confirm: Row Fill: Row Secret: Row SecretStdin: Row }`
	for _, own := range []bool{false, true} {
		opts, want := []cligen.Option{allExtensions}, "c.app.PrintBody(body)"
		if own {
			opts, want = append(opts, blocks(`{{ define "command/print" }}return mine(body){{ end }}{{ define "file/mine" }}func mine([]byte) error { return nil }{{ end }}`)), "mine(body)"
		}
		files, err := renderSDL(t, names, opts...)
		if err != nil || !inOrder(string(files["query_table_gen.go"]), "c.app.Send", want) || !inOrder(string(files["query_paged_gen.go"]), "c.app.Send", want) {
			t.Errorf("%v\n%s\n%s", err, files["query_table_gen.go"], files["query_paged_gen.go"])
		}
	}
}

// TestNotWritten: when one file cannot be written the folder stays as it was,
// and a read-only file of an earlier run is replaced as the others.
func TestNotWritten(t *testing.T) {
	cfg := folder(t, map[string]string{})
	generate := func(sdl string, opts ...cligen.Option) error {
		if err := os.WriteFile(cfg.Schema[0], []byte(sdl), 0o600); err != nil {
			t.Fatal(err)
		}
		return cligen.Generate(cfg, opts...)
	}
	state := func() (all string) {
		entries, _ := os.ReadDir(cfg.Output)
		for _, e := range entries {
			if e.Name() != filepath.Base(cfg.Schema[0]) {
				b, _ := os.ReadFile(filepath.Join(cfg.Output, e.Name()))
				all += e.Name() + "\n" + string(b)
			}
		}
		return all
	}
	const old, changed = `type Query { a: Int b: Int }`, `type Query { a(new: Int): Int c: Int }`
	if err := generate(old); err != nil {
		t.Fatal(err)
	}
	before := state()
	noPlace := cligen.Hooks(func(next cligen.Generator) cligen.Generator {
		return cligen.GenerateFunc(func(g *cligen.Graph) (cligen.Files, error) {
			files, err := next.Generate(g)
			files["z/late_gen.go"] = []byte("package port\n") // there is no folder z
			return files, err
		})
	})
	if err := generate(changed, noPlace); err == nil || !strings.Contains(err.Error(), "late_gen.go") || state() != before {
		t.Errorf("%v\n%s", err, state())
	}
	if err := os.Chmod(filepath.Join(cfg.Output, "root_gen.go"), 0o400); err != nil {
		t.Fatal(err)
	}
	if err := generate(changed); err != nil || strings.Contains(state(), "query_b") || !strings.Contains(state(), "query_c") {
		t.Errorf("%v\n%s", err, state())
	}
}

// TestRefused: a schema whose default names clash, a name that a hook asks for
// and the schema does not have, and Go that does not compile.
func TestRefused(t *testing.T) {
	noHelp := edit(func(g *cligen.Graph) { g.Op("projects").Arg("help").Flag = "with-help" })
	for _, c := range []struct {
		name, sdl string
		opts      []cligen.Option
		want      string
	}{
		{"a flag called help", sdl, nil, "--help"},
		{"two flags of one name", `type Query { f(fooBar: Int, foo_bar: Int): Int }`, nil, "--foo-bar"},
		{"one name for two commands", `type Query { ping: Int } type Mutation { ping: Int }`, nil, "both the command"},
		{"a command that is a group", `type Query { sync: [Int!] } type Mutation { sync: Int }`, nil, "and the group of"},
		{"two operations of one Go name", `type Query { fooBar: Int foo_bar(x: Int): Int }`, nil, "take one out"},
		{"cobra's own command", `type Query { help: Int }`, nil, "cobra's own"},
		{"an operation that is not there", sdl, []cligen.Option{edit(func(g *cligen.Graph) { g.Op("deleteProjekt") })}, `no operation "deleteProjekt"`},
		{"an argument that is not there", sdl, []cligen.Option{edit(func(g *cligen.Graph) { g.Op("deleteProject").Arg("ID") })}, `no argument "ID"`},
		{"a query and a mutation", `type Query { ping: Int } type Mutation { ping: Int }`, []cligen.Option{edit(func(g *cligen.Graph) { g.Op("ping") })}, "a query and a mutation"},
		{"Go that does not compile", sdl, []cligen.Option{noHelp, blocks(`{{ define "command/print/run" }}return body{{ end }}`)}, "does not compile"},
		{"no Go", sdl, []cligen.Option{noHelp, blocks(`{{ define "command/print/run" }}this is no Go{{ end }}`)}, "this is no Go"},
		{"a schema without operations", `type Foo { a: Int }`, nil, "no query and no mutation"},
		{"every operation taken out", sdl, []cligen.Option{edit(func(g *cligen.Graph) { g.Operations = nil })}, "no query and no mutation"},
		{"confirm: a name that is no argument", sdl, []cligen.Option{noHelp, edit(func(g *cligen.Graph) { g.Op("run").Annotate(confirm.Ask("Run {idd}?")) }), allExtensions}, `{idd}`},
		{"confirm on an argument", sdl, []cligen.Option{noHelp, edit(func(g *cligen.Graph) { g.Op("run").Arg("id").Annotate(confirm.Ask("Run?")) }), allExtensions}, "annotate the operation"},
		{"secret on an operation", sdl, []cligen.Option{noHelp, edit(func(g *cligen.Graph) { g.Op("run").Annotate(secret.Stdin()) }), allExtensions}, "annotate the argument"},
		{"textfile on an operation", sdl, []cligen.Option{noHelp, edit(func(g *cligen.Graph) { g.Op("run").Annotate(textfile.File()) }), allExtensions}, "annotate the text argument"},
		{"textfile on a number", portSDL, []cligen.Option{edit(func(g *cligen.Graph) { g.Op("boat").Arg("ids").Annotate(textfile.File()) }), allExtensions}, "annotate a text argument"},
		{"textfile on JSON", sdl, []cligen.Option{noHelp, edit(func(g *cligen.Graph) { g.Op("pages").Arg("list").Annotate(textfile.File()) }), allExtensions}, "annotate a text argument"},
		{"textfile on a secret", portSDL, []cligen.Option{edit(func(g *cligen.Graph) { g.Op("sink").Arg("key").Annotate(textfile.File(), secret.Stdin()) }), allExtensions}, "keep one"},
		{"textfile on a filled argument", portSDL, []cligen.Option{edit(func(g *cligen.Graph) { g.Op("sink").Arg("key").Annotate(textfile.File(), fill.With("Key")) }), allExtensions}, "keep one"},
		{"fill on an operation", sdl, []cligen.Option{noHelp, edit(func(g *cligen.Graph) { g.Op("run").Annotate(fill.With("ID")) }), allExtensions}, "annotate the argument"},
		{"table on an argument", sdl, []cligen.Option{noHelp, edit(func(g *cligen.Graph) { g.Op("run").Arg("id").Annotate(table.Columns("id")) }), allExtensions}, "annotate the operation"},
		{"paging on an argument", sdl, []cligen.Option{noHelp, edit(func(g *cligen.Graph) { g.Op("pages").Arg("list").Annotate(paging.All(1)) }), allExtensions}, "annotate the operation"},
		{"confirm: a condition that is no Go", sdl, []cligen.Option{noHelp, edit(func(g *cligen.Graph) { g.Op("run").Annotate(confirm.Ask("Run?").If("argForce")) }), allExtensions}, "undefined: argForce"},
		{"paging: an answer that is no page", pagesSDL, []cligen.Option{paged("one", 1), allExtensions}, "rows"},
		{"paging: a list", pagesSDL, []cligen.Option{paged("list", 1), allExtensions}, "rows"},
		{"paging: rows that are no list", pagesSDL, []cligen.Option{paged("row", 1), allExtensions}, "rows"},
		{"paging: no total", pagesSDL, []cligen.Option{paged("noTotal", 1), allExtensions}, "total"},
		{"paging: an offset that is text", pagesSDL, []cligen.Option{paged("text", 1), allExtensions}, "no input argument"},
		{"paging: two arguments", pagesSDL, []cligen.Option{paged("two", 1), allExtensions}, "a and b"},
		{"paging: no rows at a time", pagesSDL, []cligen.Option{paged("good", 0), allExtensions}, "All(0)"},
		{"paging: the page is not asked for", extraSDL, []cligen.Option{paged("extra", 5), allExtensions}, "does not ask for rows and page { total }"},
		{"paging: the rows are not asked for", extraSDL, []cligen.Option{paged("rowsArg", 5), allExtensions}, "does not ask for rows"},
		{"paging: a selection without the total", extraSDL, []cligen.Option{edit(func(g *cligen.Graph) { g.Op("extra").Select("rows { id } page { size }").Annotate(paging.All(5)) }), allExtensions}, "does not ask for"},
		{"paging: a query with other names", extraSDL, []cligen.Option{edit(func(g *cligen.Graph) {
			g.Op("extra").Query = "query($l: L) { extra(l: $l) { all: rows { id } page { total } } }"
			g.Op("extra").Annotate(paging.All(5))
		}), allExtensions}, "does not ask for"},
		{"confirm: the flag's name", extraSDL, []cligen.Option{asked("Drop {project-id}?"), allExtensions}, "{project-id}"},
		{"confirm: spaces", extraSDL, []cligen.Option{asked("Drop { projectId }?"), allExtensions}, "{ projectId }"},
		{"confirm: a path", extraSDL, []cligen.Option{asked("Drop {project.id}?"), allExtensions}, "{project.id}"},
		{"confirm: no name", extraSDL, []cligen.Option{asked("Drop {}?"), allExtensions}, "{}"},
		{"confirm: not closed", extraSDL, []cligen.Option{asked("Drop {projectId} or {projectId?"), allExtensions}, "{projectId?"},
		{"confirm: not opened", extraSDL, []cligen.Option{asked("Drop projectId}?"), allExtensions}, "}"},
		{"confirm: two braces", extraSDL, []cligen.Option{asked("Drop {{projectId}}?"), allExtensions}, "{{projectId}}"},
		{"a list Go writes as text", extraSDL, []cligen.Option{edit(func(g *cligen.Graph) { g.Op("drop").Arg("levels").GoType = "[]uint8" })}, "[]uint8"},
		{"a list of byte, filled", extraSDL, []cligen.Option{edit(func(g *cligen.Graph) {
			g.Op("drop").Arg("levels").GoType = "[]byte"
			g.Op("drop").Arg("levels").Annotate(fill.With("Levels"))
		}), allExtensions}, "[]byte"},
		{"a flag without a name", extraSDL, []cligen.Option{edit(func(g *cligen.Graph) { g.Op("drop").Arg("levels").Flag = "" })}, "set another Flag"},
		{"a file that is there: root", extraSDL, []cligen.Option{blocks(`{{ define "file/root" }}var N = 1{{ end }}`)}, "file/root"},
		{"a file that is there: a command", extraSDL, []cligen.Option{blocks(`{{ define "file/query_extra" }}var N = 1{{ end }}`)}, "file/query_extra"},
		{"a file that is there on a Mac", extraSDL, []cligen.Option{blocks(`{{ define "file/Root" }}var N = 1{{ end }}`)}, "file/Root"},
		{"two files that are one on a Mac", extraSDL, []cligen.Option{blocks(`{{ define "file/ab" }}var N = 1{{ end }}{{ define "file/AB" }}var M = 1{{ end }}`)}, "file/ab"},
		{"a file Go does not read: _", extraSDL, []cligen.Option{blocks(`{{ define "file/_x" }}var N = 1{{ end }}`)}, "file/_x"},
		{"a file Go does not read: .", extraSDL, []cligen.Option{blocks(`{{ define "file/.x" }}var N = 1{{ end }}`)}, "file/.x"},
		{"paging: a block that does not ask", extraSDL, []cligen.Option{edit(func(g *cligen.Graph) { g.Op("extra").Select("rows { id } page { total }").Annotate(paging.All(5)) }), allExtensions, blocks(`{{ define "query/extra" }}query($l: L) { extra(l: $l) { tookMs } }{{ end }}`)}, "does not ask for"},
		{"confirm before the hooks", extraSDL, []cligen.Option{allExtensions, asked("Drop {nope}?")}, "{nope}"},
		{"a file in a folder", extraSDL, []cligen.Option{blocks(`{{ define "file/sub/x" }}var x int{{ end }}`)}, "file/sub/x"},
		{"a file above", extraSDL, []cligen.Option{blocks(`{{ define "file/../x" }}var x int{{ end }}`)}, "file/../x"},
		{"a field with a slash", extraSDL, []cligen.Option{blocks(`{{ define "cli/field/a/b" }}x int{{ end }}`)}, "cli/field/a/b"},
		{"a setup with a slash", extraSDL, []cligen.Option{blocks(`{{ define "cli/setup/a/b" }}_ = root{{ end }}`)}, "cli/setup/a/b"},
		{"a point with a slash", extraSDL, []cligen.Option{blocks(`{{ define "command/before/additional/a/b" }}_ = 1{{ end }}`)}, "command/before/additional/a/b"},
		{"paging: not paged", sdl, []cligen.Option{noHelp, edit(func(g *cligen.Graph) { g.Op("projects").Annotate(paging.All(10)) }), allExtensions}, "no input argument"},
		{"fill: no such argument", sdl, []cligen.Option{noHelp, cligen.Extensions(fill.Extension(fill.Every("workspaceId", "W")))}, `no operation has an argument "workspaceId"`},
		{"fill: one function for two types", sdl, []cligen.Option{noHelp, edit(func(g *cligen.Graph) {
			g.Op("run").Arg("id").Annotate(fill.With("X"))
			g.Op("deleteProject").Arg("force").Annotate(fill.With("X"))
		}), allExtensions}, "use two methods"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if files, err := renderSDL(t, c.sdl, c.opts...); err == nil || !strings.Contains(err.Error(), c.want) || files != nil {
				t.Errorf("%v", err)
			}
		})
	}
	for _, name := range []string{"my-cmds", "main", "init", "_"} {
		if _, err := cligen.Render(cligen.Config{Schema: []string{"example/schema.graphql"}, Output: "none/" + name}); err == nil || !strings.Contains(err.Error(), "Package") {
			t.Errorf("a folder %s that is no name: %v", name, err)
		}
	}
}

// TestStale: the file of an operation that is gone is stale too.
func TestStale(t *testing.T) {
	named := edit(func(g *cligen.Graph) { g.Op("mutation ping").Command = "ping-write" })
	stale, err := cligen.Stale(cligen.Config{Schema: []string{"example/schema.graphql"}, Output: "example/cmdlist"}, named, edit(func(g *cligen.Graph) {
		g.Operations = slices.DeleteFunc(g.Operations, func(op *cligen.Operation) bool { return op.Name == "ping" })
	}))
	if err != nil || !slices.Contains(stale, "query_ping_gen.go") {
		t.Errorf("%v %v", stale, err)
	}
}

// TestBuildConstraints: of the files written by hand only those go
// build would take are read.
func TestBuildConstraints(t *testing.T) {
	cfg := folder(t, map[string]string{
		"os_linux.go": "package port\n\nconst OS = 1\n", "os_windows.go": "package port\n\nconst OS = 2\n",
		"pro.go": "//go:build pro\n\npackage port\n\nconst Pro = true\n", "free.go": "//go:build !pro\n\npackage port\n\nconst Pro = false\n",
		"tool.go": "//go:build ignore\n\npackage main\n\nfunc main() {}\n",
	})
	if err := cligen.Generate(cfg); err != nil {
		t.Error(err)
	}
}

// TestSDKFiles: files of gqlkit's other generator are not this one's.
func TestSDKFiles(t *testing.T) {
	const sdk = "// Code generated by gqlkit. DO NOT EDIT.\n\npackage port\n\nconst FromSDK = 1\n"
	cfg := folder(t, map[string]string{"field_page_info.go": sdk, "own.go": "package port\n\nconst Uses = FromSDK\n"})
	if err := cligen.Generate(cfg); err != nil {
		t.Fatal(err)
	}
	if have, _ := os.ReadFile(filepath.Join(cfg.Output, "field_page_info.go")); string(have) != sdk {
		t.Error("the file is gone")
	}
	if stale, err := cligen.Stale(cfg); err != nil || len(stale) > 0 {
		t.Error(stale, err)
	}
}

// TestProgramLinksNoGenerator: a generated program carries none of what only
// the generator needs.
func TestProgramLinksNoGenerator(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "./contrib/confirm/example", "./contrib/dryrun/example", "./contrib/fill/example", "./contrib/paging/example", "./contrib/secret/example", "./contrib/table/example").CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, out)
	}
	for _, not := range []string{"cligen", "templater", "gqlparser"} {
		if strings.Contains(string(out), not) {
			t.Errorf("a generated program links %s", not)
		}
	}
}

const programMain = `package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	port "github.com/ubgo/gqlkit/gqlkit-commands/PACKAGE"
	"github.com/ubgo/gqlkit/gqlkit/pkg/graphqlclient"
)

type setup = func(root *cobra.Command, find func(words ...string) *cobra.Command)

func nothing(*cobra.Command, func(...string) *cobra.Command) {}

var url string

// run runs one command line and prints: exit | stdout | stderr | what was sent.
func run(prepare setup, stdin string, args ...string) {
	var out, errOut, sent strings.Builder
	app := &commands.App{Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errOut, IsTerminal: func(any) bool { return strings.HasSuffix(stdin, "\n") },
		Client: func(*cobra.Command) (*graphqlclient.Client, error) { return graphqlclient.NewClient(url), nil }}
	handler = func(vars string) { sent.WriteString(vars) }
	root := &cobra.Command{Use: "x"}
	port.AddTo(root, app)
	prepare(root, func(words ...string) *cobra.Command { c, _, _ := root.Find(words); return c })
	code := app.Run(root, args)
	line := func(s string) string { return strings.ReplaceAll(strings.TrimSpace(s), "\n", "~") }
	fmt.Println(strings.Join(args, " "), "=>", code, "|", line(out.String()), "|", line(errOut.String()), "|", sent.String())
}

var handler func(vars string)

func main() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var in struct{ Variables json.RawMessage }
		_ = json.Unmarshal(b, &in)
		handler(string(in.Variables))
		_, _ = io.WriteString(w, ANSWER)
	}))
	url = srv.URL
	_, _, _ = nothing, os.Stdout, log.Print
SCENARIO
}
`

// programOf generates a package, puts it into a program with the scenario, and
// returns what the program prints.
func programOf(t *testing.T, sdl, answer, scenario string, opts ...cligen.Option) string {
	t.Helper()
	cfg := folder(t, map[string]string{})
	if err := os.WriteFile(cfg.Schema[0], []byte(sdl), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := cligen.Generate(cfg, opts...); err != nil {
		t.Fatal(err)
	}
	main := strings.NewReplacer("PACKAGE", filepath.Base(cfg.Output), "ANSWER", "`"+answer+"`", "SCENARIO", scenario).Replace(programMain)
	if err := errors.Join(os.Mkdir(filepath.Join(cfg.Output, "main"), 0o755), os.WriteFile(filepath.Join(cfg.Output, "main", "main.go"), []byte(main), 0o600)); err != nil {
		t.Fatal(err)
	}
	b, err := exec.Command("go", "run", "./"+filepath.Join(cfg.Output, "main")).CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, b)
	}
	return string(b)
}

// expect checks the lines a program printed, in order: each has all of the
// parts, and none that starts with "!".
func expect(t *testing.T, out string, want ...[]string) {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != len(want) {
		t.Fatalf("%d lines, want %d:\n%s", len(lines), len(want), out)
	}
	for i, parts := range want {
		for _, part := range parts {
			not, no := strings.CutPrefix(part, "!")
			if no && strings.Contains(lines[i], not) || !no && !strings.Contains(lines[i], part) {
				t.Errorf("%q in\n%s", part, lines[i])
			}
		}
	}
}

// TestAllContribs: the six extensions on one command: a secret that was
// typed is not shown, nothing is sent without a yes, and --all reads every page.
func TestAllContribs(t *testing.T) {
	const answer = `{"data":{"rows":{"rows":[{"id":"1","code":"SENTINEL-OUT"}],"page":{"total":1}}}}`
	out := programOf(t, `
input L { offset: Int limit: Int owner: String ids: [ID!] big: Long }
scalar Long
type Row { id: ID! code: String }
type Total { total: Int! }
type Rows { rows: [Row!]! page: Total! }
type Query { rows(list: L = {owner: "me", limit: 1, ids: [], big: 12345678901234567890}, key: String): Rows! typo: Row }`, answer, `
	run(nothing, "SENTINEL-IN", "rows", "list", "--key-stdin", "--dry-run")
	run(nothing, "SENTINEL-IN", "rows", "list", "--key-stdin")
	run(nothing, "SENTINEL-IN\nn\n", "rows", "list", "--key-stdin")
	run(nothing, "SENTINEL-IN\ny\n", "rows", "list", "--key-stdin")
	run(nothing, "", "rows", "list", "-y", "--all")
	run(nothing, "", "rows", "list", "--all", "--dry-run")
	run(nothing, "", "rows", "list", "-y", "--all", "--list-json", "{\"limit\":3}")
	run(nothing, "", "rows", "list", "-y", "-o", "table")
	run(nothing, "", "rows", "list", "-y", "-o", "table", "--json")
	run(nothing, "", "rows", "list", "-y", "--json")`,
		edit(func(g *cligen.Graph) {
			op := g.Op("rows")
			op.Command = "rows list"
			op.Annotate(confirm.Ask("Read {key}?"), paging.All(2), table.Rows("rows", "id", "code"))
			op.Arg("key").Annotate(secret.Stdin())
		}), allExtensions)
	expect(t, out,
		[]string{"=> 0", `"key":"****"`, "!SENTINEL"},
		[]string{"=> 2", "confirmation_required", "!SENTINEL"},
		[]string{"=> 1", "declined", "Read ****?", "!SENTINEL"},
		[]string{"=> 0", `"code": "SENTINEL-OUT"`, `{"key":"SENTINEL-IN"}`},
		[]string{"=> 0", `"code":"SENTINEL-OUT"`, `{"list":{"offset":0,"limit":2}}`},
		[]string{"=> 0", `{"list":{"offset":0,"limit":2}}`, "!SENTINEL"},
		[]string{"=> 2", "leave offset and limit out"},
		[]string{"=> 0", "ID  CODE~1   SENTINEL-OUT"},
		[]string{"=> 2", "contradict"},
		[]string{"=> 0", `"code":"SENTINEL-OUT"`})
}

type audit struct{ Reason string }

func (audit) AnnotationName() string { return "Audit" }

// TestAuditOfTheDocs: the block of customise.md, as it stands there, runs after
// a yes and not on a dry run, which sends nothing.
func TestAuditOfTheDocs(t *testing.T) {
	page, err := os.ReadFile("../docs/commands/customise.md")
	if err != nil {
		t.Fatal(err)
	}
	_, block, _ := strings.Cut(string(page), "```\n{{ define \"command/before/additional/audit\"")
	block, _, _ = strings.Cut(block, "```")
	out := programOf(t, portSDL, `{"data":{"sink":{"id":"1"}}}`, `
	log.SetFlags(0)
	log.SetOutput(os.Stdout)
	run(nothing, "", "boats", "sink", "--id", "1", "--dry-run")
	run(nothing, "y\n", "boats", "sink", "--id", "1")
	run(nothing, "n\n", "boats", "sink", "--id", "1")`,
		edit(func(g *cligen.Graph) {
			op := g.Op("sink")
			op.Command = "boats sink"
			op.Annotate(confirm.Ask("Sink {id}?"), audit{Reason: "AUDIT"})
		}), allExtensions, blocks(`{{ define "command/before/additional/audit"`+block))
	expect(t, out, []string{"=> 0", "--dry-run"}, []string{"AUDIT"}, []string{"=> 0"}, []string{"=> 1", "declined"})
}

// TestContribsArePublic: a contrib is made of what every app has: it imports
// no internal package of the library, and the core names none of them.
func TestContribsArePublic(t *testing.T) {
	list := func(args ...string) string {
		out, err := exec.Command("go", append([]string{"list", "-test", "-f"}, args...)...).Output()
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	if got := list(`{{ range .Imports }}{{ . }} {{ end }}`, "./contrib/...", "./example/..."); strings.Contains(got, "gqlkit-commands/internal") || strings.Contains(got, "gqlkit/internal") {
		t.Error("a contrib imports an internal package")
	}
	core, _ := filepath.Glob("*.go")
	generator, _ := filepath.Glob("../gqlkit/pkg/cligen/template/*.tmpl")
	for _, file := range append(core, generator...) {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "contrib/") {
			t.Errorf("%s names a contrib", file)
		}
	}
}

const pagesSDL = `
scalar Long
input List { offset: Long limit: Int }
input Text { offset: String limit: Int }
type Row { id: ID! }
type Total { total: Long }
type NoTotal { size: Int }
type Page { rows: [Row!]! page: Total! }
type OneRow { rows: Row page: Total }
type Counted { rows: [Row!]! page: NoTotal }
type Query { good(l: List): Page! one(l: List): Row list(l: List): [Page] row(l: List): OneRow noTotal(l: List): Counted text(l: Text): Page two(a: List, b: List): Page }`

func paged(name string, size int) cligen.Option {
	return edit(func(g *cligen.Graph) { g.Op(name).Annotate(paging.All(size)) })
}

// TestPagedScalar: an offset and a total of a scalar of the schema's own are
// fine.
func TestPagedScalar(t *testing.T) {
	if _, err := renderSDL(t, pagesSDL, paged("good", 5), allExtensions); err != nil {
		t.Error(err)
	}
}

// TestFileNames: operations whose names differ in a capital letter only have
// a file each.
func TestFileNames(t *testing.T) {
	files, err := renderSDL(t, `type Query { planA: String plana: String planA_2: String }`)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"planA", "plana", "planA_2"} {
		n := 0
		for _, src := range files {
			if strings.Contains(string(src), "\n  "+name+"\n") {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%s is in %d files: %v", name, n, slices.Sorted(maps.Keys(files)))
		}
	}
}

const extraSDL = `
type Row { id: ID! }
type Total { total: Int! size: Int }
type Page { rows: [Row!]! page: Total! tookMs: Int }
type ArgPage { rows(first: Int! ): [Row!]! page: Total! }
input L { offset: Int limit: Int }
type Query { extra(l: L): Page rowsArg(l: L): ArgPage }
type Mutation { drop(projectId: ID!, levels: [Int!]): Int }`

func asked(question string) cligen.Option {
	return edit(func(g *cligen.Graph) { g.Op("drop").Annotate(confirm.Ask(question)) })
}

// TestAskedForPage: a page asked for by Select, or by a query of one's own
// through fragments, is paged.
func TestAskedForPage(t *testing.T) {
	for _, set := range []func(op *cligen.Operation){
		func(op *cligen.Operation) { op.Select("rows { id } page { total }") },
		func(op *cligen.Operation) {
			op.Query = "query($l: L) { extra(l: $l) { ...P ... on Page { rows { id } } } } fragment P on Page { page { ...T } } fragment T on Total { total }"
		},
	} {
		if _, err := renderSDL(t, extraSDL, edit(func(g *cligen.Graph) { set(g.Op("extra")) }), paged("extra", 5), allExtensions); err != nil {
			t.Error(err)
		}
	}
}

// TestOddNamesRun: commands and flags of such names are reached and sent.
func TestOddNamesRun(t *testing.T) {
	out := programOf(t, `type Query { _2fa(_: Int!, _9: Int): Int _: Int }`, `{"data":{"_2fa":1}}`, `
	run(nothing, "", "2fas", "get", "--_", "5", "--9=6")
	run(nothing, "", "_")`)
	expect(t, out, []string{"=> 0", `{"_":5,"_9":6}`}, []string{"=> 0"})
}

// selects is an extension that changes a query.
type selects struct{ cligen.DefaultExtension }

func (selects) Hooks() []cligen.Hook {
	return []cligen.Hook{cligen.Edit(func(g *cligen.Graph) error { g.Op("extra").Select("rows { id } page { total }"); return nil })}
}

// TestPagedQuery: what counts for paging is the query that is sent, whoever
// wrote it: a block, or an extension that is added later.
func TestPagedQuery(t *testing.T) {
	for name, opts := range map[string][]cligen.Option{
		"a block for one":   {paged("extra", 5), allExtensions, blocks(`{{ define "query/extra" }}query($l: L) { extra(l: $l) { rows { id } page { total } } }{{ end }}`)},
		"a later one":       {paged("extra", 5), allExtensions, cligen.Extensions(selects{})},
		"an earlier one":    {paged("extra", 5), cligen.Extensions(selects{}), allExtensions},
		"a file of its own": {paged("extra", 5), allExtensions, blocks(`{{ define "command/extra" }}func (c *cli) extraQuery() *{{ import "github.com/spf13/cobra" }}.Command { return nil }{{ end }}`)},
	} {
		if _, err := renderSDL(t, extraSDL, opts...); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestAnyOrder: hooks, extensions and templates may be written in any order.
func TestAnyOrder(t *testing.T) {
	all := []cligen.Option{
		edit(func(g *cligen.Graph) {
			g.Op("extra").Select("rows { id } page { total }").Annotate(paging.All(5), table.Rows("rows", "id"))
			g.Op("drop").Annotate(confirm.Ask("Drop {projectId}?"))
			g.Op("drop").Arg("levels").Annotate(fill.With("Levels"))
			g.Op("drop").Arg("projectId").Annotate(secret.Stdin())
		}),
		allExtensions,
		blocks(`{{ define "command/print/Table" }}return c.app.PrintBody(body) // own{{ end }}`),
	}
	want, err := renderSDL(t, extraSDL, all...)
	if err != nil || !strings.Contains(string(want["query_extra_gen.go"]), "// own") {
		t.Fatalf("%v\n%s", err, want["query_extra_gen.go"])
	}
	for _, order := range [][]int{{0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
		got, err := renderSDL(t, extraSDL, all[order[0]], all[order[1]], all[order[2]])
		if err != nil || !maps.EqualFunc(got, want, func(a, b []byte) bool { return string(a) == string(b) }) {
			t.Errorf("%v: %v", order, err)
		}
	}
}

// TestOwnBlocksBeside: a block of one's own beside an extension need not use
// the extension's flag.
func TestOwnBlocksBeside(t *testing.T) {
	everything := edit(func(g *cligen.Graph) {
		g.Op("extra").Select("rows { id } page { total }").Annotate(note{}, confirm.Ask("Sure?"), paging.All(5), table.Rows("rows", "id"))
	})
	for _, block := range []string{
		`{{ define "command/print/extra" }}return c.app.PrintBody(body){{ end }}`,
		`{{ define "command/print/Note" }}return c.app.PrintBody(body){{ end }}`,
		`{{ define "command/send/extra" }}body, err := c.app.Send(cmd, request){{ end }}`,
		`{{ define "command/run/extra" }}_ = argL; return nil{{ end }}`,
	} {
		if _, err := renderSDL(t, extraSDL, everything, allExtensions, blocks(block)); err != nil {
			t.Errorf("%s: %v", block, err)
		}
	}
}

// TestDocHooks: the hooks for many operations that customise.md shows, word
// for word, give queries that a server takes.
func TestDocHooks(t *testing.T) {
	const shop = `
type Boat { id: ID! } type UserError { field: [String!] message: String! } union Any = Boat | UserError
type Payload { ok: Boolean photo(size: Int!): String big(boat: Int!): Boat small(size: Int = 1): String boat: Boat any: Any userErrors: [UserError!]! }
type Info { hasNextPage: Boolean! endCursor: String }
type BoatEdge { node: Boat } type BoatConnection { edges: [BoatEdge] pageInfo: Info! total: Int }
type AnyEdge { node: Any } type AnyConnection { edges: [AnyEdge] pageInfo: Info! }
type ErrorEdge { node: UserError } type ErrorConnection { edges: [ErrorEdge] pageInfo: Info! } type OddConnection { total: Int }
type Query { boats(first: Int): BoatConnection! anies: AnyConnection errs: ErrorConnection odd: OddConnection boat(id: ID!): Boat }
type Mutation { addBoat(name: String): Payload ping: Int }`
	docs, err := os.ReadFile("../docs/commands/customise.md")
	own, err2 := os.ReadFile("generate_test.go")
	if err != nil || err2 != nil {
		t.Fatal(err, err2)
	}
	for _, name := range []string{"connections", "payloads"} {
		_, code, _ := strings.Cut(string(own), "func "+name+"(g *cligen.Graph) error {\n")
		code, _, _ = strings.Cut(code, "\treturn nil\n}\n")
		if code = strings.ReplaceAll("\n"+code, "\n\t", "\n"); len(code) < 100 || !strings.Contains(string(docs), code) {
			t.Errorf("customise.md has not the hook\n%s", code)
		}
	}
	queries := map[string]string{}
	if _, err := renderSDL(t, shop, cligen.Hooks(cligen.Edit(connections), cligen.Edit(payloads), cligen.Edit(func(g *cligen.Graph) error {
		for _, op := range g.Operations {
			queries[op.Command] = strings.Join(strings.Fields(op.Query), " ")
			if _, err := gqlparser.LoadQueryWithRules(g.Schema, op.Query, nil); err != nil {
				t.Errorf("%s: %v", op.Query, err)
			}
		}
		return nil
	}))); err != nil {
		t.Fatal(err)
	}
	for command, want := range map[string]string{"boats list": "edges { node { id } }", "anies list": "edges { node { __typename } }", "errs list": "edges { node { __typename } }", "boats add": "userErrors { field message } ok small boat { id }"} {
		if !strings.Contains(queries[command], want) {
			t.Errorf("%s: %q", command, queries[command])
		}
	}
}

func connections(g *cligen.Graph) error {
	for _, op := range g.Operations {
		edges := g.Schema.Types[op.Def.Type.Name()].Fields.ForName("edges")
		if edges == nil || !strings.HasSuffix(op.Def.Type.Name(), "Connection") {
			continue
		}
		op.Command = strings.TrimSuffix(op.Command, " get") + " list"
		node := g.Schema.Types[g.Schema.Types[edges.Type.Name()].Fields.ForName("node").Type.Name()]
		fields := "__typename" // of a union, or a node without an id
		if node.Fields.ForName("id") != nil {
			fields = "id"
		}
		op.Select("edges { node { " + fields + " } } pageInfo { hasNextPage endCursor }")
	}
	return nil
}

func payloads(g *cligen.Graph) error {
	for _, op := range g.Operations {
		answer := g.Schema.Types[op.Def.Type.Name()]
		if op.Kind != cligen.Mutation || answer.Fields.ForName("userErrors") == nil {
			continue
		}
		fields := "userErrors { field message }" // the fields that your schema's errors have
		for _, f := range answer.Fields {
			needsArg := slices.ContainsFunc(f.Arguments, func(a *ast.ArgumentDefinition) bool { return a.Type.NonNull && a.DefaultValue == nil })
			switch t := g.Schema.Types[f.Type.Name()]; {
			case needsArg:
			case t.IsLeafType():
				fields += " " + f.Name
			case t.Fields.ForName("id") != nil:
				fields += " " + f.Name + " { id }"
			}
		}
		op.Select(fields)
	}
	return nil
}

// TestDefaultInQuestion: the condition of contrib.md for an argument with a
// default of true, and the default of a secret in the help.
func TestDefaultInQuestion(t *testing.T) {
	out := programOf(t, `type Query { x: Int } type Mutation { drop(purge: Boolean = true, pin: String! = "0000"): Int }`, `{"data":{"drop":1}}`, `
	run(nothing, "", "drop")
	run(nothing, "", "drop", "--purge")
	run(nothing, "", "drop", "--purge=false")`,
		edit(func(g *cligen.Graph) {
			g.Op("drop").Annotate(confirm.Ask("Purge?").If(`*argPurge || !flags.Changed("purge")`))
			g.Op("drop").Arg("pin").Annotate(secret.Stdin())
		}), allExtensions)
	expect(t, out, []string{"=> 2", "confirmation_required"}, []string{"=> 2", "confirmation_required"}, []string{"=> 0", `{"purge":false}`})
	files, err := renderSDL(t, `type Query { a(pin: String! = "0000", key: String!): Int }`, edit(func(g *cligen.Graph) {
		g.Op("a").Arg("pin").Annotate(secret.Stdin())
		g.Op("a").Arg("key").Annotate(secret.Stdin())
	}), allExtensions)
	if src := string(files["query_a_gen.go"]); err != nil || !strings.Contains(src, `(left out: \"0000\")`) || !strings.Contains(src, "(required)") {
		t.Errorf("%v\n%s", err, src)
	}
}

// TestOddFolder: a folder whose name is a pattern is read like any other: what
// is old goes, and a file written by hand is checked.
func TestOddFolder(t *testing.T) {
	cfg := folder(t, map[string]string{})
	cfg.Output = filepath.Join(cfg.Output, "br[1]*")
	if err := cligen.Generate(cfg); err != nil {
		t.Fatal(err)
	}
	without := edit(func(g *cligen.Graph) {
		g.Operations = slices.DeleteFunc(g.Operations, func(op *cligen.Operation) bool { return op.Name == "ping" })
	})
	if stale, err := cligen.Stale(cfg, without); err != nil || !slices.Contains(stale, "query_ping_gen.go") {
		t.Errorf("%v %v", stale, err)
	}
	if err := cligen.Generate(cfg, without); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(filepath.Join(cfg.Output, "query_ping_gen.go")); err == nil {
		t.Error("the old file stays")
	}
	if err := os.WriteFile(filepath.Join(cfg.Output, "own.go"), []byte("package port\n\nvar _ = nothing\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := cligen.Generate(cfg); err == nil || !strings.Contains(err.Error(), "nothing") {
		t.Errorf("a file that does not compile: %v", err)
	}
}
