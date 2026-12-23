# Agents and scripts

What a CI job, a script or an AI agent can rely on from every app's generated commands, by default. Each promise has a named runner test (`agents_test.go`, `security_test.go`) and holds however the app sends requests.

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
- Pass `--yes` to commands that ask; without it they exit 10 and send nothing. One whose confirmation has a `match` takes `--confirm <value>` instead. With [`Everywhere`](flags.md#rename-shorten-or-turn-them-off) every command accepts `-y`.
- Read stdout as JSON (NDJSON with `--all`), and stderr's last line as the JSON error.
- Branch on the [exit code](#exit-codes), not the message.
- Run `describe --json` to learn every command.
- Use `--dry-run` to see the request before a change.

## It never waits for input

Nothing prompts without a terminal on stdin, under `--json` or `-o json`, or in mask mode; a needed secret is exit 2, naming its flag:

```console
$ acme echo < /dev/null
{"code":"usage","message":"no terminal to ask for the message; pass it with --message-stdin","exit":2}
```

A command that asks sends nothing and exits 10 without `--yes`:

```console
$ acme todo delete 1 < /dev/null
{"code":"confirmation_required","message":"todo delete changes data; pass --yes to run it without a terminal.","exit":10}
```

No colour or spinner in a pipe.

## Output is stable JSON

When stdout is not a terminal, a generated command prints compact JSON of the answer (unless it names another pipe format; `describe --json` says which), with the root field unwrapped (`todo get 1` prints the todo, not `{"data":{"todo":...}}`); `--json` forces it on a terminal. A mutation answering `null` prints `null`; a query for one object answered `null` is exit 5.

With `--all` or `--limit N` (the first N), a [paged](paging.md) list prints one JSON object per line (NDJSON); with neither, the server's page:

```console
$ acme todo list --limit 1
{"id":"1","text":"Try the ping query","done":false,"priority":null,"tags":["demo","ping"],"user":{"id":"1","name":"Alice","email":null,"role":"USER"},"createdAt":"2025-01-15T09:30:00Z","metadata":{"priority_label":"low","source":"seed"}}
```

Only the schema or `--select` changes the shape. `--jq` runs once over the answer wherever stdout goes; under `--all` or `--limit` over the collected list (`--all --jq length` counts). A run stopped at `MaxItems` (`llms.txt` names it) ends with exit 11: its count means "at least". Data goes to stdout, notes and warnings to stderr.

## Errors are one JSON line

Every failure, the app's own commands' too, ends stderr with one JSON line: `{"code","message","exit","path","requestId"}` (`path` and `requestId` only when known). `code` is the server's error code when there is one, else the runner's own (`usage`, `confirmation_required`, ...):

```console
$ acme fail --code todo.NOT_FOUND
{"code":"todo.NOT_FOUND","message":"fail called","exit":5,"path":["fail"]}
```

A terminal first gets `acme: fail called`. No error holds a variable, request body, answer value or secret: it shows as `(not shown)`. Command-line mistakes are exit 2 and name the flag or command, an unknown one only when no value of the run is that word:

```console
$ acme ping "--bogus-flag secretvalue"
{"code":"usage","message":"unknown flag: --bogus-flag","exit":2}
$ acme todo get 1 2 extra
{"code":"usage","message":"todo get takes 1 argument(s), got 3","exit":2}
$ acme todo creat --text hello
{"code":"usage","message":"unknown command \"creat\" for acme todo; run `acme todo --help` to list them","exit":2}
```

With `commands.HTTPSender` a proxy's non-GraphQL error keeps its code and message. A panic in the app's code is exit 1, code `internal`, without its stack. A custom command running another program may end with its exit code and no JSON line.

## Exit codes

The same in every app, which maps its error codes to them with [`Errors`](generator.md#errors); `describe --json` and `llms.txt` list them too:

| Exit | Name | When | What a caller does |
|---|---|---|---|
| 0 | `ok` | Success, or stdout's reader left early. | Read stdout. |
| 1 | `api_error` | The API refused the request, or the answer is not GraphQL. Also code `hook_failed` (an app hook failed) and `internal` (an app bug). | Read `message`. |
| 2 | `usage` | A bad command line or input JSON (an unknown field, a wrong kind), a missing value, a prompt needed without a terminal, a secret in argv. | Fix the command line. |
| 3 | `unauthenticated` | No token or token refused (HTTP 401 or a mapped code). | Sign in. |
| 4 | `forbidden` | No permission (HTTP 403 or a mapped code). | Stop. |
| 5 | `not_found` | A mapped code, a lookup that found nothing, or a query for a single object answered `null`. | Treat as absent. |
| 6 | `conflict` | Already exists or version mismatch (HTTP 409 or a mapped code). | Re-read, then retry. |
| 7 | `rate_limited` | HTTP 429 or a mapped code. | Wait, then retry. |
| 8 | `unavailable` | Server unreachable, timeout, HTTP 5xx. | Retry later. |
| 9 | `schema_mismatch` | The server does not know a field or argument (`GRAPHQL_VALIDATION_FAILED`). | Update the binary or fix `--select`. |
| 10 | `confirmation_required` | No `--yes` (or right `--confirm`) without a terminal, or the answer was no. | Re-run with the flag the message names, if intended. |
| 11 | `partial` | Data and errors came back; the data is printed. Also `paging_loop`, `paging_cut`, `paging_capped` (`subCodes`): paging cut short. | Use the data, report the errors. |
| 12 | `output_failed` | The request ran, but printing its answer failed (a key the style cannot write). | Do not retry a change; read it with `-o json`. |
| 64 to 113 | app | The app's own codes ([`Errors.Exits`](generator.md#errors); acme's [exit 70](example-walkthrough.md#errors-and-exit-codes)). | See `describe --json`. |
| 130 | `interrupted` | Ctrl-C, also at a prompt ([output](example-walkthrough.md#errors-and-exit-codes)). | |
| 128+n | | A program run by a custom command was killed by signal n. | |

The runner never retries.

## Discover commands with describe

`describe --json` prints every command (kind, operation, flags, positionals, confirmation, formats, columns, paging), the translation flags as the app named them, values, groups and exit codes. Plain `describe` indents it on a terminal. A command's `runnerFlags` are the translation flags it has (`key`: the default name, as in `Options.Flags`; `flag`, `short`: this app's spelling); any other is refused with exit 2. A flag's `except` lists commands in its scope that take it otherwise (`flag`: how; none: not at all). `describe --json COMMAND` prints one, by any alias path too:

```console
$ acme describe --json todo stats
{"app":"acme","version":"dev","command":{"name":"todo stats","kind":"custom","custom":{"mode":"add","flags":{"by-user":{"type":"bool","doc":"count per user"}}},"summary":"Count open and done todos","doc":"Reads every todo (all pages) and prints how many are open and done, per user.","examples":["acme todo stats","acme todo stats --by-user -o yaml"],"flags":[{"flag":"by-user","kind":"bool","doc":"count per user"}],"runnerFlags":[{"key":"output","flag":"output","short":"o"},{"key":"json","flag":"json"},{"key":"jq","flag":"jq"},{"key":"yes","flag":"yes","short":"y"},{"key":"dry-run","flag":"dry-run"},{"key":"no-headers","flag":"no-headers"}],"confirm":null,"output":{"formats":["json","table","yaml"]}},"exitCodes":{"0":"ok","1":"api_error","2":"usage","3":"unauthenticated","4":"forbidden","5":"not_found","6":"conflict","7":"rate_limited","8":"unavailable","9":"schema_mismatch","10":"confirmation_required","11":"partial","12":"output_failed","70":"wrong_endpoint","130":"interrupted"},"subCodes":{"11":["paging_loop","paging_cut","paging_capped"]}}
```

A secret argument shows as its `--<flag>-stdin` switch: `kind` `bool`, the value's `valueKind`, `"secret": true`, `requiredWithoutTerminal` (a terminal asks) for `required`. Positionals are under `positional`. Hidden commands and `HiddenFlag` arguments are only here (`"hidden": true`).

COMMAND can be any mounted command: a group (`kind` `group`; `runs`: the list command it runs), the runner's `describe` and `api graphql` (`builtin`), or one of the app's own commands and cobra's `help` and `completion` (`app`). Those show their flags (a bare group: its list command's), `runnerFlags` and a group's `commands`. `describe --llms` prints the whole page: with COMMAND or `--json` it is exit 2.

## llms.txt

The generator writes `llms.txt` beside the command list, and `describe --llms` prints it: the translation flags, every visible command (and `api graphql`) with its flags, scoped runner flags and examples, the output and error rules and the exit codes. The start of the example's page:

```console
$ acme describe --llms | head -n 7
# acme

> Todos and users of the mock API.

Sign-in, the server address and the app's own flags are described by `acme --help`.
Every command below prints JSON when piped; every error, the app's own commands' too, is one JSON line on stderr; exit codes are listed at the end.
The commands below never prompt without a terminal or with JSON output: pass --yes for commands that ask and secrets through their --<flag>-stdin switch.
```

The full page: [`examples/commands/acme/cmdlist/llms.txt`](../../examples/commands/acme/cmdlist/llms.txt). `describe --llms` comes from the compiled list and `Mount` options: it matches the binary.

### Which llms.txt to publish

Publish the generated `cmdlist/llms.txt` with the binary, which prints it too (`describe --llms`). They agree when `gen/main.go` gets the app's flag settings ([one shared variable](flags.md#share-the-flag-settings-with-mount)). Only the mounted app knows its own commands and the mask mode.

### Ship it as an agent skill

A skill is a `SKILL.md`: front matter (`name`, `description`), then instructions, which `describe --llms` prints. Rebuild it each release:

```sh
{ printf '%s\n' --- 'name: acme' 'description: Run acme commands.' --- ''; acme describe --llms; } > skills/acme/SKILL.md
```

## Preview with --dry-run

`--dry-run` prints the GraphQL request as one JSON line, `{lookups?, operation, kind, document, variables, confirm?}`, and never calls `Send`, not even for lookups. Secret variables are redacted; `confirm` is the question a command would ask; no URL or headers.

Each lookup a real run sends (a value's fallback, a `commands.Query` lookup in `Value`, a list lookup) is under `lookups`, with its `document`; the variable it fills carries a stand-in: `$fallback:<value>`, `$lookup:<value>` or `$resolved:<resolver>`.

```console
$ acme todo complete-all --dry-run
{"operation":"completeAllTodos","kind":"mutation","document":"mutation { completeAllTodos }","variables":{},"confirm":"Mark every todo done?"}
```

A dry run runs no hooks and ignores `--jq`.

## Secrets

Whatever the hooks set:

- **No secret argument in argv.** A secret argument, JSON or input object has only `--<flag>-stdin` (or a terminal's hidden prompt); `--<flag> VALUE` is refused, unechoed. An empty or blank required secret or ID is exit 2. Inline JSON may not hold a secret field (give it through `--input-json -`, a file or `--<field>-stdin`):

  ```
  $ acme echo --message "in argv"
  {"code":"usage","message":"--message is secret and cannot be given on the command line; use --message-stdin or run on a terminal to be asked.","exit":2}
  ```
- **One reader of stdin.** Two stdin readers (`--<flag>-stdin`, `-`) are exit 2 before either reads.
- **No secret in errors.** Errors never quote a secret or any other value.
- **Masked by default.** Secret answer fields print as `••••••` in every format, under any `--select` or alias, in `api graphql` and a custom command's print, unless `--show-secrets` ([settings](output.md#step-7--mark-secret-answer-fields)).
- **A mask mode for agents.** An app can offer a mode an agent switches on (`ACME_AGENT=1`) through `Options.MaskSecrets`: every secret field then prints masked, over `--show-secrets` and a `SecretsShow` command (an export: real values) ([how](output.md#step-8--mask-every-secret-in-an-agents-mode)).
- **Redacted in dry runs and hooks.** `--dry-run` and Go hooks see secret variables as `[redacted]` (`api graphql`'s too), unless a hook has `commands.NeedsSecrets`. A `Sensitive` command sets `Request.Sensitive`, so the app's sender [skips logging the answer](output.md#step-9--keep-secret-answers-out-of-your-logs).
- **Tokens are the app's.** The runner never reads, stores or prints one.

## Calls the commands do not cover

`api graphql` sends any document through the same `Send`, error mapping and `--dry-run`:

```console
$ acme api graphql --query 'query($id: ID!) { todo(id: $id) { id text } }' --var id=2
{"todo":{"id":"2","text":"Create your first todo"}}
```

`--var NAME=VALUE` repeats (each name once; text for a `String` or `ID` variable, else JSON if it parses; built-in and input types are checked); a secret argument's takes `--var-stdin NAME`. `--file` reads it from a file or `-`. It asks nothing: a mutation runs unconfirmed.

An app can turn off `describe` and `api graphql` (`List.Agents.Describe`, `List.Agents.RawAPI`); both are then unknown commands, exit 2 ([the hook and its output](example-walkthrough.md#for-agents)).

## Try it

Ask for something missing; branch on the exit code (5), not the message:

```console
$ acme user get 7
{"code":"not_found","message":"user get found nothing","exit":5}
$ acme todo list --select 'id text' --jq 'map(.id)'
["1","2"]
```

## Pitfalls

- **A pseudo-terminal is a terminal.** A harness's pty gets tables, indented JSON, prompts and a human error line first; pass `--json` (no prompts then) and read stderr's last line.
- **`--jq` with `-o table`.** Results print as JSON unless a format is named; under `-o table` a plain result prints alone, objects go through the columns (exit 12 when unreadable).
- **Exit 11 still prints data.** On `partial`, stdout holds the data and stderr the error.

## Related

- [Getting started](getting-started.md): build an app like acme.
- [Example walkthrough](example-walkthrough.md): acme's code and every output.
- [Generator reference](generator.md#errors): mapping an API's error codes to exits.
- [The runner in Go](runner.md): `Options.MaskSecrets`, `commands.Exit` and custom commands.
