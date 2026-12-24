# examples/commands/acme

`acme`, a whole command line for the mock GraphQL API in [`../../../mockapi`](../../../mockapi), built with [gqlkit-commands](../../../gqlkit-commands). The [walkthrough](../../../docs/commands/example-walkthrough.md) explains it part by part.

| File | What it is |
|---|---|
| `gen/main.go` | The generator program: a filter, and hooks for names, words, paging, questions, a secret argument, single flags, a command written in Go and exit codes. |
| `cmdlist/` | Generated from `gen/main.go` and the mock API's schema; never edit it. |
| `main.go` | The app: `--host` and `version`, a Sender with the token from `ACME_TOKEN` and a trace on stderr with `ACME_TRACE=1`, and the command `todo stats`. |
| `gen/main_test.go` | Fails when `cmdlist/` is stale. |
| `e2e_test.go`, `regression_test.go`, `testdata/` | The built program against mockapi, served in the test: every command in every output, the help pages, every exit code. `go test -run Golden -update` accepts new help pages. |
| `guide_test.go` | Runs every command shown in the walkthrough, in [Agents and scripts](../../../docs/commands/agents.md) and in [How a command reads its input](../../../docs/commands/input.md), and compares the output. |

```sh
task examples:commands:acme:generate   # go run ./gen, after editing gen/main.go or the schema
task examples:commands:acme:test       # no live server needed
task mockapi:run                       # in another terminal, then:
task examples:commands:acme:run -- todo list -o table
```
