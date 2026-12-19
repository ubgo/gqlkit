# Command lines from a GraphQL schema

`gqlkit generate-commands` turns any GraphQL API into a scriptable command line, with no hand-written code per command. You write one config file; the generator reads it with the schema and writes a command list; the `gqlkit-commands` Go module turns that list into a full CLI with sign-in, saved profiles, output formats, paging, documented exit codes and a machine-readable description for AI agents.

![acme todo list as a table, a custom command as YAML, and --jq](screenshots/table-output.png)

![acme --help: generated commands next to login, profile, describe and api](screenshots/help.png)

![What an agent sees: exit 10 without --yes, a dry run, a mapped error with exit 5, and the exit code table](screenshots/agent-errors-and-dry-run.png)

The screenshots show `acme`, the [example app](example-walkthrough.md) built against this repo's mock API.

## Why

A GraphQL API usually gets a command line late, and by hand: a command per operation, flags per argument, token handling, JSON and table output, paging, error messages. Each new field in the schema means more of that code, and each command line handles tokens, errors and exit codes a little differently. Scripts and AI agents then have to guess how each one behaves.

With generate-commands the schema is the source. Every operation you include becomes a command with a flag per argument; a schema change is one regenerate away. And every app built this way behaves the same: the token never travels in argv, output is JSON in a pipe, an error is one JSON line on stderr, exit codes are fixed and documented, nothing prompts without a terminal, and `describe --json` lists every command for an agent.

## How it fits

```
schema/*.graphql ──────┐
                       ├─ gqlkit generate-commands ─► commands.gen.json  (committed, embedded)
commands.config.jsonc ─┘                           └► llms.txt           (committed, published)

main.go:  //go:embed commands.gen.json
          commands.New(list) + custom commands + hooks ─► your binary
```

1. **Config.** `commands.config.jsonc` names the app, the server and how sign-in works, and adjusts what the defaults do not get right: command names, positional arguments, secret arguments, confirmations, table columns, error codes. An empty config with only `app.name` already works.
2. **Generate.** `gqlkit generate-commands` reads the schema and the config and writes `commands.gen.json` (every command, flag and GraphQL document, with every default filled in) and `llms.txt` (a page for AI agents). Both are committed, so a schema change shows as a reviewable diff.
3. **Run.** The app embeds the list and hands it to `commands.New`. One runner executes every entry. Commands written in Go (`app.Add`, `Replace`, `Wrap`), hooks and Go output formats sit next to the generated ones.

The schema is read at build time, not at run time: the binary does not introspect the server, and it works offline for `--help`, `describe` and `--dry-run`.

## What a generated command line has

- A command per operation (`todos` gives `todo list`, `createTodo` gives `todo create`), with a flag per argument and input objects flattened into field flags.
- Sign-in with `login` (a hidden prompt or `--token-stdin`, or OAuth device login), saved in the OS keychain or a 0600 file; named profiles; `<PREFIX>_TOKEN` for CI. There is no `--token` flag.
- Shared values (a project, an environment) from flags, env vars, a committed project file or the profile, and arguments resolved from them by a lookup query.
- Output as JSON, YAML, tables, key-value lines (dotenv, shell), plain lines, Go templates or Go renderers, globally or per command; `--jq` and `--select` built in; secret fields masked.
- `--all` paging over Relay, cursor and offset lists, streamed as NDJSON.
- One JSON error line on stderr and fixed exit codes; retries with backoff and `Retry-After`; mutations retried only when they never left.
- Confirmations for destructive commands (`--yes`, exit 10 without a terminal), `--dry-run`, `--verbose` and `--trace` with secrets redacted.
- `describe --json`, `describe --llms` and `api graphql` for agents and for calls the list does not cover.

## Guides

| Page | Covers |
|---|---|
| [Getting started](getting-started.md) | From zero to a working CLI against the mock API: config, generate, a 15-line `main.go`, login, commands, output formats, `--dry-run`. |
| [Config reference](config-reference.md) | Every config key with its type and default, global flags, env vars, the precedence table, exit codes and files on disk. |
| [Agents and scripts](agents.md) | What a script or an AI agent can rely on: no prompts, stable JSON, the error line, exit codes, `describe`, `--dry-run`, `llms.txt`, secrets. |
| [Custom commands, hooks and formats](custom-commands.md) | `Add`, `Replace`, `Wrap`, `Hook`, `Format`, every `Ctx` method, the start-up check and the staleness test. |
| [Example walkthrough](example-walkthrough.md) | The `acme` app in [`example-commands/`](../../example-commands/README.md), with real output for every feature it uses. |

The generator command and its flags are also in the [CLI reference](../cli-reference.md#gqlkit-generate-commands).

## Install

The generator is part of the `gqlkit` CLI ([install](../../README.md#install)); `gqlkit --help` lists `generate-commands`. The runner is a Go module your app imports:

```sh
go get github.com/ubgo/gqlkit/gqlkit-commands
```

It depends on the `github.com/ubgo/gqlkit/gqlkit` module for the shared config and list types, never the other way round, so the generator itself adds no dependency to `gqlkit`.
