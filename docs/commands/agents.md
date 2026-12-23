# Agents and scripts

What a CI job, a shell script or an AI agent can rely on from the generated commands of every app, with the default settings. Read it when you write a script or an agent prompt around such an app, or when you publish one and want to know what its callers get. Each promise has a named test in the runner module (`agents_test.go`, `security_test.go`). How a request reaches the server is the app's own code; these promises hold whatever it does.

## Before you start

The examples use `acme`, the app in [`examples/commands/acme/`](../../examples/commands/acme/README.md), against mockapi with `ACME_TOKEN=tok_demo` set and stdout piped, as an agent runs it. Every output block is real: the example's test (`guide_test.go`) runs each command on this page and compares the output with the page.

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
- Pass a secret argument through its `--<flag>-stdin` flag. `--<flag> VALUE` is refused.
- Pass `--yes` to commands that ask; without it they exit 10 and send nothing. An app that sets `Everywhere` on `--yes` ([details](runner.md#mount-options)) accepts `-y` on every command, its own too, for scripts; `describe --json` lists under the flag (`except`) any command that takes it otherwise.
- Read stdout as JSON (NDJSON with `--all`), and stderr's last line as the JSON error.
- Branch on the exit code: 0 ok, 2 usage, 3 not signed in, 5 not found, 8 server unreachable, 10 needs `--yes`, and so on ([table](#exit-codes)).
- Run `describe --json` once to learn every command and flag.
- Use `--dry-run` to see the request before a change.

## It never waits for input

When stdin is not a terminal, nothing prompts: what would need a prompt is exit 2, naming the flag to pass:

```console
$ acme echo < /dev/null
{"code":"usage","message":"no terminal to ask for the message; pass it with --message-stdin","exit":2}
```

A command that asks for confirmation sends nothing and exits 10 without `--yes`:

```console
$ acme todo delete 1 < /dev/null
{"code":"confirmation_required","message":"todo delete changes data; pass --yes to run it without a terminal.","exit":10}
```

There is no colour and no spinner in a pipe.

## Output is stable JSON

When stdout is not a terminal, a generated command prints compact JSON of the answer (unless the app sets another pipe format, `List.Output.Default.Pipe`, or the command its own default, such as an export that prints `.env` lines; `llms.txt` and `describe --json` say which), with the schema's field names and the root field unwrapped (`todo get 1` prints the todo, not `{"data":{"todo":...}}`); `--json` forces it on a terminal. A query for a single nullable object that comes back `null` is exit 5, not an empty answer; a mutation that answers `null` prints `null`.

With `--all`, a [paged](paging.md) list prints one JSON object per line (NDJSON); `--limit N` stops after N items:

```console
$ acme todo list --all --limit 1
{"id":"1","text":"Try the ping query","done":false,"priority":null,"tags":["demo","ping"],"user":{"id":"1","name":"Alice","email":null,"role":"USER"},"createdAt":"2025-01-15T09:30:00Z","metadata":{"priority_label":"low","source":"seed"}}
```

The shape changes only when the schema or `--select` changes it; `--jq` filters it without a `jq` binary. Data goes to stdout only, notes and warnings to stderr.

## Errors are one JSON line

Every failure, the app's own commands included, writes one JSON line on stderr, last: `{"code","message","exit","path","requestId"}` (`path` and `requestId` only when known). `code` is the server's error code when there is one, else the runner's own (`usage`, `confirmation_required`, ...):

```console
$ acme fail --code todo.NOT_FOUND --message "no such todo"
{"code":"todo.NOT_FOUND","message":"no such todo","exit":5,"path":["fail"]}
```

On a terminal a short human line (`acme: no such todo`) comes first. An error never holds variables, the request body or a secret. Command-line mistakes are exit 2 and name the flag or command; they never repeat an argument's value (a format name, a command name or a file path you typed may be named back, a secret never):

```console
$ acme --bogus-flag secretvalue ping
{"code":"usage","message":"unknown flag: --bogus-flag","exit":2}
$ acme todo get 1 2 extra
{"code":"usage","message":"todo get takes 1 argument(s), got 3","exit":2}
$ acme help nope
{"code":"usage","message":"no help topic of that name; run `acme --help` to list the commands","exit":2}
```

With `commands.HTTPSender`, a proxy's non-GraphQL error body keeps its code and message in the error line. A custom command that runs another program may end with that program's exit code and no JSON line.

## Exit codes

The same in every app (the app maps its error codes to them with [`Errors`](generator.md#errors)); also listed by `describe --json` and at the end of `llms.txt`:

| Exit | Name | When | What a caller does |
|---|---|---|---|
| 0 | `ok` | Success. | Read stdout. |
| 1 | `api_error` | The API refused the request and no mapping is more specific, or the answer is not GraphQL. Also code `hook_failed` (an app hook failed), `paging_loop` (`--all` met a next cursor it had already followed) and `internal` (the app's Go code is wrong). | Read `message`. |
| 2 | `usage` | A bad command line, a missing value, a prompt needed without a terminal, a secret in argv. | Fix the command line. |
| 3 | `unauthenticated` | No token or token refused (HTTP 401 or a mapped code). | Sign in. |
| 4 | `forbidden` | No permission (HTTP 403 or a mapped code). | Stop. |
| 5 | `not_found` | A mapped code, a lookup that found nothing, or a query for a single object answered `null`. | Treat as absent. |
| 6 | `conflict` | Already exists or version mismatch (HTTP 409 or a mapped code). | Re-read, then retry. |
| 7 | `rate_limited` | HTTP 429 or a mapped code. | Wait, then retry. |
| 8 | `unavailable` | Server unreachable, timeout, HTTP 5xx. | Retry later. |
| 9 | `schema_mismatch` | The server does not know a field or argument (`GRAPHQL_VALIDATION_FAILED`). | Update the binary or fix `--select`. |
| 10 | `confirmation_required` | No `--yes` without a terminal, or the answer was no. | Re-run with `--yes` if intended. |
| 11 | `partial` | Data and errors came back; the data is printed. | Use the data, report the errors. |
| 64 to 113 | app | The app's own codes ([`Errors.Exits`](generator.md#errors); acme's [exit 70](example-walkthrough.md#errors-and-exit-codes)). | See `describe --json`. |
| 130 | `interrupted` | Ctrl-C, also at a prompt ([output](example-walkthrough.md#errors-and-exit-codes)). | |
| 128+n | | A program run by a custom command was killed by signal n. | |

The runner itself does not retry; retries belong to the app's sender.

## Discover commands with describe

`describe --json` prints every command with its kind, operation, flags, positional arguments, the runner flags it takes, confirmation, output formats, columns and paging, plus the translation flags (as the app named them), values, the groups (name, other names, summary) and exit codes. A command's `runnerFlags` are the translation flags it has as they are mounted: `key` is the flag's default name (as in `Options.Flags`), `flag` and `short` how this app spells it on this command (`cli-output` beside an API argument named `output`). A flag missing there is refused on that command with exit 2: a command whose answer is a plain value has no `select`. `describe --json COMMAND` prints one:

```console
$ acme describe --json todo stats
{"app":"acme","version":"dev","command":{"name":"todo stats","kind":"custom","custom":{"mode":"add","flags":{"by-user":{"type":"bool","doc":"count per user"}}},"summary":"Count open and done todos","doc":"Reads every todo (all pages) and prints how many are open and done, per user.","examples":["acme todo stats","acme todo stats --by-user -o yaml"],"flags":[{"flag":"by-user","kind":"bool","doc":"count per user"}],"runnerFlags":[{"key":"output","flag":"output","short":"o"},{"key":"json","flag":"json"},{"key":"jq","flag":"jq"},{"key":"yes","flag":"yes","short":"y"},{"key":"dry-run","flag":"dry-run"},{"key":"no-headers","flag":"no-headers"}],"confirm":null,"output":{"formats":["json","table","yaml"]}},"exitCodes":{"0":"ok","1":"api_error","2":"usage","3":"unauthenticated","4":"forbidden","5":"not_found","6":"conflict","7":"rate_limited","8":"unavailable","9":"schema_mismatch","10":"confirmation_required","11":"partial","130":"interrupted","70":"wrong_endpoint"}}
```

A secret argument shows as its `--<flag>-stdin` flag with `"secret": true`. Positional arguments are under `positional`; hidden commands have `"hidden": true`.

COMMAND can be any command under the app's root, not only one of the list: a group (`kind` `group`, with `runs` naming the list command a bare group runs), the runner's `describe` and `api graphql` (`builtin`), or one of the app's own commands and cobra's `help` and `completion` (`app`). Those are read from the command tree: name, summary, their own flags with type, default and help, `runnerFlags`, and `commands` under a group. `describe --llms` always prints the whole page, so `describe --llms COMMAND` is refused with exit 2.

## llms.txt

The generator writes `llms.txt` beside the command list, and `describe --llms` prints it: the translation flags, every visible command with its flags and examples, the output and error rules and the exit codes. Publish it with the binary so an agent can read it first. The start of the example's page:

```console
$ acme describe --llms | head -n 7
# acme

> Todos and users of the mock API.

Sign-in, the server address and the app's own flags are described by `acme --help`.
Every command below prints JSON when piped; every error, the app's own commands' too, is one JSON line on stderr; exit codes are listed at the end.
The commands below never prompt when stdin is not a terminal: pass --yes for commands that ask, and secrets through their --<flag>-stdin flag.
```

The full page: [`examples/commands/acme/cmdlist/llms.txt`](../../examples/commands/acme/cmdlist/llms.txt). `describe --llms` is built from the list compiled into the binary and the app's `Mount` options, so it matches the installed version.

### Which llms.txt to publish

Publish the generated `cmdlist/llms.txt`; an agent with the binary can read `describe --llms`. The two agree when `gen/main.go` gets the app's flag settings ([one shared variable](generator.md#share-the-flag-settings-with-mount)), but for what only the mounted app knows: the app's own commands (the generated page points to `describe --llms` for them under a flag set `Everywhere`) and a run's mask mode.

## Preview with --dry-run

`--dry-run` prints the GraphQL request as one JSON line, `{lookups?, operation, kind, document, variables, confirm?}`, and sends nothing: the app's `Send` is never called, not even for lookups. Secret variables are redacted, and `confirm` holds the question a command would ask. There is no URL and no headers: they are the sender's.

Each lookup a real run would send (a value's fallback, a lookup the app's `Value` makes with `commands.Query`, a list lookup) is listed under `lookups` with its `document`, and the variable it would fill carries a stand-in: `$fallback:<value>`, `$lookup:<value>` or `$resolved:<resolver>`.

```console
$ acme todo complete-all --dry-run
{"operation":"completeAllTodos","kind":"mutation","document":"mutation { completeAllTodos }","variables":{},"confirm":"Mark every todo done?"}
```

Hooks do not run on a dry run.

## Secrets

These hold in every app, whatever its generator hooks set:

- **No secret argument in argv.** A secret argument has only `--<flag>-stdin` (or a hidden prompt on a terminal); `--<flag> VALUE` is refused without echoing the value. A secret JSON or input object reads its JSON from `--<flag>-stdin` the same way, and an input object with a secret field refuses its JSON inline (`--input-json -` or a file gives it):

  ```
  $ acme echo --message "in argv"
  {"code":"usage","message":"--message is secret and cannot be given on the command line; use --message-stdin or run on a terminal to be asked.","exit":2}
  ```
- **One reader of stdin.** Two flags that read stdin in one run are exit 2.
- **No secret in errors.** Error lines carry the code and message only and never repeat the command line.
- **Masked by default.** Secret answer fields print as `••••••` in every format unless `--show-secrets` is given, whatever `--select` or an alias calls them, in `api graphql` and a custom command's printed answer too; a field can be secret per row ([settings](generator.md#secrets)).
- **A mask mode for agents.** A command made to hand values over (an export whose `Secrets` is `SecretsShow`) prints real values on purpose. The app can offer a mode an agent switches on (an `ACME_AGENT=1` variable, a flag of its own) through the runner's `Options.MaskSecrets`. While it is on, every secret field prints as the mask in every format, over `--show-secrets` and `SecretsShow`; custom commands check `c.MaskSecrets()` for values they write themselves. An agent that needs a program to use the values should run it through an app command such as `run -- <command>` instead of printing them.
- **Redacted in dry runs and hooks.** `--dry-run` and Go hooks see secret variables as `[redacted]`, unless a hook is registered with `commands.NeedsSecrets`. A `Sensitive` command reaches the sender with `Request.Sensitive` set, so the app does not log the answer.
- **Tokens are the app's.** The runner never reads, stores or prints a token; an app should offer no token flag.

## Calls the commands do not cover

`api graphql` sends any document through the same `Send`, error mapping and `--dry-run`:

```console
$ acme api graphql --query 'query($id: ID!) { todo(id: $id) { id text } }' --var id=2
{"todo":{"id":"2","text":"Create your first todo"}}
```

`--var NAME=VALUE` is repeatable (JSON when it parses, else text); `--file` reads the document from a file or `-`.

An app can turn off `describe` and `api graphql` (`List.Agents.Describe`, `List.Agents.RawAPI`); both are then unknown commands, exit 2 ([the hook and its output](example-walkthrough.md#for-agents)).

## Try it

Ask for something that is not there, and branch on the exit code (5), not on the message:

```console
$ acme user get 7
{"code":"not_found","message":"user get found nothing","exit":5}
$ acme todo list --select 'id text' --jq 'map(.id)'
["1","2"]
```

## Pitfalls

- **A pseudo-terminal is a terminal.** An agent harness that runs commands in a pty gets tables, indented JSON and a human error line before the JSON one. Pass `--json` and read the last line of stderr.
- **`--jq` with `-o table`.** The jq results print as JSON unless a format is named; with `-o table` they go through the command's columns, so keep the rows' shape or leave `-o` out: a result the columns cannot read is exit 2.
- **`--dry-run` ignores `--jq`.** It always prints the whole request line; filter it with a `jq` of your own.
- **Exit 11 still prints data.** On `partial`, stdout holds the data and stderr the error; check the exit code before you throw stdout away.
- **A generated `llms.txt` without the app's flag settings shows the default flag names.** When `gen/main.go` does not pass `Config.Flags` and `ClashPrefix`, an app that renames flags or sets `--yes` `Everywhere` shows its names and scope only in `describe --llms`; share one variable between the two ([which page to publish](#which-llmstxt-to-publish)).
- **Hidden flags are only in `describe --json`.** Help and `llms.txt` leave out a command's `HiddenFlag` arguments and hidden commands; `describe --json` lists them with `"hidden": true`, so an agent that reads only `llms.txt` never learns them.
- **A custom command can end without a JSON line.** One that runs another program ends with that program's exit code.

## Related

- [Getting started](getting-started.md): build an app like acme.
- [Example walkthrough](example-walkthrough.md): acme's code and every output.
- [Generator reference](generator.md#errors): mapping an API's error codes to exits.
- [The runner in Go](runner.md): `Options.MaskSecrets`, `commands.Exit` and custom commands.
