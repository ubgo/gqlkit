# Getting started

From nothing to a working command line for a GraphQL API: a small generator program writes the commands from the schema as plain Go, and a small app mounts them. Start here when you have a GraphQL API and want `acme todo list` instead of hand-written `curl` calls, for people, scripts and AI agents alike. The API is `mockapi`, the small test server in this repo (todos and users), so every command below runs on your machine.

## Contents

- [Before you start](#before-you-start)
- [Step 1 — Start the API](#step-1--start-the-api)
- [Step 2 — Write gen/main.go](#step-2--write-genmaingo)
- [Step 3 — Generate the commands](#step-3--generate-the-commands)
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

- Go 1.25 or newer, and this repo cloned as `gqlkit` (for `mockapi` and, until the release this page describes is out, for the two modules). [Task](https://taskfile.dev) is optional.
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

The first module is the generator, the second the library the generated code calls. Then `gen/main.go`, which starts with `package main` and its doc comment. First the call and the config:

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
**keep** · [`examples/commands/start/gen/main.go:35-66`](../../examples/commands/start/gen/main.go#L35-L66)

```go
var keep = map[string]bool{"todo": true, "todos": true, "users": true, "createTodo": true, "updateTodo": true, "deleteTodo": true, "requestHeader": true}

// options are the filter (which fields become commands) and the hook.
func options() []commandgen.Option {
	return []commandgen.Option{
		commandgen.Filter(func(op *commandgen.Operation) bool { return keep[op.Name] }),
		commandgen.Hook(shape),
	}
}

// shape names the app, takes ids as words, pages todo list, asks before todo
// delete and names requestHeader, which has no verb.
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
			return m.Page(c, commandspec.PagingSpec{
				Style: commandspec.PagingOffset, Limit: "pagination.limit", Offset: "pagination.offset",
			})
		}),
		m.Edit("deleteTodo", func(c *commandspec.Command) error {
			c.Confirm = &commandspec.Confirm{Message: "Delete todo {id}?"}
			return nil
		}),
	)
}
```
<!-- /ds:block hash=47c856 -->

- `Filter`: which root fields become commands. Leave it out and every field does.
- `Hook`: everything else, in Go. Here: the name and summary `describe` and `llms.txt` show; `id` and `name` taken as words (`acme todo get 1`); a name for `requestHeader`, which has no verb; offset paging for `todos`, with the two arguments that page it named, so `todo list` gets `--all` and `--limit`; and a question before `todo delete`.

Nothing is paged, asked or secret unless a hook says so; the server address and token are the app's (Step 4). Every option is in the [generator reference](generator.md).

Then add the library and what `gen/main.go` imports:

```sh
go get github.com/ubgo/gqlkit/gqlkit-commands
go get ./gen
```

## Step 3 — Generate the commands

```console
$ go run ./gen
paged:
  todo list (todos): offset
not paged (fetched once, as the server answers):
  user list (users)
changes that run without asking:
  todo create (createTodo)
  todo update (updateTodo)
```

The summary lists what is paged, what is fetched once and which changes run without asking, so a forgotten list or delete shows. It is a list of facts, not of warnings.

The folder `cmdlist/` is the whole command line, to commit and to read:

| File | What is in it |
|---|---|
| `mount_gen.go` | `Mount`, and the struct `Code` for the app's own Go (empty here). |
| `todo_gen.go`, `user_gen.go`, `root_gen.go` | One function per command, by group. It registers the flags, reads them, checks them and sends the request: open `todoDeleteCommand` and you see all that `acme todo delete` does. |
| `types_gen.go`, `inputs_gen.go` | The types of the variables and answers, and the checks of the input objects. |
| `describe.json`, `llms.txt` | What `acme describe` prints, for programs and AI agents. |

The generator compiles the new package before it replaces the old one. A mistake in a hook, or two settings that disagree, fails the run with a message that names the command and changes nothing.

## Step 4 — Write main.go and build

The app owns its root command, how a request is sent and where the token comes from. `main.go`, after `package main`:

<!-- ds:block id=startmain-qpr83tq5 -->
**commands** · [`examples/commands/start/main.go:5-33`](../../examples/commands/start/main.go#L5-L33)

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
	return cmdlist.MustMount(root, cmdlist.Code{}, opts).Execute(args)
}
```
<!-- /ds:block hash=f3c982 -->

That is the whole program. `cmdlist.MustMount` adds every generated command under the root. `commands.HTTPSender` sends one POST of `{query, variables}`; its function adds a token from `ACME_TOKEN`. `Execute` runs one command line and returns the exit code. `run` takes `commands.Options` only for the example's test.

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
  api            Call the API directly
  completion     Generate the autocompletion script for the specified shell
  describe       Describe the commands for programs and agents
  help           Help about any command
  request-header Echoes the named HTTP request header (case-insensitive), or null when the request did not send it.
  todo           Commands for todo
  user           Commands for user

Flags:
  -h, --help   help for acme

Use "acme [command] --help" for more information about a command.
```

`describe` and `api` come with the library; `completion` and `help` are cobra's. With the completion script installed, Tab offers commands, flags, enum values for a flag or a word, and what `describe` can name. [`GroupVerb`](generator.md#config) made `todos` into `todo list`, `todo` into `todo get` and `createTodo` into `todo create`.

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

A command asks for every plain field, and for objects two levels deep, no type twice on the way down (a todo's `parent`). It leaves out what the API marks `@deprecated`, and the summary names it.

## Step 6 — Send a token

The token comes from `ACME_TOKEN`, which `main.go` reads; no error ever shows it. `request-header` shows what arrived:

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

The `input` argument (`NewTodo`) became one flag per field; `--input-json` takes the whole object as JSON, from `@file` or from stdin (`-`). A field given both ways, an unknown field or a missing one is exit 2 before anything is sent.

`todo delete` asks first because the hook gave it a `Confirm`. Without a terminal or `--yes`, nothing is sent and the exit code is 10. Where stderr is a terminal, an error is a short line for people, then the JSON line for programs:

```console
$ ./acme todo delete 3 < /dev/null
acme: Delete todo 3? There is no terminal to ask: pass --yes for yes.
{"code":"confirmation_required","message":"Delete todo 3? There is no terminal to ask: pass --yes for yes.","exit":10}
```

`--dry-run` prints the request and the question, and sends nothing ([dry runs](agents.md#preview-with---dry-run)):

```console
$ ./acme todo delete 3 --dry-run
{"operation":"deleteTodo","kind":"mutation","document":"mutation($id: ID!) { deleteTodo(id: $id) }","variables":{"id":"3"},"confirm":"Delete todo 3?"}
$ ./acme todo delete 3 --yes
true
```

A bool flag sends `true` when given:

```console
$ ./acme todo update 1 --done --jq .done
true
```

## Step 8 — Pick the output: formats, jq and select

`-o` picks a format: `json`, `table`, `yaml`, or one a hook adds ([output](output.md)).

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

`--jq` runs a jq expression over the answer (no `jq` binary needed) and prints the results as JSON unless you name a format:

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

Everything around the generated commands (`--host`, sign-in, retries, values the app knows) is ordinary Go on the root command, in `Send` or in `cmdlist.Code`: [what the app owns](README.md#what-the-app-owns).

## Try it

The finished program runs the same way from its folder, with mockapi running:

```console
$ go run . user list | cat
[{"id":"1","name":"Alice","email":null,"role":"USER"},{"id":"2","name":"Bob","email":null,"role":"ADMIN"}]
```

`task examples:commands:start:test` (`go test ./...` in `examples/commands/start/`) builds it, checks `cmdlist/` is fresh, and runs every command on this page against mockapi served in the test.

## Pitfalls

- **A terminal and a pipe print differently.** A list is a table on a terminal and one line of JSON in a pipe. A script reads stdout as JSON and the last line of stderr.
- **Stale generated code.** `cmdlist/` is written only by `go run ./gen`. After the schema changes, regenerate and commit; the example's freshness test (`gen/main_test.go`) fails until you do. Copy the test.
- **`go mod tidy` before the first generate** takes the library out of `go.mod` again, since nothing imports it yet, and the generator says which `go get` to run. Tidy after Step 3, as Step 4 does.
- **A `go.work` above the app.** `go run ./gen` says the folder is not in the workspace: keep Step 2's `export GOWORK=off` in that shell.
- **A token on the command line.** Give the app no token flag; read it from the environment or a keychain, as `main.go` does.

## Related

- [Shape the commands with hooks](hooks.md): names, words, questions, flags.
- [Values the app gives](fills.md): a workspace id nobody types.
- [The app's Go](runner.md): the Sender, and commands written in Go.
- [Agents and scripts](agents.md): what an AI agent or a CI job can rely on, and the exit codes.
- [Example walkthrough](example-walkthrough.md): the bigger `acme` app in [`examples/commands/acme/`](../../examples/commands/acme/README.md).
