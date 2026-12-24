# examples/commands/custom

`widgets`, a command line for a small made-up API, built with [gqlkit-commands](../../../gqlkit-commands). It shows where an app's own Go goes in, and is the program behind [Values the app gives](../../../docs/commands/fills.md) and [The app's Go](../../../docs/commands/runner.md).

| File | What it is |
|---|---|
| `schema.graphqls` | The API: every operation takes a `workspaceId`, `widgets` also a `projectId`. |
| `gen/main.go` | The generator program: fills, documents of the app's own, a secret argument and answer field, a question with a word from the app, a wrapper, a column made in Go, five commands written in Go, and the library's flags renamed. |
| `cmdlist/` | Generated; never edit it. |
| `main.go` | The app: its root flags, the struct `Code`, and a Sender that logs and makes an error of a refused change. |
| `fills.go` | The workspace from a flag, the environment or the API; the project from its name. |
| `handlers.go` | The wrapper of `widget delete` and the commands `whereami`, `widget exists`, `widget rotate-key`, `widget env` (shows a secret) and `exec` (reveals one to a program). |
| `fakeapi/`, `cmd/fakeapi/` | The API in memory, and a program that serves it on `127.0.0.1:8099`. |
| `main_test.go` | Runs the app in the test's process: every command the guides show, dry runs, prompts on a terminal, the agent's mode, what `Mount` refuses. |

```sh
go run ./gen                   # after editing gen/main.go or the schema
go test ./...
go run ./cmd/fakeapi           # in one terminal, then in another:
go build -o widgets . && ./widgets whereami
./widgets widget list --project docs
echo a-new-key | ./widgets widget rotate-key w1 --key-stdin --yes
```
