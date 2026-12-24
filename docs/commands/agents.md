# Agents and scripts

What scripts and AI agents can rely on, whatever the sender; each promise is tested (`agents_test.go`, `security_test.go`).

## Before you start

Examples run `acme` ([`examples/commands/acme/`](../../examples/commands/acme/README.md)) against mockapi with `ACME_TOKEN=tok_demo` and stdout piped.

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

- Sign in as `acme --help` says; acme reads `ACME_TOKEN`.
- Pipe a secret argument to its `--<flag>-stdin` switch. `--<flag> VALUE` is refused.
- Pass `--yes` to commands that ask; without it they exit 10, unsent. One with a `match` takes `--confirm <value>`; one that asks only `sometimes` may run at once: `--dry-run` first. With [`Everywhere`](flags.md#rename-shorten-or-turn-them-off) all accept `-y`.
- Stdout is JSON (piped `--all`: NDJSON), stderr's last line the JSON error and [exit code](#exit-codes).
- `describe --json` lists every command.

## It never waits for input

Nothing prompts without a terminal on stdin, under `--json` or `-o json`, or in mask mode; a needed secret is exit 2, naming its flag:

```console
$ acme echo < /dev/null
{"code":"usage","message":"no terminal to ask for the message; pass it with --message-stdin","exit":2}
```

A command that asks sends only lookups and exits 10 without `--yes`:

```console
$ acme todo delete 1 < /dev/null
{"code":"confirmation_required","message":"todo delete changes data; pass --yes to run it without a terminal.","exit":10}
```

Pipes get no colour.

## Output is stable JSON

Piped or redirected, a generated command prints compact JSON of the answer (or the pipe format `describe --json` names), with the root field unwrapped (the todo, not `{"data":{"todo":...}}`); `--json` forces it on a terminal. A mutation answering `null` prints `null`; a query for one object answered `null` is exit 5.

With `--all` or `--limit N` (the first N), a [paged](paging.md) list prints one JSON item per line (NDJSON) in a pipe, one array on a terminal or with `--jq`; with neither, the server's page:

```console
$ acme todo list --limit 1
{"id":"1","text":"Try the ping query","done":false,"priority":null,"tags":["demo","ping"],"user":{"id":"1","name":"Alice","email":null,"role":"USER"},"createdAt":"2025-01-15T09:30:00Z","metadata":{"priority_label":"low","source":"seed"}}
```

Only the schema or `--select` changes it. `--jq` runs over the answer, under `--all` or `--limit` over the collected list (`--all --jq length` counts). A run stopped at `MaxItems` (in `llms.txt`) is exit 11: its count means "at least". Notes go to stderr.

## Errors are one JSON line

Every failure, app commands' too, ends stderr with: `{"code","message","exit","path","requestId"}` (the last two when known). `code` is the server's when there is one, else the runner's own (`usage`, ...):

```console
$ acme fail --code todo.NOT_FOUND
{"code":"todo.NOT_FOUND","message":"fail called","exit":5,"path":["fail"]}
```

A terminal gets `acme: fail called` first. `(not shown)` replaces a value of the run in the message, path or request id, and a secret in any field. Command-line mistakes are exit 2, naming the flag or command (unless the run has that word as a value):

```console
$ acme ping "--bogus-flag secretvalue"
{"code":"usage","message":"unknown flag: --bogus-flag","exit":2}
$ acme todo get 1 2 extra
{"code":"usage","message":"todo get takes 1 argument(s), got 3","exit":2}
$ acme todo creat --text hello
{"code":"usage","message":"unknown command \"creat\" for acme todo; run `acme todo --help` to list them","exit":2}
```

`commands.HTTPSender` keeps a proxy's non-GraphQL code and message. An app's panic is exit 1, `internal`, no stack. A command running a program may end with its exit code alone.

## Exit codes

Every app maps its errors to these codes with [`Errors`](generator.md#errors); `describe --json` and `llms.txt` list them:

| Exit | Name | When | What a caller does |
|---|---|---|---|
| 0 | `ok` | Success, stdout's reader left, or a change refused inside the answer (`userErrors`), if [not mapped](runner.md#step-9--fail-on-a-change-refused-inside-the-answer). | Read stdout. |
| 1 | `api_error` | The API refused the request, or the answer is not GraphQL (any 2xx status) or has the wrong shape. Also `hook_failed` (an app hook) and `internal` (an app bug). | Read `message`. |
| 2 | `usage` | A bad command line or input JSON (an unknown field, a wrong kind), a missing value, unreadable files or stdin, a prompt without a terminal, a secret in argv. | Fix it. |
| 3 | `unauthenticated` | No token or token refused (HTTP 401 or a mapped code). | Sign in. |
| 4 | `forbidden` | No permission (HTTP 403 or a mapped code). | Stop. |
| 5 | `not_found` | HTTP 404 or a mapped code, a lookup finding nothing, or a single object's query answered `null`. | Absent; if `message` says HTTP 404, check the address. |
| 6 | `conflict` | Already exists or version mismatch (HTTP 409 or a mapped code). | Re-read, retry. |
| 7 | `rate_limited` | HTTP 429 or a mapped code. | Wait, retry. |
| 8 | `unavailable` | Server unreachable, timeout, HTTP 5xx or a mapped code. | Retry later; check a change first. |
| 9 | `schema_mismatch` | A field or argument the server lacks (`GRAPHQL_VALIDATION_FAILED`). | Update the binary or fix `--select`. |
| 10 | `confirmation_required` | No `--yes` (or right `--confirm`) without a terminal, or the answer was no. | Re-run with the flag it names, if intended. |
| 11 | `partial` | Data and errors came; the data is printed (an app's own command may not). `code` is the server's, if any. Also `paging_loop`, `paging_cut`, `paging_capped` (`subCodes`): paging cut short. | Use the data; report it. |
| 12 | `output_failed` | Printing the answer failed (a key the style cannot write, a full disk). `message` says when nothing was sent (`describe`, a dry run). | Do not retry a change; read it with `-o json`. |
| 64 to 113 | app | The app's own ([`Errors.Exits`](generator.md#errors); acme's [exit 70](example-walkthrough.md#errors-and-exit-codes)). | `describe --json`. |
| 130 | `interrupted` | Ctrl-C, at any time ([output](example-walkthrough.md#errors-and-exit-codes)); outside a shell, SIGINT. | Check a change `message` names. |
| 128+n | | A program run by a custom command was killed by signal n. | |

The runner never retries. A failure after a mutation was sent says `(the change had run)`, `(the change was sent and may have run)` or `(an earlier change had run)`. Check before a rerun. A failed [lookup](values.md) adds `(the lookup of projectId failed; only lookups were sent)`.

## Discover commands with describe

`describe --json` prints every command (kind, operation, confirmation, formats, columns, paging), the app's translation flags, values, groups and exit codes. A command's `flags` are its own, with a `kind`; `runnerFlags` the runner's (`key`: the name in `Options.Flags`; `flag`, `short`: this app's spelling); any other is exit 2. A flag's `except` lists commands that take it otherwise (`flag`: how; none: not at all). `describe --json COMMAND` prints one, by any alias:

```console
$ acme describe --json todo stats
{"app":"acme","version":"dev","command":{"name":"todo stats","kind":"custom","custom":{"mode":"add","flags":{"by-user":{"type":"bool","doc":"count per user"}}},"summary":"Count open and done todos","doc":"Reads every todo (all pages) and prints how many are open and done, per user.","examples":["acme todo stats","acme todo stats --by-user -o yaml"],"flags":[{"flag":"by-user","kind":"bool","doc":"count per user"}],"runnerFlags":[{"key":"output","flag":"output","short":"o"},{"key":"json","flag":"json"},{"key":"jq","flag":"jq"},{"key":"yes","flag":"yes","short":"y"},{"key":"dry-run","flag":"dry-run"},{"key":"no-headers","flag":"no-headers"}],"confirm":null,"output":{"formats":["json","table","yaml"]}},"exitCodes":{"0":"ok","1":"api_error","2":"usage","3":"unauthenticated","4":"forbidden","5":"not_found","6":"conflict","7":"rate_limited","8":"unavailable","9":"schema_mismatch","10":"confirmation_required","11":"partial","12":"output_failed","70":"wrong_endpoint","130":"interrupted"},"subCodes":{"11":["paging_loop","paging_cut","paging_capped"]}}
```

A secret is its `--<flag>-stdin` switch: `valueKind`, `"secret": true`, `requiredWithoutTerminal`. Positionals are under `positional`. Only here: hidden commands and `HiddenFlag` arguments (`"hidden": true`).

A switch is `kind` `bool`; `falseForm` (`--flag=false`) gives false, `sends` what each value sends. `default` is the flag's own; `argDefault` is sent without a flag that cannot say it. [`defaultWhen`](input.md#what-a-flag-left-out-means) has those for when object `when` is given (`byJSON`: by JSON); any field flag drops one with `replacedByFields`. `needs` are fields its JSON needs, by their path inside it; `needsWhen` and `requiredWhen` count once their object is given, or filled with no default holding them, a path from the argument (`o.auth`). `listForm` says how a list is given, `items` what a list of lists holds. A command's `values` have these keys too (`choices` `[]`: no text fits all it fills). `inputs` has each input type's fields, `enums` their enums' values (with COMMAND, 50 types; `inputsMore` counts the rest). A `required` value, or argument it fills, needs its flag or the app; `orFlags` give what it fills instead, `argDefaults` is its default. A confirmation `asks` `always`, or `sometimes` with `when` (jq) or `if` (the app's code); `matchNeeded`: asking without its `match` is exit 2.

COMMAND is a generated command, a group (`kind` `group`; `runs`: its list), `describe`, `api graphql` (`builtin`), or the app's own, cobra's (`app`). A group shows its `commands` and what its list command takes.

## llms.txt

The generator writes `llms.txt` beside the command list, and `describe --llms` prints it (with COMMAND or `--json`: exit 2): the translation flags, every visible command (and `api graphql`) with its flags, scoped runner flags and examples, the output and error rules, the exit codes:

```console
$ acme describe --llms | head -n 7
# acme

> Todos and users of the mock API.

Sign-in, the server address and the app's own flags are described by `acme --help`.
Every command below prints JSON when piped; every error, the app's own commands' too, is one JSON line on stderr; exit codes are listed at the end.
The commands below never prompt without a terminal or with JSON output: pass --yes for commands that ask and secrets through their --<flag>-stdin switch.
```

[Full page](../../examples/commands/acme/cmdlist/llms.txt). `describe --llms` matches the binary. Markdown in a description is quoted: each `### ` line is a command.

### Which llms.txt to publish

Publish `cmdlist/llms.txt`: `describe --llms`, when `gen/main.go` gets the [flag settings](flags.md#share-the-flag-settings-with-mount). Only the mounted app knows its commands and mask mode.

### Ship it as an agent skill

A `SKILL.md` is front matter, then `describe --llms`. Each release:

```sh
{ printf '%s\n' --- 'name: acme' 'description: Run acme commands.' --- ''; acme describe --llms; } > skills/acme/SKILL.md
```

## Preview with --dry-run

`--dry-run` prints one JSON line, `{lookups?, operation, kind, document, variables, confirm?, confirmUnsure?}`, never calling `Send`. `confirm` is the run's question.

`lookups` holds each lookup a run sends, once, in order, with `document` and `variables`; what one finds is a stand-in: `$fallback:<value>`, `$lookup:<value>` or `$resolved:<resolver>`. `confirmUnsure` lists what hangs on one: `asks` (it may not ask), `text` (`confirm` shows a stand-in), `match` (`--confirm` not compared, or none to type back).

```console
$ acme todo complete-all --dry-run
{"operation":"completeAllTodos","kind":"mutation","document":"mutation { completeAllTodos }","variables":{},"confirm":"Mark every todo done?"}
```

No hooks run, nor `--jq`.

## Secrets

- **No secret argument in argv.** A secret argument, JSON or input object has only `--<flag>-stdin` (or a terminal's hidden prompt); `--<flag> VALUE` is refused, unechoed. An empty or blank required secret or ID is exit 2. Inline JSON may not hold a secret field (give it through `--input-json -`, a file or `--<field>-stdin`):

  ```
  $ acme echo --message "in argv"
  {"code":"usage","message":"--message is secret and cannot be given on the command line; use --message-stdin or run on a terminal to be asked.","exit":2}
  ```
- **One reader of stdin.** Two stdin readers (`--<flag>-stdin`, `-`) are exit 2 before either reads.
- **No secret in errors** ([limits](../choosing/commands-secrets.md#what-an-error-line-hides)).
- **Masked by default.** Secret answer fields print as `••••••` in every format, under any `--select` or alias, in `api graphql` and a custom command's print, unless `--show-secrets` ([settings](output.md#step-7--mark-secret-answer-fields)).
- **A mask mode for agents.** `Options.MaskSecrets` lets an agent (`ACME_AGENT=1`) mask every secret field, over `--show-secrets` and `SecretsShow` ([how](output.md#step-8--mask-every-secret-in-an-agents-mode)).
- **Redacted in dry runs and hooks.** `--dry-run` and Go hooks see secrets, [those in a document](input.md#secrets-in-a-document) too, as `[redacted]`, unless a hook has `commands.NeedsSecrets`. A `Sensitive` command sets `Request.Sensitive`: the app's sender [logs no answer](output.md#step-9--keep-secret-answers-out-of-your-logs).
- **Tokens are the app's,** never printed.

## Calls the commands do not cover

`api graphql` sends one operation's document through the same `Send`, error mapping and `--dry-run`:

```console
$ acme api graphql --query 'query($id: ID!) { todo(id: $id) { id text } }' --var id=2
{"todo":{"id":"2","text":"Create your first todo"}}
```

`--var NAME=VALUE` repeats (each name once; known types read as flags are, or JSON `null` and lists; others JSON if it parses, else text); a secret argument's takes `--var-stdin NAME`, never `--query`. `--file` takes a file or `-`; two operations are exit 2. A mutation runs unconfirmed.

`List.Agents.Describe` and `List.Agents.RawAPI` turn off `describe` and `api graphql`; both are then unknown commands, exit 2 ([the hook and its output](example-walkthrough.md#for-agents)).

## Try it

Ask for something missing (exit 5):

```console
$ acme user get 7
{"code":"not_found","message":"user get found nothing","exit":5}
$ acme todo list --select 'id text' --jq 'map(.id)'
["1","2"]
```

## Pitfalls

- **A pseudo-terminal is a terminal:** tables, prompts, a human error line first; pass `--json`.
- **`--jq` with `-o table`.** A plain result prints as unquoted text; objects without the columns' fields show their own.

## Related

- [Getting started](getting-started.md)
- [Example walkthrough](example-walkthrough.md)
- [Generator reference](generator.md#errors)
- [The runner in Go](runner.md)
