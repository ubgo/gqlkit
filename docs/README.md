# gqlkit documentation

gqlkit generates typed GraphQL client SDKs for Go and TypeScript from a schema. You fetch the schema once (`gqlkit-sdl`), generate an SDK from it (`gqlkit`), and then write queries in code with builders that pick fields at the call site. It can also turn a schema into a full command line for the API (the `commandgen` generator library plus the `gqlkit-commands` Go module). This page is the map of every guide and runnable example in the repo.

![How gqlkit fits together: generated SDK request/response stack at run time, and the gqlkit-sdl to gqlkit generate pipeline at build time](assets/architecture.svg)

## Contents

- [Learning path](#learning-path)
- [Start from your goal](#start-from-your-goal)
- [Getting started](#getting-started)
- [Go guides](#go-guides)
- [TypeScript guides](#typescript-guides)
- [CLI guides](#cli-guides)
- [Command lines from a schema](#command-lines-from-a-schema): [learning path](#commands-learning-path), [start from your goal](#commands-start-from-your-goal), [all guides](#commands-all-guides)
- [Choosing guides](#choosing-guides)
- [Reference](#reference)
- [Runnable examples](#runnable-examples)
- [Contributing](#contributing)

## Learning path

Twelve steps from a first query to a production setup. Each step names what you learn, the guide that teaches it, and a program you can run. Go and TypeScript share the path; pick your column at each step. Most examples call the local test server, so start it once with `task mockapi:run` from the repo root. Building a command line from a schema has its own path: [commands learning path](#commands-learning-path).

| # | What you learn | Guide | Runnable example |
| --- | --- | --- | --- |
| 1 | Install the two CLIs (`gqlkit`, `gqlkit-sdl`) | [README: Install](../README.md#install) | [`examples/cli/test.sh`](../examples/cli/test.sh) runs both |
| 2 | Fetch a schema from a live endpoint, with auth headers if needed | [Fetch a schema](cli/fetch-schema.md) | [`examples/cli/fetch-and-filter.sh`](../examples/cli/fetch-and-filter.sh) |
| 3 | Generate an SDK: Go (`-m` import path) or TypeScript | [Generate Go](cli/generate-go.md), [Generate TypeScript](cli/generate-ts.md) | [`generate-go.sh`](../examples/cli/generate-go.sh), [`generate-ts.sh`](../examples/cli/generate-ts.sh) |
| 4 | Send a first query with the generated client | [Getting started — Go](getting-started-go.md#step-5-use-the-generated-sdk), [Getting started — TypeScript](getting-started-typescript.md#step-6-use-the-generated-sdk) | `runPing` in [Go samples](../examples/go-mockapi/cmd/samples/main.go), [TS `main.ts`](../examples/ts/cmd/samples/main.ts) |
| 5 | Select fields: nested objects, self-references, interfaces, and how result types narrow | [Go](go/selecting-fields.md), [TypeScript](typescript/selecting-fields.md) | [Go `selecting-fields`](../examples/go-mockapi/cmd/selecting-fields/main.go), [TS `selecting.ts`](../examples/ts/cmd/samples/selecting.ts) |
| 6 | Pass arguments, input objects and enums | [Go](go/arguments-and-inputs.md), [TypeScript](typescript/arguments-and-inputs.md) | [Go `enums-and-inputs`](../examples/go-mockapi/cmd/enums-and-inputs/main.go), [TS `enums.ts`](../examples/ts/cmd/samples/enums.ts) |
| 7 | Understand generated types, map custom scalars, write `config.jsonc` | [Go types](go/types-and-scalars.md), [TS types](typescript/types-scalars-enums.md), [config.jsonc](cli/config.md), [choosing a binding](choosing/scalar-bindings.md) | `runTodoWithScalars` in [Go samples](../examples/go-mockapi/cmd/samples/main.go), [TS `scalars.ts`](../examples/ts/cmd/samples/scalars.ts) |
| 8 | Handle errors: GraphQL errors, HTTP failures, partial data | [Go](go/errors.md), [TypeScript](typescript/errors.md) | [Go `errors`](../examples/go-mockapi/cmd/errors/main.go), [TS `errors.ts`](../examples/ts/cmd/samples/errors.ts) |
| 9 | Batch several queries or mutations into one request | [Go](go/batching.md), [TypeScript](typescript/batching.md), [single vs batch](choosing/single-vs-batch.md) | [Go `batch-mutations`](../examples/go-mockapi/cmd/batch-mutations/main.go), [TS `batch-options.ts`](../examples/ts/cmd/samples/batch-options.ts) |
| 10 | Configure the client: auth, headers, timeouts, cancellation, tests | [Go](go/client.md), [TypeScript](typescript/client.md), [client setup by app](choosing/client-setup.md) | [Go `client-options`](../examples/go-mockapi/cmd/client-options/main.go), [TS `client-options.ts`](../examples/ts/cmd/samples/client-options.ts) |
| 11 | Query unions and interfaces with `On<Type>` / `on<Type>`, and drop to the low-level builder for what the builders cannot express | [Go selecting fields](go/selecting-fields.md#step-4--query-a-field-that-returns-a-union), [TS unions](typescript/unions.md), [Go low-level](go/low-level-builder.md), [TS low-level](typescript/low-level.md) | [Go `selecting-fields`](../examples/go-mockapi/cmd/selecting-fields/main.go), [TS `unions.ts`](../examples/ts/cmd/samples/unions.ts), [Go `low-level`](../examples/go-mockapi/cmd/low-level/main.go) |
| 12 | Keep the SDK in sync: filter big schemas, regenerate cleanly, check it in CI | [Filter a schema](cli/filter-schema.md), [When to regenerate](choosing/when-to-regenerate.md), [Recipes](recipes.md#keep-the-sdk-in-sync-as-the-schema-changes) | [`examples/cli/test.sh`](../examples/cli/test.sh) |

## Start from your goal

| I want to... | Read | Run |
| --- | --- | --- |
| Decide whether gqlkit fits my project | [gqlkit or a query-first generator](choosing/vs-query-first.md) | — |
| Call a third-party API from Go | [Recipe](recipes.md#generate-a-go-sdk-for-an-api-you-do-not-control), [Generate Go](cli/generate-go.md) | [`generate-go.sh`](../examples/cli/generate-go.sh) |
| Call an API from a TypeScript app | [Getting started — TypeScript](getting-started-typescript.md), [Generate TypeScript](cli/generate-ts.md) | [`generate-ts.sh`](../examples/cli/generate-ts.sh) |
| Generate Go and TypeScript from one schema | [Recipe](recipes.md#generate-both-a-go-and-a-typescript-client-from-one-schema), [Go or TypeScript](choosing/go-vs-typescript.md) | [`examples/cli/test.sh`](../examples/cli/test.sh) |
| Use only part of a huge vendor schema (Shopify, GitHub) | [Filter a schema](cli/filter-schema.md), [Recipe](recipes.md#trim-a-huge-vendor-schema-down-to-what-you-use) | [`fetch-and-filter.sh`](../examples/cli/fetch-and-filter.sh) |
| Build from a schema split across files | [Recipe](recipes.md#assemble-a-schema-from-several-sdl-files), [Where the schema comes from](choosing/schema-source.md) | [`multi-file-schema.sh`](../examples/cli/multi-file-schema.sh) |
| Load one screen's data in one round trip | [Single vs batch](choosing/single-vs-batch.md), [Go batching](go/batching.md), [TS batching](typescript/batching.md) | `runBatch` in [Go samples](../examples/go-mockapi/cmd/samples/main.go), [TS `batch-options.ts`](../examples/ts/cmd/samples/batch-options.ts) |
| Send the signed-in user's token | [Client setup by app](choosing/client-setup.md) | [Go `client-options`](../examples/go-mockapi/cmd/client-options/main.go), [TS `client-options.ts`](../examples/ts/cmd/samples/client-options.ts) |
| Map `DateTime`, `UUID` or `JSON` scalars | [Choosing a scalar binding](choosing/scalar-bindings.md), [config.jsonc](cli/config.md) | [Go config](../examples/go-mockapi/cmd/generate/config.jsonc), [TS config](../examples/ts/cmd/generate/config.jsonc) |
| Clear a field with an explicit `null` from Go | [Go arguments and inputs, Step 5](go/arguments-and-inputs.md#step-5--send-an-explicit-null-with-optt), [config.jsonc, Step 4](cli/config.md#step-4-choose-how-nullable-inputs-look-in-go-optional) | [Go `enums-and-inputs`](../examples/go-mockapi/cmd/enums-and-inputs/main.go) |
| Remove files for operations the schema dropped | [When to regenerate](choosing/when-to-regenerate.md#step-1-generate-with---prune) | [`examples/cli/test.sh`](../examples/cli/test.sh) |
| Show a partial page when one field fails | [Go errors](go/errors.md#step-4--keep-partial-data-from-a-batch), [TS errors](typescript/errors.md#step-3--partial-data) | [Go `errors`](../examples/go-mockapi/cmd/errors/main.go), [TS `errors.ts`](../examples/ts/cmd/samples/errors.ts) |
| Send an operation the builders cannot express | [Which method to call](choosing/execute-methods.md) | [Go `low-level`](../examples/go-mockapi/cmd/low-level/main.go), [TS `low-level.ts`](../examples/ts/cmd/samples/low-level.ts) |
| Test my code without a GraphQL server | [Client setup by app](choosing/client-setup.md) | [TS `client-options.ts`](../examples/ts/cmd/samples/client-options.ts) |
| Run the generators from my own Go program | [Run the generators from Go code](cli/programmatic.md), [CLI or Go program](choosing/cli-or-go-program.md) | [`examples/go-mockapi/cmd/generate`](../examples/go-mockapi/cmd/generate/main.go) |
| Give an API a command line for scripts and AI agents | [Command lines from a schema](commands/README.md), [Getting started](commands/getting-started.md) | [`examples/commands/start/`](../examples/commands/start/README.md), [`examples/commands/acme/`](../examples/commands/acme/README.md) |
| Choose how to extend a generated command line in Go | [Which extension point?](choosing/commands-extension-point.md), [The runner in Go](commands/runner.md) | [`examples/commands/custom/`](../examples/commands/custom/README.md) |
| Debug a fetch that fails | [Recipe](recipes.md#debug-a-failing-introspection-fetch), [Fetch a schema](cli/fetch-schema.md#how-a-fetch-fails) | [`fetch-and-filter.sh`](../examples/cli/fetch-and-filter.sh) |

## Getting started

- [Getting started — Go](getting-started-go.md): install, fetch, generate and a first tour of the Go SDK.
- [Getting started — TypeScript](getting-started-typescript.md): the same for the TypeScript SDK and the `gqlkit-ts` runtime.
- [Recipes](recipes.md): end-to-end workflows (third-party APIs, trimming vendor schemas, both languages, keeping in sync, multi-file schemas, batching, debugging a fetch).

## Go guides

| Page | Covers |
| --- | --- |
| [Client](go/client.md) | `NewClient`, `WithAuthToken`, `WithHeader(s)`, `WithHTTPClient`, context deadlines |
| [Selecting fields](go/selecting-fields.md) | `Select`, nested objects, self-referencing fields, interfaces, unions |
| [Arguments and inputs](go/arguments-and-inputs.md) | argument setters, input structs, pointers or `Opt[T]` for optional fields, enums |
| [Types, scalars and enums](go/types-and-scalars.md) | generated structs, built-in and custom scalar mappings, what "unselected" means in Go |
| [Errors](go/errors.md) | `GraphQLErrors`, `HTTPError`, transport errors, partial data from a batch |
| [Batching](go/batching.md) | `batch.RunQueries`, `batch.RunMutations`, compile-time gating, alias namespacing |
| [Low-level builder](go/low-level-builder.md) | `BuildQuery`, `GetVariables`, hand-built selections, `ExecuteRaw`, `Client.Execute`, `RawQuery` |

## TypeScript guides

| Page | Covers |
| --- | --- |
| [Client](typescript/client.md) | `authToken`, `headers`, custom `fetch`, token rotation, timeouts, cancellation, tests without a server |
| [Selecting fields](typescript/selecting-fields.md) | `.select()`, narrowed result types, nested objects, nullable results, self-references, interfaces |
| [Arguments and inputs](typescript/arguments-and-inputs.md) | setters, input interfaces, partial updates, filters |
| [Types, scalars and enums](typescript/types-scalars-enums.md) | generated interfaces, scalar bindings, enums, `null` vs `undefined` |
| [Errors](typescript/errors.md) | `GraphQLErrors`, `GraphQLHTTPError`, partial data, network failures |
| [Batching](typescript/batching.md) | `batch()`, `opName`, batched mutations, what is rejected before sending |
| [Unions](typescript/unions.md) | `on<Type>` selectors and narrowing on `__typename` |
| [Low-level API](typescript/low-level.md) | `executeRaw`, `client.execute<T>`, `FieldSelection`, `BaseBuilder` |

## CLI guides

| Page | Covers |
| --- | --- |
| [Generate a Go SDK](cli/generate-go.md) | `gqlkit generate`, which import-path flag to pass (`-m`, `-p`, `go.mod`) |
| [Generate a TypeScript SDK](cli/generate-ts.md) | `gqlkit generate-ts`, module resolution |
| [config.jsonc](cli/config.md) | every config key for Go and TypeScript, built-in mappings |
| [Fetch a schema](cli/fetch-schema.md) | `gqlkit-sdl fetch`, headers, JSON output, failure modes |
| [Filter a schema](cli/filter-schema.md) | exact and regex filters, `--remove-unused`, how flags combine |
| [Run the generators from Go code](cli/programmatic.md) | `clientgen.New`, `clientgents.New`, the `gqlkit-sdl/schema` Go API |
| [CLI reference](cli-reference.md) | every command and flag with captured output and exit codes |

## Command lines from a schema

The `commandgen` library, called from a project's own `gen/main.go`, reads a schema and writes Go code that builds a command list; filters, hooks and templates shape it. The `gqlkit-commands` Go module mounts it under the app's own root command, with output formats, paging, fixed exit codes and `describe --json` for agents; sign-in and tokens stay the app's. Overview: [commands/README.md](commands/README.md).

![How a command line is built from a schema: gen/main.go and commandgen write the command list at build time; the app mounts it with gqlkit-commands and sends each request through its own Send at run time](assets/commands-architecture.svg)

### Commands learning path

Twelve steps from a first generated command to a production command line. Each step names what you learn, the guide that teaches it and a program you can run; every example is its own Go module whose test runs the commands its guide shows, against an in-process fake API or mockapi.

| # | What you learn | Guide | Runnable example |
| --- | --- | --- | --- |
| 1 | Generate a command list from a schema and run your first commands against the mock API | [Getting started, Steps 1 to 5](commands/getting-started.md#step-2--write-genmaingo) | [`examples/commands/start/`](../examples/commands/start/README.md) |
| 2 | Change data safely (`--yes`, `--dry-run`) and pick the output (`-o`, `--jq`, `--select`) | [Getting started, Steps 7 and 8](commands/getting-started.md#step-7--change-data) | [`examples/commands/start/main_test.go`](../examples/commands/start/main_test.go) |
| 3 | Shape the commands with hooks: flag names, filters, renames, positional ids, confirmations, hidden commands, templates | [Shape the generated commands](commands/hooks.md#step-1--write-the-config), [Generator reference](commands/generator.md#hooks-and-the-model) | [`examples/commands/shaping/`](../examples/commands/shaping/README.md) |
| 4 | Give the app its own sign-in, server flag and `Send` | [Getting started, Step 6](commands/getting-started.md#step-6--send-a-token), [The runner, Step 1](commands/runner.md#step-1--mount-the-list-under-your-root-command), [Send or HTTPSender](choosing/commands-sender.md) | `sender` in [`examples/commands/acme/main.go`](../examples/commands/acme/main.go) |
| 5 | Fill shared arguments from values (flag, default, fallback query, the app's settings) and turn slugs into ids with lookups | [Values and lookups, Steps 1 to 4](commands/values.md#step-1--fill-arguments-from-values), [Flags, values or lookups](choosing/commands-values.md) | [`examples/commands/custom/gen/main.go`](../examples/commands/custom/gen/main.go) |
| 6 | Page lists of every style, with `--all`, `--limit` and the safety stops | [Paging, Steps 1 to 7](commands/paging.md#step-1--generate-and-read-the-summary), [Which paging style](choosing/commands-paging-style.md) | [`examples/commands/paging/`](../examples/commands/paging/README.md) |
| 7 | Choose formats and columns: tables, key-value exports, `lines`, templates, a Go renderer | [Output and secrets, Steps 1 to 6](commands/output.md#step-1--know-the-built-in-formats-and-their-defaults), [Which output format](choosing/commands-output.md) | [`examples/commands/output/`](../examples/commands/output/README.md) |
| 8 | Keep secrets safe: secret arguments, masked answer fields, logs that skip sensitive answers | [Output and secrets, Steps 7 and 9](commands/output.md#step-7--mark-secret-answer-fields), [Agents: secrets](commands/agents.md#secrets), [How to handle secrets](choosing/commands-secrets.md) | [`examples/commands/output/gen/main.go`](../examples/commands/output/gen/main.go), `echo` in [`examples/commands/acme/`](../examples/commands/acme/README.md) |
| 9 | Write Go where the list cannot: add, replace and wrap commands, request hooks, `Ctx.Call` | [The runner in Go, Steps 2 to 9](commands/runner.md#step-2--declare-the-command-in-a-generator-hook), [Which extension point?](choosing/commands-extension-point.md) | [`examples/commands/custom/handlers.go`](../examples/commands/custom/handlers.go), [`hooks.go`](../examples/commands/custom/hooks.go) |
| 10 | Map the API's errors to fixed exit codes and the app's own codes | [Generator reference: errors](commands/generator.md#errors), [Example walkthrough: errors](commands/example-walkthrough.md#errors-and-exit-codes), [Errors from Go](commands/runner.md#errors-and-exit-codes-from-go) | `errorCodes` in [`examples/commands/acme/gen/main.go`](../examples/commands/acme/gen/main.go) |
| 11 | Run it under an AI agent: stable JSON, the error line, `describe --json`, `llms.txt` and the mask mode | [Agents and scripts](commands/agents.md#the-short-version), [Output and secrets, Step 8](commands/output.md#step-8--mask-every-secret-in-an-agents-mode) | [`examples/commands/acme/guide_test.go`](../examples/commands/acme/guide_test.go), `newApp` in [`examples/commands/output/main.go`](../examples/commands/output/main.go) |
| 12 | Release with confidence: the freshness test, the start-up check, in-process tests, then the regression suite, fuzzing and the combination matrix | [The runner, Step 11](commands/runner.md#step-11--test-the-app-in-process), [Freshness test](commands/runner.md#the-start-up-check-and-the-freshness-test), [Releasing gqlkit-commands](releasing.md#gqlkit-commands-go-module), [Regressions](../gqlkit-commands/REGRESSIONS.md) | [`examples/commands/acme/gen/main_test.go`](../examples/commands/acme/gen/main_test.go), [`matrix_test.go`](../gqlkit-commands/matrix_test.go) (`task commands:test`, `task commands:matrix`) |

### Commands: start from your goal

| I want to... | Read | Run |
| --- | --- | --- |
| See a finished command line before building one | [Example walkthrough](commands/example-walkthrough.md) | [`examples/commands/acme/`](../examples/commands/acme/README.md) |
| Build a command line for my API in ten minutes | [Getting started](commands/getting-started.md) | [`examples/commands/start/`](../examples/commands/start/README.md) |
| Rename commands, take ids by position, ask before deleting | [Shape the generated commands](commands/hooks.md) | [`examples/commands/shaping/`](../examples/commands/shaping/README.md) |
| Read the server address from my own `--host` flag, add retries or a timeout | [Send or HTTPSender](choosing/commands-sender.md) | `sender` in [`examples/commands/acme/main.go`](../examples/commands/acme/main.go) |
| Stop typing the workspace id on every command | [Flags, values or lookups](choosing/commands-values.md), [Values, Step 1](commands/values.md#step-1--fill-arguments-from-values) | [`examples/commands/custom/`](../examples/commands/custom/README.md) |
| Let people type a project slug where the API wants an id | [Values, Step 4](commands/values.md#step-4--turn-a-slug-into-an-id) | `lookups` in [`examples/commands/custom/gen/main.go`](../examples/commands/custom/gen/main.go) |
| Fetch every item of a paged list | [Which paging style](choosing/commands-paging-style.md), [Paging](commands/paging.md) | [`examples/commands/paging/`](../examples/commands/paging/README.md) |
| Write `.env` files or `export` lines from an API | [Output and secrets, Step 6](commands/output.md#step-6--give-one-command-formats-of-its-own) | `export` in [`examples/commands/output/gen/main.go`](../examples/commands/output/gen/main.go) |
| Keep passwords and tokens out of argv, output, logs and agent transcripts | [How to handle secrets](choosing/commands-secrets.md) | [`examples/commands/output/`](../examples/commands/output/README.md) |
| Add a command the API does not have, or change one in Go | [Which extension point?](choosing/commands-extension-point.md), [The runner in Go](commands/runner.md) | [`examples/commands/custom/`](../examples/commands/custom/README.md) |
| Let an AI agent drive the tool safely | [Agents and scripts](commands/agents.md), [Which output format and masking mode](choosing/commands-output.md) | [`examples/commands/acme/`](../examples/commands/acme/README.md) |
| Look up every feature with its guide and example | [Feature reference: command lines](reference/features.md#command-lines-commandgen-gqlkit-commands) | — |

### Commands: all guides

| Page | Covers |
| --- | --- |
| [Getting started](commands/getting-started.md) | a copyable `gen/main.go`, `go run ./gen`, a short `main.go`, a token, commands, output formats, `--dry-run` |
| [Shape the generated commands](commands/hooks.md) | step by step: flag names, input-object flags, filters, renames and aliases, positional arguments, confirmations, hidden and removed commands, `NoFlags`, templates, `RequireHelp` |
| [Generator reference](commands/generator.md) | `Config`, filters, hooks, templates, every field a hook can change, the generated code, precedence |
| [Translation flags](commands/flags.md) | the runner's flags and where each appears, API arguments that keep their names, `Options.Flags` (rename, shorten, turn off, `Everywhere`), sharing the settings with `Config.Flags` |
| [Output and secrets](commands/output.md) | built-in formats and their defaults, tables and columns from Go, `keyvalue`, `lines`, `template`, a Go renderer, `--select`, secret fields, `--show-secrets` and mask mode |
| [Values and lookups](commands/values.md) | values with a flag, default, fallback query or `Options.Value` and `commands.Query`; list lookups; precedence |
| [Paging](commands/paging.md) | nothing paged unless a hook says so, the summary and hints, every style, APIs with their own names, arguments named like runner flags, safety stops |
| [Agents and scripts](commands/agents.md) | no prompts, stable JSON, the error line, exit codes, `describe`, `--dry-run`, `llms.txt`, secrets |
| [The runner in Go](commands/runner.md) | `Mount` and its options, `Send`, `Handle` (add, replace, passthrough), `Wrap`, `Hook` (before, after, `NeedsSecrets`), `Ctx`, testing in-process, the start-up check and the freshness test |
| [Example walkthrough](commands/example-walkthrough.md) | the `acme` app in `examples/commands/acme/` with real output |

Decision pages for command lines (sending, paging, values, output, secrets, extension points) are under [Choosing guides](#choosing-guides); every feature with its guide and example is in the [feature reference](reference/features.md#command-lines-commandgen-gqlkit-commands).

## Choosing guides

Decision pages: which option fits which situation, with a guide and an example per option.

| Page | Decision |
| --- | --- |
| [gqlkit or a query-first generator](choosing/vs-query-first.md) | whether gqlkit fits your project |
| [Go or TypeScript](choosing/go-vs-typescript.md) | what each SDK promises, and what differs |
| [Where the schema comes from](choosing/schema-source.md) | introspection, an SDL file, a glob, or `schema.json` |
| [CLI or Go program](choosing/cli-or-go-program.md) | how to run the generate step |
| [Choosing a scalar binding](choosing/scalar-bindings.md) | built-in, `any`, a simple type or a library type, per scalar |
| [Client setup by app](choosing/client-setup.md) | which client options for a service, web server, SPA, SSR, CLI or tests |
| [Which method to call](choosing/execute-methods.md) | typed `Execute`, raw result, batch or a hand-written document |
| [Single vs batch](choosing/single-vs-batch.md) | when to merge operations into one request |
| [When to regenerate](choosing/when-to-regenerate.md) | what needs a regeneration, and how to do it cleanly |
| [Which extension point?](choosing/commands-extension-point.md) | for a generated command line: add, replace, wrap, a hook, `Options.Value` or a Go format; a generator hook, a template or `Ctx.Call` |
| [Send or HTTPSender](choosing/commands-sender.md) | how a generated command line reaches the API: the default sender, your own client, or a `Send` of your own |
| [Which paging style](choosing/commands-paging-style.md) | whether to page a command, and relay, cursor, offset or page numbers |
| [Flags, values or lookups](choosing/commands-values.md) | where an argument's value comes from: a flag, a default, a shared value, the app, or a lookup |
| [Which output format and masking mode](choosing/commands-output.md) | formats and masking for people, scripts and AI agents |
| [How to handle secrets](choosing/commands-secrets.md) | tokens, secret arguments, secret fields, logs and the agent's mask mode |
| [Time or date argument](choosing/commands-time-arguments.md) | which kind a time scalar gets, and what `7d`, `+7d`, a day or a full time sends |

## Reference

- [Feature reference](reference/features.md): every user-facing feature with its guide and example.
- [CLI reference](cli-reference.md): every command and flag.
- [gqlkit README](../gqlkit/README.md), [gqlkit-sdl README](../gqlkit-sdl/README.md), [gqlkit-ts README](../gqlkit-ts/README.md): per-artifact overviews and API summaries.
- [pkg/builder README](../gqlkit/pkg/builder/README.md) and [pkg/batch README](../gqlkit/pkg/batch/README.md): the builder and batch runtime as they are generated into every Go SDK.
- [Design notes for code assistants](ai-friendly.md) and [llms.txt](../llms.txt).
- Changelogs: [gqlkit](../gqlkit/CHANGELOG.md), [gqlkit-sdl](../gqlkit-sdl/CHANGELOG.md), [gqlkit-ts](../gqlkit-ts/CHANGELOG.md), [gqlkit-commands](../gqlkit-commands/CHANGELOG.md).

## Runnable examples

All of these run against the local test server ([mockapi](../mockapi/README.md), `task mockapi:run`) unless noted. `task examples:test` runs every live suite and fails when mockapi is down.

| Example | What it shows | Run |
| --- | --- | --- |
| [`examples/cli/`](../examples/cli/README.md) | the CLIs end to end: fetch, filter, generate Go and TS, build and call | `task examples:cli:test` |
| [`examples/go-mockapi/cmd/samples`](../examples/go-mockapi/cmd/samples/main.go) | a tour: roots, arguments, nested selection, connections, scalars, mutations, batch | `task examples:go-mockapi:run` |
| [`examples/go-mockapi/cmd/selecting-fields`](../examples/go-mockapi/cmd/selecting-fields/README.md) | self-references, interfaces, unions | `go run ./cmd/selecting-fields` |
| [`examples/go-mockapi/cmd/enums-and-inputs`](../examples/go-mockapi/cmd/enums-and-inputs/README.md) | enums, input structs, optional pointers and `Opt[T]` | `go run ./cmd/enums-and-inputs` |
| [`examples/go-mockapi/cmd/errors`](../examples/go-mockapi/cmd/errors/README.md) | every error shape and partial data | `go run ./cmd/errors` |
| [`examples/go-mockapi/cmd/batch-mutations`](../examples/go-mockapi/cmd/batch-mutations/README.md) | `batch.RunMutations` and the merged document | `go run ./cmd/batch-mutations` |
| [`examples/go-mockapi/cmd/client-options`](../examples/go-mockapi/cmd/client-options/README.md) | auth, headers, `http.Client`, deadlines | `go run ./cmd/client-options` |
| [`examples/go-mockapi/cmd/low-level`](../examples/go-mockapi/cmd/low-level/README.md) | `BuildQuery`, hand-built selections, `Client.Execute`, `RawQuery` | `go run ./cmd/low-level` |
| [`examples/go-mockapi/cmd/generate`](../examples/go-mockapi/cmd/generate/main.go) | `clientgen.New` with scalar bindings (no server needed) | `task examples:go-mockapi:generate` |
| [`examples/ts/cmd/samples`](../examples/ts/README.md) | `main.ts` tour plus one file per guide (`selecting`, `enums`, `scalars`, `errors`, `batch-options`, `client-options`, `unions`, `low-level`) | `task examples:ts:samples` |
| [`examples/ts/cmd/samples/type-test.ts`](../examples/ts/cmd/samples/type-test.ts) | compile-time narrowing (type-check only, no server) | `task examples:ts:test` |
| [`examples/ts/cmd/generate`](../examples/ts/cmd/generate/main.go) | `clientgents.New` with string and npm-import bindings (no server needed) | `task examples:ts:generate` |
| [`examples/commands/acme/`](../examples/commands/acme/README.md) | a command line generated from the mockapi schema: custom command, hook, secret argument, confirmations, error mapping (the e2e test serves mockapi in-process) | `task examples:commands:acme:test` |
| [`examples/commands/start/`](../examples/commands/start/README.md) | the two files [Getting started](commands/getting-started.md) builds, `gen/main.go` and `main.go`; the test runs every command the guide shows (mockapi in-process) | `task examples:commands:start:test` |
| [`examples/commands/shaping/`](../examples/commands/shaping/README.md) | a shop command line shaped by generator hooks: flag names, filters, aliases, positional arguments, conditional confirmations, hidden commands, a template (an in-memory store, no server needed) | `task examples:commands:shaping:test` |
| [`examples/commands/output/`](../examples/commands/output/README.md) | `acme-env`: the built-in formats, `lines`, `template` and a Go renderer, a column computed in Go, `.env` export, secret fields and mask mode (fake API in-process) | `task examples:commands:output:test` |
| [`examples/commands/custom/`](../examples/commands/custom/README.md) | the `widgets` command line: values, list lookups, commands added, replaced and wrapped in Go, before and after hooks, mount options (an in-memory fake API, no server needed) | `task examples:commands:custom:test` |
| [`examples/commands/paging/`](../examples/commands/paging/README.md) | a shop with one query per paging shape: relay, cursor, offset, page number, its own names, safety stops (fake shop in-process) | `task examples:commands:paging:test` |
| [`gqlkit-ts-demo/`](../gqlkit-ts-demo/README.md) | the published npm package against a public endpoint (needs internet, not mockapi) | see its README |
| [`examples/go-chat/`](../examples/go-chat/README.md) | generation against a large production schema; its samples need a private server | read-only |

The Go commands run from `examples/go-mockapi/`; each folder also has a `main_test.go` (`go test ./cmd/<name>`) that checks the output the guide quotes.

## Contributing

- [CONTRIBUTING.md](../CONTRIBUTING.md): setup, repo layout, checks to run before a pull request.
- [TypeScript codegen internals](typescript-codegen.md): how the TypeScript generator is built.
- [Releasing](releasing.md): tag conventions and release steps for each artifact.
- Per-module guides: [gqlkit](../gqlkit/CONTRIBUTING.md), [gqlkit-sdl](../gqlkit-sdl/CONTRIBUTING.md), [gqlkit-ts](../gqlkit-ts/CONTRIBUTING.md).
