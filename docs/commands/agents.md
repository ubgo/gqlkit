# Agents and scripts

What scripts and AI agents can rely on, however the app sends requests; each promise has a runner test (`agents_test.go`, `security_test.go`).

## Before you start

The examples run `acme` ([`examples/commands/acme/`](../../examples/commands/acme/README.md)) against mockapi with `ACME_TOKEN=tok_demo` and stdout piped.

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
- Pipe a secret argument to its `--<flag>-stdin` switch. `--<flag> VALUE` is refused.
- Pass `--yes` to commands that ask; without it they exit 10 and send nothing. One whose confirmation has a `match` takes `--confirm <value>` instead; one that asks only `sometimes` may run at once: `--dry-run` first. With [`Everywhere`](flags.md#rename-shorten-or-turn-them-off) all accept `-y`.
- Read stdout as JSON (piped `--all`: NDJSON), stderr's last line as the JSON error.
- Branch on the [exit code](#exit-codes).
- `describe --json` lists every command.
- `--dry-run` shows the request before a change.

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

A pipe gets no colour or spinner.

## Output is stable JSON

When stdout is not a terminal, a generated command prints compact JSON of the answer (unless it names another pipe format; `describe --json` says which), with the root field unwrapped (`todo get 1` prints the todo, not `{"data":{"todo":...}}`); `--json` forces it on a terminal. A mutation answering `null` prints `null`; a query for one object answered `null` is exit 5.

With `--all` or `--limit N` (the first N), a [paged](paging.md) list prints one JSON item per line (NDJSON) in a pipe, one array on a terminal or with `--jq`; with neither, the server's page:

```console
$ acme todo list --limit 1
{"id":"1","text":"Try the ping query","done":false,"priority":null,"tags":["demo","ping"],"user":{"id":"1","name":"Alice","email":null,"role":"USER"},"createdAt":"2025-01-15T09:30:00Z","metadata":{"priority_label":"low","source":"seed"}}
```

Only the schema or `--select` changes the shape. `--jq` runs once over the answer, under `--all` or `--limit` over the collected list (`--all --jq length` counts). A run stopped at `MaxItems` (in `llms.txt`) is exit 11: its count means "at least". Data goes to stdout, notes and warnings to stderr.

## Errors are one JSON line

Every failure, the app's own commands' too, ends stderr with one JSON line: `{"code","message","exit","path","requestId"}` (`path` and `requestId` only when known). `code` is the server's error code when there is one, else the runner's own (`usage`, `confirmation_required`, ...):

```console
$ acme fail --code todo.NOT_FOUND
{"code":"todo.NOT_FOUND","message":"fail called","exit":5,"path":["fail"]}
```

A terminal first gets `acme: fail called`. `(not shown)` replaces a value of the run in the message, path or request id, and a secret in any field. Command-line mistakes are exit 2 and name the flag or command, an unknown one only when no value of the run is that word:

```console
$ acme ping "--bogus-flag secretvalue"
{"code":"usage","message":"unknown flag: --bogus-flag","exit":2}
$ acme todo get 1 2 extra
{"code":"usage","message":"todo get takes 1 argument(s), got 3","exit":2}
$ acme todo creat --text hello
{"code":"usage","message":"unknown command \"creat\" for acme todo; run `acme todo --help` to list them","exit":2}
```

`commands.HTTPSender` keeps the code and message of a proxy's non-GraphQL error (a failed status). A panic in the app's code is exit 1, code `internal`, without its stack. A custom command running another program may end with its exit code and no JSON line.

## Exit codes

Every app has the same codes and maps its errors to them with [`Errors`](generator.md#errors); `describe --json` and `llms.txt` list them:

| Exit | Name | When | What a caller does |
|---|---|---|---|
| 0 | `ok` | Success, or stdout's reader left early. | Read stdout. |
| 1 | `api_error` | The API refused the request, or the answer is not GraphQL (any 2xx status) or has the wrong shape. Also `hook_failed` (an app hook) and `internal` (an app bug). | Read `message`. |
| 2 | `usage` | A bad command line or input JSON (an unknown field, a wrong kind), a missing value, unreadable files or stdin, a prompt needed without a terminal, a secret in argv. | Fix the command line. |
| 3 | `unauthenticated` | No token or token refused (HTTP 401 or a mapped code). | Sign in. |
| 4 | `forbidden` | No permission (HTTP 403 or a mapped code). | Stop. |
| 5 | `not_found` | A mapped code, a lookup that found nothing, or a query for a single object answered `null`. | Treat as absent. |
| 6 | `conflict` | Already exists or version mismatch (HTTP 409 or a mapped code). | Re-read, then retry. |
| 7 | `rate_limited` | HTTP 429 or a mapped code. | Wait, then retry. |
| 8 | `unavailable` | Server unreachable, timeout, HTTP 5xx. | Retry later. |
| 9 | `schema_mismatch` | The server does not know a field or argument (`GRAPHQL_VALIDATION_FAILED`). | Update the binary or fix `--select`. |
| 10 | `confirmation_required` | No `--yes` (or right `--confirm`) without a terminal, or the answer was no. | Re-run with the flag the message names, if intended. |
| 11 | `partial` | Data and errors came back; the data is printed. `code` is the server's, if any. Also `paging_loop`, `paging_cut`, `paging_capped` (`subCodes`): paging cut short. | Use the data, report the errors. |
| 12 | `output_failed` | The request ran, but printing its answer failed (a key the style cannot write, a full disk). `message` says when no request was sent (`describe`, a dry run). | Do not retry a change; read it with `-o json`. |
| 64 to 113 | app | The app's own codes ([`Errors.Exits`](generator.md#errors); acme's [exit 70](example-walkthrough.md#errors-and-exit-codes)). | See `describe --json`. |
| 130 | `interrupted` | Ctrl-C, at any time ([output](example-walkthrough.md#errors-and-exit-codes)); outside a shell, SIGINT. | If `message` names a change, check it. |
| 128+n | | A program run by a custom command was killed by signal n. | |

The runner never retries.

## Discover commands with describe

`describe --json` prints every command (kind, operation, flags, positionals, confirmation, formats, columns, paging), the translation flags as the app named them, values, groups and exit codes. A command's `runnerFlags` are its translation flags (`key`: the name in `Options.Flags`; `flag`, `short`: this app's spelling); any other is refused with exit 2. A flag's `except` lists commands in its scope that take it otherwise (`flag`: how; none: not at all). `describe --json COMMAND` prints one, by any alias path too:

```console
$ acme describe --json todo stats
{"app":"acme","version":"dev","command":{"name":"todo stats","kind":"custom","custom":{"mode":"add","flags":{"by-user":{"type":"bool","doc":"count per user"}}},"summary":"Count open and done todos","doc":"Reads every todo (all pages) and prints how many are open and done, per user.","examples":["acme todo stats","acme todo stats --by-user -o yaml"],"flags":[{"flag":"by-user","kind":"bool","doc":"count per user"}],"runnerFlags":[{"key":"output","flag":"output","short":"o"},{"key":"json","flag":"json"},{"key":"jq","flag":"jq"},{"key":"yes","flag":"yes","short":"y"},{"key":"dry-run","flag":"dry-run"},{"key":"no-headers","flag":"no-headers"}],"confirm":null,"output":{"formats":["json","table","yaml"]}},"exitCodes":{"0":"ok","1":"api_error","2":"usage","3":"unauthenticated","4":"forbidden","5":"not_found","6":"conflict","7":"rate_limited","8":"unavailable","9":"schema_mismatch","10":"confirmation_required","11":"partial","12":"output_failed","70":"wrong_endpoint","130":"interrupted"},"subCodes":{"11":["paging_loop","paging_cut","paging_capped"]}}
```

A secret shows as its `--<flag>-stdin` switch: `valueKind` (the value's), `"secret": true`, `requiredWithoutTerminal`. Positionals are under `positional`. Hidden commands and `HiddenFlag` arguments are only here (`"hidden": true`).

Each flag is described as it is given. A switch is `kind` `bool`; `falseForm` (`--flag=false`) gives false, `sends` says what each value sends (a `BoolMap`, an `Invert`). `default` is the flag's own; `argDefault` is sent without a flag that cannot say it. `needs` are fields its JSON must hold; `needsWhen` and `requiredWhen` count once the optional object they name is given. A confirmation `asks` `always`, or `sometimes` with `when` (jq) or `if` (the app's code).

COMMAND can be any mounted command: a group (`kind` `group`; `runs`: its list command), `describe` and `api graphql` (`builtin`), or one of the app's own and cobra's (`app`). Those show their flags, `runnerFlags` and a group's `commands`. `describe --llms` prints the whole page: with COMMAND or `--json` it is exit 2.

## llms.txt

The generator writes `llms.txt` beside the command list, and `describe --llms` prints it: the translation flags, every visible command (and `api graphql`) with its flags, scoped runner flags and examples, the output and error rules and the exit codes. It starts:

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

Publish `cmdlist/llms.txt` with the binary. It agrees with `describe --llms` when `gen/main.go` gets the app's flag settings ([one shared variable](flags.md#share-the-flag-settings-with-mount)). Only the mounted app knows its own commands and the mask mode.

### Ship it as an agent skill

A skill is a `SKILL.md`: front matter (`name`, `description`), then instructions, which `describe --llms` prints. Rebuild it each release:

```sh
{ printf '%s\n' --- 'name: acme' 'description: Run acme commands.' --- ''; acme describe --llms; } > skills/acme/SKILL.md
```

## Preview with --dry-run

`--dry-run` prints the GraphQL request as one JSON line, `{lookups?, operation, kind, document, variables, confirm?}`, and never calls `Send`. Secret variables are redacted; `confirm` is the question a command would ask; no URL or headers.

Each lookup a real run sends is under `lookups`, with its `document`; the variable it fills carries a stand-in: `$fallback:<value>`, `$lookup:<value>` or `$resolved:<resolver>`.

```console
$ acme todo complete-all --dry-run
{"operation":"completeAllTodos","kind":"mutation","document":"mutation { completeAllTodos }","variables":{},"confirm":"Mark every todo done?"}
```

A dry run runs no hooks and ignores `--jq`.

## Secrets

Always:

- **No secret argument in argv.** A secret argument, JSON or input object has only `--<flag>-stdin` (or a terminal's hidden prompt); `--<flag> VALUE` is refused, unechoed. An empty or blank required secret or ID is exit 2. Inline JSON may not hold a secret field (give it through `--input-json -`, a file or `--<field>-stdin`):

  ```
  $ acme echo --message "in argv"
  {"code":"usage","message":"--message is secret and cannot be given on the command line; use --message-stdin or run on a terminal to be asked.","exit":2}
  ```
- **One reader of stdin.** Two stdin readers (`--<flag>-stdin`, `-`) are exit 2 before either reads.
- **No secret in errors** ([limits](../choosing/commands-secrets.md#what-an-error-line-hides)).
- **Masked by default.** Secret answer fields print as `••••••` in every format, under any `--select` or alias, in `api graphql` and a custom command's print, unless `--show-secrets` ([settings](output.md#step-7--mark-secret-answer-fields)).
- **A mask mode for agents.** `Options.MaskSecrets` lets an agent switch on (`ACME_AGENT=1`) masking of every secret field, over `--show-secrets` and `SecretsShow` ([how](output.md#step-8--mask-every-secret-in-an-agents-mode)).
- **Redacted in dry runs and hooks.** `--dry-run` and Go hooks see secrets, [those in a document](input.md#secrets-in-a-document) too, as `[redacted]`, unless a hook has `commands.NeedsSecrets`. A `Sensitive` command sets `Request.Sensitive`: the app's sender [logs no answer](output.md#step-9--keep-secret-answers-out-of-your-logs).
- **Tokens are the app's.** The runner prints none; errors hide what `HTTPSender` sends.

## Calls the commands do not cover

`api graphql` sends any document through the same `Send`, error mapping and `--dry-run`:

```console
$ acme api graphql --query 'query($id: ID!) { todo(id: $id) { id text } }' --var id=2
{"todo":{"id":"2","text":"Create your first todo"}}
```

`--var NAME=VALUE` repeats (each name once; text for a `String` or `ID` variable, else JSON if it parses; built-in and input types are checked); a secret argument's takes `--var-stdin NAME`, never `--query`. `--file` reads it from a file or `-`. A mutation runs unconfirmed.

An app can turn off `describe` and `api graphql` (`List.Agents.Describe`, `List.Agents.RawAPI`); both are then unknown commands, exit 2 ([the hook and its output](example-walkthrough.md#for-agents)).

## Try it

Ask for something missing (exit 5):

```console
$ acme user get 7
{"code":"not_found","message":"user get found nothing","exit":5}
$ acme todo list --select 'id text' --jq 'map(.id)'
["1","2"]
```

## Pitfalls

- **A pseudo-terminal is a terminal.** A pty gets tables, prompts and a human error line first; pass `--json` (no prompts), read stderr's last line.
- **`--jq` with `-o table`.** A plain result prints as unquoted text; objects go through the columns (exit 12 when unreadable).

## Related

- [Getting started](getting-started.md): build an app like acme.
- [Example walkthrough](example-walkthrough.md): acme's code and every output.
- [Generator reference](generator.md#errors): mapping an API's error codes to exits.
- [The runner in Go](runner.md): `Options.MaskSecrets`, `commands.Exit` and custom commands.
