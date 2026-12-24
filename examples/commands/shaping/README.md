# examples/commands/shaping

`shop`, a small shop's command line in which every command is shaped by a hook. It is the program behind [Shape the commands with hooks](../../../docs/commands/hooks.md) and the [generator reference](../../../docs/commands/generator.md).

| Path | What it is |
|---|---|
| `schema/shop.graphqls` | The shop's API. |
| `shape/` | The config, filters and hooks (`shape.go`, `hooks.go`), and the mistakes the guide makes on purpose (`mistakes.go`). |
| `gen/main.go` | The generator program. `-bare` prints the summary without any hook, `-mistake NAME` makes a mistake; both write nothing. |
| `cmdlist/` | Generated; never edit it. `widget_gen.go` is a good first file to read. |
| `store/` | The API in memory, as a `commands.Sender`. No server is needed. |
| `main.go` | The app, and the function that says when `widget delete` asks. |

```sh
go run ./gen
go run . widget ls -o table
go run . widget delete w2 --force --dry-run
go test ./...
```
