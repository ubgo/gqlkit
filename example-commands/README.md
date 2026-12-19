# example-commands

`acme`, a command line for the mock GraphQL API in [`../mockapi`](../mockapi), built with [gqlkit-commands](../gqlkit-commands). It is the worked example for [docs/commands](../docs/commands/README.md) and the module's end-to-end test.

| File | What it is |
|---|---|
| `commands.config.jsonc` | The config: names, positional arguments, a secret argument, confirmations, offset paging for `todo list` (nothing is paged, confirmed or secret unless it says so), one custom command, one hook, error mapping. No server or sign-in: those are the app's. |
| `commands.gen.json`, `llms.txt` | Generated from the config and `../mockapi/graph/schema.graphqls`; never edit by hand. |
| `main.go` | The app: its own cobra root with a persistent `--host` flag (also `ACME_HOST`, default `http://localhost:8081`), the token only from `ACME_TOKEN`, its own `Send` built on `commands.HTTPSender` (adds `Authorization` and `X-Acme-Client`), a `version` command; mounts the list with `commands.MustMount`, registers the custom command `todo stats` and the hook `trace` (prints each request on stderr when `ACME_TRACE=1`). |
| `e2e_test.go` | Builds the binary and runs it against mockapi served in-process; checks the list is fresh and every registration is declared. |
| `regression_test.go`, `testdata/` | Help goldens (`testdata/help`), the describe golden, every command as JSON, table and `--dry-run`, and the exit-code table. |

```sh
task example-commands:generate   # after editing commands.config.jsonc
task example-commands:test       # end to end; no live server needed
task commands:test               # from the repo root: the whole commands regression suite
task mockapi:run                 # in another terminal, then:
task example-commands:run -- todo list -o table
task example-commands:run -- todo stats --by-user
```
