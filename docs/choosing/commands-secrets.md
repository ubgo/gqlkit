# How to handle secrets in a generated command line

A command line leaks secrets in more places than a server: the shell's history, the process list, a terminal's scrollback, a CI log, an agent's transcript. Nothing is secret until you say so. This page says what to mark, and what happens then.

## What to mark

| The secret | Mark it | Then |
|---|---|---|
| An argument (a password, a new key) | `c.Arg("key").Secret = true` | No flag takes the value: `--key-stdin` reads it from stdin, and a required one is asked for on a terminal, showing nothing. |
| A field in an argument given as JSON | `c.Arg("items").SecretFields = []string{"value"}` | The JSON comes from `@file` or stdin only. |
| A field of an answer | `m.Secrets.Fields = []string{"Token.token"}` | It prints as `••••••` in every format. |
| A field that is a secret only sometimes | `m.Secrets.When` with a Boolean field beside it | Masked where that is not false. |
| The app's token | nothing with `HTTPSender`; else `commands.MarkSecret(ctx, token)` | No error shows it. |
| A secret your Go reads (a keychain) | `c.MarkSecret(text)` | A `commands.Secret`. |

A required secret is asked for, an optional one is read only with its flag: a prompt for something you may leave out would stop people for nothing.

## Show a secret on purpose

| You want | Use |
|---|---|
| The person to see it once | `--show-secrets` |
| A command that is there to hand it over (`variable export`) | `c.Secrets = commandspec.SecretsShow` |
| To pass it to a program, in Go | `secret.Reveal()` |
| To print it in a command of your own | `c.Show(secret)`, which gives the mask where it must not be seen |
| That an agent never sees one | `Options.MaskSecrets`, over all of the above |

## What an error line hides

Every failure leaves through one place, which replaces the run's secrets: secret arguments, the token, secret fields of answers, shown or not, what `MarkSecret` named. It finds them also as they are written in JSON, in Go, in a URL, in HTML, in base64 and in hex. A secret shorter than four characters is replaced only where it stands as a word.

`--dry-run` prints `[redacted]` for a secret.

## What is not hidden

- **What your own code prints.** A `commands.Secret` protects itself: printed, logged or encoded it reads `[redacted]`. The string `Reveal` gives does not.
- **What your Sender logs.** `Request.Variables` hold real values. Log the command and the document, and no answer where `Request.Sensitive` is true: that is every one that may hold a secret field, masked or not.
- **A field you did not mark**, unless its name is that of one you did: then the generation fails until `m.Secrets.Public` or `Fields` names it too. Go through the schema once for passwords, tokens, keys and links that sign in, and hold the list in [a test on the model](../commands/hooks.md#when-a-hook-is-wrong).

## Masked too much

Under `--select` and in `api graphql` a field is masked by its name where the document does not tell its type (a field of an interface), and so is a value whose `When` field was not asked for. This may hide something harmless, and never shows a secret.

## Related

- [Output and secrets](../commands/output.md#step-5--mark-secret-answer-fields), [Secrets in Go](../commands/runner.md#secrets-in-go)
- [`examples/commands/output/`](../../examples/commands/output/README.md)
