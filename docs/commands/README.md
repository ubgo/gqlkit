# Command lines from a GraphQL schema

gqlkit turns a GraphQL API into a scriptable command line, no hand-written code per command. A small Go program of yours (`gen/main.go`) calls the generator library, `commandgen.Generate`, which reads the schema and writes Go code that builds a command list; the `gqlkit-commands` module mounts that list under your app's own root command. The generated part translates input into a GraphQL request, and the answer into JSON, tables or YAML, with paging, fixed exit codes and a description for AI agents.

![acme todo list as a table, a custom command as YAML, and --jq](screenshots/table-output.png)

![acme --help: generated commands next to the app's own commands, describe and api](screenshots/help.png)

![What an agent sees: exit 10 without --yes, a dry run, a mapped error with exit 5, and a get that finds nothing (exit 5)](screenshots/agent-errors-and-dry-run.png)

The screenshots show `acme`, the [example app](example-walkthrough.md).

## Why

A GraphQL API usually gets its command line late and by hand: a command per operation, flags per argument, token handling, output formats, paging, error messages. Every schema change means more code, and every command line handles tokens, errors and exit codes differently, so scripts and AI agents guess.

The schema is the source: each operation becomes a command with a flag per argument; a schema change is one regenerate away. Every app's generated commands behave alike: a secret argument never travels in argv, output is JSON in a pipe (unless the app or the command names another default), an error is one JSON line on stderr, exit codes are fixed, nothing prompts without a terminal, and `describe --json` lists every command.

## What the app owns

The runner does not sign in, keep tokens, pick a server or retry. Those differ between apps (an env var, a keychain, a company login), so the app does them in its own Go code:

- Flags such as `--host` or `--profile`: on the app's root command; `Send` gets the running `*cobra.Command` and reads them.
- Sign-in, a saved token, `version`, other commands: plain cobra commands on the root.
- Sending: the app's `Send` function gets each `commands.Request` and returns a `*commands.Response`; `commands.HTTPSender` is a small default (one POST). Retries, timeouts, logging and other transports are a `Send` of your own.
- Shared values a command needs (a workspace id): `Options.Value` fills them from the app's settings.

A list name or flag that clashes with the app's own fails at `Mount`, naming both.

## How it fits

```
schema/*.graphql ─┐
                  ├─ go run ./gen ─► cmdlist/commands_gen.go  (generated Go, committed)
gen/main.go ──────┘   (commandgen)  └► cmdlist/llms.txt        (committed, published)

main.go:  your cobra root (flags, sign-in, version)
          + commands.Mount(root, cmdlist.List(), Options{Send: ...})
          + custom commands + hooks                       ─► your binary
```

1. **gen/main.go** calls `commandgen.Generate(commandgen.Config{...}, options...)`. `Filter` picks the operations (`FilterArgs` and `FilterFields` the arguments and fields), `Hook` changes the command model in Go, and `Templates` overrides blocks of the generated code. With no options it works and assumes nothing: no command is paged, confirmed or secret until a hook says so. `Generate` returns a summary of what is paged, with hints for what a hook could switch on.
2. **`go run ./gen`** writes `commands_gen.go` (a `List()` function that builds every command with every default filled in) and `llms.txt` (a page for AI agents). Both are committed, so a schema change is a reviewable diff.
3. **Mount.** The app calls `commands.Mount(root, cmdlist.List(), commands.Options{Send: send})` and `app.Run(os.Args[1:])`, which returns the exit code. Commands written in Go, hooks and Go output formats sit next to the generated ones.

The schema is read at generation time: the binary does not introspect the server, and `--help`, `describe` and `--dry-run` work offline.

## What a generated command line has

- A command per operation (`setVariable` is `set-variable`; with `GroupVerb` naming, `todos` is `todo list` and `createTodo` is `todo create`), with a summary, a flag per argument and input objects flattened into field flags (`--text`, `--user-id`).
- Shared values the app fills in Go, or from a flag, a default or a lookup query.
- Output as JSON, YAML, tables, key-value lines, plain lines, Go templates or Go renderers; `--jq` and `--select` built in; secret fields masked.
- `--all` and `--limit` on the commands a hook pages, streamed as NDJSON; see [Paging](paging.md).
- One JSON error line on stderr and fixed exit codes, mapped from GraphQL error codes and HTTP statuses.
- Confirmations (`--yes`, exit 10 without a terminal) and `--dry-run`, which prints the request and sends nothing.
- Translation flags only where they fit, which the app can rename or turn off; an API argument with the same name keeps it.
- No broken command line from any schema (huge enums, recursive inputs, unions, colliding names, arguments named `help` or `limit`): a corpus and a fuzz test check every command's help and dry run.
- `describe --json`, `describe --llms` and `api graphql` for agents and for calls the list does not cover.

## Guides

| Page | Covers |
|---|---|
| [Getting started](getting-started.md) | From zero to a working CLI against the mock API ([`examples/commands/start/`](../../examples/commands/start/README.md)). |
| [Shape the generated commands](hooks.md) | Flag names, filters, aliases, positional arguments, confirmations, hidden commands, templates ([`examples/commands/shaping/`](../../examples/commands/shaping/README.md)). |
| [Generator reference](generator.md) | `Config`, filters, hooks, every field a hook can change, templates, precedence. |
| [Translation flags](flags.md) | `-o`, `--jq`, `--yes` and the rest: where each appears and how to rename them. |
| [Output and secrets](output.md) | Formats, tables, key-value lines, templates, a Go renderer, secret fields, mask mode ([`examples/commands/output/`](../../examples/commands/output/README.md)). |
| [How a command reads its input](input.md) | Words, switches, numbers, lists and JSON: what is taken, what is refused. |
| [Values and lookups](values.md) | Values from a flag, a default, a fallback query or `Options.Value`; lookups from a slug to an id; precedence. |
| [Paging](paging.md) | Every style, own names, safety stops ([`examples/commands/paging/`](../../examples/commands/paging/README.md)). |
| [Agents and scripts](agents.md) | No prompts, stable JSON, the error line, exit codes, `describe`, `--dry-run`, `llms.txt`, secrets. |
| [The runner in Go](runner.md) | `Mount`, `Send`, commands added, replaced and wrapped in Go, hooks, `Ctx`, tests ([`examples/commands/custom/`](../../examples/commands/custom/README.md)). |
| [Example walkthrough](example-walkthrough.md) | The `acme` app in [`examples/commands/acme/`](../../examples/commands/acme/README.md), with real output. |
| [Which extension point?](../choosing/commands-extension-point.md) | Add, replace, wrap, hook, `Options.Value` or a Go format: which when. |
| Choosing: [sending](../choosing/commands-sender.md), [paging](../choosing/commands-paging-style.md), [values](../choosing/commands-values.md), [output](../choosing/commands-output.md), [secrets](../choosing/commands-secrets.md), [times](../choosing/commands-time-arguments.md) | Which option fits which situation. |

## Install

```sh
go get github.com/ubgo/gqlkit/gqlkit            # the generator (commandgen), used by gen/main.go
go get github.com/ubgo/gqlkit/gqlkit-commands   # the runner your app imports
```

These pages need the next release; until then, `replace` both by a clone ([Getting started](getting-started.md#step-2--write-genmaingo)). The first releases are `github.com/ubgo/gqlkit/gqlkit` v0.14.2 (the first with `commandgen` and `commandspec`) and `github.com/ubgo/gqlkit/gqlkit-commands` v0.1.0. The runner depends on `github.com/spf13/cobra` and on the `gqlkit` module for the shared list types (`commandspec`), never the other way round. There is no `gqlkit` subcommand for command lines: the generator is the library.
