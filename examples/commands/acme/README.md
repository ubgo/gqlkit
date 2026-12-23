# examples/commands/acme

`acme`, a command line for the mock GraphQL API in [`../../../mockapi`](../../../mockapi), built with [gqlkit-commands](../../../gqlkit-commands). It is the worked example for [docs/commands](../../../docs/commands/README.md) and the module's end-to-end test.

| File | What it is |
|---|---|
| `gen/main.go` | The generator program (`go run ./gen`): `commandgen.Generate` with a `Filter` (no `node`), hooks for names, positional arguments, a secret argument, confirmations, offset paging for `todo list` (nothing is paged, confirmed or secret unless a hook says so), one custom command, one runner hook and error mapping, flags shaped by the `inputs` hook (a file argument, an inverted switch, a default the app sends, a short and a hidden flag, comma lists), HTTP 404 mapped to acme's own exit 70 with a message (`errorCodes`), and one template override (the generated package's comment). Two more hooks (`noAgents`, `adminSwitch`) are used only by the tests. No server or sign-in: those are the app's. |
| `gen/main_test.go` | Fails when `cmdlist/` is stale, and checks the compiled `cmdlist.List()` equals the model the hooks built. |
| `gen/variants_test.go` | Builds the list with `noAgents` or `adminSwitch` added and runs the walkthrough's blocks for them. |
| `cmdlist/commands_gen.go`, `cmdlist/llms.txt` | Generated from `gen/main.go` and `../../../mockapi/graph/schema.graphqls`; never edit by hand. |
| `main.go` | The app: its own cobra root with a persistent `--host` flag (also `ACME_HOST`, default `http://localhost:8081`), the token only from `ACME_TOKEN`, its own `Send` built on `commands.HTTPSender` (adds `Authorization` and `X-Acme-Client`), a `version` command; mounts the list with `commands.MustMount`, registers the custom command `todo stats` and the hook `trace` (prints each request on stderr when `ACME_TRACE=1`). |
| `e2e_test.go` | Builds the binary and runs it against mockapi served in-process; checks every registration is declared. |
| `regression_test.go`, `testdata/` | Help goldens (`testdata/help`), the describe golden, every command as JSON, table and `--dry-run`, and the exit-code table. `go test -run Golden -update` accepts new goldens. |
| `guide_test.go` | Runs every command shown in [Agents and scripts](../../../docs/commands/agents.md) and the [walkthrough](../../../docs/commands/example-walkthrough.md) and compares the output with the page; a gateway answering 404 and a Ctrl-C (SIGINT to the built binary) cover the two blocks mockapi cannot produce. The pages are read with the shared [`examples/commands/tryit`](../tryit/README.md) module. |

```sh
task examples:commands:acme:generate   # go run ./gen, after editing gen/main.go or the schema
task examples:commands:acme:test       # end to end; no live server needed
task commands:test               # from the repo root: the whole commands regression suite
task mockapi:run                 # in another terminal, then:
task examples:commands:acme:run -- todo list -o table
task examples:commands:acme:run -- todo stats --by-user
```
