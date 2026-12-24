# Customise

- [Hooks: change the Graph](#hooks-change-the-graph)
- [Change the GraphQL](#change-the-graphql)
- [Templates: change the Go](#templates-change-the-go)
- [Annotations](#annotations)
- [Write an extension](#write-an-extension)
- [What the generator refuses](#what-the-generator-refuses)

Everything here goes into the generator program, as options of `cligen.Generate`:

```go
err := cligen.Generate(config,
	cligen.Hooks(cligen.Edit(names)),
	cligen.Templates(templates),
	cligen.QueryFiles("queries/*.graphql"),
	cligen.Extensions(confirm.Extension(), table.Extension()),
)
```

## Hooks: change the Graph

`cligen.Edit` is a hook that changes the Graph before anything is rendered:

```go
func names(g *cligen.Graph) error {
	// Rename a command, and its help.
	op := g.Op("currentUser")
	op.Command, op.Short = "whoami", "Who is signed in"

	// Rename a flag, and say what it takes.
	id := g.Op("deleteProject").Arg("id")
	id.Flag, id.Help = "project", "The project's id"

	// No command for these.
	g.Operations = slices.DeleteFunc(g.Operations, func(op *cligen.Operation) bool {
		return strings.HasPrefix(op.Name, "internal")
	})
	return nil
}
```

| | Fields a hook may set |
|---|---|
| `Graph` | `Operations`; `Schema` (the parsed SDL) to read |
| `Operation` | `Command`, `Short`, `Long`, `Example`, `Query`, `Args`, `Annotations` |
| `Arg` | `Flag`, `Help`, `Required`, `Enum` (the values a text flag takes), `GoType`, `Annotations` |

`g.Op` and `Arg` with a name the schema does not have end the generation with an error, so a renamed field is never missed. Where the schema has a query and a mutation of one name, say `g.Op("mutation ping")`.

Take an optional argument out of `op.Args` and the command has no flag for it.

A `cligen.Hook` is the general form, the same as ent's: it wraps the generator, so it can also change the files after rendering.

```go
func(next cligen.Generator) cligen.Generator {
	return cligen.GenerateFunc(func(g *cligen.Graph) (cligen.Files, error) {
		files, err := next.Generate(g)
		// files is a map from file name to content
		return files, err
	})
}
```

Your hooks run in the order given, then the extensions' hooks.

## Change the GraphQL

Ask for other fields and keep the rest of the query:

```go
g.Op("projects").Select("id name owner { id name }")
```

Or write the whole query, in a file. `cligen.QueryFiles("queries/*.graphql")` takes one operation with one root field per file, and it replaces the query of that field:

```graphql
query ProjectsWithOwners($kind: Kind, $ids: [ID!], $limit: Int) {
  projects(kind: $kind, ids: $ids, limit: $limit) { ...Row }
}
fragment Row on Project { id name owner { name } }
```

Every query is checked against the schema. Each argument of the command needs a variable of its name.

## Templates: change the Go

The files are rendered from named blocks of Go's `text/template`. Define a block of the same name to replace it, for every command or for one:

```go
templates := templater.MustParse(cligen.NewTemplate("acme").ParseGlob("gen/templates/*.tmpl"))
```

```
{{/* Every command prints with our own function. */}}
{{ define "command/print" }}return {{ import "example.com/acme/internal/show" }}.Answer(data){{ end }}

{{/* Only deleteProject: something to do before it is sent. */}}
{{ define "command/before/deleteProject" }}
	if err := {{ import "example.com/acme/internal/backup" }}.Save(cmd, *argID); err != nil {
		return err
	}
{{ end }}

{{/* Only the argument id of deleteProject. */}}
{{ define "arg/flag/deleteProject.id" }}
	argID := flags.StringP("id", "i", "", "the project's id")
{{ end }}
```

(`templater` is `github.com/ubgo/gqlkit/gqlkit/pkg/templater`.)

| Block | Its dot | What it renders |
|---|---|---|
| `command` | `*Operation` | the whole file of a command |
| `command/use` | `*Operation` | `Use:` and `Args:` of the cobra command |
| `command/flags` | `*Operation` | the flags: `arg/flag` for each argument, then `--dry-run` |
| `command/run` | `*Operation` | the body of the command; it renders the next four in this order |
| `command/before` | `*Operation` | nothing. Runs when `request` is filled and nothing is sent |
| `command/send` | `*Operation` | `data, err := c.app.Send(cmd, request)` |
| `command/answer` | `*Operation` | nothing. May change `data` |
| `command/print` | `*Operation` | `return c.app.Print(data)` |
| `query` | `*Operation` | the GraphQL text |
| `arg/flag` | `*Arg` | declares the flag |
| `arg/value` | `*Arg` | puts its value into `request.Variables` |
| `root` | `*Graph` | `root_gen.go`: the type `cli` and `AddTo` |
| `cli/field/<name>` | `*Graph` | a field `<name> <Type>` of `cli`, and a parameter of `AddTo` |
| `file/<name>` | `*Graph` | a file of your own, `<name>_gen.go` |

The names in the generated code are yours to use: `cmd`, `args`, `flags`, `request`, `data`, `err`, `c.app`, and for the argument `projectId` the variable `argProjectID`, a pointer to the flag's value. [The default templates](../../gqlkit/pkg/cligen/template) are the reference. What a block may call:

| Function | |
|---|---|
| `import "path"` | imports a package into the file and gives the name to call it by |
| `go` | a value as Go source: `{{ go .Name }}` is `"id"` |
| `render "block" node` | renders a block, with the overrides and annotations of that node |
| `camel`, `fields`, `last`, `lower`, `upper`, `pascalCase` | text |

Go files you write by hand may live in the output folder too. They are type-checked with the generated ones, and never removed, so a template can call a function that stands beside it.

An operation that is named like a part of a block (`run`, `flags`, `use`, `before`, `send`, `answer`, `print`) has no `command/<operation>` override: that name is the block for every command.

## Annotations

An annotation is data on an operation or argument for a template to read. Yours needs one method:

```go
type Audit struct{ Reason string }

func (Audit) AnnotationName() string { return "Audit" }
```

```go
g.Op("deleteProject").Annotate(Audit{Reason: "projects hold customer data"})
```

A block with the annotation's name applies only where the annotation is: `<block>+Audit` is rendered after the block, `<block>@Audit` in place of it.

```
{{ define "command/before+Audit" }}
	{{ import "log" }}.Print({{ go .Annotations.Audit.Reason }})
{{ end }}
```

For one operation, `<block>/<operation>` wins over all of these and is rendered alone.

## Write an extension

An extension is hooks and templates in a package. The five in [contrib](contrib.md) are written this way; [confirm](../../gqlkit-commands/contrib/confirm) is a good one to copy.

```go
type extension struct{ cligen.DefaultExtension }

func Extension() cligen.Extension { return extension{} }

func (extension) Templates() []*templater.Template {
	return []*templater.Template{templater.MustParse(cligen.NewTemplate("audit").ParseFS(files, "audit.tmpl"))}
}

func (extension) Hooks() []cligen.Hook { return []cligen.Hook{cligen.Edit(check)} }
```

Extensions do not know about each other. When two of them replace the same block of one operation (`arg/value@Fill` and `arg/value@SecretStdin`), generation stops and names the block to define: you decide what happens there.

## What the generator refuses

Nothing is written, and the error names the place:

- two commands with one name, or a command that is also a group;
- two flags of one name on a command (an argument `output` beside a table's `--output`): set another `Flag`;
- a query that is not valid for the schema, has another root field, or lacks an argument's variable;
- an annotation no template reads: the extension was not added;
- a block for an operation or argument that does not exist;
- Go that does not compile.
