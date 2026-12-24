# Getting started

From nothing to a working command line for a GraphQL API: a small generator program writes the commands from the schema, and a small app mounts them. Start here when you have a GraphQL API and want `acme todo list` instead of hand-written `curl` calls, for people, scripts and AI agents alike. The API is `mockapi`, the small test server in this repo (todos and users), so every command below runs on your machine.

## Contents

- [Before you start](#before-you-start)
- [Step 1 — Start the API](#step-1--start-the-api)
- [Step 2 — Write gen/main.go](#step-2--write-genmaingo)
- [Step 3 — Generate the command list](#step-3--generate-the-command-list)
- [Step 4 — Write main.go and build](#step-4--write-maingo-and-build)
- [Step 5 — Run your first commands](#step-5--run-your-first-commands)
- [Step 6 — Send a token](#step-6--send-a-token)
- [Step 7 — Change data](#step-7--change-data)
- [Step 8 — Pick the output: formats, jq and select](#step-8--pick-the-output-formats-jq-and-select)
- [Step 9 — Tell "absent" from "empty"](#step-9--tell-absent-from-empty)
- [Try it](#try-it)
- [Pitfalls](#pitfalls)
- [Related](#related)

## Before you start

- Go 1.25 or newer, and this repo cloned as `gqlkit` (for `mockapi` and, until the next release this page needs, the modules). [Task](https://taskfile.dev) is optional.
- The finished program is [`examples/commands/start/`](../../examples/commands/start/README.md): the two files below are its files, and its test runs every command on this page against mockapi and compares the output with this page.
- Every output block is from a real run on a terminal, unless the command ends in `| cat` (a pipe) or `< /dev/null` (no terminal on stdin). The age column (`23mo ago`) is counted from the day the page was made.

## Step 1 — Start the API

From the repo root, in a second terminal:

```sh
task mockapi:run          # go run ./server.go in mockapi/
```

It serves GraphQL at `http://localhost:8081/query`. It does not check tokens, and its `requestHeader` field shows what arrived.

## Step 2 — Write gen/main.go

The commands are generated, not written: a Go program of your own reads the schema and writes a Go package with every command in it. From the repo root, make a folder beside the clone and copy the schema there:

```sh
cd .. && mkdir acme && cd acme
export GOWORK=off   # even under a go.work
cp ../gqlkit/mockapi/graph/schema.graphqls .
go mod init example.com/acme
go mod edit -replace=github.com/ubgo/gqlkit/gqlkit=../gqlkit/gqlkit -replace=github.com/ubgo/gqlkit/gqlkit-commands=../gqlkit/gqlkit-commands
```

Then `gen/main.go`, which starts with `package main` and its doc comment. First the call and the config:

<!-- ds:block id=startgen-fwnepj7d -->
**startgen-fwnepj7d** · [`examples/commands/start/gen/main.go:6-31`](../../examples/commands/start/gen/main.go#L6-L31)

```go
import (
	"errors"
	"fmt"
	"os"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

func main() {
	sum, err := commandgen.Generate(config, options()...)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
	fmt.Print(sum.Text())
}

// config says where the schema is, where the code goes and how commands
// are named: "noun verb" (createTodo is "todo create").
var config = commandgen.Config{
	Schema:  []string{"schema.graphqls"},
	Output:  "cmdlist",
	Package: "cmdlist",
	Naming:  commandgen.Naming{Command: commandgen.GroupVerb()},
}
```
<!-- /ds:block hash=fd42df -->

- `Config`: the schema files, the folder and Go package the code goes to, and how commands are named. `GroupVerb` names them "noun verb" (`createTodo` is `todo create`); without it a command is the field in kebab case (`create-todo`).
- `Generate` writes the files and returns a summary to print (Step 3).

Then the rest of the file: which fields become commands, and the hook that shapes them:

<!-- ds:block id=starthook-9cpjyaxd -->
**keep** · [`examples/commands/start/gen/main.go:35-64`](../../examples/commands/start/gen/main.go#L35-L64)

```go
var keep = map[string]bool{"todo": true, "todos": true, "users": true, "createTodo": true, "updateTodo": true, "deleteTodo": true, "requestHeader": true}

// options are the filter (which fields become commands) and the hook.
func options() []commandgen.Option {
	return []commandgen.Option{
		commandgen.Filter(func(op *commandgen.Operation) bool { return keep[op.Name] }),
		commandgen.Hook(shape),
	}
}

// shape names the app, takes ids by position, pages todo list, asks
// before todo delete and names requestHeader, which has no verb.
func shape(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "acme", Summary: "Todos and users of the mock API"}
	for field, arg := range map[string]string{"todo": "id", "updateTodo": "id", "deleteTodo": "id", "requestHeader": "name"} {
		if err := m.Edit(field, func(c *commandspec.Command) error { return m.Positional(c, arg) }); err != nil {
			return err
		}
	}
	return errors.Join(
		m.Rename("requestHeader", "request-header"),
		m.Edit("todos", func(c *commandspec.Command) error {
			return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingOffset})
		}),
		m.Edit("deleteTodo", func(c *commandspec.Command) error {
			c.Confirm = &commandspec.Confirm{}
			return nil
		}),
	)
}
```
<!-- /ds:block hash=e34fd0 -->

- `Filter`: which root fields become commands. Leave it out and every field does.
- `Hook`: everything else, in Go. Here: the name and summary `describe` and `llms.txt` show; `id` and `name` taken by position (`acme todo get 1`); a name for `requestHeader`, which has no verb; offset paging for `todos`, so `todo list` gets `--all` and `--limit`; and a confirmation before `todo delete`.

Nothing is paged, confirmed or secret unless a hook says so; the server address and token are the app's (Step 4). Every option and default is in the [generator reference](generator.md).

Then add what `gen/main.go` imports:

```sh
go mod tidy
```

## Step 3 — Generate the command list

```console
$ go run ./gen
paged:
  todo list (todos): offset
not paged (fetched once, as the server answers):
  user list (users)
```

The summary says what is paged and what is fetched once, so a forgotten list shows ([the summary](paging.md#the-summary)). Two files land in `cmdlist/`, both to commit: `commands_gen.go` (a `List()` function) and `llms.txt` (a page for AI agents, also `acme describe --llms`).

A mistake in a hook fails the run and names the command: a document the schema refuses, two commands with one name, an error a hook returns (`gen: hook: ...`).

## Step 4 — Write main.go and build

The app owns its root command, how a request is sent and where the token comes from. `main.go`, after `package main`:

<!-- ds:block id=startmain-qpr83tq5 -->
**commands** · [`examples/commands/start/main.go:5-34`](../../examples/commands/start/main.go#L5-L34)

```go
import (
	"net/http"
	"os"

	"example.com/acme/cmdlist"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// endpoint is where mockapi listens (task mockapi:run).
var endpoint = "http://localhost:8081/query"

func main() {
	commands.End(run(os.Args[1:], commands.Options{}))
}

// run builds the app and runs one command line. main passes no options;
// a test passes its own streams, terminal and clock.
func run(args []string, opts commands.Options) int {
	root := &cobra.Command{Use: "acme", Short: "Todos and users of the mock API"}
	opts.Send = commands.HTTPSender(endpoint, func(r *http.Request) error {
		if tok := os.Getenv("ACME_TOKEN"); tok != "" {
			r.Header.Set("Authorization", "Bearer "+tok)
		}
		return nil
	})
	app := commands.MustMount(root, cmdlist.List(), opts)
	return app.Run(args)
}
```
<!-- /ds:block hash=e93400 -->

That is the whole program. `commands.MustMount` adds every generated command under the root. `commands.HTTPSender` sends one POST of `{query, variables}`; its function adds a token from `ACME_TOKEN`. `app.Run` returns the exit code. `run` takes `commands.Options` only for the example's test.

```sh
go mod tidy
go build -o acme .
```

## Step 5 — Run your first commands

```console
$ ./acme --help
Todos and users of the mock API

Usage:
  acme [command]

Available Commands:
  api            Raw API calls for what the commands do not cover
  completion     Generate the autocompletion script for the specified shell
  describe       Describe every command (or one) for people and AI agents
  help           Help about any command
  request-header Echoes the named HTTP request header (case-insensitive), or null when the request did not send it.
  todo           Commands for todo
  user           Commands for user

Flags:
  -h, --help   help for acme

Use "acme [command] --help" for more information about a command.
```

`describe` and `api` are the runner's; `completion` and `help` are cobra's. [`GroupVerb`](generator.md#config) made `todos` into `todo list`, `todo` into `todo get` and `createTodo` into `todo create`.

On a terminal a list prints as a table:

```console
$ ./acme todo list
ID  TEXT                    DONE   PRIORITY  CREATED   METADATA
1   Try the ping query      false            23mo ago  {"priority_label":"low","source":"seed"}
2   Create your first todo  false            23mo ago
```

Piped, or with `--json`, it prints compact JSON:

```console
$ ./acme todo list | cat
[{"id":"1","text":"Try the ping query","done":false,"priority":null,"tags":["demo","ping"],"user":{"id":"1","name":"Alice","email":null,"role":"USER"},"createdAt":"2025-01-15T09:30:00Z","metadata":{"priority_label":"low","source":"seed"}},{"id":"2","text":"Create your first todo","done":false,"priority":null,"tags":["demo"],"user":{"id":"2","name":"Bob","email":null,"role":"ADMIN"},"createdAt":"2025-01-16T14:00:00Z","metadata":null}]
```

A single object prints as indented JSON on a terminal:

```console
$ ./acme todo get 1
{
  "id": "1",
  "text": "Try the ping query",
  "done": false,
  "priority": null,
  "tags": [
    "demo",
    "ping"
  ],
  "user": {
    "id": "1",
    "name": "Alice",
    "email": null,
    "role": "USER"
  },
  "createdAt": "2025-01-15T09:30:00Z",
  "metadata": {
    "priority_label": "low",
    "source": "seed"
  }
}
```

The default selection is every scalar field plus object fields two levels deep, no type twice on the way down (a todo's `parent`).

## Step 6 — Send a token

The token comes from `ACME_TOKEN`, which `main.go` reads; the runner never prints it. `request-header` shows what arrived:

```console
$ ./acme request-header Authorization
null
$ ACME_TOKEN=tok_alice ./acme request-header Authorization
"Bearer tok_alice"
```

Where a token comes from is the app's choice (an env var, a keychain, a `login` command); keep it off the command line, out of shell history and `ps`.

## Step 7 — Change data

```console
$ ./acme todo create --text "Write the docs" --user-id 1 | cat
{"id":"3","text":"Write the docs","done":false,"priority":null,"tags":[],"user":{"id":"1","name":"Alice","email":null,"role":"USER"},"createdAt":"2026-12-19T14:37:29Z","metadata":null}
```

The `input` argument (`NewTodo`) was flattened into one flag per field; `--input-json` takes the whole object as a JSON object (anything else is exit 2), `@file` or `-` for stdin. A required field that is an object or a list of objects, or a field inside one, has no flag: help says `--input-json` "must hold" it (`phones[].number` for a field of each list item; with "when" for an optional object's), and a call without it stops with exit 2 before sending.

`todo delete` asks first because the hook gave it a `Confirm`. Without a terminal or `--yes`, nothing is sent and the exit code is 10. On a terminal, an error is a short line for people, then the JSON line for programs:

```console
$ ./acme todo delete 3 < /dev/null
acme: todo delete changes data; pass --yes to run it without a terminal.
{"code":"confirmation_required","message":"todo delete changes data; pass --yes to run it without a terminal.","exit":10}
```

`--dry-run` prints the request and the question, and sends nothing ([dry runs](agents.md#preview-with---dry-run)):

```console
$ ./acme todo delete 3 --dry-run
{"operation":"deleteTodo","kind":"mutation","document":"mutation($id: ID!) { deleteTodo(id: $id) }","variables":{"id":"3"},"confirm":"Run todo delete?"}
$ ./acme todo delete 3 --yes
true
```

A bool flag sends `true` when given:

```console
$ ./acme todo update 1 --done --jq .done
true
```

## Step 8 — Pick the output: formats, jq and select

`-o` picks a format: `json`, `table`, `yaml`, or one a hook adds ([output formats](generator.md#output-formats)).

```console
$ ./acme todo get 1 -o table
ID  TEXT                DONE  PRIORITY  CREATED   METADATA
1   Try the ping query  true            23mo ago  {"priority_label":"low","source":"seed"}
```

```console
$ ./acme todo list -o yaml --limit 1
- id: "1"
  text: Try the ping query
  done: true
  priority: null
  tags:
  - demo
  - ping
  user:
    id: "1"
    name: Alice
    email: null
    role: USER
  createdAt: "2025-01-15T09:30:00Z"
  metadata:
    priority_label: low
    source: seed
```

`--jq` runs a jq expression over the answer (no `jq` binary needed) and prints the results as JSON unless you name a format, on a terminal too:

```console
$ ./acme todo list --jq '.[] | .text'
"Try the ping query"
"Create your first todo"
$ ./acme todo list --jq length | cat
2
```

`--select` replaces the GraphQL selection, so the server sends only what you ask for:

```console
$ ./acme todo get 1 --select 'id text user { name }'
{
  "id": "1",
  "text": "Try the ping query",
  "user": {
    "name": "Alice"
  }
}
```

## Step 9 — Tell "absent" from "empty"

A query for a single nullable object that comes back `null` exits 5, so a script can tell "absent" from "empty":

```console
$ ./acme todo get 99 | cat
acme: todo get found nothing
{"code":"not_found","message":"todo get found nothing","exit":5}
```

Everything around the generated commands (`--host`, sign-in, retries, shared values) is ordinary Go on the root command or in `Send`; the list is in [what the app owns](README.md#what-the-app-owns). The translation flags (`-o`, `--json`, `--jq`, ...) can be renamed or turned off with `Options.Flags` ([translation flags](flags.md)).

## Try it

The finished program runs the same way from its folder, with mockapi running:

```console
$ go run . user list | cat
[{"id":"1","name":"Alice","email":null,"role":"USER"},{"id":"2","name":"Bob","email":null,"role":"ADMIN"}]
```

`task examples:commands:start:test` (`go test ./...` in `examples/commands/start/`) builds it, checks `cmdlist/` is fresh, and runs every command on this page against mockapi served in the test.

## Pitfalls

- **`--jq` with `-o table`.** A plain result (`.[0].id`) prints as unquoted text; objects keep the command's columns, so a filter that reshapes them may not fit; without `-o` results print as JSON.
- **A terminal and a pipe print differently.** A single object is indented on a terminal and compact in a pipe; an error adds a line for people (`acme: ...`) before the JSON line on a terminal. A script reads stdout as JSON and the last line of stderr.
- **Stale generated code.** `cmdlist/` is written only by `go run ./gen`. After the schema changes, regenerate and commit; the example's freshness test (`gen/main_test.go`) fails until you do. Copy the test.
- **A `go.work` above the app.** `go run ./gen` says the folder is not in the workspace: keep Step 2's `export GOWORK=off` in that shell.
- **`go mod tidy` before the first generate.** `main.go` imports `cmdlist/`, which only `go run ./gen` writes, so tidy it after Step 3, as Step 4 does.
- **A rename or edit that names a missing field.** `m.Edit`, `m.Rename` and `m.Positional` fail the run when the schema no longer has the field or argument, naming it. Read the error; do not wrap it away.
- **`todo delete` in a script.** Without a terminal it exits 10 and sends nothing until you pass `--yes`.
- **A token on the command line.** Give the app no token flag; read it from the environment or a keychain, as `main.go` does.

## Related

- [Generator reference](generator.md): every option and every field a hook can change.
- [Agents and scripts](agents.md): what an AI agent or a CI job can rely on, and the exit codes.
- [The runner in Go](runner.md): `Mount`, `Send`, and commands written in Go.
- [Example walkthrough](example-walkthrough.md): the bigger `acme` app in [`examples/commands/acme/`](../../examples/commands/acme/README.md).
