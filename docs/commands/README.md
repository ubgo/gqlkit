# Command lines from a GraphQL schema

`gqlkit generate-commands` turns any GraphQL API into a scriptable command line, with no hand-written code per command. You write one config file; the generator reads it with the schema and writes a command list; the `gqlkit-commands` Go module mounts that list as commands under your app's own root command. The generated part only translates: command-line input into a GraphQL request, and the answer into JSON, tables, YAML or other formats, with paging, documented exit codes and a machine-readable description for AI agents. Your app keeps everything else: its flags, sign-in, where the token lives, and how a request is sent.

![acme todo list as a table, a custom command as YAML, and --jq](screenshots/table-output.png)

![acme --help: generated commands next to the app's own commands, describe and api](screenshots/help.png)

![What an agent sees: exit 10 without --yes, a dry run, a mapped error with exit 5, and a get that finds nothing (exit 5)](screenshots/agent-errors-and-dry-run.png)

The screenshots show `acme`, the [example app](example-walkthrough.md) built against this repo's mock API.

## Why

A GraphQL API usually gets a command line late, and by hand: a command per operation, flags per argument, token handling, JSON and table output, paging, error messages. Each new field in the schema means more of that code, and each command line handles tokens, errors and exit codes a little differently. Scripts and AI agents then have to guess how each one behaves.

With generate-commands the schema is the source. Every operation you include becomes a command with a flag per argument; a schema change is one regenerate away. And the generated commands of every app behave the same: a secret argument never travels in argv, output is JSON in a pipe, an error is one JSON line on stderr, exit codes are fixed and documented, nothing prompts without a terminal, and `describe --json` lists every command for an agent.

The runner does not sign in, keep tokens, pick a server or retry. Those differ between apps (an env var, a keychain, a cloud credential helper, a company's own login), so the app does them in its own Go code and hands the runner a `Send` function that sends each request.

## How it fits

```
schema/*.graphql ──────┐
                       ├─ gqlkit generate-commands ─► commands.gen.json  (committed, embedded)
commands.config.jsonc ─┘                           └► llms.txt           (committed, published)

main.go:  //go:embed commands.gen.json
          your cobra root (flags, sign-in, version)
          + commands.Mount(root, list, Options{Send: ...})
          + custom commands + hooks                       ─► your binary
```

1. **Config.** `commands.config.jsonc` names the app and adjusts what the defaults do not get right: command names, positional arguments, secret arguments, confirmations, paging, table columns, error codes. An empty config with only `app.name` already works, and assumes nothing: no command is paged, confirmed or secret until the config says so. Each run prints a summary of what is paged and hints for what the config could switch on.
2. **Generate.** `gqlkit generate-commands` reads the schema and the config and writes `commands.gen.json` (every command, flag and GraphQL document, with every default filled in) and `llms.txt` (a page for AI agents). Both are committed, so a schema change shows as a reviewable diff.
3. **Mount.** The app builds its own cobra root command, embeds the list and calls `commands.Mount(root, list, commands.Options{Send: send})`, which adds every generated command under the root. `Send` sends each request (`commands.HTTPSender` is a small default: one POST, with a function that adds headers such as `Authorization`). `app.Run(os.Args[1:])` returns the exit code. Commands written in Go (`app.Add`, `Replace`, `Wrap`), hooks and Go output formats sit next to the generated ones.

The schema is read at build time, not at run time: the binary does not introspect the server, and it works offline for `--help`, `describe` and `--dry-run`.

## What a generated command line has

- A command per operation (`todos` gives `todo list`, `createTodo` gives `todo create`), each with a summary (from the schema, else "Create a todo", "List todos"), a flag per argument and input objects flattened into field flags (`--text`, `--user-id`).
- Shared values (a project, an environment) from a flag or the app's own settings (`Options.Value`), and arguments resolved from them by a lookup query.
- Output as JSON, YAML, tables, key-value lines (dotenv, shell), plain lines, Go templates or Go renderers, globally or per command; `--jq` and `--select` built in; secret fields masked.
- `--all` and `--limit` on the commands the config pages (Relay, cursor, offset and page-number styles, or any API's own names), streamed as NDJSON; see [Paging](paging.md).
- One JSON error line on stderr and fixed exit codes, from GraphQL error codes and HTTP statuses.
- Confirmations for destructive commands (`--yes`, exit 10 without a terminal), and `--dry-run`, which prints the GraphQL request with secrets redacted and sends nothing.
- Translation flags only where they fit, which the app can rename or turn off (`Options.Flags`); an API argument with the same name keeps it (the runner's becomes `--cli-<name>`); a clash with the app's own flags or commands fails at `Mount`.
- Whatever the schema (huge enums, recursive inputs, unions, colliding names, arguments named `help` or `limit`), the generator with no config never produces a broken command line: a corpus and a fuzz test check every command's help and dry run.
- `describe --json`, `describe --llms` and `api graphql` for agents and for calls the list does not cover.

The app adds what it needs around them: `--host` or `--profile` flags, a `login` command, a token from an env var or a keychain, retries, logging, `version`, completion.

## Guides

| Page | Covers |
|---|---|
| [Getting started](getting-started.md) | From zero to a working CLI against the mock API: config, generate, a short `main.go` with a token from an env var, commands, output formats, `--dry-run`. |
| [Paging](paging.md) | Nothing paged unless the config says so; the generator's summary and hints; relay, cursor, offset and page styles; APIs with their own names; arguments named like the runner's flags; the safety stops. |
| [Config reference](config-reference.md) | Every config key with its type and default, the translation flags, the precedence table and exit codes. |
| [Agents and scripts](agents.md) | What a script or an AI agent can rely on: no prompts, stable JSON, the error line, exit codes, `describe`, `--dry-run`, `llms.txt`, secrets. |
| [Custom commands, hooks and formats](custom-commands.md) | `Mount` and its options, `Send` and `HTTPSender`, `Add`, `Replace`, `Wrap`, `Hook`, `Format`, every `Ctx` method, the start-up check and the staleness test. |
| [Example walkthrough](example-walkthrough.md) | The `acme` app in [`example-commands/`](../../example-commands/README.md), with real output for every feature it uses. |

The generator command and its flags are also in the [CLI reference](../cli-reference.md#gqlkit-generate-commands).

## Install

The generator is part of the `gqlkit` CLI ([install](../../README.md#install)); `gqlkit --help` lists `generate-commands`. The runner is a Go module your app imports:

```sh
go get github.com/ubgo/gqlkit/gqlkit-commands
```

It depends on `github.com/spf13/cobra` (the app's root is a `*cobra.Command`) and on the `github.com/ubgo/gqlkit/gqlkit` module for the shared config and list types, never the other way round, so the generator itself adds no dependency to `gqlkit`.
