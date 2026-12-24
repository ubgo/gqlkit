# examples/commands/start

The program [getting started](../../../docs/commands/getting-started.md) builds, step by step: `acme`, a command line for the mock GraphQL API in [`../../../mockapi`](../../../mockapi), in two small files. The guide's code blocks are copies of these files kept in step by docsync (`ds check`), and the test runs every command the guide shows and compares the output with the page.

| File | What it is |
|---|---|
| `schema.graphqls` | A copy of `../../../mockapi/graph/schema.graphqls`; a test fails when the two differ. |
| `gen/main.go` | The generator program: a filter and one hook (names, ids as words, offset paging for `todo list`, a question before `todo delete`). |
| `gen/main_test.go` | Fails when `cmdlist/` is stale; the one to copy into your own app. |
| `cmdlist/` | Generated, one file per group of commands; never edit it. |
| `main.go` | The app: a cobra root, `commands.HTTPSender` with the token from `ACME_TOKEN`, `cmdlist.MustMount`. |
| `main_test.go` | Runs every transcript of the guide in page order against mockapi served in-process (on a fixed clock, with the terminal or pipe each command shows), and builds the binary as the guide does. The page is read with the shared [`examples/commands/tryit`](../tryit/README.md) module. |

```sh
task examples:commands:start:generate   # go run ./gen, after editing gen/main.go or the schema
task examples:commands:start:test       # go test ./...; no live server needed
task mockapi:run                       # in another terminal, then:
go run . todo list
```
