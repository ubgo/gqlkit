# Example walkthrough: example-commands

[`example-commands/`](../../example-commands/README.md) is `acme`, a command line for the mock GraphQL API in [`mockapi/`](../../mockapi/README.md), built with gqlkit-commands. It shows more than the [getting started](getting-started.md) app: commands renamed and taken by position, a secret argument, confirmations, error mapping, a custom command written in Go and a hook. It is also the module's end-to-end test.

Every output below was captured from the built binary against mockapi, with stdout piped (so commands print JSON) and `ACME_TOKEN=tok_demo` set. Run the same yourself:

```sh
task mockapi:run                      # in another terminal
cd example-commands
go build -o acme .
export ACME_TOKEN=tok_demo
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
| [`main.go`](../../example-commands/main.go) | Embeds the list, registers `todo stats` and the `client-tag` hook. |
| [`e2e_test.go`](../../example-commands/e2e_test.go) | Builds the binary and runs it against mockapi served in-process. |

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
"app": { "name": "acme", "summary": "Todos and users of the mock API", "envPrefix": "ACME" },
"server": { "host": "http://localhost:8081", "path": "/query" },
"operations": { "exclude": ["node"] },
```

The schema path is relative to the config file. `scalars` tells the flag parser what mockapi's custom scalars are. `node` (a Relay interface lookup) is left out.

```jsonc
"commands": {
  "todo": { "positional": ["id"] },
  "todos": { "output": { "columns": ["id", "text", "done", "priority", { "title": "USER", "path": ".user.name" }] } },
  "todosConnection": { "name": "todo page", "paging": false },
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
- `todos` gets table columns, one of them a nested path.
- `todosConnection` would also be `todo list`; it is renamed `todo page` and its paging is turned off.
- `upsertUser` and `completeAllTodos` start with no known verb, so they need a name (generation fails without one).
- `echo`'s `message` is secret: it can only come from stdin.
- `deleteTodo` would ask anyway (its name starts with `delete`); the config sets the question. `completeAllTodos` asks because the config says so.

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
  "before": [{ "hook": "client-tag", "commands": ["*"] }]
},
"errors": { "exact": { "MOCK_FAILURE": 1 }, "segment": { "NOT_FOUND": 5 } }
```

One custom command and one hook, both written in Go, and two error mappings: `MOCK_FAILURE` stays exit 1, and any code with a `NOT_FOUND` part (`todo.NOT_FOUND`) becomes exit 5.

## main.go

```go
//go:embed commands.gen.json
var list []byte

// version is set at build time with -ldflags "-X main.version=v1.2.3".
var version = "dev"

func main() {
	os.Exit(newApp().Run(os.Args[1:]))
}

// newApp builds the app; tests pass options (streams, env, keychain).
func newApp(opts ...commands.Option) *commands.App {
	app := commands.New(list, append([]commands.Option{commands.WithVersion(version)}, opts...)...)
	app.Add("todo stats", todoStats)
	app.Hook("client-tag", clientTag)
	return app
}
```

`newApp` is split out of `main` so the tests can build the same app with test streams, env and keychain. The handler and the hook are in [custom commands](custom-commands.md#add-a-command).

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
  echo           
  fail           Always fails: resolves to null and adds a GraphQL error carrying extensions.code.
  login          Sign in and save the login in the keychain (or a 0600 file)
  logout         Forget the saved login of the profile
  ping           
  profile        List, show, choose and edit saved profiles
  request-header Echoes the named HTTP request header (case-insensitive), or null when the request did not send it.
  search         
  server-info    
  sum            
  todo           Commands for todo
  user           Commands for user
  version        Print the version
```

A summary is the first sentence of the field's description in the schema, with wrapped lines joined; fields without a description have none. Set `commands.<field>.summary` to write one.

```
$ acme todo --help
Commands for todo

Usage:
  acme todo [flags]
  acme todo [command]

Available Commands:
  complete-all 
  create       
  delete       
  get          
  list         
  page         
  stats        Count open and done todos
  update       
```

A bare group runs its list command (the `naming.queryList` verb), so `acme todo` is the same as `acme todo list`. Flags show their kind in help, and input objects are flattened into field flags:

```
$ acme todo list --help
Usage:
  acme todo list [flags]

Flags:
      --filter-done                   
      --filter-has-tag string         
      --filter-json string            The whole TodoFilter as JSON, a file path or - for stdin; field flags override its fields (JSON, @file or -)
      --filter-min-priority int       
      --filter-text-contains string   
      --pagination-json string        The whole PaginationInput as JSON, a file path or - for stdin; field flags override its fields (JSON, @file or -)
      --pagination-limit int          
      --pagination-offset int
```

An enum argument lists its choices in help:

```
$ acme user upsert --help
Usage:
  acme user upsert [flags]

Flags:
      --email string   
      --id string      
      --name string    (required)
      --role string    (one of ADMIN|USER|GUEST)
```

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

## Paging

`todos` takes a `pagination: { limit, offset }` input, so the generator found offset paging (`pagination.limit`, `pagination.offset`). Without `--all` one page comes back; with `--all` the runner follows the pages and, in a pipe, prints one JSON object per line:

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

`todo stats` pages through `todo list` with `ctx.Call` and prints through the selected format:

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

mockapi's `requestHeader` field echoes a request header, which makes both visible. The token from `ACME_TOKEN` arrives as a bearer token, and the `client-tag` hook adds its header with the build's version:

```
$ acme request-header Authorization
"Bearer tok_demo"
```

```
$ acme request-header X-Acme-Client
"acme-cli/dev"
```

`--trace` shows every header the request carried, with the token redacted:

```
$ echo s3cret | acme echo --message-stdin --trace
{"document":"query($message: String!) { echo(message: $message) }","headers":{"Accept":"application/json","Authorization":"[redacted]","Content-Type":"application/json","User-Agent":"acme/dev gqlkit-commands/0.1.0","X-Acme-Client":"acme-cli/dev"},"variables":{"message":"[redacted]"}}
POST http://localhost:8081/query -> 200 (26 B, 2ms)
"s3cret"
```

The first two lines went to stderr, the answer to stdout.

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

`--dry-run` shows the request and the question it would ask:

```
$ acme todo complete-all --dry-run
{"url":"http://localhost:8081/query","operation":"completeAllTodos","document":"mutation { completeAllTodos }","variables":{},"headers":{"Authorization":"[redacted]"},"confirm":"Mark every todo done?"}
```

```
$ acme todo create --input-text dry --input-user-id 1 --dry-run
{"url":"http://localhost:8081/query","operation":"createTodo","document":"mutation($input: NewTodo!) { createTodo(input: $input) { id text done priority tags user { id name email role } createdAt metadata } }","variables":{"input":{"text":"dry","userId":"1"}},"headers":{"Authorization":"[redacted]"}}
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

`task example-commands:test` runs [`e2e_test.go`](../../example-commands/e2e_test.go). No live server is needed: the test serves mockapi in-process on a random port.

- `TestEndToEnd` builds the binary (with `-ldflags -X main.version=v9.9.9`) and runs it with a temporary `HOME`: ping, the token and hook headers, paging with `--all` and `--limit`, `todo stats` against `todo list`, the secret from stdin and the refused one, the two error mappings, exit 10, `--dry-run`, delete with `--yes`, `describe --json` and `describe --llms` against the committed `llms.txt`.
- `TestLoginSavesAndUsesToken` runs `login --token-stdin`, a call with the saved token and `logout` in-process with an in-memory keychain, so the real OS keychain is never touched.
- `TestCommandListFresh` fails when `commands.gen.json` or `llms.txt` is stale.
- `TestRegistrations` runs the start-up check: every custom command and hook the config declares is registered in Go, and nothing else is.

The last two are the pattern every app should copy; see [the start-up check and the staleness test](custom-commands.md#the-start-up-check-and-the-staleness-test).
