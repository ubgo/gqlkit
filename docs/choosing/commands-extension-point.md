# Which extension point: add, replace, wrap, hook, Value or Format

A command line generated with `commandgen` and run by `gqlkit-commands` covers each API operation as it is. When a command must do more, Go code plugs in at one of six places. This page helps you pick the smallest one that does the job, and says when a generator hook or template does it with no run-time code at all ([below](#generator-hook-template-custom-command-or-ctxcall)).

## Before you start

You have a generated list mounted with `commands.Mount`, as in [Getting started](../commands/getting-started.md). Every extension point is declared in a generator hook (`gen/main.go`) and registered in Go; the app checks at start-up that both sides agree. The step-by-step guides are [The runner in Go](../commands/runner.md) and [Values and lookups](../commands/values.md); [`examples/commands/custom`](../../examples/commands/custom) uses all six.

## Decision table

| Situation | Use | Why | Guide | Example |
| --- | --- | --- | --- | --- |
| A command the API has no operation for (a report, a script helper, a login) | Add (`ModeAdd`, `app.Handle`) | A new command with its own flags; it can still call generated commands with `c.Call` and print through the selected format. | [Add a command](../commands/runner.md#add-a-command) | `widgetExists`, `whereami` in [`handlers.go`](../../examples/commands/custom/handlers.go) |
| Running another program with settings from the app | Add with `Passthrough: true` | Everything after `--` is handed over untouched; `commands.PassExit` keeps the program's exit code. | [Add a command](../commands/runner.md#add-a-command) | `execProgram` in [`handlers.go`](../../examples/commands/custom/handlers.go) |
| A generated command whose answer needs Go to make sense (combine fields, add a link, a second request) | Replace (`ModeReplace`, `app.Handle`) | Keeps the command's flags (`--select` only with `CustomSpec.Select`), positional arguments and document, checked and confirmed before the handler runs; `c.Call` of its own name runs the operation with the run's arguments. | [Replace a generated command](../commands/runner.md#replace-a-generated-command) | `showWidget` in [`handlers.go`](../../examples/commands/custom/handlers.go) |
| Something before or after one command that still runs as generated (a progress line, a cache refresh) | Wrap (`ModeWrap`, `app.Wrap`) | The generated command still checks its arguments and asks its confirmation (before your code runs) and sends in `next()`. | [Wrap a generated command](../commands/runner.md#wrap-a-generated-command) | `deleteWidget` in [`handlers.go`](../../examples/commands/custom/handlers.go) |
| The same check or change on every request of many commands (audit, signing, validation, renaming an answer field) | Hook (`m.Hooks.Before` / `After`, `app.Hook`) | Chosen by command globs, runs for every page and lookup (`"!lookup", "!resolve *"` keeps it off them; `"resolve *"` alone is only the lookups of arguments); it sees variables and answers, never headers. | [Hooks](../commands/runner.md#hooks) | [`hooks.go`](../../examples/commands/custom/hooks.go) |
| An argument most commands share (a workspace, a project, the signed-in user) | `Options.Value` (with a value in `m.Values`) | Answered once per run from the app's settings or a `commands.Query` lookup; no command asks for it again. | [Values and lookups](../commands/values.md#values) | `appValue` in [`main.go`](../../examples/commands/custom/main.go) |
| An id people know by another name (a slug) | A list lookup (`m.Arguments`), no Go | The list sends the lookup itself, caches it per run and exits 5 with your message when nothing matches. | [List lookups](../commands/values.md#list-lookups) | `lookups` in [`gen/main.go`](../../examples/commands/custom/gen/main.go) |
| Output none of the built-in formats can write | `Format` (`FormatGo`, `app.Format`) | A Go function writes the answer after `--jq`, for every command that offers the format. | [Output and secrets](../commands/output.md#step-5--add-formats-every-command-can-use) | `markdown` in [`examples/commands/output/main.go`](../../examples/commands/output/main.go) |

## Generator hook, template, custom command or Ctx.Call

The table above is about Go code that runs when a command runs. Much of what people ask for needs no run-time code at all: it is a change to the generated list. Pick the earliest place that can do it.

| You want to change | Use | When it acts | Guide | Example |
| --- | --- | --- | --- | --- |
| Names, flags, positional arguments, confirmations, hidden commands, selections, columns, paging, secrets, values | A generator hook (`commandgen.Hook(func(m *commandgen.Model) error)`) | At `go run ./gen`; the result is plain data in `commands_gen.go` | [Shape the generated commands](../commands/hooks.md) | [`shape/hooks.go`](../../examples/commands/shaping/shape/hooks.go) |
| Which operations, arguments or fields exist at all | `commandgen.Filter`, `FilterArgs`, `FilterFields` | At generation, before the hooks | [Shape the generated commands, Step 2](../commands/hooks.md#step-2--drop-arguments-and-fields) | [`shape/shape.go`](../../examples/commands/shaping/shape/shape.go) |
| The GraphQL document a command sends (an operation name, a fixed fragment) | `Command.Document` in a hook, keeping `{ <SelectPlaceholder> }` | At generation, checked against the schema | [Step 7](../commands/hooks.md#step-7--send-your-own-document) | `Documents` in [`shape/hooks.go`](../../examples/commands/shaping/shape/hooks.go) |
| The shape of the generated Go code, or an extra generated file (a command table for the repository, a names file) | `commandgen.Templates` with a `{{define}}` of a built-in block (`header`, `list`, `settings`, `command`, `arg`) or named like a file | At generation | [Step 8](../commands/hooks.md#step-8--write-an-extra-file), [Generator reference: templates](../commands/generator.md#templates) | `CommandsMarkdown` in [`shape/hooks.go`](../../examples/commands/shaping/shape/hooks.go) |
| A command the API has no operation for | `m.Add` in a hook plus `app.Handle` in Go (the table above) | At run time | [Add a command](../commands/runner.md#add-a-command) | [`handlers.go`](../../examples/commands/custom/handlers.go) |
| Inside a handler, run a generated command and use its answer | `c.Call(name, vars)`; `c.CallAll` for every page of a paged one | At run time, with the list's values, lookups, hooks and error mapping; prints the request and returns `nil, nil` under `--dry-run` | [Step 4](../commands/runner.md#step-4--take-over-a-generated-command), [Step 10](../commands/runner.md#step-10--prompt-confirm-and-print-from-a-handler) | `showWidget`, `rotateKey` in [`handlers.go`](../../examples/commands/custom/handlers.go); `todoStats` in [`examples/commands/acme/main.go`](../../examples/commands/acme/main.go) |
| Inside a handler, send a document no command has | `c.Query(doc, vars, &out)` | At run time, through `Send` and the hooks; under `--dry-run` it prints the request and leaves `out` untouched, so check `c.DryRun()` before reading `out` | [Step 3](../commands/runner.md#step-3--write-the-handler) | `whereami`, `widgetExists` in [`handlers.go`](../../examples/commands/custom/handlers.go) |

Prefer a hook to Go whenever the change is the same on every run: it shows in `--help`, `describe` and `llms.txt`, it is reviewed as a diff of `commands_gen.go`, and it costs nothing at run time. Prefer `c.Call` to `c.Query` inside a handler: it keeps the command's selection, values, lookups and dry run.

## If X, then Y

- **If a hook would only ever match one command**, prefer wrap: it reads the command's flags and arguments through `Ctx`, which a hook cannot.
- **If you would replace a command only to change its printed fields**, change its selection or output in a generator hook instead (`Model.Select`, columns, formats); Go is not needed.
- **If a custom command needs a value the API knows**, do not query it in the handler: declare a value with a `Fallback` or answer it in `Options.Value`, and read it with `c.Value`. Every command then shares one request per run.
- **If the check needs a secret's real value**, register the hook with `commands.NeedsSecrets`; otherwise it sees `[redacted]`.
- **If the command changes data**, an added command asks itself with `c.Confirm`; a replaced or wrapped command keeps the generated confirmation, asked before its Go code runs.

## Pitfalls

- A name declared in `gen/main.go` and not registered in Go (or the other way round) ends every run with exit 1 (`internal`); keep the names in one package of constants and call `app.Check()` in a test.
- Replace and wrap are for generated commands only: the generator refuses them on a command added with `m.Add`.
- Hooks do not run in a dry run, and `c.Query` fills nothing in one: see the [runner's pitfalls](../commands/runner.md#pitfalls).

## Related

- [The runner in Go](../commands/runner.md)
- [Values and lookups](../commands/values.md)
- [Generator reference](../commands/generator.md#custom-commands)
- [Agents and scripts](../commands/agents.md)
