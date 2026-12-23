# examples/commands/custom

`widgets`, a command line for a small synthetic API ([`schema.graphqls`](schema.graphqls): workspaces, projects, widgets) built with [gqlkit-commands](../../../gqlkit-commands). It shows values, list lookups and every Go extension point of the runner, and is the worked example for [Values and lookups](../../../docs/commands/values.md), [The runner in Go](../../../docs/commands/runner.md) and [Which extension point?](../../../docs/choosing/commands-extension-point.md).

| File | What it is |
|---|---|
| `schema.graphqls` | The API: every operation takes a `workspaceId`; `widgets` also takes a `projectId`; `paintWidget` records who painted. |
| `gen/main.go` | The generator program (`go run ./gen`): values with a flag and a fallback query (`workspaceId`), a flag and a default (`project`) or only the app (`me`); a list lookup from the project slug to its id; `widget show` replaced and `widget delete` wrapped in Go; before and after hooks; four commands added in Go. |
| `gen/main_test.go` | Fails when `cmdlist/` is stale, and checks the compiled `cmdlist.List()` equals the model the hooks built. |
| `cmdlist/` | Generated from `gen/main.go` and `schema.graphqls`; never edit by hand. |
| `names/names.go` | The names both sides use (values, the lookup, hooks, commands), so a typo does not compile. |
| `main.go` | The app: `Options.Value` (the workspace from `WIDGETS_WORKSPACE`, the user from the API with `commands.Query`), `Options.Flags`, `Options.ClashPrefix`, and the registrations. |
| `handlers.go` | The commands written in Go: `whereami`, `widget show` (replace), `widget exists`, `widget rotate-key`, `exec` (passthrough), and the `widget delete` wrapper. |
| `hooks.go` | `audit` (before, every command), `checkkey` (before, sees the real key with `NeedsSecrets`), `spelling` (after, rewrites the answer). |
| `fakeapi/`, `cmd/fakeapi/` | The in-memory API the tests serve on a random port, and a program that serves it on `127.0.0.1:8099` for trying the app by hand. No account, no network beyond localhost. |
| `main_test.go`, `tryit/` | Runs the app in-process (`Options.Stdin`, `Stdout`, `Stderr`, `Terminal`, `Now`) against the fake: every command the guides quote, compared with `tryit/<name>.txt`; requests sent once per run; a dry run sends nothing; prompts on a terminal; the clash errors at `Mount`. |

```sh
go run ./gen                   # after editing gen/main.go or the schema
go test ./...                  # end to end against the fake; go test -update rewrites tryit/
go run ./cmd/fakeapi           # in one terminal, then in another:
go build -o widgets . && ./widgets whereami
./widgets widget list --project docs
echo the-new-key-1234567 | ./widgets widget rotate-key w1 --key-stdin --yes
```

The same through the repository's tasks: `task examples:commands:custom:generate`, `task examples:commands:custom:test`.
