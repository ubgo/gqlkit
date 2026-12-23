# examples/commands/output

`acme-env`, a small command line generated with gqlkit commandgen and run by gqlkit-commands, for a project's variables (some of them secret) and API tokens. It is the program behind the guide [Output and secrets](../../../docs/commands/output.md): every snippet there is a function of this folder, and every "Try it" transcript there is run by this folder's test.

What it shows:

- the built-in formats `json`, `yaml` and `table`, `--json`, `--jq` and the terminal and pipe defaults;
- the list-wide JSON settings (`Output.Pretty`, `Unwrap`, `YAML`), applied by the test only (`jsonLook` in `gen/main.go`);
- table columns from field names and from a Go function (package `columns`), `Output.Table.MaxColumns`, times as ages, `--no-headers`;
- `Model.Select` and `--select`;
- formats for every command: `lines` (`-o keys`), `template` (`-o report`) and a Go renderer (`-o markdown`, registered with `app.Format`);
- one command's own formats: `variable export` with key-value lines in the dotenv, shell, plain, json and yaml styles, its own default and its own `--format`/`-f` flag;
- secret answer fields (`Secrets.Fields`, a per-row `Secrets.When`), `--show-secrets`, commands that print secrets on purpose (`SecretsShow`);
- a mask mode for agents (`Options.MaskSecrets`, `ACME_ENV_AGENT=1`) and a custom command that follows it (`Ctx.MaskSecrets`, `Ctx.Mask`);
- `Command.Sensitive`, read by the app's own debug log (`ACME_ENV_LOG=1`).

## Layout

| Path | What it is |
|---|---|
| `fakeapi/` | The in-memory GraphQL API: `schema.graphqls` and a handler that validates each document and answers exactly the fields it selects. |
| `fakeapi/serve/` | Serves the fake API on `http://localhost:8094`, acme-env's default host. |
| `gen/main.go` | The generator program: config and hooks. `go run ./gen` writes `cmdlist/`. |
| `cmdlist/` | The generated command list and `llms.txt`. Do not edit. |
| `columns/` | The Go function behind the `ENVIRONMENTS` column. |
| `names/` | Command and format names shared by `gen/main.go` and `main.go`. |
| `main.go` | The app: mount, sender with its debug log, mask mode, the Markdown format and the `variable value` command. |

## Run it

```sh
go run ./fakeapi/serve &
go build -o acme-env .
./acme-env variable list --project widgets -o table
./acme-env variable export --project widgets --environment production
ACME_ENV_AGENT=1 ./acme-env variable export --project widgets --environment production
```

`--host` or `ACME_ENV_HOST` points it at another server.

## Regenerate and test

```sh
go run ./gen                 # after changing gen/main.go or fakeapi/schema.graphqls
GOWORK=off go test ./...     # builds acme-env, serves the fake API in-process, runs every transcript of the guide
```

The tests (the page is read with the shared [`examples/commands/tryit`](../tryit/README.md) module): `TestGuideTranscripts` runs each command of `docs/commands/output.md` and compares the page's output with the real one; `gen`'s `TestJSONLook` does the same for the transcripts made with the `jsonLook` hook; `TestGeneratedCodeIsFresh` fails when `cmdlist/` is stale; `TestCheck` runs the start-up check (`App.Check`).
