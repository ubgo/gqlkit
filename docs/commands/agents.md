# Agents and scripts

A binary built with gqlkit-commands is made to be driven by programs as much as by people: CI jobs, shell scripts and AI coding agents. This page lists what such a caller can rely on in every app, with the default config. Each promise has a named test in the runner module (`agents_test.go`, `security_test.go`).

The examples use `acme`, the app in [`example-commands/`](../../example-commands/README.md), run against mockapi with `ACME_TOKEN` set and stdout piped (which is how an agent runs it). Every output block is real.

## Contents

- [The short version](#the-short-version)
- [It never waits for input](#it-never-waits-for-input)
- [Output is stable JSON](#output-is-stable-json)
- [Errors are one JSON line](#errors-are-one-json-line)
- [Exit codes](#exit-codes)
- [Discover commands with describe](#discover-commands-with-describe)
- [llms.txt](#llmstxt)
- [Preview with --dry-run](#preview-with---dry-run)
- [Tokens and secrets](#tokens-and-secrets)
- [Calls the commands do not cover](#calls-the-commands-do-not-cover)
- [Rules at a glance](#rules-at-a-glance)

## The short version

- Sign in with the `<PREFIX>_TOKEN` env var, or pipe the token to `--token-stdin`. **There is no `--token` flag.** In a container without a keychain, set `<PREFIX>_STORE=file` before `login` so the login is kept in a 0600 file.
- Pass a secret argument through its `--<flag>-stdin` flag. `--<flag> VALUE` is refused.
- Pass `--yes` to commands that ask; without it they exit 10 and send nothing.
- Read stdout as JSON (one compact line; NDJSON with `--all`), and stderr's last line as the JSON error.
- Branch on the exit code: 0 ok, 2 usage, 3 not signed in, 5 not found, 8 server unreachable, 10 needs `--yes`, and so on ([table](#exit-codes)).
- Run `describe --json` once to learn every command, flag and exit code, or read `describe --llms`.
- Use `--dry-run` to see the exact request before a change.

## It never waits for input

When stdin is not a terminal, or `--no-input` is given, or `<PREFIX>_NO_INPUT=1` is set, nothing prompts. Whatever would need a prompt fails at once with exit 2 and names the flag to pass:

```
$ acme echo < /dev/null
{"code":"usage","message":"message needs input; pass it with --message-stdin (no prompt without a terminal)","exit":2}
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

Device login (when an app uses `auth.login.mode: "device"`) prints the verification URL and code as one JSON line on stderr (`{"verification_uri","verification_uri_complete","user_code","expires_in"}`) and polls; it never opens a browser without a terminal.

There is no colour and no spinner in a pipe.

## Output is stable JSON

When stdout is not a terminal, every command prints compact JSON of the answer, with field names as in the schema. The root field is unwrapped: `todo get 1` prints the todo, not `{"data":{"todo":...}}`. `--json` forces the same on a terminal.

```
$ acme ping
"pong from gqlgenapi"
```

With `--all`, a list prints one JSON object per line (NDJSON), so a caller can stream it; `--limit N` stops after N items:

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

Every failure writes one JSON line on stderr, with nothing after it: `{"code","message","exit","path","requestId"}` (`path` and `requestId` only when known). `code` is the server's error code (`extensions.code`) when there is one, else the runner's own (`usage`, `unauthenticated`, `confirmation_required`, ...):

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

An error never holds variables, headers, the request body or the value of a secret flag. Command-line mistakes (an unknown flag or command, a wrong number of arguments) are exit 2 and name the flag or command, never the values given:

```
$ acme --bogus-flag secretvalue ping
{"code":"usage","message":"unknown flag: --bogus-flag","exit":2}
$ acme todo get 1 2 extra
{"code":"usage","message":"todo get takes 1 argument(s), got 3","exit":2}
```

When a proxy or gateway answers with a non-GraphQL error body (`{"error":{"code","message"}}`, `{"error":"..."}`, `{"code","message"}` or `{"message"}`), its code and message are kept in the error line, and the app's `errors` mappings apply to that code.

A custom command that runs another program may end with that program's exit code and print no JSON line (the program already wrote to stderr); a program killed by signal n gives 128+n.

## Exit codes

The same in every app, listed by `describe --json` (`exitCodes`) and at the end of `llms.txt`:

| Exit | Name | Typical cause | What a caller does |
|---|---|---|---|
| 0 | `ok` | Success. | Read stdout. |
| 1 | `api_error` | The API refused the request. | Read `message`; do not retry blindly. |
| 2 | `usage` | Bad flag, missing argument, a prompt needed, a secret on the command line, plain `http://` to a remote host. | Fix the command line; `message` names the flag. |
| 3 | `unauthenticated` | No token, token refused, unsafe credentials file. | Set `<PREFIX>_TOKEN` or fix the file. |
| 4 | `forbidden` | No permission. | Stop. |
| 5 | `not_found` | The thing does not exist. | Treat as absent. |
| 6 | `conflict` | Already exists, version mismatch. | Re-read, then retry. |
| 7 | `rate_limited` | Still limited after retries. | Wait and retry later. |
| 8 | `unavailable` | Server unreachable, timeout, 5xx after retries. | Retry later. |
| 9 | `schema_mismatch` | The server does not know a field (old or new binary, or a bad `--select`). | Update the binary. |
| 10 | `confirmation_required` | A confirmation was needed. | Re-run with `--yes` if the change is intended. |
| 11 | `partial` | Data and errors both came back; the data is printed. | Use the data, report the errors. |
| 64 to 113 | app | The app's own codes (`errors.exits`). | See `describe --json`. |
| 130 | `interrupted` | Ctrl-C. | |
| 128+n | | A program run by a custom command was killed by signal n. | |

The runner already retries network failures and 429/502/503/504 (honouring `Retry-After`), and retries a mutation only when the request never left the machine, so a caller does not need its own retry loop for those.

## Discover commands with describe

`describe --json` prints every command with its kind, operation, flags (type, kind, required, choices, default, secret), positional arguments, confirmation, output formats, columns and paging, plus the global flags, values, auth sources and exit codes. `describe --json COMMAND` prints one:

```
$ acme describe --json todo stats
{"app":"acme","version":"dev","command":{"name":"todo stats","kind":"custom","custom":{"mode":"add","flags":{"by-user":{"type":"bool","doc":"count per user"}}},"summary":"Count open and done todos","doc":"Reads every todo (all pages) and prints how many are open and done, per user.","examples":["acme todo stats","acme todo stats --by-user -o yaml"],"flags":[{"flag":"by-user","kind":"bool","doc":"count per user"}],"confirm":null,"output":{"formats":["json","table","yaml"]}},"exitCodes":{"0":"ok","1":"api_error","2":"usage","3":"unauthenticated","4":"forbidden","5":"not_found","6":"conflict","7":"rate_limited","8":"unavailable","9":"schema_mismatch","10":"confirmation_required","11":"partial","130":"interrupted"}}
```

A secret argument shows up as its `--<flag>-stdin` flag with `"secret": true`, never as a value flag. Positional arguments are listed under `positional`, not `flags`. Hidden commands are included with `"hidden": true`. `commands --json` is the same as `describe --json`.

## llms.txt

`gqlkit generate-commands` writes an `llms.txt` next to the command list, and the binary prints the same page with `describe --llms`. It says how to sign in without a terminal, the global flags, every visible command with its flags and examples, the output and error rules and the exit codes. Publish it with the binary (in the repo, on the docs site) so an agent can read it before it runs anything. The start of the example's page:

```
$ acme describe --llms
# acme

> Todos and users of the mock API.

Sign in without a terminal: set ACME_TOKEN, or pipe the token to `acme login --token-stdin`.
Every command prints JSON when piped; errors are one JSON line on stderr; exit codes are listed at the end.
Nothing ever prompts when stdin is not a terminal: pass --yes for commands that ask, and secrets through their --<flag>-stdin flag.
```

The full page: [`example-commands/llms.txt`](../../example-commands/llms.txt).

## Preview with --dry-run

`--dry-run` prints the request as one JSON line and sends nothing, not even resolver lookups (those are listed under `lookups`). Secret variables and the auth header are redacted; a command that would ask for confirmation shows the question under `confirm`:

```
$ acme todo create --input-text dry --input-user-id 1 --dry-run
{"url":"http://localhost:8081/query","operation":"createTodo","document":"mutation($input: NewTodo!) { createTodo(input: $input) { id text done priority tags user { id name email role } createdAt metadata } }","variables":{"input":{"text":"dry","userId":"1"}},"headers":{"Authorization":"[redacted]"}}
```

```
$ acme todo complete-all --dry-run
{"url":"http://localhost:8081/query","operation":"completeAllTodos","document":"mutation { completeAllTodos }","variables":{},"headers":{"Authorization":"[redacted]"},"confirm":"Mark every todo done?"}
```

Before hooks do not run on a dry run, so headers a hook would add are not shown.

## Tokens and secrets

These hold in every app, whatever its config:

- **No secret in argv.** There is no `--token` flag. A secret argument has only `--<flag>-stdin` (or a hidden prompt on a terminal); `--<flag> VALUE` is refused without echoing the value:

  ```
  $ acme echo --message "in argv"
  {"code":"usage","message":"--message is secret and cannot be given on the command line; use --message-stdin or run on a terminal to be asked.","exit":2}
  ```

  ```
  $ echo "hello from stdin" | acme echo --message-stdin
  "hello from stdin"
  ```

- **Only one reader of stdin.** `--token-stdin` and a `--<flag>-stdin` in the same run are refused (exit 2); give the token through `<PREFIX>_TOKEN` instead.
- **No secret in logs.** `--verbose` prints method, URL, status, size and time. `--trace` adds the document, variables and headers with secret variables and the auth header shown as `[redacted]`. A command marked `sensitive` never has its answer logged.
- **No secret in errors.** Error lines carry the server's code and message only.
- **No token in a project file.** Keys such as `token`, `secret`, `password` in the project file are refused (exit 2).
- **Saved logins are private.** The OS keychain first; otherwise a 0600 file in a 0700 folder. A credentials file with a wider mode, another owner or a symlink is refused:

  ```
  $ acme user list
  {"code":"unauthenticated","message":"/home/alice/.config/acme/credentials.json has mode 0644; refusing to read it (chmod 600 /home/alice/.config/acme/credentials.json)","exit":3}
  ```

- **No token in clear text.** Plain `http://` is refused for any host not in `server.insecureHosts` (default: `localhost`, `127.0.0.1`, `::1`):

  ```
  $ acme --host http://api.example.com ping
  {"code":"usage","message":"refusing plain http to api.example.com: a token would travel in clear text; use https (plain http is only for localhost, 127.0.0.1, ::1)","exit":2}
  ```

  A host given without a scheme gets `https://`:

  ```
  $ acme todo get 1 --host api.example.com --dry-run
  {"url":"https://api.example.com/query","operation":"todo","document":"query($id: ID!) { todo(id: $id) { id text done priority tags user { id name email role } createdAt metadata } }","variables":{"id":"1"},"headers":{"Authorization":"[redacted]"}}
  ```

- **Masked by default.** Secret answer fields (`secrets.fields`) print as `••••••` in `json`, `yaml` and `table` unless `--show-secrets` is given.
- **Hooks see redacted copies.** A Go hook gets secret variables redacted and never sees the auth header, unless the app registered it with `commands.NeedsSecrets`.
- **Env shadowing is visible.** When `<PREFIX>_TOKEN` wins over an explicit `--profile`, a note says so on stderr:

  ```
  $ acme --profile work ping
  using ACME_TOKEN; --profile ignored
  "pong from gqlgenapi"
  ```

## Calls the commands do not cover

`api graphql` sends any document with the same host, token, retries, error mapping and exit codes:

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
| A7 | Secret fields masked. | [Tokens and secrets](#tokens-and-secrets) |
| A8 | An `llms.txt` per app. | [llms.txt](#llmstxt) |
| A9 | No colour or progress in a pipe. | [It never waits for input](#it-never-waits-for-input) |
| S1 to S11 | No secret in argv, logs or errors; no token in a project file; private credentials files; keychain first; no clear-text token; masked by default; redacted hooks; visible env shadowing; dry run sends nothing. | [Tokens and secrets](#tokens-and-secrets) |
