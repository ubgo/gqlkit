# Agents and scripts

A binary built with gqlkit-commands is made to be driven by programs as much as by people: CI jobs, shell scripts and AI coding agents. This page lists what such a caller can rely on for the generated commands of every app, with the default settings. Each promise has a named test in the runner module (`agents_test.go`, `security_test.go`).

The runner only translates: command-line input into a GraphQL request, and the answer into output and an exit code. How a request reaches the server (address, token, sign-in, retries, timeouts) is the app's own code, so `acme --help` and the app's own docs say how to sign in and where to point it. The promises below are about the translation, and hold whatever the app does around it.

The examples use `acme`, the app in [`example-commands/`](../../example-commands/README.md), run against mockapi with `ACME_HOST` pointing at it, `ACME_TOKEN` set and stdout piped (which is how an agent runs it). Every output block is real.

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
- [Rules at a glance](#rules-at-a-glance)

## The short version

- Sign in the way the app says (`acme --help`). acme reads its token from the `ACME_TOKEN` env var and has no token flag; apps built this way should keep tokens off the command line.
- Pass a secret argument through its `--<flag>-stdin` flag. `--<flag> VALUE` is refused.
- Pass `--yes` to commands that ask; without it they exit 10 and send nothing.
- Read stdout as JSON (one compact line; NDJSON with `--all`), and stderr's last line as the JSON error.
- Branch on the exit code: 0 ok, 2 usage, 3 not signed in, 5 not found, 8 server unreachable, 10 needs `--yes`, and so on ([table](#exit-codes)).
- Run `describe --json` once to learn every command, flag and exit code, or read `describe --llms`.
- Use `--dry-run` to see the exact GraphQL request before a change.

## It never waits for input

When stdin is not a terminal, nothing prompts. Whatever would need a prompt fails at once with exit 2 and names the flag to pass:

```
$ acme echo < /dev/null
{"code":"usage","message":"no terminal to ask for the message; pass it with --message-stdin","exit":2}
```

A command that asks for confirmation sends nothing and exits 10 without `--yes`:

```
$ acme todo delete 1 < /dev/null
{"code":"confirmation_required","message":"todo delete changes data; pass --yes to run it without a terminal.","exit":10}
```

```
$ acme todo delete 1 --yes
true
```

There is no colour and no spinner in a pipe.

## Output is stable JSON

When stdout is not a terminal, every command prints compact JSON of the answer, with field names as in the schema. The root field is unwrapped: `todo get 1` prints the todo, not `{"data":{"todo":...}}`. A single nullable object that comes back `null` is exit 5, not an empty answer:

```
$ acme todo get 99
{"code":"not_found","message":"todo get found nothing","exit":5}
```

`--json` forces the same on a terminal:

```
$ acme ping
"pong from gqlgenapi"
```

With `--all`, a [paged](paging.md) list prints one JSON object per line (NDJSON), so a caller can stream it; `--limit N` stops after N items:

```
$ acme todo list --all --limit 1
{"id":"1","text":"Try the ping query","done":false,"priority":null,"tags":["demo","ping"],"user":{"id":"1","name":"Alice","email":null,"role":"USER"},"createdAt":"2025-01-15T09:30:00Z","metadata":{"priority_label":"low","source":"seed"}}
```

The shape changes only when the schema or `--select` changes it. `--jq` filters it without a `jq` binary:

```
$ acme todo list --jq length
2
```

Data goes to stdout only. Notes and warnings go to stderr.

## Errors are one JSON line

Every failure, from the generated commands and from the app's own commands, writes one JSON line on stderr, with nothing after it: `{"code","message","exit","path","requestId"}` (`path` and `requestId` only when known). `code` is the server's error code (`extensions.code`) when there is one, else the runner's own (`usage`, `unauthenticated`, `confirmation_required`, ...):

```
$ acme fail --code todo.NOT_FOUND --message "no such todo"
{"code":"todo.NOT_FOUND","message":"no such todo","exit":5,"path":["fail"]}
```

On a terminal a short human line comes first; the JSON line is still there:

```
$ acme fail --code todo.NOT_FOUND --message "no such todo"
acme: no such todo
{"code":"todo.NOT_FOUND","message":"no such todo","exit":5,"path":["fail"]}
```

An error never holds variables, the request body or the value of a secret flag. Command-line mistakes (an unknown flag or command, a wrong number of arguments) are exit 2 and name the flag or command, never the values given:

```
$ acme --bogus-flag secretvalue ping
{"code":"usage","message":"unknown flag: --bogus-flag","exit":2}
$ acme todo get 1 2 extra
{"code":"usage","message":"todo get takes 1 argument(s), got 3","exit":2}
```

When a proxy or gateway answers with a non-GraphQL error body and the app sends through `commands.HTTPSender` (`{"error":{"code","message"}}`, `{"error":"..."}`, `{"code","message"}` or `{"message"}`), its code and message are kept in the error line, and the app's `errors` mappings apply to that code.

A custom command that runs another program may end with that program's exit code and print no JSON line (the program already wrote to stderr).

## Exit codes

The same in every app (this is the one table; the app maps its error codes to these exits with [`Errors`](generator.md#errors)), listed by `describe --json` (`exitCodes`) and at the end of `llms.txt`:

| Exit | Name | When | What a caller does |
|---|---|---|---|
| 0 | `ok` | Success. | Read stdout. |
| 1 | `api_error` | The API refused the request and no mapping is more specific, or the answer is not GraphQL. Code `hook_failed`: a hook of the app failed. Code `internal`: the app's own Go code is wrong. | Read `message`; do not retry blindly. |
| 2 | `usage` | An unknown flag or command, a wrong number of arguments, a bad or missing value, a prompt needed without a terminal, a secret on the command line. | Fix the command line; `message` names the flag. |
| 3 | `unauthenticated` | No token, token refused (HTTP 401 or a mapped code). | Sign in the way the app says (`--help`). |
| 4 | `forbidden` | No permission (HTTP 403 or a mapped code). | Stop. |
| 5 | `not_found` | The thing does not exist: a mapped code, a lookup that found nothing, or a single nullable object answered `null`. | Treat as absent. |
| 6 | `conflict` | Already exists, version mismatch (HTTP 409 or a mapped code). | Re-read, then retry. |
| 7 | `rate_limited` | Rate limited (HTTP 429 or a mapped code). | Wait and retry later. |
| 8 | `unavailable` | Server unreachable, timeout, HTTP 5xx. | Retry later. |
| 9 | `schema_mismatch` | The server does not know a field or argument (`GRAPHQL_VALIDATION_FAILED`: an old or new binary, or a bad `--select`). | Update the binary. |
| 10 | `confirmation_required` | A confirmation was needed and `--yes` was missing without a terminal, or the answer was no. | Re-run with `--yes` if the change is intended. |
| 11 | `partial` | Data and errors both came back; the data is printed. | Use the data, report the errors. |
| 64 to 113 | app | The app's own codes ([`Errors.Exits`](generator.md#errors)). | See `describe --json`. |
| 130 | `interrupted` | Ctrl-C, also at a prompt. | |
| 128+n | | A program run by a custom command was killed by signal n. | |

The runner itself does not retry: retries belong to the app's sender, so check the app's docs before adding a retry loop of your own. A server that cannot be reached is exit 8:

```
$ ACME_HOST=http://127.0.0.1:1 acme ping
{"code":"unavailable","message":"failed to execute request: Post \"http://127.0.0.1:1/query\": dial tcp 127.0.0.1:1: connect: connection refused","exit":8}
```

## Discover commands with describe

`describe --json` prints every command with its kind, operation, flags (type, kind, required, choices, default, secret), positional arguments, confirmation, output formats, columns and paging, plus the translation flags (under `flags`, with the names the app chose), values and exit codes. `describe --json COMMAND` prints one:

```
$ acme describe --json todo stats
{"app":"acme","version":"dev","command":{"name":"todo stats","kind":"custom","custom":{"mode":"add","flags":{"by-user":{"type":"bool","doc":"count per user"}}},"summary":"Count open and done todos","doc":"Reads every todo (all pages) and prints how many are open and done, per user.","examples":["acme todo stats","acme todo stats --by-user -o yaml"],"flags":[{"flag":"by-user","kind":"bool","doc":"count per user"}],"confirm":null,"output":{"formats":["json","table","yaml"]}},"exitCodes":{"0":"ok","1":"api_error","2":"usage","3":"unauthenticated","4":"forbidden","5":"not_found","6":"conflict","7":"rate_limited","8":"unavailable","9":"schema_mismatch","10":"confirmation_required","11":"partial","130":"interrupted"}}
```

A secret argument shows up as its `--<flag>-stdin` flag with `"secret": true`, never as a value flag. Positional arguments are listed under `positional`, not `flags`. Hidden commands are included with `"hidden": true`.

## llms.txt

The generator (`commandgen.Generate`) writes an `llms.txt` next to the generated command list, and the binary prints the same page with `describe --llms`. It points at `--help` for sign-in and the app's own flags, then lists the translation flags, every visible command with its flags and examples, the output and error rules and the exit codes. Publish it with the binary (in the repo, on the docs site) so an agent can read it before it runs anything. The start of the example's page:

```
$ acme describe --llms
# acme

> Todos and users of the mock API.

Sign-in, the server address and the app's own flags are described by `acme --help`.
Every command prints JSON when piped; errors are one JSON line on stderr; exit codes are listed at the end.
Nothing ever prompts when stdin is not a terminal: pass --yes for commands that ask, and secrets through their --<flag>-stdin flag.
```

The full page: [`example-commands/cmdlist/llms.txt`](../../example-commands/cmdlist/llms.txt). `describe --llms` names the translation flags as the app renamed them; the file the generator writes shows the default names. The page is built from the command list compiled into the binary, so an installed binary prints it with no repository at hand, always matching its own version.

## Preview with --dry-run

`--dry-run` prints the GraphQL request as one JSON line, `{lookups?, operation, kind, document, variables, confirm?}`, and sends nothing: the app's `Send` is never called, not even for resolver lookups (those are listed under `lookups`). Secret variables are redacted; a command that would ask for confirmation shows the question under `confirm`. There is no URL and no headers: they are the sender's.

```
$ acme todo create --text dry --user-id 1 --dry-run
{"operation":"createTodo","kind":"mutation","document":"mutation($input: NewTodo!) { createTodo(input: $input) { id text done priority tags user { id name email role } createdAt metadata } }","variables":{"input":{"text":"dry","userId":"1"}}}
```

```
$ acme todo complete-all --dry-run
{"operation":"completeAllTodos","kind":"mutation","document":"mutation { completeAllTodos }","variables":{},"confirm":"Mark every todo done?"}
```

Before hooks do not run on a dry run.

## Secrets

These hold in every app, whatever its generator hooks set:

- **No secret argument in argv.** A secret argument has only `--<flag>-stdin` (or a hidden prompt on a terminal); `--<flag> VALUE` is refused without echoing the value:

  ```
  $ acme echo --message "in argv"
  {"code":"usage","message":"--message is secret and cannot be given on the command line; use --message-stdin or run on a terminal to be asked.","exit":2}
  ```

  ```
  $ echo "hello from stdin" | acme echo --message-stdin
  "hello from stdin"
  ```

- **Only one reader of stdin.** Two flags that read stdin in the same run (a `--<flag>-stdin`, or a flag given `-`) are refused (exit 2).
- **No secret in errors.** Error lines carry the server's code and message only, and a refused command line never repeats its arguments.
- **Masked by default.** Secret answer fields (`Secrets.Fields`) print as `••••••` in `json`, `yaml` and `table` unless `--show-secrets` is given, whatever `--select` or an alias calls them. A field can be secret per row (`Secrets.When`): an export's `value` is masked only where its `secret` field is true, so plain values stay readable.
- **A mask mode for agents.** A command made to hand values over (an `export` whose `Secrets` is `SecretsShow`) prints real values on purpose. The app can offer a mode an agent switches on, through the runner's `Options.MaskSecrets`; the app picks the switch (for example an `ACME_AGENT=1` variable it reads, or a flag of its own). While it is on, every secret field prints as the mask in every format, `keyvalue` and `--show-secrets` included, `api graphql` masks fields named like a secret field (an alias of one too), and custom commands check `ctx.MaskSecrets()`. People who do not set it see no change. An agent that needs a program to *use* the values should not print them at all: an app's `run -- <command>` style command (one that starts a program with the values in its environment) is the way, and the app's docs and `describe` say so.
- **Redacted in dry runs and hooks.** `--dry-run` and Go hooks see secret variables as `[redacted]`, unless the app registered a hook with `commands.NeedsSecrets`. A command marked `sensitive` reaches the sender with `Request.Sensitive` set, so the app knows not to log the answer.
- **Tokens are the app's.** The runner never reads, stores or prints a token. acme takes it only from `ACME_TOKEN`; an app built this way should do the same and offer no token flag.

## Calls the commands do not cover

`api graphql` sends any document through the app's same `Send`, with the same error mapping, exit codes and `--dry-run`:

```
$ acme api graphql --query 'query($id: ID!) { todo(id: $id) { id text } }' --var id=2
{"todo":{"id":"2","text":"Create your first todo"}}
```

`--var NAME=VALUE` is repeatable (the value is read as JSON when it parses, else as text); `--file` reads the document from a file or `-` for stdin.

## Rules at a glance

| # | Promise | Where it shows |
|---|---|---|
| A1 | Never prompts without a terminal; exit 2 names the flag; confirmations need `--yes` (else exit 10). | [It never waits for input](#it-never-waits-for-input) |
| A2 | Compact JSON in a pipe, NDJSON with `--all`. | [Output is stable JSON](#output-is-stable-json) |
| A3 | One JSON error line on stderr. | [Errors are one JSON line](#errors-are-one-json-line) |
| A4 | Documented exit codes. | [Exit codes](#exit-codes) |
| A5 | `describe --json` lists everything. | [Discover commands with describe](#discover-commands-with-describe) |
| A6 | `--dry-run` sends nothing. | [Preview with --dry-run](#preview-with---dry-run) |
| A7 | Secret fields masked. | [Secrets](#secrets) |
| A8 | An `llms.txt` per app. | [llms.txt](#llmstxt) |
| A9 | No colour or progress in a pipe. | [It never waits for input](#it-never-waits-for-input) |
| S1, S3, S8, S9, S11 | No secret argument in argv; no secret in errors; masked by default; hooks see redacted copies; a dry run never calls `Send`. | [Secrets](#secrets) |
