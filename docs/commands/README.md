# Command lines from a schema

> A generated command is just a GraphQL request over HTTP, like curl or any HTTP client. Flags become variables, the request is POSTed, the server's answer (data or errors, as sent) is printed, the exit code says whether it worked. Anything an HTTP client would not do, the library does not do.

`cligen` generates a command line from a GraphQL schema: one [cobra](https://github.com/spf13/cobra) command per query and mutation, one flag per argument. It works the way [ent](https://entgo.io) generates a client. The schema becomes a **Graph** (plain data), **hooks** change the Graph, and **templates** render Go files that your program compiles.

```
SDL ──> Graph ──hooks──> Graph ──templates──> Go files, one per command
```

The library has no settings for what a command does. To change something you change the Graph, define a template block of the same name, or add an extension. The result is Go code you can open and read. The defaults and the extensions are tested; [what your own hooks and templates do is yours to test](customise.md#who-answers-for-what).

- [Get started](#get-started)
- [What you get](#what-you-get)
- [Customise](customise.md): hooks, templates, your own queries, your own extension
- [Extensions](contrib.md): confirm, dryrun, secret, table, fill, paging
- [Runtime](runtime.md): output, errors, exit codes, and commands written by hand

| Piece | Where |
|---|---|
| The generator | `github.com/ubgo/gqlkit/gqlkit/pkg/cligen` |
| What generated commands run on | `github.com/ubgo/gqlkit/gqlkit-commands` (package `commands`) |
| The extensions | `github.com/ubgo/gqlkit/gqlkit-commands/contrib/...` |

## Get started

You need Go 1.25 or newer, a Go module, and the schema as SDL files ([`gqlkit-sdl`](../cli-reference.md#gqlkit-sdl) fetches it from a server).

**1. Get the packages.** Do not run `go mod tidy` before step 3: nothing imports cobra yet, and tidy would take it out again. The `/...` fetches what the [extensions](contrib.md) need too.

```bash
go get github.com/ubgo/gqlkit/gqlkit/pkg/cligen github.com/ubgo/gqlkit/gqlkit-commands/... github.com/spf13/cobra
```

**2. Write the generator program**, `gen/main.go`:

```go
package main

import (
	"fmt"
	"os"

	"github.com/ubgo/gqlkit/gqlkit/pkg/cligen"
)

func main() {
	err := cligen.Generate(cligen.Config{
		Schema: []string{"schema/*.graphql"},
		Output: "cmdlist",
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
```

**3. Run it** from the module's folder: `go run ./gen`. It writes the package `cmdlist`, named after the folder (set `Package` in the Config when the folder's name is no name for a Go package): a file per command, and `root_gen.go` with `AddTo`. The generated Go is type-checked first; when it does not compile, or anything else is wrong, nothing is written: the folder keeps its old files.

**4. Write your program**, `main.go`. The client and the root command are yours:

```go
package main

import (
	"os"

	"example.com/acme/cmdlist"
	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit/pkg/graphqlclient"
)

func main() {
	app := &commands.App{Client: func(cmd *cobra.Command) (*graphqlclient.Client, error) {
		return graphqlclient.NewClient(os.Getenv("ACME_URL"), graphqlclient.WithAuthToken(os.Getenv("ACME_TOKEN"))), nil
	}}
	root := &cobra.Command{Use: "acme", Short: "The Acme command line"}
	cmdlist.AddTo(root, app)
	os.Exit(app.Run(root, os.Args[1:]))
}
```

Run `go mod tidy` now, commit `cmdlist`, and run `go run ./gen` again when the schema changes. This is [`gqlkit-commands/example`](../../gqlkit-commands/example), which adds two extensions for scripts and AI agents: [describe](contrib.md#describe) and [textfile](contrib.md#textfile).

A test that fails when the generated code is out of date:

```go
stale, err := cligen.Stale(config, options...) // the names of the files that would be written, changed or removed
```

## What you get

For this schema:

```graphql
type Query {
  "The projects of the workspace, by name."
  projects(kind: Kind, ids: [ID!], limit: Int = 20): [Project!]!
}

type Mutation {
  "Create a project."
  createProject(input: ProjectInput!): Project!
}
```

```console
$ acme projects list --kind APP --ids p1,p2
{"data":{"projects":[{"id":"p1","name":"Shop","kind":"APP"},{"id":"p2","name":"Blog","kind":"APP"}]}}
$ acme projects create --input-json '{"name":"Docs"}'
{"data":{"createProject":{"id":"p3","name":"Docs","kind":"APP"}}}
$ acme projects create
{"errors":[{"message":"Variable \"$input\" of required type \"ProjectInput!\" was not provided."}]}
{"code":"error","message":"the server answered with errors","exit":1}
```

**Names.** A mutation starts with its verb: `deleteProject` is `projects delete`. A usual verb at its end counts too: `projectCreate` is `projects create`. A query for a list is `projects list`; one for an object is `projects get`, a page or a Relay connection too ([a hook for all of them](customise.md#hooks-change-the-graph)). A query for one plain value is a `get` too (`openCount` is `open-counts get`). A mutation of one word (`login`), and a query of one word without arguments that answers no list (`ping`), keep their name. A hook sets any other name. Two commands with one name are an error, and so is an argument called `help`, whose flag is taken: a hook sets another `Flag`.

**Flags.** The argument's name in kebab case. A flag's text is turned into the value its type has in JSON; whether the server takes that value is for the server to say, as with curl. A flag you do not give is not sent. Of a flag given twice the last value counts, but for a list, which takes them all; in the help a flag that takes a list is `string,...`. Text has to be UTF-8, since JSON cannot carry anything else: other bytes are refused.

| GraphQL type | Flag |
|---|---|
| `String`, `ID`, `Time`, any scalar gqlkit does not know | text |
| `Int`, `Float` | a decimal number: `10`; for a `Float` also `-0.5` and `1e3`. Written as JSON writes it: `010`, `0x10`, `.5` and `NaN` are no number, and one too large for the type is refused. A `Float` is sent as the nearest 64-bit number, so `1e-400` is 0 |
| `Boolean` | `--archived`, or `--archived=false` (with the `=`) |
| an enum | text, sent as typed; the help lists the values |
| a list of these | `--ids a,b` or `--ids a --ids b`; a value with a comma in it goes in double quotes: `--ids '"a,b",c'`. `--ids ''` is the empty list, and `--ids '""'` a list of one empty text. A value that begins with a double quote is written in quotes too, with each quote doubled: `--names '"say ""hi""",b'` sends `say "hi"` and `b`. All else is part of the value, spaces and line ends too. A file with an id a line, none of them with a comma or a quote, goes in as `--ids "$(paste -sd, ids.txt)"` |
| an input object, a list of them, a list of lists, the scalar `JSON` | `--<name>-json`: JSON text, or `@file` (`@/dev/stdin` reads stdin) |

A default in the schema is the server's: the help shows it as the schema has it (`(left out: 20)`; a backquote in it as `'`), and it is never sent. Such an argument's variable has no `!` in the query, so the request is valid without the flag.

An argument that is `!` and has no default is shown as `(required)` in the help. The command sends the request without it too, and prints what the server says.

**Fields.** A command asks for the plain fields (scalars and enums) of the type it answers. A type that has none is asked for the plain fields of its objects, and no deeper. A union, or a type that has none at that place either, is asked for `__typename`. A field that needs an argument is left out. [Select or a query of your own](customise.md#change-the-graphql) asks for anything else. Look at the mutations first: one whose answer tells its errors in a field (`userErrors`) beside a plain one [does not ask for them by itself](customise.md#change-the-graphql).
