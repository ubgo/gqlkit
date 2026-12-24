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
{"code":"usage","message":"unknown command \"creat\" for acme todo; run `acme todo --help` to list them","exit":2}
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
| 10 | `confirmation_required` | The command asks, and nobody said yes. | Pass `--yes` if it is meant. |
| 11 | `partial` | Data and an error, or a list [cut short](paging.md#where-a-run-ends) (`paging_capped`, `paging_loop`, `paging_cut`). The data is printed. | Use it, and say that it is not all. |
| 12 | `output_failed` | The API answered, and printing failed. | Do not repeat a change; use `-o json`. |
| 64 to 113 | the app's | [Its own codes](generator.md#errors-and-exit-codes). | See `describe`. |
| 130 | `interrupted` | Ctrl-C. | |

An app maps the API's error codes to these as well: `todo.NOT_FOUND` above is exit 5. A command that runs another program ends with that program's code.

## After a change that failed

A request is sent once; nothing is retried. When a mutation was sent before a run failed, the message ends with `(the change had run)` or `(the change was sent and may have run)`. Look at the state before you run it again.

## Preview with --dry-run

`--dry-run` checks the whole command line and prints the request as one line of JSON. It sends nothing:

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

`describe --json` prints every command, `describe --json COMMAND` one, by any of its names: a generated one, a group, `api graphql` or a command of the app's own.

```console
$ acme describe --json todo delete
{"app":"acme","version":"dev","command":{"name":"todo delete","kind":"mutation","operation":"deleteTodo","summary":"Delete a todo","positional":["id"],"flags":[{"flag":"id","arg":"id","type":"ID","kind":"string","required":true,"doc":"(required: the word ID or this flag)","positional":1}],"runnerFlags":[{"key":"output","flag":"output","short":"o"},{"key":"json","flag":"json"},{"key":"jq","flag":"jq"},{"key":"yes","flag":"yes","short":"y"},{"key":"dry-run","flag":"dry-run"}],"confirm":{"message":"Delete todo {id}?","asks":"always"},"output":{"formats":["json","table","yaml"]},"returns":"Boolean!"},"exitCodes":{"0":"ok","1":"api_error","2":"usage","3":"unauthenticated","4":"forbidden","5":"not_found","6":"conflict","7":"rate_limited","8":"unavailable","9":"schema_mismatch","10":"confirmation_required","11":"partial","12":"output_failed","70":"wrong_endpoint","130":"interrupted"},"subCodes":{"11":["paging_loop","paging_cut","paging_capped"]},"appFlags":[{"flag":"host","kind":"string","doc":"server URL (also ACME_HOST; default http://localhost:8081)"}]}
```

| Key of a command | |
|---|---|
| `kind` | `query`, `mutation`, `custom`, `group`, `builtin` or `app`. |
| `positional`, `flags` | Its words, and its own flags: `kind`, `required`, `list`, `choices`, `default`, `secret`, what a switch `sends`. |
| `runnerFlags` | The library's flags it takes, by `key` and by their name in this app. |
| `filled` | Arguments the app gives. |
| `confirm` | `null`, or the question and whether it asks `always` or `sometimes`. |
| `output`, `paging`, `returns` | Its formats, columns and secret fields; how it pages; the type of the answer. |

`inputs` and `enums` hold the types its JSON flags take, `exitCodes` and `subCodes` the codes, `appFlags` the flags of the app's root. The whole description also has `flags`, `groups` and `commands`.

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

`--var NAME=VALUE` is text for a `String` or `ID`, else JSON where it is some. A secret goes through `--var-stdin NAME`; one in the command line is refused. `--file` reads the document from a file or stdin.

`m.Agents` in a hook turns off `describe`, `llms.txt` or `api graphql`.

## Related

- [The library's flags](flags.md), [How a command reads its input](input.md)
- [How to handle secrets](../choosing/commands-secrets.md)
- [Example walkthrough](example-walkthrough.md)
