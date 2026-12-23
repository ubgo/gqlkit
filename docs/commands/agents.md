# Agents and scripts

What a CI job, a script or an AI agent can rely on from every app's generated commands, by default. Each promise has a named test in the runner module (`agents_test.go`, `security_test.go`) and holds however the app sends requests.

## Before you start

The examples run `acme` ([`examples/commands/acme/`](../../examples/commands/acme/README.md)) against mockapi with `ACME_TOKEN=tok_demo` and stdout piped; its `guide_test.go` checks each command here.

## Contents

- [The short version](#the-short-version)
- [It never waits for input](#it-never-waits-for-input)
- [Output is stable JSON](#output-is-stable-json)
- [Errors are one JSON line](#errors-are-one-json-line)
- [Exit codes](#exit-codes)
- [Discover commands with describe](#discover-commands-with-describe)
- [llms.txt](#llmstxt)
- [Preview with --dry-run](#preview-with---dry-run)
- [Secrets](#secrets)
- [Calls the commands do not cover](#calls-the-commands-do-not-cover)
- [Try it](#try-it)
- [Pitfalls](#pitfalls)
- [Related](#related)

## The short version

- Sign in the way the app says (`acme --help`); acme reads its token from `ACME_TOKEN`.
- Pipe a secret argument on stdin with its `--<flag>-stdin` switch (no value). `--<flag> VALUE` is refused.
- Pass `--yes` to commands that ask; without it they exit 10 and send nothing. One whose confirmation has a `match` takes `--confirm <value>` instead. With [`Everywhere`](flags.md#rename-shorten-or-turn-them-off) every command accepts `-y`; `describe --json` lists any that takes it otherwise under the flag's `except`.
- Read stdout as JSON (NDJSON with `--all`), and stderr's last line as the JSON error.
- Branch on the [exit code](#exit-codes), not the message.
- Run `describe --json` once to learn every command.
- Use `--dry-run` to see the request before a change.

## It never waits for input

When stdin is not a terminal, nothing prompts: a needed prompt is exit 2, naming the flag to pass:

```console
$ acme echo < /dev/null
{"code":"usage","message":"no terminal to ask for the message; pass it with --message-stdin","exit":2}
```

A command that asks for confirmation sends nothing and exits 10 without `--yes`:

```console
$ acme todo delete 1 < /dev/null
{"code":"confirmation_required","message":"todo delete changes data; pass --yes to run it without a terminal.","exit":10}
```

No colour or spinner in a pipe.

## Output is stable JSON

When stdout is not a terminal, a generated command prints compact JSON of the answer (unless it names another pipe format, such as `.env` lines; `describe --json` says which), with the schema's field names and the root field unwrapped (`todo get 1` prints the todo, not `{"data":{"todo":...}}`); `--json` forces it on a terminal. A mutation answering `null` prints `null`; a query for one object answered `null` is exit 5.

With `--all`, a [paged](paging.md) list prints one JSON object per line (NDJSON); `--limit N` stops after N items:

```console
$ acme todo list --all --limit 1
{"id":"1","text":"Try the ping query","done":false,"priority":null,"tags":["demo","ping"],"user":{"id":"1","name":"Alice","email":null,"role":"USER"},"createdAt":"2025-01-15T09:30:00Z","metadata":{"priority_label":"low","source":"seed"}}
```

Only the schema or `--select` changes the shape; `--jq` filters it without a `jq` binary. Data goes to stdout, notes and warnings to stderr.

## Errors are one JSON line

Every failure, the app's own commands' too, ends stderr with one JSON line: `{"code","message","exit","path","requestId"}` (`path` and `requestId` only when known). `code` is the server's error code when there is one, else the runner's own (`usage`, `confirmation_required`, ...):

```console
$ acme fail --code todo.NOT_FOUND --message "no such todo"
{"code":"todo.NOT_FOUND","message":"no such todo","exit":5,"path":["fail"]}
```

On a terminal a human line (`acme: no such todo`) comes first. An error never holds variables, the request body or a secret. Command-line mistakes are exit 2, name the flag or command and never repeat a value, a `--jq` expression's included (a format, file or mistyped command name may come back):

```console
$ acme --bogus-flag secretvalue ping
{"code":"usage","message":"unknown flag: --bogus-flag","exit":2}
$ acme todo get 1 2 extra
{"code":"usage","message":"todo get takes 1 argument(s), got 3","exit":2}
$ acme todo lst
{"code":"usage","message":"unknown command \"lst\" for acme todo; run `acme todo --help` to list them","exit":2}
```

With `commands.HTTPSender` a proxy's non-GraphQL error keeps its code and message. A custom command running another program may end with its exit code and no JSON line.

## Exit codes

The same in every app, which maps its error codes to them with [`Errors`](generator.md#errors); `describe --json` and `llms.txt` list them too:

| Exit | Name | When | What a caller does |
|---|---|---|---|
| 0 | `ok` | Success. | Read stdout. |
| 1 | `api_error` | The API refused the request, or the answer is not GraphQL. Also code `hook_failed` (an app hook failed), `paging_loop` (`--all` met a cursor twice) and `internal` (an app bug). | Read `message`. |
| 2 | `usage` | A bad command line, a missing value, a prompt needed without a terminal, a secret in argv. | Fix the command line. |
| 3 | `unauthenticated` | No token or token refused (HTTP 401 or a mapped code). | Sign in. |
| 4 | `forbidden` | No permission (HTTP 403 or a mapped code). | Stop. |
| 5 | `not_found` | A mapped code, a lookup that found nothing, or a query for a single object answered `null`. | Treat as absent. |
| 6 | `conflict` | Already exists or version mismatch (HTTP 409 or a mapped code). | Re-read, then retry. |
| 7 | `rate_limited` | HTTP 429 or a mapped code. | Wait, then retry. |
| 8 | `unavailable` | Server unreachable, timeout, HTTP 5xx. | Retry later. |
| 9 | `schema_mismatch` | The server does not know a field or argument (`GRAPHQL_VALIDATION_FAILED`). | Update the binary or fix `--select`. |
| 10 | `confirmation_required` | No `--yes` (or right `--confirm`) without a terminal, or the answer was no. | Re-run with the flag the message names, if intended. |
| 11 | `partial` | Data and errors came back; the data is printed. | Use the data, report the errors. |
| 12 | `output_failed` | The request ran, but printing its answer failed (a key the style cannot write). | Do not retry a change; read it with `-o json`. |
| 64 to 113 | app | The app's own codes ([`Errors.Exits`](generator.md#errors); acme's [exit 70](example-walkthrough.md#errors-and-exit-codes)). | See `describe --json`. |
| 130 | `interrupted` | Ctrl-C, also at a prompt ([output](example-walkthrough.md#errors-and-exit-codes)). | |
| 128+n | | A program run by a custom command was killed by signal n. | |

The runner never retries; the app's sender may.

## Discover commands with describe

`describe --json` prints every command with its kind, operation, flags, positional arguments, confirmation, output formats, columns and paging, plus the translation flags as the app named them, values, groups and exit codes. Plain `describe` prints the same JSON, indented on a terminal. A command's `runnerFlags` are the translation flags it has: `key` is the default name (as in `Options.Flags`), `flag` and `short` how this app spells it there. A flag missing there is refused with exit 2. Each translation flag's `except` lists the commands its scope covers that take it otherwise: `flag` says how (`--cli-output` beside an API argument), and no `flag` means it is not there (`NoFlags`). `describe --json COMMAND` prints one, by its name or any alias path (`todos ls` is `todo list`):

```console
$ acme describe --json todo stats
{"app":"acme","version":"dev","command":{"name":"todo stats","kind":"custom","custom":{"mode":"add","flags":{"by-user":{"type":"bool","doc":"count per user"}}},"summary":"Count open and done todos","doc":"Reads every todo (all pages) and prints how many are open and done, per user.","examples":["acme todo stats","acme todo stats --by-user -o yaml"],"flags":[{"flag":"by-user","kind":"bool","doc":"count per user"}],"runnerFlags":[{"key":"output","flag":"output","short":"o"},{"key":"json","flag":"json"},{"key":"jq","flag":"jq"},{"key":"yes","flag":"yes","short":"y"},{"key":"dry-run","flag":"dry-run"},{"key":"no-headers","flag":"no-headers"}],"confirm":null,"output":{"formats":["json","table","yaml"]}},"exitCodes":{"0":"ok","1":"api_error","2":"usage","3":"unauthenticated","4":"forbidden","5":"not_found","6":"conflict","7":"rate_limited","8":"unavailable","9":"schema_mismatch","10":"confirmation_required","11":"partial","12":"output_failed","70":"wrong_endpoint","130":"interrupted"}}
```

A secret argument shows as its `--<flag>-stdin` switch: `kind` `bool`, the value's `valueKind`, `"secret": true`, and `requiredWithoutTerminal` (a terminal asks) for `required`. Positional arguments are under `positional`, by the names the list gives them; help and `llms.txt` show them upper-case (`ID`). Hidden commands and `HiddenFlag` arguments are only here, with `"hidden": true`: help and `llms.txt` leave them out.

COMMAND can be any command under the app's root: a group (`kind` `group`, with `runs` naming the list command a bare group runs), the runner's `describe` and `api graphql` (`builtin`), or one of the app's own commands and cobra's `help` and `completion` (`app`). Those show name, summary, their own flags (a bare group: its list command's), `runnerFlags`, and `commands` under a group. `describe --llms` prints the whole page: with COMMAND or `--json` it is exit 2.

## llms.txt

The generator writes `llms.txt` beside the command list, and `describe --llms` prints it: the translation flags, every visible command (and `api graphql`) with its flags, the runner flags it takes and examples, the output and error rules and the exit codes. Its Runner flags section says who takes each: every command it lists (custom ones and `api graphql` too) takes a flag with no note, and each command's section names the scoped ones it has (`--select`, `--yes`, `--show-secrets`, `--no-headers`, paging, confirmation); `describe` takes none but an `Everywhere` flag. The start of the example's page:

```console
$ acme describe --llms | head -n 7
# acme

> Todos and users of the mock API.

Sign-in, the server address and the app's own flags are described by `acme --help`.
Every command below prints JSON when piped; every error, the app's own commands' too, is one JSON line on stderr; exit codes are listed at the end.
The commands below never prompt when stdin is not a terminal: pass --yes for commands that ask and secrets through their --<flag>-stdin switch.
```

The full page: [`examples/commands/acme/cmdlist/llms.txt`](../../examples/commands/acme/cmdlist/llms.txt). `describe --llms` comes from the compiled list and `Mount` options: it matches the binary.

### Which llms.txt to publish

Publish the generated `cmdlist/llms.txt` with the binary; an agent with the binary can read `describe --llms`. The two agree when `gen/main.go` gets the app's flag settings ([one shared variable](flags.md#share-the-flag-settings-with-mount)). Only the mounted app knows its own commands and a run's mask mode.

## Preview with --dry-run

`--dry-run` prints the GraphQL request as one JSON line, `{lookups?, operation, kind, document, variables, confirm?}`, and never calls `Send`, not even for lookups. Secret variables are redacted; `confirm` holds the question a command would ask. URL and headers are not shown.

Each lookup a real run would send (a value's fallback, a `commands.Query` lookup in the app's `Value`, a list lookup) is listed under `lookups` with its `document`; the variable it fills carries a stand-in: `$fallback:<value>`, `$lookup:<value>` or `$resolved:<resolver>`.

```console
$ acme todo complete-all --dry-run
{"operation":"completeAllTodos","kind":"mutation","document":"mutation { completeAllTodos }","variables":{},"confirm":"Mark every todo done?"}
```

Hooks do not run on a dry run. `--dry-run` ignores `--jq`: filter the line with a `jq` of your own.

## Secrets

These hold whatever the generator hooks set:

- **No secret argument in argv.** A secret argument, JSON or input object has only `--<flag>-stdin` (or a hidden prompt on a terminal); `--<flag> VALUE` is refused without echoing the value. Inline JSON may not hold a secret field (give it through `--input-json -`, a file or `--<field>-stdin`):

  ```
  $ acme echo --message "in argv"
  {"code":"usage","message":"--message is secret and cannot be given on the command line; use --message-stdin or run on a terminal to be asked.","exit":2}
  ```
- **One reader of stdin.** Two stdin readers (`--<flag>-stdin`, `-`) are exit 2 before either reads.
- **No secret in errors.** Errors never quote the command line or stdin (broken JSON: flag and byte offset).
- **Masked by default.** Secret answer fields print as `••••••` in every format, under any `--select` or alias, in `api graphql` and a custom command's printed answer too, unless `--show-secrets` is given ([settings](output.md#step-7--mark-secret-answer-fields)).
- **A mask mode for agents.** A `SecretsShow` command (an export) prints real values on purpose. An app can offer a mode an agent switches on (an `ACME_AGENT=1` variable) through `Options.MaskSecrets`: then every secret field prints as the mask, over `--show-secrets` and `SecretsShow` ([how](output.md#step-8--mask-every-secret-in-an-agents-mode)).
- **Redacted in dry runs and hooks.** `--dry-run` and Go hooks see secret variables as `[redacted]`, unless a hook has `commands.NeedsSecrets`. A `Sensitive` command sets `Request.Sensitive`, so the app's sender [skips logging the answer](output.md#step-9--keep-secret-answers-out-of-your-logs).
- **Tokens are the app's.** The runner never reads, stores or prints one; an app should offer no token flag.

## Calls the commands do not cover

`api graphql` sends any document through the same `Send`, error mapping and `--dry-run`:

```console
$ acme api graphql --query 'query($id: ID!) { todo(id: $id) { id text } }' --var id=2
{"todo":{"id":"2","text":"Create your first todo"}}
```

`--var NAME=VALUE` repeats (JSON when it parses, else text); `--file` reads the document from a file or `-` (not with `--query`). It asks nothing: a mutation runs unconfirmed.

An app can turn off `describe` and `api graphql` (`List.Agents.Describe`, `List.Agents.RawAPI`); both are then unknown commands, exit 2 ([the hook and its output](example-walkthrough.md#for-agents)).

## Try it

Ask for something that is not there; branch on the exit code (5), not the message:

```console
$ acme user get 7
{"code":"not_found","message":"user get found nothing","exit":5}
$ acme todo list --select 'id text' --jq 'map(.id)'
["1","2"]
```

## Pitfalls

- **A pseudo-terminal is a terminal.** A harness that runs commands in a pty gets tables, indented JSON and a human error line first. Pass `--json` and read stderr's last line.
- **`--jq` with `-o table`.** jq results print as JSON unless a format is named; with `-o table` they go through the command's columns, and a result the columns cannot read is exit 2.
- **Exit 11 still prints data.** On `partial`, stdout holds the data and stderr the error.

## Related

- [Getting started](getting-started.md): build an app like acme.
- [Example walkthrough](example-walkthrough.md): acme's code and every output.
- [Generator reference](generator.md#errors): mapping an API's error codes to exits.
- [The runner in Go](runner.md): `Options.MaskSecrets`, `commands.Exit` and custom commands.
