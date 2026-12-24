# Agents and scripts

What a script or an AI agent can rely on, in every app built this way. Examples run `acme` ([`examples/commands/acme/`](../../examples/commands/acme/README.md)) in a pipe, with `ACME_TOKEN` set.

## Contents

- [The short version](#the-short-version)
- [It never waits for input](#it-never-waits-for-input)
- [Output is JSON](#output-is-json)
- [Errors are one JSON line](#errors-are-one-json-line)
- [Exit codes](#exit-codes)
- [After a change that failed](#after-a-change-that-failed)
- [Preview with --dry-run](#preview-with---dry-run)
- [Find the commands with describe](#find-the-commands-with-describe)
- [llms.txt](#llmstxt)
- [Calls the commands do not cover](#calls-the-commands-do-not-cover)
- [Related](#related)

## The short version

- Read stdout as JSON, and the last line of stderr as the error when the exit code is not 0.
- Pass `--yes` to a command that asks, once a person wants the change. Pipe a secret to its `--<name>-stdin` flag.
- Read `describe --json` instead of guessing flags.
- Do not repeat a change on exit 8 or 12, nor where the message says that it ran or may have run.

## It never waits for input

Without a terminal on stdin, or with JSON output named, nothing prompts. A question is exit 10, a missing secret exit 2, and nothing is sent:

```console
$ acme todo delete 1
{"code":"confirmation_required","message":"Delete todo 1? There is no terminal to ask: pass --yes for yes.","exit":10}
$ acme echo
{"code":"usage","message":"there is no terminal to ask for message; pass it with --message-stdin","exit":2}
```

## Output is JSON

In a pipe a command prints its answer as one line of JSON, or its default format where the app chose one. `--all` and `--limit` on a [paged command](paging.md#what-the-flags-do) print one JSON item per line. Numbers keep every digit and keys the order of the request.

```console
$ acme todo list --select 'id text' --jq 'map(.id)'
["1","2"]
```

Secret fields print as `••••••`. An app may have [a mode for agents](output.md#step-6--mask-every-secret-for-an-agent) in which no flag shows them.

## Errors are one JSON line

The last line of stderr is `{"code","message","exit","path","requestId"}`; the last two only when they are known. `code` is the server's own where it gave one, else a name from the table below. On a terminal a line for people comes first.

```console
$ acme fail --code todo.NOT_FOUND
{"code":"todo.NOT_FOUND","message":"fail called","exit":5,"path":["fail"]}
$ acme todo creat --text hello
{"code":"usage","message":"unknown flag: --text","exit":2}
$ acme todo get 1 2
{"code":"usage","message":"acme todo get takes 1 word(s), got 2","exit":2}
```

No error shows a secret of the run: a secret argument, the app's token, a secret field of an answer. An unknown flag is named without its value.

## Exit codes

| Exit | Name | When | What a caller does |
|---|---|---|---|
| 0 | `ok` | It worked, or the reader of stdout had enough (`head`). | Read stdout. |
| 1 | `api_error` | The API refused, or its answer cannot be read. Also `internal`, a mistake of the program. | Read `message`. |
| 2 | `usage` | The command line cannot be meant. Nothing was sent. | Fix it. |
| 3 | `unauthenticated` | No sign-in, or HTTP 401. | Sign in. |
| 4 | `forbidden` | HTTP 403. | Stop. |
| 5 | `not_found` | HTTP 404, or a query for one object answered `null`. | Treat it as absent. |
| 6 | `conflict` | HTTP 409. | Read again, then decide. |
| 7 | `rate_limited` | HTTP 429. | Wait, then retry. |
| 8 | `unavailable` | No connection, a timeout, HTTP 5xx. | Retry a query later; look before you repeat a change. |
| 9 | `schema_mismatch` | The server does not know a field or an argument. | Update the program. |
| 10 | `confirmation_required` | The command asks, and nobody said yes. | Pass the flags it names if it is meant. |
| 11 | `partial` | Data and an error, a failing HTTP status being one, or a list [cut short](paging.md#where-a-run-ends) (`paging_capped`, `paging_loop`, `paging_cut`). The data is printed. | Use it, and say that it is not all. |
| 12 | `output_failed` | The API answered, and printing failed. | Do not repeat a change; use `-o json`. |
| 64 to 113 | the app's | [Its own codes](generator.md#errors-and-exit-codes). | See `describe`. |
| 129, 130, 143 | `interrupted` | A closed terminal (SIGHUP), Ctrl-C, SIGTERM (`timeout`). | Look before you repeat a change. |

An app maps the API's error codes to these as well: `todo.NOT_FOUND` above is exit 5. A command that runs another program ends with that program's code.

## After a change that failed

A request is sent once; nothing is retried. When a mutation was sent before a run failed, the message ends with `(the change had run)` or `(the change was sent and may have run)`. `(only lookups were sent)` says that it ended before its own request. Look at the state before you run it again. Exit 8 has no such note where a server or a proxy answered with an HTTP error and no GraphQL (a 502): nobody knows then, so look too.

## Preview with --dry-run

`--dry-run` checks the whole command line and prints the request as one line of JSON. It sends nothing and asks nothing, for a secret neither:

```console
$ acme todo delete 1 --dry-run
{"operation":"deleteTodo","kind":"mutation","document":"mutation($id: ID!) { deleteTodo(id: $id) }","variables":{"id":"1"},"confirm":"Delete todo 1?"}
$ acme user upsert --name Zed --dry-run
{"operation":"upsertUser","kind":"mutation","document":"mutation($id: ID, $name: String!, $email: String, $role: Role) { upsertUser(id: $id, name: $name, email: $email, role: $role) { id name email role } }","variables":{"name":"Zed","role":"GUEST"}}
```

| Key | |
|---|---|
| `operation`, `kind`, `document`, `variables` | The request. Secrets read `[redacted]`. |
| `confirm` | The question the run would ask. |
| `confirmUnsure` | `true` when only the run itself can know whether it asks, since that hangs on a lookup. |
| `lookups` | The queries the app would send first; what they find is `$lookup:<argument>` in `variables`. |

## Find the commands with describe

`describe --json` prints every command of the list. `describe --json COMMAND` prints the same with that one alone under `commands`, by any of its names, and a group's name keeps the commands of that group. `api graphql` and the commands the app adds itself, as `version`, are not in it: they have `--help`.

```console
$ acme describe --json todo delete
{"app":"acme","summary":"Todos and users of the mock API","runnerFlags":[{"key":"output","flag":"output","short":"o","doc":"output format"},{"key":"json","flag":"json","doc":"compact JSON (-o json on one line)"},{"key":"jq","flag":"jq","doc":"jq expression over the answer"},{"key":"select","flag":"select","doc":"GraphQL selection that replaces the default"},{"key":"all","flag":"all","doc":"follow every page"},{"key":"limit","flag":"limit","doc":"the first N items, following the pages"},{"key":"yes","flag":"yes","short":"y","doc":"answer yes to confirmations"},{"key":"dry-run","flag":"dry-run","doc":"print the request and send nothing"},{"key":"no-headers","flag":"no-headers","doc":"tables without a header row"}],"groups":[{"name":"todo","summary":"Commands for todo","runs":"todo list"},{"name":"user","summary":"Commands for user","runs":"user list"}],"commands":[{"name":"todo delete","kind":"mutation","operation":"deleteTodo","summary":"Delete a todo","positional":[{"word":"ID","flag":"id","arg":"id","type":"ID!","required":true}],"flags":[{"flag":"id","arg":"id","type":"ID!","kind":"string","doc":"(required: the word ID or this flag)"}],"runnerFlags":["output","json","jq","yes","dry-run"],"confirm":{"message":"Delete todo {id}?","asks":"always"},"output":{"formats":["json","table","yaml"]},"returns":"Boolean!"}],"inputs":{"NewTodo":{"text":"String!","userId":"ID!","priority":"Int","tags":"[String!]"},"PaginationInput":{"limit":"Int! = 10","offset":"Int! = 0"},"TodoFilter":{"textContains":"String","done":"Boolean","minPriority":"Int","hasTag":"String"},"UpdateTodoInput":{"text":"String","done":"Boolean","priority":"Int","tags":"[String!]"}},"enums":{"Role":["ADMIN","USER","GUEST"]},"exitCodes":[{"exit":0,"name":"ok"},{"exit":1,"name":"api_error"},{"exit":2,"name":"usage"},{"exit":3,"name":"unauthenticated"},{"exit":4,"name":"forbidden"},{"exit":5,"name":"not_found"},{"exit":6,"name":"conflict"},{"exit":7,"name":"rate_limited"},{"exit":8,"name":"unavailable"},{"exit":9,"name":"schema_mismatch"},{"exit":10,"name":"confirmation_required"},{"exit":11,"name":"partial","codes":["paging_loop","paging_cut","paging_capped"]},{"exit":12,"name":"output_failed"},{"exit":70,"name":"wrong_endpoint"},{"exit":129,"name":"interrupted"},{"exit":130,"name":"interrupted"},{"exit":143,"name":"interrupted"}],"version":"dev","appFlags":[{"flag":"host","kind":"string","doc":"server URL (also ACME_HOST; default http://localhost:8081)"}]}
```

| Key of a command | |
|---|---|
| `kind` | `query`, `mutation`, or `custom` for one written in Go. |
| `positional` | Its words: `word`, `required`, `list`, and the `flag` that gives the same. |
| `flags` | Its own flags: `kind`, `required`, `repeat`, `choices`, `default`, `secret`, what a switch `sends`. `requiredWhen` is the object whose other fields make it needed. `stdin` marks a switch that reads a secret from stdin, and `requiredWithoutTerminal` that only a terminal asks for it. |
| `runnerFlags` | The names of the library's flags it takes. |
| `filled` | Arguments the app gives. |
| `confirm` | The question, and whether it asks `always` or `sometimes`. Not there when it never asks. |
| `output`, `paging`, `returns` | Its formats and column titles; how it pages; the type of the answer. |

`runnerFlags` at the top says what each of the library's flags does, `appFlags` are the flags of the app's root, `inputs` and `enums` the types that JSON flags take, and `exitCodes` a list of `{exit, name, codes}`.

## llms.txt

The generator writes `cmdlist/llms.txt`, one page with every command, its flags and the exit codes, and `describe --llms` prints the same page from the program:

```console
$ acme describe --llms | head -n 8
# acme

> Todos and users of the mock API

Sign-in, the server address and the app's own flags are described by `acme --help`; this page cannot know them.
Every command below prints JSON when piped; every error, the app's own commands' too, is one JSON line on stderr; exit codes are listed at the end.
Nothing prompts without a terminal or with JSON output: pass --yes for commands that ask and secrets through their --<flag>-stdin switch.

```

It cannot know the flags and commands of the app's own root, and says so.

### Ship it as an agent skill

A `SKILL.md` is a short front matter and then that page. Write it with each release:

```sh
{ printf '%s\n' --- 'name: acme' 'description: Run acme commands.' --- ''; acme describe --llms; } > skills/acme/SKILL.md
```

## Calls the commands do not cover

`api graphql` sends any document through the app's sign-in and error rules. It asks nothing: **a mutation runs at once**.

```console
$ acme api graphql --query 'query($id: ID!) { todo(id: $id) { id text } }' --var id=2
{"todo":{"id":"2","text":"Create your first todo"}}
```

`--var NAME=VALUE` is text for a `String` or `ID`, one of its values in any case for an enum, else JSON where it is some. A secret goes through `--var-stdin NAME`, an input object as JSON; one in the command line is refused. `--file` reads the document from a file or stdin.

`m.Agents` in a hook turns off `describe`, `llms.txt` or `api graphql`.

## Related

- [The library's flags](flags.md), [How a command reads its input](input.md)
- [How to handle secrets](../choosing/commands-secrets.md)
- [Example walkthrough](example-walkthrough.md)
