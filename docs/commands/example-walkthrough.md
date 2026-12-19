# Example walkthrough: example-commands

[`example-commands/`](../../example-commands/README.md) is `acme`, a command line for the mock GraphQL API in [`mockapi/`](../../mockapi/README.md), built with gqlkit-commands. It shows more than the [getting started](getting-started.md) app: the app's own root command with a `--host` flag, its own `Send` and `version` command, commands renamed and taken by position, a secret argument, confirmations, error mapping, a custom command written in Go and a hook. It is also the module's end-to-end test.

Every output below was captured from the built binary against mockapi, with stdout piped (so commands print JSON) and `ACME_TOKEN=tok_demo` set. Run the same yourself:

```sh
task mockapi:run                      # in another terminal
cd example-commands
go build -o acme .
export ACME_TOKEN=tok_demo            # acme's token; ACME_HOST or --host picks the server
./acme todo list -o table
```

Or through the Taskfile: `task example-commands:run -- todo list -o table`.

## Contents

- [The files](#the-files)
- [The config, part by part](#the-config-part-by-part)
- [main.go](#maingo)
- [Commands it gives](#commands-it-gives)
- [Reading data](#reading-data)
- [Paging](#paging)
- [The custom command](#the-custom-command)
- [The hook and the token](#the-hook-and-the-token)
- [A secret argument](#a-secret-argument)
- [Errors and exit codes](#errors-and-exit-codes)
- [Confirmations and dry runs](#confirmations-and-dry-runs)
- [For agents](#for-agents)
- [The tests](#the-tests)

## The files

| File | What it is |
|---|---|
| [`commands.config.jsonc`](../../example-commands/commands.config.jsonc) | The config. |
| [`commands.gen.json`](../../example-commands/commands.gen.json) | The command list, generated; embedded by `main.go`. |
| [`llms.txt`](../../example-commands/llms.txt) | The agent page, generated; also printed by `acme describe --llms`. |
| [`main.go`](../../example-commands/main.go) | The app: its root command with `--host`, its `version` command and `Send`; mounts the list, registers `todo stats` and the `trace` hook. |
| [`e2e_test.go`](../../example-commands/e2e_test.go) | Builds the binary and runs it against mockapi served in-process. |
| [`regression_test.go`](../../example-commands/regression_test.go) | The regression suite: help and describe goldens (`testdata/`), every command as JSON, table and `--dry-run`, the exit-code table. |

Regenerate after editing the config with `task example-commands:generate`, which runs:

```sh
gqlkit generate-commands -c ../example-commands/commands.config.jsonc -o ../example-commands
```

## The config, part by part

```jsonc
"schema": {
  "files": ["../mockapi/graph/schema.graphqls"],
  "scalars": { "DateTime": "time", "Metadata": "json", "Cursor": "string" }
},
"app": { "name": "acme", "summary": "Todos and users of the mock API" },
"operations": { "exclude": ["node"] },
```

The config has no server address and no sign-in: those are in `main.go`. The schema path is relative to the config file. `scalars` tells the flag parser what mockapi's custom scalars are. `node` (a Relay interface lookup) is left out.

```jsonc
"commands": {
  "todo": { "positional": ["id"] },
  // Nothing is paged unless the config says so: todos takes offset pages.
  "todos": { "paging": { "style": "offset" }, "output": { "columns": ["id", "text", "done", "priority", { "title": "USER", "path": ".user.name" }] } },
  "todosConnection": { "name": "todo page", "paging": false, "output": { "from": "[.edges[].node]", "columns": ["id", "text", "done", "priority", "createdAt", "metadata"] } },
  "user": { "positional": ["id"] },
  "ping": { "name": "ping" },
  "fail": { "name": "fail" },
  "search": { "name": "search", "positional": ["term"] },
  "echo": { "name": "echo", "args": { "message": { "secret": true, "doc": "the message, read from stdin" } } },
  "sum": { "name": "sum", "positional": ["a", "b"] },
  "serverInfo": { "name": "server-info" },
  "requestHeader": { "name": "request-header", "positional": ["name"] },
  "updateTodo": { "positional": ["id"] },
  "deleteTodo": { "positional": ["id"], "confirm": { "message": "Delete todo {id}?" } },
  "upsertUser": { "name": "user upsert" },
  "completeAllTodos": { "name": "todo complete-all", "confirm": { "message": "Mark every todo done?" } }
},
```

- Fields with no noun to group under (`ping`, `echo`, `sum`) are named as top-level commands.
- `todos` is paged in the offset style (its `pagination: { limit, offset }` input) and gets table columns, one of them a nested path.
- `todosConnection` would also be `todo list`; it is renamed `todo page`, its paging is off, and its table reads the connection's nodes (`output.from`): the generator never guesses either.
- `ping`, `echo`, `sum` and `server-info` have no description in the schema, so their summaries are built from the operation's name and kind ("Run the ping query").
- `upsertUser` and `completeAllTodos` start with no known verb; without a name they would be top-level `upsert-user` and `complete-all-todos` (with a note).
- `echo`'s `message` is secret: it can only come from stdin.
- `deleteTodo` and `completeAllTodos` ask because the config says so; nothing asks by its name (the summary only hints at `delete*` mutations).

```jsonc
"custom": {
  "todo stats": {
    "mode": "add",
    "summary": "Count open and done todos",
    "doc": "Reads every todo (all pages) and prints how many are open and done, per user.",
    "examples": ["acme todo stats", "acme todo stats --by-user -o yaml"],
    "args": { "flags": { "by-user": { "type": "bool", "doc": "count per user" } } }
  }
},
"hooks": {
  "before": [{ "hook": "trace", "commands": ["*"] }]
},
// fail --code CODE answers with any code, so every exit can be shown.
"errors": {
  "exact": { "MOCK_FAILURE": 1, "UNAUTHENTICATED": 3, "FORBIDDEN": 4, "CONFLICT": 6, "RATE_LIMITED": 7 },
  "segment": { "NOT_FOUND": 5 }
}
```

One custom command and one hook, both written in Go, and the error mappings: `MOCK_FAILURE` stays exit 1, a few exact codes get their exits, and any code with a `NOT_FOUND` part (`todo.NOT_FOUND`) becomes exit 5.

## main.go

```go
//go:embed commands.gen.json
var list []byte

// version is set at build time with -ldflags "-X main.version=v1.2.3".
var version = "dev"

// defaultHost is where mockapi listens (task mockapi:run).
const defaultHost = "http://localhost:8081"

func main() {
	os.Exit(newApp(os.Getenv, commands.Options{}).Run(os.Args[1:]))
}

// newApp builds the app. getenv and opts are for tests (streams, terminal).
func newApp(getenv func(string) string, opts commands.Options) *commands.App {
	root := &cobra.Command{Use: "acme", Short: "Todos and users of the mock API", Version: version}
	root.PersistentFlags().String("host", "", "server URL (also ACME_HOST; default "+defaultHost+")")
	root.AddCommand(&cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), "acme", version)
			return err
		},
	})
	opts.Send = sender(getenv)
	opts.Version = version
	app := commands.MustMount(root, list, opts)
	app.Add("todo stats", todoStats)
	app.Hook("trace", trace(getenv, app))
	return app
}
```

The app owns the root command, the persistent `--host` flag (with `ACME_HOST` and a default), the `version` command, and `sender`: a small `Send` built on `commands.HTTPSender` that reads `--host` from the running command and adds `Authorization: Bearer $ACME_TOKEN` and `X-Acme-Client`. The token comes only from the env var; there is no token flag. `newApp` is split out of `main` so the tests can build the same app with test streams and env. The sender, the handler and the hook are in [custom commands](custom-commands.md#mount-the-app-and-the-runner).

## Commands it gives

```
$ acme --help
Todos and users of the mock API

Usage:
  acme [command]

Available Commands:
  api            Raw API calls for what the commands do not cover
  completion     Generate the autocompletion script for the specified shell
  describe       Describe every command (or one) for people and AI agents
  echo           Run the echo query
  fail           Always fails: resolves to null and adds a GraphQL error carrying extensions.code.
  help           Help about any command
  ping           Run the ping query
  request-header Echoes the named HTTP request header (case-insensitive), or null when the request did not send it.
  search         List search results
  server-info    Run the server info query
  sum            Run the sum query
  todo           Commands for todo
  user           Commands for user
  version        Print the version

Flags:
  -h, --help          help for acme
      --host string   server URL (also ACME_HOST; default http://localhost:8081)
  -v, --version       version for acme

Use "acme [command] --help" for more information about a command.
```

`describe` and `api` come from the runner; `version`, `--host` and `--version` are the app's; `completion` and `help` are cobra's. The root has no translation flags: they are on each generated command.

A summary is the first sentence of the field's description in the schema, with wrapped lines joined; a field without a description gets one built from its name and kind ("Run the sum query", "List search results", "Create a todo"). Set `commands.<field>.summary` to write your own.

```
$ acme todo --help
Commands for todo

Usage:
  acme todo [flags]
  acme todo [command]

Available Commands:
  complete-all Complete all todos
  create       Create a todo
  delete       Delete a todo
  get          Get a todo
  list         List todos
  page         List todos
  stats        Count open and done todos
  update       Update a todo

Flags:
      --all             follow every page
      --dry-run         print the request and send nothing
  -h, --help            help for todo
      --jq string       jq expression over the answer
      --json            compact JSON (same as -o json)
      --limit int       stop after N items
      --no-headers      tables without a header row
  -o, --output string   output format: json, table, yaml
      --select string   GraphQL selection that replaces the default

Global Flags:
      --host string   server URL (also ACME_HOST; default http://localhost:8081)

Use "acme todo [command] --help" for more information about a command.
```

A bare group runs its list command (the `naming.queryList` verb), so `acme todo` is the same as `acme todo list` and takes its translation flags. The app's `--host` shows under "Global Flags". Flags show their kind in help, and input objects are flattened into one flag per field, without the argument's name:

```
$ acme todo list --help
List todos

Usage:
  acme todo list [flags]

Flags:
      --all                      follow every page
      --done                     
      --dry-run                  print the request and send nothing
      --filter-json string       The whole TodoFilter; field flags override its fields (JSON, @file or -)
      --has-tag string           
  -h, --help                     help for list
      --jq string                jq expression over the answer
      --json                     compact JSON (same as -o json)
      --limit int                stop after N items
      --min-priority int         
      --no-headers               tables without a header row
      --offset int               
  -o, --output string            output format: json, table, yaml
      --pagination-json string   The whole PaginationInput; field flags override its fields (JSON, @file or -)
      --select string            GraphQL selection that replaces the default
      --text-contains string

Global Flags:
      --host string   server URL (also ACME_HOST; default http://localhost:8081)
```

`pagination.limit` is the page size of a paged command whose flag would be `--limit`, so `--limit` fills it: one flag. On `todo page` (not paged) the same field is the API's own `--limit`, sent as given.

An enum argument lists its choices in help:

```
$ acme user upsert --help
Upsert a user

Usage:
  acme user upsert [flags]

Flags:
      --dry-run         print the request and send nothing
      --email string    
  -h, --help            help for upsert
      --id string       
      --jq string       jq expression over the answer
      --json            compact JSON (same as -o json)
      --name string     (required)
      --no-headers      tables without a header row
  -o, --output string   output format: json, table, yaml
      --role string     (one of ADMIN|USER|GUEST)
      --select string   GraphQL selection that replaces the default

Global Flags:
      --host string   server URL (also ACME_HOST; default http://localhost:8081)
```

`--all` and `--limit` are only on paged commands, `--yes` on commands that confirm, `--show-secrets` where the answer has secret fields, `--no-headers` and `--select` where the answer has fields (`ping` has neither). Every help page is pinned in [`testdata/help/`](../../example-commands/testdata/help).

## Reading data

```
$ acme ping
"pong from gqlgenapi"
```

```
$ acme sum 2 3
5
```

```
$ acme todo list -o table
ID  TEXT                    DONE   PRIORITY  USER
1   Try the ping query      false            Alice
2   Create your first todo  false            Bob
```

```
$ acme todo get 1
{"id":"1","text":"Try the ping query","done":false,"priority":null,"tags":["demo","ping"],"user":{"id":"1","name":"Alice","email":null,"role":"USER"},"createdAt":"2025-01-15T09:30:00Z","metadata":{"priority_label":"low","source":"seed"}}
```

```
$ acme todo list --jq '.[] | {id, user: .user.name}'
{"id":"1","user":"Alice"}
{"id":"2","user":"Bob"}
```

```
$ acme search alice
[{"__typename":"User","id":"1","name":"Alice","email":null,"role":"USER"}]
```

`search` returns a union; the generated selection asks for `__typename` and each member's fields.

A single nullable object that comes back `null` is exit 5:

```
$ acme todo get 99
{"code":"not_found","message":"todo get found nothing","exit":5}
```

## Paging

`todos` takes a `pagination: { limit, offset }` input and the config pages it in the offset style (`"paging": { "style": "offset" }`; the parts are found by the offset names, `pagination.limit` and `pagination.offset`). See [Paging](paging.md) for the other styles. Without `--all` one page comes back; with `--all` the runner follows the pages and, in a pipe, prints one JSON object per line:

```
$ acme todo list --all
{"id":"1","text":"Try the ping query","done":false,"priority":null,"tags":["demo","ping"],"user":{"id":"1","name":"Alice","email":null,"role":"USER"},"createdAt":"2025-01-15T09:30:00Z","metadata":{"priority_label":"low","source":"seed"}}
{"id":"2","text":"Create your first todo","done":false,"priority":null,"tags":["demo"],"user":{"id":"2","name":"Bob","email":null,"role":"ADMIN"},"createdAt":"2025-01-16T14:00:00Z","metadata":null}
```

```
$ acme todo list --all --limit 1
{"id":"1","text":"Try the ping query","done":false,"priority":null,"tags":["demo","ping"],"user":{"id":"1","name":"Alice","email":null,"role":"USER"},"createdAt":"2025-01-15T09:30:00Z","metadata":{"priority_label":"low","source":"seed"}}
```

## The custom command

`todo stats` pages through `todo list` with `c.Call` (through the same `Send`) and prints through the selected format:

```
$ acme todo stats
{"open":2,"done":0}
```

```
$ acme todo stats --by-user -o yaml
Alice:
  open: 1
  done: 0
Bob:
  open: 1
  done: 0
```

A table of an object whose values are objects prints one row per key, with a `KEY` column:

```
$ acme todo stats --by-user -o table
KEY    OPEN  DONE
Alice  1     0
Bob    1     0
```

It is listed like any generated command, with `"kind": "custom"`:

```
$ acme describe --json todo stats
{"app":"acme","version":"dev","command":{"name":"todo stats","kind":"custom","custom":{"mode":"add","flags":{"by-user":{"type":"bool","doc":"count per user"}}},"summary":"Count open and done todos","doc":"Reads every todo (all pages) and prints how many are open and done, per user.","examples":["acme todo stats","acme todo stats --by-user -o yaml"],"flags":[{"flag":"by-user","kind":"bool","doc":"count per user"}],"confirm":null,"output":{"formats":["json","table","yaml"]}},"exitCodes":{"0":"ok","1":"api_error","2":"usage","3":"unauthenticated","4":"forbidden","5":"not_found","6":"conflict","7":"rate_limited","8":"unavailable","9":"schema_mismatch","10":"confirmation_required","11":"partial","130":"interrupted"}}
```

## The hook and the token

mockapi's `requestHeader` field echoes a request header, which makes acme's `Send` visible. The token from `ACME_TOKEN` arrives as a bearer token, and the client header carries the build's version:

```
$ acme request-header Authorization
"Bearer tok_demo"
```

```
$ acme request-header X-Acme-Client
"acme-cli/dev"
```

The `trace` hook prints each request's command, document and variables on stderr when `ACME_TRACE=1` is set. A hook gets a redacted copy of the variables, so the secret never shows:

```
$ echo s3cret | ACME_TRACE=1 acme echo --message-stdin
{"command":"echo","document":"query($message: String!) { echo(message: $message) }","variables":{"message":"[redacted]"}}
"s3cret"
```

The first line went to stderr, the answer to stdout. The host comes from `--host`, else `ACME_HOST`, else `http://localhost:8081`; a server that cannot be reached is exit 8:

```
$ acme --host http://127.0.0.1:1 ping
{"code":"unavailable","message":"Post \"http://127.0.0.1:1/query\": dial tcp 127.0.0.1:1: connect: connection refused","exit":8}
```

## A secret argument

`echo`'s `message` is marked secret, so it has no value flag, only `--message-stdin`:

```
$ echo "hello from stdin" | acme echo --message-stdin
"hello from stdin"
```

```
$ acme echo --message "in argv"
{"code":"usage","message":"--message is secret and cannot be given on the command line; use --message-stdin or run on a terminal to be asked.","exit":2}
```

The refused value is not repeated in the error.

## Errors and exit codes

mockapi's `fail` field always fails, with a code you choose. The default code `MOCK_FAILURE` maps to exit 1:

```
$ acme fail
{"code":"MOCK_FAILURE","message":"fail called","exit":1,"path":["fail"]}
```

`todo.NOT_FOUND` matches the `NOT_FOUND` segment mapping, so the exit is 5:

```
$ acme fail --code todo.NOT_FOUND --message "no such todo"
{"code":"todo.NOT_FOUND","message":"no such todo","exit":5,"path":["fail"]}
```

A field the server does not know is exit 9, here through `--select`:

```
$ acme todo list --select 'id nope'
{"code":"GRAPHQL_VALIDATION_FAILED","message":"Cannot query field \"nope\" on type \"Todo\". Did you mean \"done\"?","exit":9}
```

A bad positional value is caught before anything is sent:

```
$ acme sum 2 x
{"code":"usage","message":"B takes a whole number","exit":2}
```

## Confirmations and dry runs

Without a terminal and without `--yes`, `todo delete` sends nothing and exits 10:

```
$ acme todo delete 1
{"code":"confirmation_required","message":"todo delete changes data; pass --yes to run it without a terminal.","exit":10}
```

`--dry-run` shows the GraphQL request it would hand to `Send` and the question it would ask; `Send` is not called, so there is no URL and no header in it:

```
$ acme todo complete-all --dry-run
{"operation":"completeAllTodos","kind":"mutation","document":"mutation { completeAllTodos }","variables":{},"confirm":"Mark every todo done?"}
```

```
$ acme todo create --text dry --user-id 1 --dry-run
{"operation":"createTodo","kind":"mutation","document":"mutation($input: NewTodo!) { createTodo(input: $input) { id text done priority tags user { id name email role } createdAt metadata } }","variables":{"input":{"text":"dry","userId":"1"}}}
```

Nothing was created, and nothing was deleted, until `--yes`:

```
$ acme todo list --jq length
2
$ acme todo delete 1 --yes
true
$ acme todo list --jq length
1
```

## For agents

`acme describe --json` lists every command above with its flags and the exit codes, and `acme describe --llms` prints [`llms.txt`](../../example-commands/llms.txt). The rules an agent can rely on are in [Agents and scripts](agents.md).

## The tests

`task example-commands:test` runs the example's tests; `task commands:test` (from the repo root) runs the whole commands regression suite: the generator goldens, the `generate-commands` tests, the runner tests, the acme tests below and short fuzz runs. `task commands:fuzz FUZZTIME=5m` fuzzes longer. No live server is needed: the tests serve mockapi in-process on a random port.

- `TestEndToEnd` builds the binary (with `-ldflags -X main.version=v9.9.9`) and runs it: ping, the token and client headers from `Send`, paging with `--all` and `--limit`, `todo stats` against `todo list`, the secret from stdin and the refused one, the error mappings, exit 10, `--dry-run`, delete with `--yes`, `describe --json` and `describe --llms` against the committed `llms.txt`.
- `TestHelpGolden` pins `--help` of the root, every group, every command and every built-in in [`testdata/help/`](../../example-commands/testdata/help); no command may be without a summary.
- `TestDescribeGolden` pins `describe --json`, the contract agents read.
- `TestEveryCommandEveryOutput` runs every command as JSON, as a table and with `--dry-run` (nothing sent, no token in the output) on a fresh mockapi.
- `TestTables` pins table shapes, and `TestExitCodes` is the exit-code table: each documented exit with a command that produces it.
- `TestCommandListFresh` fails when `commands.gen.json` or `llms.txt` is stale.
- `TestRegistrations` runs the start-up check: every custom command and hook the config declares is registered in Go, and nothing else is.

The last two are the pattern every app should copy; see [the start-up check and the staleness test](custom-commands.md#the-start-up-check-and-the-staleness-test).
