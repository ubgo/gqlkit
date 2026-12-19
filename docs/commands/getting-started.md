# Getting started with generate-commands

From nothing to a working command line for a GraphQL API in about ten minutes. The API is `mockapi`, the small test server in this repo (todos and users), so every command below runs on your machine. Every output block is captured from a real run; only the time column (`23mo ago`) depends on the day you run it.

You need Go 1.25 or newer and a `gqlkit` build that has the `generate-commands` command (`gqlkit --help` lists it).

## Contents

- [Step 1: start the API](#step-1-start-the-api)
- [Step 2: write the config](#step-2-write-the-config)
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

It serves GraphQL at `http://localhost:8081/query`. mockapi does not check tokens, which makes it a good playground: whatever token you send, it answers, and its `requestHeader` field shows what arrived.

## Step 2: write the config

Make a folder for the app and copy the schema next to it:

```sh
mkdir acme && cd acme
cp ../mockapi/graph/schema.graphqls .
go mod init example.com/acme
```

Write `commands.config.jsonc`. Comments and trailing commas are allowed:

```jsonc
// The acme command line: todos and users of the mock API.
{
  "schema": { "files": ["schema.graphqls"] },
  "app": { "name": "acme", "summary": "Todos and users of the mock API" },
  "operations": { "include": ["todo", "todos", "users", "createTodo", "updateTodo", "deleteTodo", "requestHeader"] },
  "commands": {
    "todo": { "positional": ["id"] },
    "todos": { "paging": { "style": "offset" } },
    "updateTodo": { "positional": ["id"] },
    "deleteTodo": { "positional": ["id"], "confirm": {} },
    "requestHeader": { "name": "request-header", "positional": ["name"] }
  }
}
```

What each part does:

- `schema.files`: the SDL to read. Paths are relative to the config file.
- `app.name` and `app.summary`: the name and one line that `describe` and `llms.txt` show. The binary's own root command, its flags and its env vars are written in Go (step 4), not here.
- `operations.include`: which root fields become commands. Leave it out and every field does.
- `commands.<field>.positional`: take `id` by position (`acme todo get 1`) instead of as `--id 1`.
- `commands.todos.paging`: `todos` takes offset pages (`pagination: { limit, offset }`), so `todo list` gets `--all` and `--limit`. The generator never pages a command by itself; see [Paging](paging.md).
- `commands.deleteTodo.confirm`: ask before deleting (exit 10 without `--yes` and a terminal). Nothing asks unless the config says so.
- `commands.requestHeader.name`: `requestHeader` has no verb in its name, so it gets one. mockapi's `requestHeader` field echoes a request header, which step 6 uses to show the token arriving.

There is no server address, token or sign-in in the config: the generator and the runner only translate between the command line and GraphQL. Where requests go and what they carry is the app's own code.

Every key, with its default, is in the [config reference](config-reference.md).

## Step 3: generate the command list

```
$ gqlkit generate-commands -o gen
paged:
  todo list (todos): offset, from commands.<field>.paging
not paged (fetched once, as the server answers):
  user list (users)
wrote gen/commands.gen.json
wrote gen/llms.txt
```

The summary says which commands are paged and in which style, and which lists are fetched once as the server answers them; a forgotten list shows here. Input objects are flattened into one flag per field (`--offset`); `pagination.limit` is the page size of a paged command, so `--limit` fills it.

`-c` defaults to `commands.config.jsonc` and `-s` to `schema.files`, so no other flag is needed. Two files land in `gen/`:

- `commands.gen.json`: every command, its flags, its GraphQL document and every setting with its default filled in. Your binary embeds it. Commit it.
- `llms.txt`: a page that tells an AI agent how to use the binary. The binary prints the same page with `acme describe --llms`.

The generator is strict. A key it does not know fails the run, so a typo never goes unnoticed:

```
$ gqlkit generate-commands -o gen
Error: config commands.config.jsonc: unknown key "sumary" (not in the commands config spec)
```

It also fails when it cannot name a command. Without the `operations.include` line, two mutations of mockapi have no verb from the verb list at their start or end:

```
$ gqlkit generate-commands -o gen
Error: mutation: cannot split "upsertUser" into a noun and a verb (no word of naming.verbs at its start or end); set commands.upsertUser.name
mutation: cannot split "completeAllTodos" into a noun and a verb (no word of naming.verbs at its start or end); set commands.completeAllTodos.name
```

The fix is in the message: give each a name, for example `"upsertUser": { "name": "user upsert" }`.

## Step 4: write main.go and build

```go
// Command acme is a command line for the mock todo API.
package main

import (
	_ "embed"
	"net/http"
	"os"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

//go:embed gen/commands.gen.json
var list []byte

func main() {
	root := &cobra.Command{Use: "acme", Short: "Todos and users of the mock API"}
	send := commands.HTTPSender("http://localhost:8081/query", func(r *http.Request) error {
		if tok := os.Getenv("ACME_TOKEN"); tok != "" {
			r.Header.Set("Authorization", "Bearer "+tok)
		}
		return nil
	})
	app := commands.MustMount(root, list, commands.Options{Send: send})
	os.Exit(app.Run(os.Args[1:]))
}
```

That is the whole program. The app owns three things: its root command (a plain cobra command, where its own flags and commands go), how a request is sent (`Send`), and where the token comes from (here the `ACME_TOKEN` env var). `commands.MustMount` adds every generated command under the root; there is no code per command. `commands.HTTPSender` is a small default sender: one POST of `{query, variables}` to the URL, after the function adds what each request needs. `app.Run` returns the exit code.

```sh
go get github.com/ubgo/gqlkit/gqlkit-commands github.com/spf13/cobra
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

`describe` and `api` are the runner's; `completion` and `help` are cobra's. Root fields became `group verb` commands: `todos` is `todo list`, `todo` is `todo get`, `createTodo` is `todo create`. The [naming rules](config-reference.md#operations-naming-commands) explain how, and how to rename.

On a terminal a list prints as a table:

```
$ ./acme todo list
ID  TEXT                    DONE   PRIORITY  CREATED   METADATA
1   Try the ping query      false            23mo ago  {"priority_label":"low","source":"seed"}
2   Create your first todo  false            23mo ago
```

Piped, or with `--json`, the same command prints compact JSON, so scripts never parse a table:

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

The default selection is every scalar field plus object fields two levels deep (`output.select.depth`).

## Step 6: send a token

A real API wants a token. In this app it comes from `ACME_TOKEN`, because that is what `main.go` reads; the runner never sees it. mockapi does not check tokens, but `request-header` shows what arrived:

```
$ ./acme request-header Authorization
null
$ ACME_TOKEN=tok_alice ./acme request-header Authorization
"Bearer tok_alice"
```

Where a token comes from is the app's choice: an env var, a keychain entry, a file written by its own `login` command, a cloud credential helper. Keep it off the command line (no `--token VALUE` flag), so it never lands in shell history or `ps`. The [acme example](example-walkthrough.md#maingo) does the same with a `--host` flag added to its root.

## Step 7: change data

```
$ ./acme todo create --text "Write the docs" --user-id 1
{"id":"3","text":"Write the docs","done":false,"priority":null,"tags":[],"user":{"id":"1","name":"Alice","email":null,"role":"USER"},"createdAt":"2026-12-19T14:37:29Z","metadata":null}
```

The `input` argument (`NewTodo`) was flattened into one flag per field (`--text`, `--user-id`; when a field's flag would clash with another flag, the argument stays as a prefix and the generator prints a `note:` line, as for `--pagination-limit` in step 3). `--input-json` takes the whole object as JSON, `@file` or `-` for stdin.

Mutations named `delete*`, `remove*` or `revoke*` ask first. Without a terminal and without `--yes`, nothing is sent and the exit code is 10:

```
$ ./acme todo delete 3 < /dev/null
{"code":"confirmation_required","message":"todo delete changes data; pass --yes to run it without a terminal.","exit":10}
```

`--dry-run` prints the GraphQL request it would hand to `Send` (secret variables redacted) and the question it would ask, and sends nothing:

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

`-o` picks a format: `json`, `table` and `yaml` are built in, and the config can add more ([output formats](config-reference.md#output)).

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

`--jq` runs a jq expression over the answer before it is printed (no `jq` binary needed):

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

Everything around the generated commands is ordinary Go on the root command, and the runner stays out of it:

- Flags such as `--host` or `--profile`: add them to `root.PersistentFlags()`; `Send` gets the running `*cobra.Command` and reads them.
- Sign-in, logout, a saved token, version, extra commands: add them with `root.AddCommand`.
- Retries, timeouts, logging, other transports: write your own `Send` (it gets a `commands.Request` and returns a `*commands.Response`).
- Shared values a command needs (a workspace id): `Options.Value` fills them from the app's own settings.

A name of the list that clashes with one of the app's commands or flags fails at `Mount` and names both, so nothing is shadowed silently. The translation flags (`-o`, `--json`, `--jq`, ...) can be renamed or turned off with `Options.Flags`; see the [config reference](config-reference.md#translation-flags).

## Where to go next

- [Config reference](config-reference.md): every key, the precedence table and the exit codes.
- [Agents and scripts](agents.md): what an AI agent or a CI job can rely on.
- [Custom commands and hooks](custom-commands.md): add commands written in Go next to the generated ones.
- [Example walkthrough](example-walkthrough.md): the bigger `acme` app in [`example-commands/`](../../example-commands/README.md), with its own `--host` flag and Send, a custom command, a hook, a secret argument and error mapping.
