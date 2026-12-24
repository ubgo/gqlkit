# examples/commands/output

`acme-env`, a command line for a project's variables (some of them secret) and API tokens. It is the program behind [Output and secrets](../../../docs/commands/output.md).

| Path | What it is |
|---|---|
| `gen/main.go` | The generator program. Its hooks set the secret fields, the columns, a template and a Go format of `variable list`, the key-value formats of `variable export`, and the fields `token list` asks for. |
| `cmdlist/` | Generated; never edit it. |
| `main.go` | The app: the column and the format made in Go, the mode for agents (`ACME_ENV_AGENT=1`), and a log of answers that leaves out the sensitive ones (`ACME_ENV_LOG=1`). |
| `fakeapi/` | The API in memory: it checks each document against its schema and answers the fields it asks for. `fakeapi/serve/` serves it on `http://localhost:8094`. |
| `e2e_test.go` | Builds the app and runs every command of the guide. |

```sh
go run ./gen                 # after editing gen/main.go or the schema
go test ./...
go run ./fakeapi/serve       # in one terminal, then in another:
go build -o acme-env . && ./acme-env variable list --project widgets -o table
```

`--host` or `ACME_ENV_HOST` points it at another server.
