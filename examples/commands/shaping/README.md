# examples/commands/shaping

The program behind [Shape the generated commands](../../../docs/commands/hooks.md): a small shop API (`schema/shop.graphqls`) turned into a command line, `shop`, with every generated command shaped by a generator hook. It shows flag naming and input-object flags, argument and field filters, renames, aliases, group aliases and the list verb, positional and variadic arguments, conditional confirmations (`Confirm.When` and `Confirm.If`), hidden and removed commands, `NoFlags`, a hook's own document, an extra file written by a template, and `RequireHelp`.

Requests are answered by an in-memory store (package `store`) that answers only the fields a document selects, as a server would, so nothing needs a server or an account.

| Path | What it is |
|---|---|
| `schema/shop.graphqls` | The shop API. |
| `shape/` | The generator config, filters, hooks and template (`shape.go`, `hooks.go`), the `Confirm.If` function the generated code calls, and the mistakes the guide shows (`mistakes.go`). |
| `gen/main.go` | The generator program: `go run ./gen`. |
| `cmdlist/` | Generated: `commands_gen.go`, `llms.txt` and `COMMANDS.md` (the extra file). |
| `store/` | The in-memory shop API, a `commands.Sender`. |
| `main.go` | The `shop` app: mounts `cmdlist` under its root. |

## Run it

From this folder:

```
go run ./gen                          # write cmdlist/ and print the summary
go run ./gen -bare                    # the summary of the config alone; writes nothing
go run ./gen -mistake name-clash      # one mistake and its error: drop-required, name-clash, flag-clash, no-help, bad-noflag
go run . widget ls -o table
go run . widget delete w2 --force --dry-run
```

## Test it

```
go test ./...
```

`gen/main_test.go` fails when `cmdlist/` is stale and checks the summaries, the mistakes' errors and the generated lines the docs quote; `e2e_test.go` runs the app in-process for every output quoted in the guide. From the repository root the same runs with `task examples:commands:shaping:test`.
