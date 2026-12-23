# Example walkthrough: examples/commands/acme

[`examples/commands/acme/`](../../examples/commands/acme/README.md) is `acme`, a command line for the mock API in [`mockapi/`](../../mockapi/README.md). Beyond the [getting started](getting-started.md) app it has a `--host` flag, its own `Send` and `version` command, a secret argument, arguments shaped into friendlier flags, error mapping with an exit code of its own, a custom command and a hook. Read it when your app needs more than the getting-started program: each section shows one piece, its code and what it prints. It is also the module's end-to-end test.

## Before you start

Read [getting started](getting-started.md) first. Every output below is real, with stdout piped and `ACME_TOKEN=tok_demo` set; the example's tests run each command on this page against mockapi and compare the output with the page:

```sh
task mockapi:run                      # in another terminal
cd examples/commands/acme
go build -o acme .
export ACME_TOKEN=tok_demo            # acme's token; ACME_HOST or --host picks the server
./acme todo list -o table
```

Or `task examples:commands:acme:run -- todo list -o table`.

## Contents

- [The files](#the-files)
- [gen/main.go, part by part](#genmaingo-part-by-part)
- [main.go](#maingo)
- [Commands it gives](#commands-it-gives)
- [Reading data](#reading-data)
- [Paging](#paging)
- [The custom command](#the-custom-command)
- [The hook and the token](#the-hook-and-the-token)
- [A secret argument](#a-secret-argument)
- [Inputs: files, switches and defaults](#inputs-files-switches-and-defaults)
- [Errors and exit codes](#errors-and-exit-codes)
- [Confirmations and dry runs](#confirmations-and-dry-runs)
- [For agents](#for-agents)
- [The tests](#the-tests)
- [Try it](#try-it)
- [Pitfalls](#pitfalls)
- [Related](#related)

## The files

| File | What it is |
|---|---|
| [`gen/main.go`](../../examples/commands/acme/gen/main.go) | The generator program: `Config`, a `Filter`, five hooks and one template override, plus two hooks only the tests add. |
| [`gen/main_test.go`](../../examples/commands/acme/gen/main_test.go) | The freshness test. |
| [`gen/variants_test.go`](../../examples/commands/acme/gen/variants_test.go) | Builds the list with one more hook and runs this page's blocks for it. |
| [`cmdlist/commands_gen.go`](../../examples/commands/acme/cmdlist/commands_gen.go) | The generated command list. |
| [`cmdlist/llms.txt`](../../examples/commands/acme/cmdlist/llms.txt) | The generated agent page. |
| [`main.go`](../../examples/commands/acme/main.go) | The app. |
| [`e2e_test.go`](../../examples/commands/acme/e2e_test.go) | Builds the binary and runs it against mockapi served in-process. |
| [`regression_test.go`](../../examples/commands/acme/regression_test.go) | Help and describe goldens, every command in every output, the exit codes. |
| [`guide_test.go`](../../examples/commands/acme/guide_test.go) | Runs every command of this page and of [Agents and scripts](agents.md) and compares the output with the page. |

Regenerate after editing `gen/main.go` or the schema with `task examples:commands:acme:generate` (`go run ./gen`).

## gen/main.go, part by part

[`gen/main.go`](../../examples/commands/acme/gen/main.go) has the shape of [the one in getting started](getting-started.md#step-2--write-genmaingo), split into five hooks:

- **Config.** `GroupVerb` naming; `Scalars` maps mockapi's `DateTime` and `Metadata`. The config takes the folder as an argument: `.` for `go run ./gen`, `..` from the freshness test in `gen/`.
- **Filter.** `node(id)` is Relay plumbing, not a command anyone types.
- **Hook `app`**, the list-wide settings: the name and summary, the error mappings (`MOCK_FAILURE` stays exit 1, a few exact codes get their exits, any code with a `NOT_FOUND` part is exit 5), the `trace` hook on every command, and the custom command `todo stats`.
- **Hook `names`.** `ping`, `echo` and `sum` are top-level commands. `todosConnection` would also be `todo list`, so it is `todo page`. `upsertUser` and `completeAllTodos` have no known verb, so they are named `user upsert` and `todo complete-all`. Ids, search terms and numbers are taken by position (`acme sum 2 3`).
- **Hook `behaviour`.** `todos` is paged (offset style) with table columns, one a nested path (`USER=.user.name`). `todo page` stays unpaged and its table reads the connection's nodes (`Output.From`). `echo`'s `message` is secret. `deleteTodo` and `completeAllTodos` ask first.
- **Hook `inputs`.** Friendlier flags: a file argument, an inverted switch, a default the app sends, a short flag, a flag kept out of help, comma lists ([Inputs](#inputs-files-switches-and-defaults)).
- **Hook `errorCodes`.** HTTP 404 becomes acme's own exit 70 with a name and a message ([Errors](#errors-and-exit-codes)).

The template override replaces the built-in `header` block, so the generated file gets a package comment:

<!-- ds:block id=header-686qr8zv -->
**header** · [`examples/commands/acme/gen/main.go:215-222`](../../examples/commands/acme/gen/main.go#L215-L222)

```go
`{{define "header"}}// Code generated by gqlkit commandgen. DO NOT EDIT.

// Package {{.Package}} is acme's command list, generated by ../gen from the
// mockapi schema; commands.Mount mounts it under acme's root command.
package {{.Package}}

import "github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
{{end}}`
```
<!-- /ds:block hash=d5bcb6 -->

## main.go

[`main.go`](../../examples/commands/acme/main.go) is one screen: `newApp` builds the root command with `--host` and `version`, mounts the list, and registers the `todo stats` handler and the `trace` hook; tests build the same app with their own streams. Its code is in [the runner in Go](runner.md#mount-the-app-and-the-runner). The host comes from `--host`, else `ACME_HOST`, else `http://localhost:8081`; the token only from `ACME_TOKEN`; every request carries an `X-Acme-Client` header.

## Commands it gives

```console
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

`describe` and `api` come from the runner; `version`, `--host` and `--version` are the app's; `completion` and `help` are cobra's. A summary is the first sentence of the schema description, else built from the name ("Run the sum query").

A bare group runs its list command (`ListVerb`) with the same flags: `acme todo --min-priority 2` is `acme todo list --min-priority 2`. Input objects are flattened into one flag per field:

```console
$ acme todo list --help
List todos

Usage:
  acme todo list [flags]

Flags:
      --all                      follow every page
      --dry-run                  print the request and send nothing
      --filter-json string       The whole TodoFilter; field flags override its fields (JSON, @file or -)
      --has-tag string           
  -h, --help                     help for list
      --jq string                jq expression over the answer
      --json                     compact JSON (same as -o json)
      --limit int                page size and stop: API argument pagination.limit, default 10
      --min-priority int         
      --no-headers               tables without a header row
      --offset int               (default 0)
      --open                     only todos not done (the opposite of filter.done: --open sends false and --open=false sends true)
  -o, --output string            output format: json, table, yaml
      --pagination-json string   The whole PaginationInput; field flags override its fields (JSON, @file or -)
      --select string            GraphQL selection that replaces the default
      --text-contains string

Global Flags:
      --host string   server URL (also ACME_HOST; default http://localhost:8081)
```

`--limit` fills `pagination.limit`. On `todo page` (not paged) the same field is the API's own `--limit`.

An enum argument lists its choices in help (`--role string   (one of ADMIN|USER|GUEST)`). `--all` and `--limit` are only on paged commands, `--yes` on commands that confirm, `--show-secrets` where the answer has secret fields, `--select` where the answer has fields and `--no-headers` where a table of rows is possible (`ping` has neither). Every help page is pinned in [`testdata/help/`](../../examples/commands/acme/testdata/help).

## Reading data

```console
$ acme ping
"pong from gqlgenapi"
```

```console
$ acme sum 2 3
5
```

```console
$ acme todo list -o table
ID  TEXT                    DONE   PRIORITY  USER
1   Try the ping query      false            Alice
2   Create your first todo  false            Bob
```

`--no-headers` drops the header row, for a script that reads a table (the empty column is `EMAIL`):

```console
$ acme user list -o table --no-headers
1  Alice    USER
2  Bob      ADMIN
```

```console
$ acme todo get 1
{"id":"1","text":"Try the ping query","done":false,"priority":null,"tags":["demo","ping"],"user":{"id":"1","name":"Alice","email":null,"role":"USER"},"createdAt":"2025-01-15T09:30:00Z","metadata":{"priority_label":"low","source":"seed"}}
```

```console
$ acme todo list --jq '.[] | {id, user: .user.name}'
{"id":"1","user":"Alice"}
{"id":"2","user":"Bob"}
```

```console
$ acme search alice
[{"__typename":"User","id":"1","name":"Alice","email":null,"role":"USER"}]
```

`search` returns a union; the selection asks for `__typename` and each member's fields (a field two members type differently is aliased `<Member>_<field>`).

A single nullable object that comes back `null` is exit 5:

```console
$ acme todo get 99
{"code":"not_found","message":"todo get found nothing","exit":5}
```

## Paging

A hook pages `todos` in the offset style ([Paging](paging.md)). In a pipe `--all` prints one JSON object per line:

```console
$ acme todo list --all
{"id":"1","text":"Try the ping query","done":false,"priority":null,"tags":["demo","ping"],"user":{"id":"1","name":"Alice","email":null,"role":"USER"},"createdAt":"2025-01-15T09:30:00Z","metadata":{"priority_label":"low","source":"seed"}}
{"id":"2","text":"Create your first todo","done":false,"priority":null,"tags":["demo"],"user":{"id":"2","name":"Bob","email":null,"role":"ADMIN"},"createdAt":"2025-01-16T14:00:00Z","metadata":null}
```

## The custom command

`todo stats` reads every page of `todo list` with `c.CallAll` ([its code](runner.md#add-a-command)) and prints through the selected format:

```console
$ acme todo stats
{"open":2,"done":0}
```

```console
$ acme todo stats --by-user -o yaml
Alice:
  open: 1
  done: 0
Bob:
  open: 1
  done: 0
```

As a table, an object of objects is one row per key:

```console
$ acme todo stats --by-user -o table
KEY    OPEN  DONE
Alice  1     0
Bob    1     0
```

It is listed like any generated command, with `"kind": "custom"` ([describe output](agents.md#discover-commands-with-describe)).

## The hook and the token

mockapi's `requestHeader` echoes a request header, which makes acme's `Send` visible:

```console
$ acme request-header Authorization
"Bearer tok_demo"
```

```console
$ acme request-header X-Acme-Client
"acme-cli/dev"
```

With `ACME_TRACE=1` the `trace` hook prints each request on stderr; a hook gets a redacted copy of the variables:

```console
$ echo s3cret | ACME_TRACE=1 acme echo --message-stdin
{"command":"echo","document":"query($message: String!) { echo(message: $message) }","variables":{"message":"[redacted]"}}
"s3cret"
```

The first line went to stderr; the server got the value. A server that cannot be reached is exit 8; the address from argv is hidden:

```console
$ acme --host http://127.0.0.1:1 ping
{"code":"unavailable","message":"failed to execute request: Post \"(not shown):1/query\": dial tcp (not shown):1: connect: connection refused","exit":8}
```

## A secret argument

`echo`'s `message` is marked secret, so it has no value flag, only `--message-stdin`:

```console
$ echo "hello from stdin" | acme echo --message-stdin
"hello from stdin"
```

A value on the command line is refused; see [Secrets](agents.md#secrets).

## Inputs: files, switches and defaults

The generator makes one flag per argument, named after it. The `inputs` hook changes how some of them read:

<!-- ds:block id=inputs-5a9zjvkd -->
**inputs** · [`examples/commands/acme/gen/main.go:143-169`](../../examples/commands/acme/gen/main.go#L143-L169)

```go
func inputs(m *commandgen.Model) error {
	// --tags docs,demo is two tags (by default only enum lists split).
	m.Flags.Lists.Comma = commandspec.CommaAll
	return errors.Join(
		m.Edit("updateTodo", func(c *commandspec.Command) error {
			text := c.Arg("input.text")
			text.File, text.Flag, text.Doc = true, "text-file", "the new text, read from a file"
			return nil
		}),
		m.Edit("todos", func(c *commandspec.Command) error {
			// --open sends done: false.
			done := c.Arg("filter.done")
			done.Invert, done.Doc = &commandspec.Invert{Flag: "open"}, "only todos not done"
			return nil
		}),
		m.Edit("upsertUser", func(c *commandspec.Command) error {
			// A default a hook sets is sent (the generator sets
			// SendDefault); the schema's USER was only shown.
			c.Arg("role").Default = "GUEST"
			c.Arg("name").Short = "n"
			// --id still updates a user; help shows only what a new
			// user needs.
			c.Arg("id").HiddenFlag = true
			return nil
		}),
	)
}
```
<!-- /ds:block hash=9afe55 -->

`Arg.File` makes a flag take a path, or `-` for stdin, and send the file's text. `--dry-run` shows what would be sent:

```console
$ echo "Tried the ping query" | acme todo update 1 --text-file - --dry-run
{"operation":"updateTodo","kind":"mutation","document":"mutation($id: ID!, $input: UpdateTodoInput!) { updateTodo(id: $id, input: $input) { id text done priority tags user { id name email role } createdAt metadata } }","variables":{"id":"1","input":{"text":"Tried the ping query\n"}}}
```

The file's text is sent as it is, last newline included. A JSON flag (`--filter-json`, `--input-json`) takes the same `-`, or `@path` (`List.Flags.FileRef`, `@` by default):

```console
$ echo '{"hasTag": "ping"}' | acme todo list --filter-json - --jq '.[].text'
"Try the ping query"
```

`Arg.Invert` is a switch that sends the opposite of its value: `--open` sends `done: false`, `--open=false` sends `done: true`, and no flag sends nothing:

```console
$ acme todo list --open --dry-run
{"operation":"todos","kind":"query","document":"query($filter: TodoFilter, $pagination: PaginationInput) { todos(filter: $filter, pagination: $pagination) { id text done priority tags user { id name email role } createdAt metadata } }","variables":{"filter":{"done":false}}}
```

A default a hook sets is sent when the flag is not given (`Arg.SendDefault`); a schema default, like `role`'s `USER`, is left to the server. Help prints both; `--dry-run` shows what is sent. A required argument with a default is no longer marked required (`Arg.Needed`). `Arg.Short` gives `-n`, and `Arg.HiddenFlag` keeps `--id` working while help and `llms.txt` leave it out (`describe --json` lists it as hidden):

```console
$ acme user upsert --help
Upsert a user

Usage:
  acme user upsert [flags]

Flags:
      --dry-run         print the request and send nothing
      --email string    
  -h, --help            help for upsert
      --jq string       jq expression over the answer
      --json            compact JSON (same as -o json)
  -n, --name string     (required)
      --no-headers      tables without a header row
  -o, --output string   output format: json, table, yaml
      --role string     (one of ADMIN|USER|GUEST; default GUEST)
      --select string   GraphQL selection that replaces the default

Global Flags:
      --host string   server URL (also ACME_HOST; default http://localhost:8081)
$ acme user upsert -n Carol --dry-run
{"operation":"upsertUser","kind":"mutation","document":"mutation($id: ID, $name: String!, $email: String, $role: Role = USER) { upsertUser(id: $id, name: $name, email: $email, role: $role) { id name email role } }","variables":{"name":"Carol","role":"GUEST"}}
```

Three list-wide settings parse flag text (`List.Flags`). `Enums.CaseInsensitive` (on by default) takes `--role admin` for `ADMIN`. `Lists.Comma` says which list flags also split at commas: `enums` (the default), `all` (acme's setting) or `none`; list flags repeat too (`--tags a --tags b`). `Time.Relative` (on by default) lets a time or date argument take an age such as `24h` or `7d` (the past; `+7d` is [ahead](../choosing/commands-time-arguments.md)); mockapi has no time argument, so acme cannot show it ([generator reference](generator.md#list-wide-settings)).

```console
$ acme user upsert -n Dave --role admin --jq .role
"ADMIN"
$ acme todo create --text "Write the docs" --user-id 1 --tags docs,demo --dry-run
{"operation":"createTodo","kind":"mutation","document":"mutation($input: NewTodo!) { createTodo(input: $input) { id text done priority tags user { id name email role } createdAt metadata } }","variables":{"input":{"tags":["docs","demo"],"text":"Write the docs","userId":"1"}}}
```

`Arg.Bool` maps a switch to two values of a string or enum argument: `--admin` sends `True`, `--admin=false` sends `False`, and no flag sends the default, as for any argument. acme keeps `--role`; the test builds a variant with this hook:

<!-- ds:block id=adminswitch-nfgm6yc6 -->
**adminSwitch** · [`examples/commands/acme/gen/main.go:203-210`](../../examples/commands/acme/gen/main.go#L203-L210)

```go
func adminSwitch(m *commandgen.Model) error {
	return m.Edit("upsertUser", func(c *commandspec.Command) error {
		role := c.Arg("role")
		role.Bool = &commandspec.BoolMap{Flag: "admin", True: "ADMIN", False: "USER"}
		role.Doc = "make the user an admin"
		return nil
	})
}
```
<!-- /ds:block hash=8352a9 -->

<!-- tryit: admin-switch -->

```console
$ acme user upsert -n Erin --admin --jq .role
"ADMIN"
$ acme user upsert -n Frank --admin=false --jq .role
"USER"
$ acme user upsert -n Grace --jq .role
"GUEST"
```

## Errors and exit codes

mockapi's `fail` always fails with a code you choose, so it can show every [exit code](agents.md#exit-codes). `MOCK_FAILURE` is exit 1:

```console
$ acme fail
{"code":"MOCK_FAILURE","message":"fail called","exit":1,"path":["fail"]}
```

`todo.NOT_FOUND` matches the `NOT_FOUND` segment mapping:

```console
$ acme fail --code todo.NOT_FOUND
{"code":"todo.NOT_FOUND","message":"fail called","exit":5,"path":["fail"]}
```

`m.Errors.Messages` rewrites the message of a code, with `{message}` for the server's text. The `errorCodes` hook gives `RATE_LIMITED` one:

```console
$ acme fail --code RATE_LIMITED
{"code":"RATE_LIMITED","message":"the API is busy, try again in a minute (fail called)","exit":7,"path":["fail"]}
```

An answer that is not GraphQL keeps its HTTP status. `m.Errors.HTTP` maps a status to an exit code (`401` is 3, `404` is 5, `5xx` is 8 by default), `m.Errors.Exits` names an app's own code (64 to 113) and `Messages` words it:

<!-- ds:block id=errorcodes-acz8vdjd -->
**errorCodes** · [`examples/commands/acme/gen/main.go:178-188`](../../examples/commands/acme/gen/main.go#L178-L188)

```go
func errorCodes(m *commandgen.Model) error {
	// Setting Errors.HTTP replaces the default map, so start from it.
	m.Errors.HTTP = maps.Clone(commandspec.DefaultHTTPExits)
	m.Errors.HTTP["404"] = exitWrongEndpoint
	m.Errors.Exits = map[string]string{strconv.Itoa(exitWrongEndpoint): "wrong_endpoint"}
	m.Errors.Messages = map[string]string{
		"wrong_endpoint": "no GraphQL API at this address ({message}); check --host or ACME_HOST",
		"RATE_LIMITED":   "the API is busy, try again in a minute ({message})",
	}
	return nil
}
```
<!-- /ds:block hash=9dd690 -->

With `ACME_HOST` pointing at a gateway that answers 404 on every path (mockapi itself serves its playground on every path, so the test stands one in):

<!-- tryit: wrong-endpoint -->

```console
$ acme ping
{"code":"wrong_endpoint","message":"no GraphQL API at this address (the server answered HTTP 404); check --host or ACME_HOST","exit":70}
```

`describe --json` lists `"70":"wrong_endpoint"` beside the base codes, so an agent can branch on it.

Ctrl-C ends a run in order: the request is cancelled, and the run exits 130 with its error line. A second Ctrl-C kills the program. The test sends the signal while the server has not answered:

<!-- tryit: interrupted -->

```console
$ acme todo list
{"code":"interrupted","message":"interrupted","exit":130}
```

A field the server does not know is exit 9, here through `--select`:

```console
$ acme todo list --select 'id nope'
{"code":"GRAPHQL_VALIDATION_FAILED","message":"Cannot query field \"(not shown)\" on type \"Todo\". Did you mean \"done\"?","exit":9}
```

## Confirmations and dry runs

Without a terminal and `--yes`, `todo delete` and `todo complete-all` exit 10 ([Agents and scripts](agents.md#it-never-waits-for-input)). Nothing is deleted until `--yes`:

```console
$ acme todo list --jq length
2
$ acme todo delete 1 --yes
true
$ acme todo list --jq length
1
```

## For agents

`acme describe --json` lists every command with its flags, and `acme describe --llms` prints [`llms.txt`](../../examples/commands/acme/cmdlist/llms.txt); see [Agents and scripts](agents.md).

An app that publishes no agent surface turns off `describe` and `api graphql` with `List.Agents`. acme keeps both; the test builds a variant with this hook:

<!-- ds:block id=noagents-hw4jmegh -->
**noAgents** · [`examples/commands/acme/gen/main.go:193-197`](../../examples/commands/acme/gen/main.go#L193-L197)

```go
func noAgents(m *commandgen.Model) error {
	m.Agents.Describe = commandspec.Ptr(false)
	m.Agents.RawAPI = commandspec.Ptr(false)
	return nil
}
```
<!-- /ds:block hash=cbeb7a -->

<!-- tryit: no-agents -->

```console
$ acme describe --json
{"code":"usage","message":"unknown command \"describe\" for acme; run `acme --help` to list them","exit":2}
$ acme api graphql --query '{ ping }'
{"code":"usage","message":"unknown command \"api\" for acme; run `acme --help` to list them","exit":2}
```

## The tests

`task examples:commands:acme:test` runs the example's tests; `task commands:test` (from the repo root) runs the whole commands suite, `task commands:matrix` more combinations and `task commands:fuzz FUZZTIME=5m` longer fuzzing. The tests serve mockapi in-process.

- `TestEndToEnd` builds the binary and runs every feature above, including `describe --llms` against the committed `llms.txt`.
- `TestHelpGolden` pins every `--help` in [`testdata/help/`](../../examples/commands/acme/testdata/help).
- `TestDescribeGolden` pins `describe --json`, the contract agents read.
- `TestEveryCommandEveryOutput` runs every command as JSON, as a table and with `--dry-run`.
- `TestTables` pins table shapes; `TestExitCodes` produces each documented exit.
- `TestAgentsPageTranscripts` and `TestWalkthroughTranscripts` run every command of [Agents and scripts](agents.md) and of this page, in page order, and compare the output with the page; `TestWrongEndpoint` and `TestInterrupted` run the blocks that need a gateway or a signal, and `gen/variants_test.go` the blocks of the two test-only hooks.
- `TestGeneratedCodeIsFresh` (in `gen/`) and `TestRegistrations` are the pattern every app should copy: [the start-up check and the freshness test](runner.md#the-start-up-check-and-the-freshness-test).

After changing `gen/main.go`: `task examples:commands:acme:generate`, then `go test ./... -run Golden -update` in `examples/commands/acme/` to accept the new help and describe output (read the diff), then fix the pages the transcript tests name.

## Try it

With mockapi running, from `examples/commands/acme/`, after the commands above (the delete in [Confirmations](#confirmations-and-dry-runs) removed todo 1, and Dave was added):

```console
$ acme todo list --open --jq 'map(.text)'
["Create your first todo"]
$ acme user list --jq 'map(.name)'
["Alice","Bob","Dave"]
```

## Pitfalls

- **Setting `Errors.HTTP` replaces the defaults.** A new map drops `401`, `403`, `429` and `5xx`; start from `maps.Clone(commandspec.DefaultHTTPExits)`, as `errorCodes` does.
- **`Invert.Flag` and `BoolMap.Flag` rename the flag.** The generator copies them into the argument's `Flag`, so `Invert{Flag: "open"}` gives `--open` and the old `--done` is gone; a list made by hand sets both to the same name, or `Mount` refuses it.
- **`@path` is for JSON flags and file arguments.** `--filter-json @filter.json` reads the file; a plain string flag sends `@notes.txt` as text. Make it a file argument (`Arg.File`) to read files.
- **A file argument keeps the last newline.** `echo` adds one; trim it in a hook or the server, or write the file without one.
- **`Lists.Comma` `all` splits every list flag.** A tag that holds a comma can then only be sent through `--input-json`.
- **A hidden flag is hidden from most agents too.** Only `describe --json` lists a `HiddenFlag`; keep it for overrides people rarely need.
- **A switch's `False` needs `=false`.** Without the flag, `Arg.Bool` sends the default, not `False`; give the argument a default if no flag should mean `False`.
- **A default set in a hook is sent.** Moving `role` to `GUEST` changes what the server receives for every caller that leaves the flag out.
- **An app exit code needs a name.** A mapping to a code that is neither a base code nor named in `Errors.Exits` (64 to 113) fails generation.

## Related

- [Getting started](getting-started.md): the small program this one grows from.
- [Agents and scripts](agents.md): the exit codes, describe and the guarantees.
- [Generator reference](generator.md): every hook field used here.
- [The runner in Go](runner.md): `main.go`, the custom command and the hook.
