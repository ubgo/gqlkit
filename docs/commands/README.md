# Command lines from a GraphQL schema

gqlkit turns a GraphQL API into a command line that people, scripts and AI agents can use. A small Go program of yours reads the schema and writes **plain Go**: one function per command that shows everything the command does. A library, `gqlkit-commands`, does what only a run can do: send, print, ask, page, hide secrets.

![acme todo list as a table, a command written in Go as YAML, and --jq](screenshots/table-output.png)

![acme --help: generated commands next to the app's own, describe and api](screenshots/help.png)

![What an agent sees: exit 10 without --yes, a dry run, a mapped error with exit 5, and a get that finds nothing](screenshots/agent-errors-and-dry-run.png)

The screenshots show `acme`, the [example app](example-walkthrough.md).

## Why

An API usually gets its command line late and by hand: a command per operation, a flag per argument, tokens, formats, paging, errors. Each one does that differently, so scripts and agents guess, and every schema change is work.

Here the schema is the source and a change is one `go run ./gen` away. All commands behave alike: JSON in a pipe, one JSON line for an error, fixed exit codes, no prompt without a terminal, no secret in the command line or in an error.

And you can check it. What a command does is not decided by settings while it runs: it stands in its function. Two settings that disagree fail the generation. An argument the schema renamed no longer compiles where your Go uses it.

## How it fits

```
schema/*.graphql ─┐
                  ├─ go run ./gen ─► cmdlist/*_gen.go          one function per command
gen/main.go ──────┘   (commandgen)   cmdlist/describe.json, llms.txt

main.go:  your cobra root (--host, login, version)
          + cmdlist.Mount(root, cmdlist.Code{...}, commands.Options{Send: ...})   ─► your binary
```

1. `gen/main.go` calls `commandgen.Generate` with a config and **hooks**, Go functions that name, shape, page and protect the commands. Without hooks nothing is assumed: no command is paged, asks or has a secret.
2. `go run ./gen` writes the package `cmdlist`. You commit it, so a hook or a schema change is a diff you can review.
3. `main.go` mounts the commands on your own root. What is particular to your app is Go in the struct `cmdlist.Code`, each function with the exact type the commands need.

The schema is read when the code is generated: `--help`, `describe` and `--dry-run` work offline.

## What the app owns

- The root command, its flags (`--host`, `--profile`), sign-in, the token, `version`: ordinary cobra.
- How a request is sent: `Options.Send`. `commands.HTTPSender` is a small default, one POST without a retry.
- Values the commands need and nobody types, such as a workspace id: [fills](fills.md).

## Guides

| Page | What it is for |
|---|---|
| [Getting started](getting-started.md) | A working command line in two files, step by step. |
| [Shape the commands with hooks](hooks.md) | Names, words, flags, questions. |
| [Values the app gives](fills.md) | Arguments nobody types: a workspace, a project by its name. |
| [Paging](paging.md) | `--all` and `--limit`. |
| [Output and secrets](output.md) | Columns, formats, `.env` lines, masked fields. |
| [The app's Go](runner.md) | The Sender, wrappers, commands of your own, tests. |
| [Agents and scripts](agents.md) | What a caller can rely on; the exit codes; `describe`. |
| [Example walkthrough](example-walkthrough.md) | A whole app. |
| [Move from v0.1.2](upgrading.md) | What changes in hooks, app and tests. |

To look things up: [generator reference](generator.md), [the library's flags](flags.md), [how input is read](input.md).

To choose: [which extension point](../choosing/commands-extension-point.md), [which Sender](../choosing/commands-sender.md), [which paging style](../choosing/commands-paging-style.md), [which output](../choosing/commands-output.md), [how to handle secrets](../choosing/commands-secrets.md), [times and dates](../choosing/commands-time-arguments.md).

## What it does not do

- Subscriptions are left out, and the summary names them.
- The types do not tell one ID from another: every GraphQL `ID` is a `commands.ID`. [A scalar of its own](fills.md#what-the-types-do-not-catch) is a type.
- Nothing is retried and there is no timeout of its own: both belong in your Sender.

## Install

```sh
go get github.com/ubgo/gqlkit/gqlkit            # the generator, for gen/main.go
go get github.com/ubgo/gqlkit/gqlkit-commands   # the library the generated code calls
```

These pages describe the next release of both, which is not out yet. Until then `replace` them by a clone, as [Getting started](getting-started.md#step-2--write-genmaingo) does.
