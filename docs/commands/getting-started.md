# Getting started with generate-commands

From nothing to a working command line for a GraphQL API in about ten minutes. The API is `mockapi`, the small test server in this repo (todos and users), so every command below runs on your machine. Every output block is captured from a real run; only the time column (`23mo ago`) depends on the day you run it.

You need Go 1.25 or newer and a `gqlkit` build that has the `generate-commands` command (`gqlkit --help` lists it).

## Contents

- [Step 1: start the API](#step-1-start-the-api)
- [Step 2: write the config](#step-2-write-the-config)
- [Step 3: generate the command list](#step-3-generate-the-command-list)
- [Step 4: write main.go and build](#step-4-write-maingo-and-build)
- [Step 5: run your first commands](#step-5-run-your-first-commands)
- [Step 6: sign in](#step-6-sign-in)
- [Step 7: change data](#step-7-change-data)
- [Step 8: output formats, jq and select](#step-8-output-formats-jq-and-select)
- [Step 9: sign out](#step-9-sign-out)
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
  "server": { "host": "http://localhost:8081", "path": "/query" },
  // Tutorial only: keep the saved login in a 0600 file, not the OS keychain.
  "auth": { "store": "file" },
  "operations": { "include": ["todo", "todos", "users", "createTodo", "updateTodo", "deleteTodo"] },
  "commands": {
    "todo": { "positional": ["id"] },
    "updateTodo": { "positional": ["id"] },
    "deleteTodo": { "positional": ["id"] }
  }
}
```

What each part does:

- `schema.files`: the SDL to read. Paths are relative to the config file.
- `app.name`: the binary's name. It also gives the env var prefix (`ACME_TOKEN`, `ACME_HOST`) and the config folder (`~/.config/acme`).
- `server`: where requests go. `http://` is allowed only for `localhost`, `127.0.0.1` and `::1`; any other host must use `https://`.
- `auth.store: "file"`: keeps this tutorial's saved login in a 0600 file. Leave it out in a real app, and the login goes into the OS keychain. Without the line, `ACME_STORE=file` does the same for one run (handy in CI and containers).
- `operations.include`: which root fields become commands. Leave it out and every field does.
- `commands.<field>.positional`: take `id` by position (`acme todo get 1`) instead of as `--id 1`.

Every key, with its default, is in the [config reference](config-reference.md).

## Step 3: generate the command list

```
$ gqlkit generate-commands -o gen
wrote gen/commands.gen.json
wrote gen/llms.txt
```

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
	"os"

	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

//go:embed gen/commands.gen.json
var list []byte

func main() {
	os.Exit(commands.New(list).Run(os.Args[1:]))
}
```

That is the whole program. There is no code per command: the runner reads the list and builds every command, flag, login and output format from it.

```sh
go get github.com/ubgo/gqlkit/gqlkit-commands
go build -o acme .
```

## Step 5: run your first commands

```
$ ./acme --help
Todos and users of the mock API

Usage:
  acme [command]

Available Commands:
  api         Raw API calls for what the commands do not cover
  completion  Generate the autocompletion script for the specified shell
  describe    Describe every command (or one) for people and AI agents
  login       Sign in and save the login in the keychain (or a 0600 file)
  logout      Forget the saved login of the profile
  profile     List, show, choose and edit saved profiles
  todo        Commands for todo
  user        Commands for user
  version     Print the version
```

Root fields became `group verb` commands: `todos` is `todo list`, `todo` is `todo get`, `createTodo` is `todo create`. The [naming rules](config-reference.md#operations-naming-commands) explain how, and how to rename.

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

## Step 6: sign in

A real API wants a token. The runner reads it from, in order: `--token-stdin`, the `ACME_TOKEN` env var, a named profile's saved login, then the default profile's saved login. There is no `--token VALUE` flag, so a token never shows up in your shell history or in `ps`.

Save a login. `--token-stdin` reads the token from stdin; on a terminal, plain `./acme login` asks for it with the input hidden:

```
$ echo tok_alice | ./acme login --token-stdin
{"profile":"default","host":"http://localhost:8081","store":"file"}
```

The token went into `~/.config/acme/credentials.json` with mode 0600 (in a real app with the default `auth.store`, into the OS keychain). The profile holds only the host, never the token:

```
$ ./acme profile list
[{"name":"default","host":"http://localhost:8081","current":true}]
```

From now on every command sends `Authorization: Bearer tok_alice`. In CI or an agent, skip `login` and set `ACME_TOKEN` instead.

## Step 7: change data

```
$ ./acme todo create --text "Write the docs" --user-id 1
{"id":"3","text":"Write the docs","done":false,"priority":null,"tags":[],"user":{"id":"1","name":"Alice","email":null,"role":"USER"},"createdAt":"2026-12-19T08:32:53Z","metadata":null}
```

The `input` argument (`NewTodo`) was flattened into one flag per field (`--text`, `--user-id`; when two fields share a name, the argument stays as a prefix and the generator prints a note). `--input-json` takes the whole object as JSON, `@file` or `-` for stdin.

Mutations named `delete*`, `remove*` or `revoke*` ask first. Without a terminal and without `--yes`, nothing is sent and the exit code is 10:

```
$ ./acme todo delete 3 < /dev/null
{"code":"confirmation_required","message":"todo delete changes data; pass --yes to run it without a terminal.","exit":10}
```

`--dry-run` prints the request it would send, with the token redacted, and sends nothing:

```
$ ./acme todo delete 3 --dry-run
{"url":"http://localhost:8081/query","operation":"deleteTodo","document":"mutation($id: ID!) { deleteTodo(id: $id) }","variables":{"id":"3"},"headers":{"Authorization":"[redacted]"},"confirm":"Run todo delete?"}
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
  done: false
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

## Step 9: sign out

```
$ ./acme logout
Signed out of http://localhost:8081 (profile default).
```

## Where to go next

- [Config reference](config-reference.md): every key, the precedence table and the exit codes.
- [Agents and scripts](agents.md): what an AI agent or a CI job can rely on.
- [Custom commands and hooks](custom-commands.md): add commands written in Go next to the generated ones.
- [Example walkthrough](example-walkthrough.md): the bigger `acme` app in [`example-commands/`](../../example-commands/README.md), with a custom command, a hook, a secret argument and error mapping.
