# Getting started

From nothing to a working command line for a GraphQL API. The API is `mockapi`, the small test server in this repo (todos and users), so every command below runs on your machine. Every output block is from a real run; only the time column (`23mo ago`) depends on the day. You need Go 1.25 or newer.

## Contents

- [Step 1: start the API](#step-1-start-the-api)
- [Step 2: write gen/main.go](#step-2-write-genmaingo)
- [Step 3: generate the command list](#step-3-generate-the-command-list)
- [Step 4: write main.go and build](#step-4-write-maingo-and-build)
- [Step 5: run your first commands](#step-5-run-your-first-commands)
- [Step 6: send a token](#step-6-send-a-token)
- [Step 7: change data](#step-7-change-data)
- [Step 8: output formats, jq and select](#step-8-output-formats-jq-and-select)
- [Step 9: what the app owns](#step-9-what-the-app-owns)
- [Where to go next](#where-to-go-next)

## Step 1: start the API

From the repo root, in a second terminal:

```sh
task mockapi:run
```

It serves GraphQL at `http://localhost:8081/query`. It does not check tokens, and its `requestHeader` field shows what arrived.

## Step 2: write gen/main.go

Make a folder for the app and copy the schema next to it:

```sh
mkdir acme && cd acme
cp ../mockapi/graph/schema.graphqls .
go mod init example.com/acme
go get github.com/ubgo/gqlkit/gqlkit github.com/ubgo/gqlkit/gqlkit-commands github.com/spf13/cobra
```

The generator is a Go library your project calls from a small program, `gen/main.go`:

```go
// Command gen writes acme's command list into package cmdlist.
// Run it with `go run ./gen` after the schema or this file changes.
package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// keep is the operations that become commands.
var keep = map[string]bool{"todo": true, "todos": true, "users": true, "createTodo": true, "updateTodo": true, "deleteTodo": true, "requestHeader": true}

func main() {
	sum, err := commandgen.Generate(commandgen.Config{
		Schema:  []string{"schema.graphqls"},
		Output:  "cmdlist",
		Package: "cmdlist",
		Naming:  commandgen.Naming{Command: commandgen.GroupVerb()},
	},
		commandgen.Filter(func(op *commandgen.Operation) bool { return keep[op.Name] }),
		commandgen.Hook(func(m *commandgen.Model) error {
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
		}),
	)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
	fmt.Print(sum.Text())
}
```

- `Config`: the schema files, the folder and Go package the code goes to, and how commands are named. `GroupVerb` names them "noun verb" (`createTodo` is `todo create`); without it a command is the field in kebab case (`create-todo`).
- `Filter`: which root fields become commands. Leave it out and every field does.
- `Hook`: everything else, in Go. Here: the name and summary `describe` and `llms.txt` show; offset paging for `todos`, so `todo list` gets `--all` and `--limit`; a confirmation before `todo delete`; a name for `requestHeader`, which has no verb; and `id` and `name` taken by position (`acme todo get 1`).

Nothing is paged, confirmed or secret unless a hook says so, and there is no server address or token here: those are the app's (step 4). Every option and default is in the [generator reference](generator.md).

## Step 3: generate the command list

```
$ go run ./gen
paged:
  todo list (todos): offset
not paged (fetched once, as the server answers):
  user list (users)
```

The summary says which commands are paged and which lists are fetched once, so a forgotten list shows here ([the summary](paging.md#the-summary)). Two files land in `cmdlist/`, both to commit: `commands_gen.go` (a `List()` function that builds every command with its defaults filled in) and `llms.txt` (a page for AI agents, also printed by `acme describe --llms`).

A mistake in a hook fails the run and names the command: a document the schema refuses, two commands with one name, an error a hook returns (`gen: hook: ...`).

## Step 4: write main.go and build

```go
// Command acme is a command line for the mock todo API.
package main

import (
	"net/http"
	"os"

	"example.com/acme/cmdlist"
	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

func main() {
	root := &cobra.Command{Use: "acme", Short: "Todos and users of the mock API"}
	send := commands.HTTPSender("http://localhost:8081/query", func(r *http.Request) error {
		if tok := os.Getenv("ACME_TOKEN"); tok != "" {
			r.Header.Set("Authorization", "Bearer "+tok)
		}
		return nil
	})
	app := commands.MustMount(root, cmdlist.List(), commands.Options{Send: send})
	os.Exit(app.Run(os.Args[1:]))
}
```

That is the whole program. The app owns its root command, how a request is sent (`Send`) and where the token comes from (here `ACME_TOKEN`). `commands.MustMount` adds every generated command under the root. `commands.HTTPSender` sends one POST of `{query, variables}` after the function adds what each request needs. `app.Run` returns the exit code.

```sh
go build -o acme .
```

## Step 5: run your first commands

```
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

```
$ ./acme todo list
ID  TEXT                    DONE   PRIORITY  CREATED   METADATA
1   Try the ping query      false            23mo ago  {"priority_label":"low","source":"seed"}
2   Create your first todo  false            23mo ago
```

Piped, or with `--json`, it prints compact JSON:

```
$ ./acme todo list | cat
[{"id":"1","text":"Try the ping query","done":false,"priority":null,"tags":["demo","ping"],"user":{"id":"1","name":"Alice","email":null,"role":"USER"},"createdAt":"2025-01-15T09:30:00Z","metadata":{"priority_label":"low","source":"seed"}},{"id":"2","text":"Create your first todo","done":false,"priority":null,"tags":["demo"],"user":{"id":"2","name":"Bob","email":null,"role":"ADMIN"},"createdAt":"2025-01-16T14:00:00Z","metadata":null}]
```

A single object prints as indented JSON on a terminal:

```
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

The default selection is every scalar field plus object fields two levels deep.

## Step 6: send a token

The token comes from `ACME_TOKEN` because that is what `main.go` reads; the runner never sees it. `request-header` shows what arrived:

```
$ ./acme request-header Authorization
null
$ ACME_TOKEN=tok_alice ./acme request-header Authorization
"Bearer tok_alice"
```

Where a token comes from is the app's choice (an env var, a keychain, its own `login` command). Keep it off the command line, so it never lands in shell history or `ps`. The [acme example](example-walkthrough.md#maingo) adds a `--host` flag to its root as well.

## Step 7: change data

```
$ ./acme todo create --text "Write the docs" --user-id 1
{"id":"3","text":"Write the docs","done":false,"priority":null,"tags":[],"user":{"id":"1","name":"Alice","email":null,"role":"USER"},"createdAt":"2026-12-19T14:37:29Z","metadata":null}
```

The `input` argument (`NewTodo`) was flattened into one flag per field; `--input-json` takes the whole object as JSON, `@file` or `-` for stdin.

`todo delete` asks first because the hook gave it a `Confirm`. Without a terminal and without `--yes`, nothing is sent and the exit code is 10:

```
$ ./acme todo delete 3 < /dev/null
{"code":"confirmation_required","message":"todo delete changes data; pass --yes to run it without a terminal.","exit":10}
```

`--dry-run` prints the request and the question, and sends nothing ([dry runs](agents.md#preview-with---dry-run)):

```
$ ./acme todo delete 3 --dry-run
{"operation":"deleteTodo","kind":"mutation","document":"mutation($id: ID!) { deleteTodo(id: $id) }","variables":{"id":"3"},"confirm":"Run todo delete?"}
```

```
$ ./acme todo delete 3 --yes
true
```

A bool flag sends `true` when given:

```
$ ./acme todo update 1 --done
{"id":"1","text":"Try the ping query","done":true,"priority":null,"tags":["demo","ping"],"user":{"id":"1","name":"Alice","email":null,"role":"USER"},"createdAt":"2025-01-15T09:30:00Z","metadata":{"priority_label":"low","source":"seed"}}
```

## Step 8: output formats, jq and select

`-o` picks a format: `json`, `table`, `yaml`, or one a hook adds ([output formats](generator.md#output-formats)).

```
$ ./acme todo get 1 -o table
ID  TEXT                DONE  PRIORITY  CREATED
1   Try the ping query  true            23mo ago
```

```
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

`--jq` runs a jq expression over the answer (no `jq` binary needed):

```
$ ./acme todo list --jq '.[] | .text'
"Try the ping query"
"Create your first todo"
```

```
$ ./acme todo list --jq length
2
```

`--select` replaces the GraphQL selection, so the server sends only what you ask for:

```
$ ./acme todo get 1 --select 'id text user { name }'
{"id":"1","text":"Try the ping query","user":{"name":"Alice"}}
```

## Step 9: what the app owns

A single nullable object that comes back `null` exits 5, so a script can tell "absent" from "empty":

```
$ ./acme todo get 99
{"code":"not_found","message":"todo get found nothing","exit":5}
```

Everything around the generated commands (`--host`, sign-in, retries, shared values) is ordinary Go on the root command or in `Send`; the list is in [what the app owns](README.md#what-the-app-owns). The translation flags (`-o`, `--json`, `--jq`, ...) can be renamed or turned off with `Options.Flags` ([translation flags](generator.md#translation-flags)).

## Where to go next

- [Generator reference](generator.md): every option and every field a hook can change.
- [Agents and scripts](agents.md): what an AI agent or a CI job can rely on, and the exit codes.
- [The runner in Go](runner.md): `Mount`, `Send`, and commands written in Go.
- [Example walkthrough](example-walkthrough.md): the bigger `acme` app in [`example-commands/`](../../example-commands/README.md).
