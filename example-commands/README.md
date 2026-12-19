# example-commands

`acme`, a command line for the mock GraphQL API in [`../mockapi`](../mockapi), built with [gqlkit-commands](../gqlkit-commands). It is the worked example for [docs/commands](../docs/commands/README.md) and the module's end-to-end test.

| File | What it is |
|---|---|
| `commands.config.jsonc` | The config: names, positional arguments, a secret argument, confirmations, one custom command, one hook, error mapping. |
| `commands.gen.json`, `llms.txt` | Generated from the config and `../mockapi/graph/schema.graphqls`; never edit by hand. |
| `main.go` | Embeds the list, registers the custom command `todo stats` and the hook `client-tag`, runs the app. |
| `e2e_test.go` | Builds the binary and runs it against mockapi served in-process with a temporary `HOME`; checks the list is fresh and every registration is declared. |

```sh
task example-commands:generate   # after editing commands.config.jsonc
task example-commands:test       # end to end; no live server needed
task mockapi:run                 # in another terminal, then:
task example-commands:run -- todo list -o table
task example-commands:run -- todo stats --by-user
```
