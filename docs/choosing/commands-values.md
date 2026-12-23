# Flags, filled values or lookups: where an argument's value comes from

Every argument of a generated command starts as a flag of that command. When the same argument appears on many commands (a workspace id), when the app already knows it (the signed-in user), or when people know it by another name (a project slug instead of its id), a flag on every command is the wrong tool. This page helps you choose between a plain flag, a hook default, a shared value with its own flag, default or fallback query, an answer from the app's Go code, and a list lookup.

## Before you start

You have a generator program and an app that mounts its list, as in [Getting started](../commands/getting-started.md). Values and lookups are declared in a generator hook and answered at run time; the step-by-step guide is [Values and lookups](../commands/values.md), with the `widgets` program in [`examples/commands/custom/`](../../examples/commands/custom/README.md).

## Decision table

| Situation | Use | What people type | Guide | Example |
| --- | --- | --- | --- | --- |
| An argument only one command has, which people give each time | The generated flag (nothing to do) | `--text "Buy milk"` | [Getting started, Step 7](../commands/getting-started.md#step-7--change-data) | [`examples/commands/start/`](../../examples/commands/start/README.md) |
| The main argument of a command (an id) | A positional argument (`m.Positional`) | `widget get w1` | [Shape the generated commands, Step 4](../commands/hooks.md#step-4--take-arguments-by-position) | [`shape/hooks.go`](../../examples/commands/shaping/shape/hooks.go) |
| An argument with a sensible fixed value most runs want | A hook default (`Arg.Default`), sent when the flag is not given | nothing, or the flag to change it | [Example walkthrough: inputs](../commands/example-walkthrough.md#inputs-files-switches-and-defaults) | `inputs` in [`examples/commands/acme/gen/main.go`](../../examples/commands/acme/gen/main.go) |
| An argument many commands share, which people set per run | A value with a flag (`m.FillAll` plus `m.Values[name].Flag`, `Short`) | `-w ws_acme` on any command | [Values, Step 1](../commands/values.md#step-1--fill-arguments-from-values) | `values` in [`examples/commands/custom/gen/main.go`](../../examples/commands/custom/gen/main.go) |
| A shared value with one usual answer (the `main` project) | The value's `Default` | nothing | [Values, Step 1](../commands/values.md#step-1--fill-arguments-from-values) | `values` (`project`) |
| A shared value the API can tell (the API key's workspace) | The value's `Fallback` query and `Pick` | nothing; one request per run, shared by every value with that query | [Values, Step 1](../commands/values.md#step-1--fill-arguments-from-values) | `values` (`workspace`) |
| A value the app knows from its settings, env, config file or sign-in | `Options.Value` (a `commands.ValueFunc`), with `commands.Query` for a lookup in Go | nothing | [Values, Step 2](../commands/values.md#step-2--answer-a-value-from-the-app) | `appValue` in [`examples/commands/custom/main.go`](../../examples/commands/custom/main.go) |
| An id people know by another name (a slug, an email) | A list lookup (`m.Arguments` with a `Resolve`), the argument's `Source` set to it | `--project docs`; `--project-id prj_docs` still works when the flag is kept as `HiddenFlag` | [Values, Step 4](../commands/values.md#step-4--turn-a-slug-into-an-id) | `lookups` in [`examples/commands/custom/gen/main.go`](../../examples/commands/custom/gen/main.go) |
| A custom command that needs a shared value | `Command.Values` in the hook, `c.Value` or `c.RequireValue` in Go | the value's flag, on that command too | [Values, Step 3](../commands/values.md#step-3--read-a-value-and-its-source-in-go) | `whereami` in [`examples/commands/custom/handlers.go`](../../examples/commands/custom/handlers.go) |

## The order sources are tried in

| Setting | 1 (highest) | 2 | 3 | 4 | 5 |
| --- | --- | --- | --- | --- | --- |
| value | its flag | the app's `Options.Value` | `Default` | `Fallback` query | missing and required: exit 2 |
| argument | its position or flag (a `HiddenFlag` one included) | a value or a list lookup (`Source`) | a hook's `Default` | the schema's default (not sent) | missing and required: exit 2 |

So a flag always wins (a value's flag that nothing would read is exit 2), an optional argument is filled as a required one is, and `Options.Value` beats a value's default and fallback. The full table is in [Values and lookups: precedence](../commands/values.md#precedence).

## If X, then Y

- **If the API can answer the value itself,** prefer a `Fallback` over code: it needs no Go, shows in `describe`, and values sharing a query send it once.
- **If the answer depends on the app's own state** (a profile, the saved login, an env var), answer it in `Options.Value`, and return `commands.ErrDryRun` from `commands.Query` as it is so a dry run lists the lookup.
- **If people should still be able to override a filled argument per command,** give the value a `Flag`; `m.Fill` creates a value with no flag.
- **If the lookup can find nothing,** the command exits 5 instead of sending a request with a null id, with "nothing found for <key>" by default; write a `NotFound` message with the `{value}` placeholders to word it for your users.
- **If the same lookup runs many times in one run** (a script calling `c.Call` in a loop), keep the default `commandspec.CacheRun`; use `CacheNone` only when the answer can change mid-run.
- **If an argument should never be set by people,** fill it from a value with no flag, or drop it with `commandgen.FilterArgs` when the server fills it.

## Pitfalls

- **`Default` wins over `Fallback`.** A value with both never sends its fallback query; give it one or the other.
- **An empty answer is "not set"; an empty flag is a mistake.** `Options.Value` returning `"", true, nil`, as for an environment variable set to nothing, passes to the next source. `--workspace ""` (a shell variable that was not set) is exit 2: the person named a workspace, so no other may stand in for it.
- **A default on one field of an optional input object sends the object on every run.** So does a value with a default, or a lookup that needs no unset value. The object's required fields are then needed on every run, and help, `describe` and `llms.txt` say `required`. A value that may be unset sends the object only when it is set, and a `Fallback` only when the object then lacks no required field.
- **`commands.Query` needs the context the runner gave `Options.Value`;** any other context fails with exit 1 (`internal`).
- **Dry runs hand out stand-ins** (`$fallback:<value>`, `$lookup:<value>`) for values a real run looks up; a custom command must not send or store them.
- **`Pick` must give exactly one value.** A list, an object or `null` leaves a fallback unset. A list lookup exits 5 when its `Pick` finds nothing, `null` or several results; a single list or object it finds is sent as the argument's value.
- **A custom command sees only its declared values' flags.** `c.Value` reads any value, but the flag exists on it only when `Command.Values` names the value. A generated command takes the flags of the values its arguments use by itself, those of a lookup included.
- **Hidden flags are not in help or `llms.txt`,** only in `describe --json` (`"hidden": true`), so an agent that reads `llms.txt` never learns a `HiddenFlag` override.

## Related

- [Values and lookups](../commands/values.md): the guide behind every row, with transcripts of each source winning.
- [Which extension point?](commands-extension-point.md): a value, a hook or a command of your own.
- [Generator reference: argument fields](../commands/generator.md#argument-fields): `Default`, `SendDefault`, `Source`, `HiddenFlag`.
- [Agents and scripts: exit codes](../commands/agents.md#exit-codes): 2 for a missing value, 5 for a lookup that found nothing.
