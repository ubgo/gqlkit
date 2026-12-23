# Contributing to GQLKit

Thanks for your interest in improving **gqlkit**. By participating you agree to abide by our [Code of Conduct](CODE_OF_CONDUCT.md).

## Architecture

```
┌─────────────────────────────────────────────────────────────┐
│                        gqlkit (core)                         │
│                                                              │
│  GraphQL SDL ──→ schemagql ──→ typegql ──→ clientgen (Go)    │
│                                       └──→ clientgents (TS)  │
│                                                              │
│  Runtime: builder + graphqlclient (Go), gqlkit-ts (TS)       │
└─────────────────────────────────────────────────────────────┘

┌──────────────┐   introspection   ┌──────────────┐
│  gqlkit-sdl  │ ────────────────→ │ .graphql SDL  │
│  (CLI tool)  │   fetch + convert │   (schema)    │
└──────────────┘                   └──────┬───────┘
                                          │
                              ┌───────────┴───────────┐
                              ▼                       ▼
                    Go SDK (examples/go-*)   TS SDK (examples/ts)
```

## Modules

| Module | Description |
|--------|-------------|
| [gqlkit](./gqlkit) | Core SDK generator — parses schema, generates Go and TypeScript client code |
| [gqlkit-ts](./gqlkit-ts) | TypeScript runtime library (npm) — `GraphQLClient`, `BaseBuilder`, `FieldSelection` |
| [gqlkit-sdl](./gqlkit-sdl) | CLI tool — fetches GraphQL schema via introspection, outputs SDL |
| [mockapi](./mockapi) | Test GraphQL API (gqlgen) — todo/user CRUD with filtering and pagination |
| [examples/go-chat](./examples/go-chat) | Example: Go SDK from a production chatbot schema (~50 queries, ~57 mutations) |
| [examples/go-mockapi](./examples/go-mockapi) | Example: Go SDK from the test API |
| [examples/ts](./examples/ts) | Example: TypeScript SDK from the test API |
| [examples/cli](./examples/cli) | Example: the two CLIs end to end as shell scripts |
| [docs](./docs) | User guides; start at [docs/README.md](./docs/README.md) |

## Requirements

* Go 1.25+
* Node.js 18+ (for TypeScript SDK)
* [Task](https://taskfile.dev) (optional, for task runner)

## Development — TypeScript SDK

Generates a fully typed TypeScript SDK from a GraphQL schema. Results are narrowed to **only the selected fields**, so reading an unselected field is a compile-time error. (The Go SDK does not narrow: its results are full structs with zero values for unselected fields.)

Full technical docs: [docs/typescript-codegen.md](./docs/typescript-codegen.md)

### 1. Start the GraphQL server

```bash
cd mockapi
go run server.go
# → running on http://localhost:8081/query
```

### 2. Build the TypeScript runtime library

```bash
cd gqlkit-ts
npm install
npm run build
```

### 3. Install TypeScript dependencies

```bash
cd examples/ts
npm install
```

### 4. Build the Go generator

```bash
cd examples/ts
go build ./cmd/generate/
```

### 5. Generate the TypeScript SDK

```bash
cd examples/ts
go run cmd/generate/main.go
```

Output goes to `examples/ts/sdk/` (~30 `.ts` files).

### 6. Type-check the generated SDK

```bash
cd examples/ts
npx tsc --noEmit
# no output = no errors
```

### 7. Run sample queries against the live server

```bash
cd examples/ts
npm run samples
```

### Quick re-test (after changing generator code)

```bash
cd examples/ts
task examples:ts:test
# or manually:
go build ./cmd/generate/ && rm -rf sdk && go run cmd/generate/main.go && npx tsc --noEmit
```

### Tasks

```bash
task examples:ts:setup           # Steps 2-6 in one command (first-time)
task examples:ts:test            # Build + vet + clean generate + typecheck
task examples:ts:generate        # Generate SDK
task examples:ts:generate:clean  # rm -rf sdk + generate
task examples:ts:typecheck       # tsc --noEmit
task examples:ts:run             # Run samples
task gqlkit-ts:setup            # Install + build runtime library
```

## Development — Go SDK

### Generate the Go SDK

```bash
cd examples/go-chat
go run ./cmd/generate
```

### End-to-end with test API

```bash
# 1) Start API (in one terminal)
task mockapi:run

# 2) Fetch schema from test API
task examples:go-mockapi:fetch-schema

# 3) Generate SDK
task examples:go-mockapi:generate

# 4) Run sample queries
task examples:go-mockapi:run
```

### Regenerating mockapi

`mockapi` is a gqlgen server. After changing its schema, regenerate its Go code with:

```bash
task mockapi:generate
```

The task pins `GOTOOLCHAIN=go1.25.5` (and `GOWORK=off`) because gqlgen v0.17.87 cannot load packages under newer toolchains: under Go 1.27 it fails with `package ... without types`. Do not run `go run github.com/99designs/gqlgen generate` by hand with your default toolchain.

## Testing

Each Go module is tested in isolation (the repo uses a `go.work`, so tests run with `GOWORK=off`):

```bash
cd gqlkit     && GOWORK=off go test ./...
cd gqlkit-sdl && GOWORK=off go test ./...
cd gqlkit-ts  && npm test
```

The examples are checked against the running test server by one task. Start `task mockapi:run` in another terminal first; the task fails straight away with a clear message when mockapi is down:

```bash
task examples:test   # Go guide programs, TypeScript samples and examples/cli, against mockapi
task docs:check      # links, anchors and formatting of every markdown file
```

CI runs on manual dispatch only, so the local gate is `task check`: it runs `task lint` (gofmt + golangci-lint on every Go module), `task commands:lint` (stricter rules for the command-line packages: long or branching functions, repeated blocks, error comparisons), the Go tests exactly as CI runs them (`GOWORK=off`, `-race`; gqlkit-commands runs whole without `-race` and then with `-race -short`, which leaves out the tests marked `matrix(t)`: thousands of runs one after the other, where the race detector finds nothing and takes five times as long), the gqlkit-ts type check and tests, `task docs:check` and `task examples:test`. Run it with mockapi up before opening a pull request.

The command-line runner keeps the app of every blind test round as a replayable scenario (`gqlkit-commands/scenario_*_test.go`, fixtures and transcripts in `gqlkit-commands/testdata/scenarios/`): its schema, generator settings and Go code, a fake GraphQL server that logs every request, and every command line of the round's findings and of its "checked and right" list, compared with a golden transcript and checked for sentinel secrets by `TestScenarios` in the normal test run. Each future blind round adds its app there; `go test -run TestScenarios -update` rewrites the transcripts (review the diff: a transcript records the fixed behaviour, never a bug). A line that stands for a finding also carries what the report expects (`.exits(2).sends()` and the like in the scenario), checked on every run and with `-update` too, so a transcript can never freeze a wrong result.

The generator has a two-layer test suite in `gqlkit/pkg/clientgen` and `gqlkit/pkg/clientgents`: targeted unit tests on the type-mapping functions **plus** end-to-end guards that generate an SDK and then `go build` / `tsc` it. New generator behavior should ship with both where it makes sense. **After any template or generator change, regenerate the examples and confirm they build** (`task examples:ts:test`, and rebuild `examples/go-mockapi/sdk`) — this catches template regressions the unit tests can't.

## Ways to contribute

- **Report a bug** — open an issue using the bug template; include a minimal schema, the exact command, your OS + `gqlkit --version`, and what you expected.
- **Request a feature** — open an issue using the feature template; describe the problem first, then your proposed solution.
- **Send a pull request** — for anything non-trivial, open an issue first so we can agree on the approach.

## Branches & commits

- Branch off `main`. Use a short descriptive branch name (`fix/...`, `feat/...`, `docs/...`).
- **Commit subjects are sentence case, ≤70 characters, with no prefix.** This repo does **not** use Conventional Commits (`feat:` / `fix:` / `chore:`) — mixing styles pollutes the changelog. Explain the *why* in the body and group by subsystem when a change spans more than one.
- Keep commits focused; one logical change per commit where practical.

## Pull request checklist

- [ ] The change is scoped and described (link the issue it closes).
- [ ] `task check` passes with mockapi running (it covers the test, lint, docs and examples items below).
- [ ] `go test ./...` (each Go module) and `npm test` (gqlkit-ts) pass; `gofmt` and `go vet` are clean.
- [ ] New behavior has tests where it makes sense.
- [ ] Generator/template changes were verified by regenerating the examples.
- [ ] `task examples:test` passes with mockapi running (`task mockapi:run`).
- [ ] Docs changes pass `task docs:check`, and every feature you add or change is linked from [docs/reference/features.md](./docs/reference/features.md) to a guide and a runnable example.
- [ ] The affected artifact's `CHANGELOG.md` is updated under `[Unreleased]` for user-facing changes.
- [ ] No unrelated files or formatting churn.

## Changelog & releases

The three shippable artifacts (`gqlkit`, `gqlkit-sdl`, `gqlkit-ts`) version independently and each keep their own `CHANGELOG.md` — there is intentionally no combined top-level changelog. Put user-facing changes under `[Unreleased]` in the affected artifact's changelog, following [Keep a Changelog](https://keepachangelog.com/). Releases are tag-triggered (`gqlkit@vX.Y.Z` / `gqlkit-sdl@vX.Y.Z` build via GoReleaser, and a matching `gqlkit/vX.Y.Z` / `gqlkit-sdl/vX.Y.Z` tag on the same commit is the Go module version tag; `gqlkit-ts` publishes to npm); the changelog edit must land before the tag. Maintainers handle tags.

## Questions

Open a [discussion or issue](https://github.com/ubgo/gqlkit/issues). We're happy to help you land your first contribution.
