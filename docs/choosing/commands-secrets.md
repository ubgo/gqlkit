# How to handle secrets in a generated command line

A command line built from a schema meets secrets in five places: the token it signs in with, secret arguments people pass in (a password, a new key), secret fields the API answers (a variable's value, a created token), logs, and the transcript of an AI agent that runs it. This page says which setting covers which, what each guarantees, and where the app has to do its part.

## Before you start

You have a generated list and an app that mounts it, as in [Getting started](../commands/getting-started.md). Secret arguments and secret fields are set in generator hooks; the token, logs and the agent's mode are the app's Go code. The guarantees every app gets are listed in [Agents and scripts: secrets](../commands/agents.md#secrets).

## Decision table

| The secret | Use | What it guarantees | Guide | Example |
| --- | --- | --- | --- | --- |
| The API token or other credentials | The app's own code: `prepare` of `commands.HTTPSender`, or its `Send`, reads it from an env var, a keychain or a saved login | `HTTPSender` never takes it to another host on a redirect. The runner never stores or prints it, and an error of the server or a library that quotes it shows `(not shown)` ([how](#what-an-error-line-hides)); with no token flag it never lands in shell history or `ps` | [Getting started, Step 6](../commands/getting-started.md#step-6--send-a-token), [Send or HTTPSender](commands-sender.md) | `sender` in [`examples/commands/acme/main.go`](../../examples/commands/acme/main.go) |
| An argument of a generated command (a password, a key, a JSON of credentials) | `a.Secret = true` in a hook; a whole input object `c.Whole("input").Secret = true` | No `--<flag> VALUE`: only `--<flag>-stdin` or a no-echo prompt on a terminal; a value on the command line is refused without echoing it; `[redacted]` in `--dry-run`, hooks and the confirmation question. A secret field of an input object (`input.password`) also keeps the object's JSON off the command line: `--input-json -` or a file instead | [Example walkthrough: a secret argument](../commands/example-walkthrough.md#a-secret-argument) | `behaviour` (`echo`) in [`examples/commands/acme/gen/main.go`](../../examples/commands/acme/gen/main.go) |
| A secret a custom command asks for | A bool `--<name>-stdin` flag in its `CustomSpec` and `c.ReadSecret(prompt, flag)` | stdin with the flag, a no-echo prompt on a terminal, else exit 2; never argv | [The runner in Go, Step 10](../commands/runner.md#step-10--prompt-confirm-and-print-from-a-handler) | `rotateKey` in [`examples/commands/custom/handlers.go`](../../examples/commands/custom/handlers.go) |
| A field of the answer (`Variable.value`, `Token.token`) | `m.Secrets.Fields`, per row with `m.Secrets.When` | The mask (`••••••`; a list prints one per item) in every format, under any alias or `--select`, also in `api graphql` and a custom command's `c.Print`; the real value only with `--show-secrets` | [Output and secrets, Step 7](../commands/output.md#step-7--mark-secret-answer-fields) | `secrets` in [`examples/commands/output/gen/main.go`](../../examples/commands/output/gen/main.go) |
| A command whose job is to hand secrets over (an export, a token create) | `Command.Secrets = commandspec.SecretsShow` and `Command.Sensitive = true` | Real values in every format but the table; `Request.Sensitive` tells your sender not to log the answer | [Output and secrets, Steps 7 and 9](../commands/output.md#step-9--keep-secret-answers-out-of-your-logs) | `export`, `tokens` in [`examples/commands/output/gen/main.go`](../../examples/commands/output/gen/main.go) |
| Everything, while an AI agent runs the tool | `Options.MaskSecrets` returning true (from an env var the agent's setup sets) | Every secret field masked in every format, over `--show-secrets` and `SecretsShow` | [Output and secrets, Step 8](../commands/output.md#step-8--mask-every-secret-in-an-agents-mode) | `newApp` in [`examples/commands/output/main.go`](../../examples/commands/output/main.go) |
| A secret a Go hook must check (a key's length) | `app.Hook(name, hook, commands.NeedsSecrets)` | Only that hook sees real secrets; every other hook sees `[redacted]`, in the document, the variables, the answer's data and its errors ([what counts](#what-a-hook-and-a-dry-run-hide)) | [The runner in Go, Step 7](../commands/runner.md#step-7--see-real-secrets-when-the-hook-needs-them) | `checkKey` in [`examples/commands/custom/hooks.go`](../../examples/commands/custom/hooks.go) |
| Values another program needs | A custom command with `Passthrough: true` that puts them in the child's environment | They never print; the child's exit code is the command's | [The runner in Go, Step 3](../commands/runner.md#step-3--write-the-handler) | `execProgram` in [`examples/commands/custom/handlers.go`](../../examples/commands/custom/handlers.go) |

## If X, then Y

- **If your app has a token,** offer a `login` command of its own and no token flag; read the token in `prepare`.
- **If a mutation takes a password,** mark the argument secret; scripts pipe it: `printf '%s' "$PW" | app user create --password-stdin`. A required secret that comes empty (an unset `PW`, nothing typed at the prompt, `""` in `c.Call` vars or the object's JSON) is exit 2 (`--password-stdin read nothing`), never sent as `""`.
- **If the argument is positional or a list of plain values,** it cannot be secret: a secret is a non-positional string, JSON value, input object or list of input objects (`c.Arg("logins").Secret = true`: the whole list comes as JSON from `--logins-stdin`). Take it in a custom command with `c.ReadSecret` instead.
- **If an input object holds a secret** (a token inside `--input-json`), mark the field secret when it has a flag of its own (`c.Arg("input.password")`), or the whole object (`c.Whole("input").Secret = true`) when it sits deeper; the generator's summary points out fields that look secret.
- **If a field is secret only on some rows,** use `Secrets.When` with the Boolean field beside it, so an export masks the secret values and prints the plain ones.
- **If an agent needs to use a secret,** give it a command that runs the program needing it (`run -- <program>`), not one that prints it, and turn on the mask mode for its sessions.
- **If a custom command prints a value it writes itself** (from `c.Call` or `c.Query`), check `c.MaskSecrets()` and print `c.Mask()`: `c.Call` and `c.Query` return real values. `c.Print` masks on its own: a `*Result` at its command's secret fields, any other value by field name in any case (a Go struct's `Codes` is the schema's `codes`) and by the secrets the run got ([what a handler prints](#what-a-handler-prints)). A custom command that exists to print secrets sets `Secrets: commandspec.SecretsShow`.

## What a handler prints

A handler often prints a part of an answer: `c.Print(res.Raw)`, a struct it decoded, one field. When the secret is the whole answer or an object (`Query.key`, `Account.key`), the names in that part (`id`, `token`) are not the secret's, so `c.Print` also compares what it prints with the secrets of the answers `c.Call` and `c.Query` got in this run. It masks:

- the answer's own bytes (`res.Raw`, collected pages too), at the command's secret fields, as `c.Print(res)` does;
- an object that is one of the secret's, whole, also inside a struct or a list of the app's; a list of the secret's item by item, so it stays a list, as `c.Print(res)` prints it;
- a text or a number of a secret under the field name it had there, whatever its length and in any case;
- under another name, or alone: a secret field's own value and a text from inside a secret object, from 4 characters on, and a number from 6 digits on, in each spelling Go gives one it decoded (a `float64` or `float32`, rounded, with an exponent, quoted). The digits are those of its value in plain decimal, however the server writes it: `1.25E7` has eight, `5.000` one. What a `float32` leaves of a longer number (36733 of 36733.001) counts from 4 digits on. A value printed alone (`c.Print(key)`) that is a whole secret field is masked at any length;
- the same text or number as an object's key (`{"<token>": 3}`): the first one prints as `••••••`, the next as `••••••:2`, so no entry is lost. A key that is a field name of the answer stays.

What it cannot tell, and prints as it is:

- a secret the app changed: joined into another text (`"token: " + t`), cut, hashed, encoded, formatted (a time written another way, a number with separators);
- a secret no answer gave: what `c.ReadSecret` read, a secret argument, what `commands.MarkSecret` named. The handler holds it on purpose (a new key it shows once);
- `true`, `false`, `null` and an empty text, but in `res.Raw`, in a whole object or list that also holds a text or a number, or under a secret field's own name;
- a text under 4 characters or a number under 6 digits under a name of the app's; and one word of up to 15 letters from inside a secret object (`ACTIVE`), which the app may as well print of its own;
- a value the run also holds in the open: typed on the command line, sent as a plain argument, or in a part of an answer that is not secret;
- what is written to `c.Stdout` without `c.Print`.

For those, check `c.MaskSecrets()` and print `c.Mask()`, or print the `*Result`. `--show-secrets` and `SecretsShow` print the real values, and the mask mode masks over both.

## What a hook and a dry run hide

A handler may pass a secret on in an argument the schema does not mark: a token it read from one answer goes into the JSON of the next request. `--dry-run`, the confirmation question and a hook without `NeedsSecrets` show `[redacted]` for it all the same: as a value, as a key (`[redacted:1]`), and for the whole text that holds it (`Bearer abc` becomes `[redacted]`, in the variables and in a string of the document), since what stands around a secret is often a part of it. A hook that reads that text, its scheme for one, needs `NeedsSecrets`. The server gets the request as it was given. They hide:

- each argument marked secret, and what `c.ReadSecret` read;
- what `commands.MarkSecret` named, and what a request of `HTTPSender` carried under a name that says so (`Authorization`, `X-Api-Key`, a `session` cookie, `?token=`). Another header's value (`X-Area: north-east`) is hidden in error lines only;
- the secrets of earlier answers of the run, as far as [a handler's print](#what-a-handler-prints) knows them under any name.

A question of the handler's own (`c.Confirm`, the prompt of `c.ReadSecret`) hides the same secrets, but only them, as [an error line finds them](#what-an-error-line-hides): `c.Confirm("Replace " + token + "?")` asks `Replace [redacted]?`. The text is yours, so name the thing by its id or name.

A word typed on the command line stays readable, unless it is one of the first two. A before hook may move or copy what it sees: the real value goes wherever the mark stands, also in a longer text (a second secret is `[redacted:2]`). It may remove a secret; one it writes over, or a mark kept from another request, is exit 1, `hook_failed`, nothing sent. When a Go struct among the variables holds a secret, the hook sees it as the JSON it is sent as; one it leaves alone is sent as it was.

## What an error line hides

An error line often quotes somebody else: the server ("token Bearer ... is expired"), a proxy, a library. The runner replaces a secret it knows with `(not shown)` in every field of the line. It knows:

- each secret argument, however it was given, and what `c.ReadSecret` read;
- each secret field of the answers;
- what the request carries, when `commands.HTTPSender` or `HTTPSenderWith` sends it: the value of every header the app, its client's transport or its cookie jar sets (the token without its scheme word, so `Bearer (not shown)`; both halves of a `Basic` one; each cookie), and the URL's user, password, query values, fragment and the parts of its path that are not plain words (`/v2/graphql` stays readable). Headers that only describe the request (`User-Agent`, `Accept`, `Content-Type`, a request id) are no secrets, nor is a value under 4 characters.

A `Sender` of your own that does not go through `HTTPSender` tells the runner itself, with the `ctx` it got; so does code that signs in inside a handler (`c.Context`):

```go
commands.MarkSecret(ctx, token) // the token alone, without "Bearer "
```

A known secret is found however it is quoted: in JSON, HTML, a URL, a Go, SQL or shell string, one inside another up to four deep; in upper or lower case; with its white space collapsed; a number in any spelling (`1.25E7` and `12500000`); in base64 (also in the middle of a longer text, such as a login) and in hex; and cut short.

The limits, so you know what an error line may still show:

- A piece of a secret is hidden from half the secret's length on, 6 characters at least and 12 at most, quotes and white space not counted. So `tok-AP...` of a 14-character token stays, as does the first or last few characters some APIs show on purpose.
- A secret of 4 or 5 characters is hidden whole, and in another case only as a word of its own; one under 4 characters only as it is written and as a word. A PIN is too short to tell from the server's own words.
- A secret that was changed is not found: hashed, encrypted, compressed, reversed, spelled with other letters, or with something put between its characters (`a-b-c`).
- What the run does not know is not hidden: a secret the server adds that no secret field names, or a token of a `Sender` that did not call `MarkSecret`.

## Pitfalls

- **Every format masks, `lines`, `template`, `keyvalue` and `go` too,** unless `--show-secrets` is given or the command is `SecretsShow`; an export that hands values over in `.env` lines sets `SecretsShow`. Earlier releases printed real values in those formats with no flag.
- **`Send` sees real variables and raw, unmasked answers.** A debug log of every answer holds every secret; skip `req.Sensitive` and log only while debugging.
- **Go's own log stays quiet about answers.** `net/http` logs what a server sends beyond its `Content-Length`; the runner takes that line out of the standard logger's output and leaves your own lines alone. `GODEBUG=http2debug=1` still prints headers, tokens too.
- **`Sensitive` is only a hint.** It changes nothing in the runner; your sender must read it.
- **Masking happens before `--jq`,** so a filter cannot unmask; and `--show-secrets` exists only on commands with secret fields (custom commands and `api graphql` only when the list declares some).
- **A hook without `NeedsSecrets` sees `[redacted]`,** so a check on a secret's value written without it refuses every value. In an after hook's data each secret (a secret field, or a text that holds one) is a string of its own, `[redacted:1]`: move it or leave it and the real value prints, in a longer text (`Bearer [redacted:1]`) only with `--show-secrets`, else all of it is masked; a hook that changes a secret value, or reads a secret number, needs `NeedsSecrets`.
- **Two inputs that read stdin in one run are exit 2,** before either reads it, so a command can take one secret from stdin at a time.
- **The prompt names a secret by its flag in words** (`admin token:` for `--admin-token-stdin`), and its error without a terminal names the `--<flag>-stdin` to pass, never the internal path (`input.adminToken`). A signal that ends the program at the prompt (`timeout`, a closed terminal) leaves the terminal with its echo on.
- **`HiddenFlag` on a secret also hides its `--<flag>-stdin`** from help and `llms.txt`; only `describe --json` lists it (`"hidden": true`).
- **A misspelt `Type.field` in `Secrets.Fields` fails generation;** a field read through an interface counts for every type behind it, and the root field makes the whole answer secret.

## Related

- [Agents and scripts: secrets](../commands/agents.md#secrets): what every app guarantees.
- [Output and secrets](../commands/output.md): masking step by step.
- [Which output format and masking mode](commands-output.md): formats for people and agents.
- [Generator reference: secrets](../commands/generator.md#secrets) and [argument fields](../commands/generator.md#argument-fields).
