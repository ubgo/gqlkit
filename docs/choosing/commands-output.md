# Which output format and masking mode, for people and for agents

A generated command already picks a sensible output with no flag: a table or indented JSON on a terminal, compact JSON in a pipe. This page helps you decide what to change: the default format, extra formats such as `.env` lines or a Go renderer, and how secret fields are masked for a person at a terminal, a script and an AI agent.

## Before you start

You have a generated list as in [Getting started](../commands/getting-started.md); formats and secret fields are set in generator hooks, the agent's mask mode in `commands.Options`. The step-by-step guide is [Output and secrets](../commands/output.md), with the `acme-env` program in [`examples/commands/output/`](../../examples/commands/output/README.md).

## Who reads the output

| Reader | What they get with no flag | What to give them | Guide | Example |
| --- | --- | --- | --- | --- |
| A person at a terminal | A table for a list (at most 8 default columns, times as ages), indented JSON for anything else | Columns that matter (`CommandOutput.Columns`), a computed column (`commandspec.ColumnFromFunc`), `-o yaml` for nested data | [Step 3](../commands/output.md#step-3--choose-table-columns) | `variableTable` in [`gen/main.go`](../../examples/commands/output/gen/main.go) |
| A shell script | Compact JSON of the unwrapped answer; NDJSON with `--all` | `--jq` (no `jq` binary needed), a `lines` format for `xargs`, `--no-headers` for `cut` and `awk` | [Step 5](../commands/output.md#step-5--add-formats-every-command-can-use) | the `keys` format in [`gen/main.go`](../../examples/commands/output/gen/main.go) |
| Another tool (`.env` files, `docker compose`, `eval`) | JSON | A `keyvalue` format with a style (`KVDotenv`, `KVShell`, `KVPlain`, `KVJSON`, `KVYAML`), often as the command's default | [Step 6](../commands/output.md#step-6--give-one-command-formats-of-its-own) | `export` in [`gen/main.go`](../../examples/commands/output/gen/main.go) |
| A report or a document (Markdown, a summary line) | JSON | A `template` format (Go `text/template`) or a `go` format (`app.Format`) | [Step 5](../commands/output.md#step-5--add-formats-every-command-can-use) | `markdown` in [`main.go`](../../examples/commands/output/main.go) |
| An AI agent | Compact JSON in a pipe; a table if its harness runs commands in a pseudo-terminal | `--json` in its instructions, `describe --json` for the formats each command has, and the app's mask mode | [Agents and scripts](../commands/agents.md#output-is-stable-json), [Step 8](../commands/output.md#step-8--mask-every-secret-in-an-agents-mode) | `newApp` in [`main.go`](../../examples/commands/output/main.go) |

## Decision table: which format kind

| You need | Kind | Masked by default? | Where it is set |
| --- | --- | --- | --- |
| Data any program reads | built-in `json` (`--json` for compact) | yes | always there |
| Nested data a person reads | built-in `yaml` | yes | on unless `Output.YAML` is off |
| Rows and columns | built-in `table`, or `FormatTable` with its own `Columns` and `From` | yes | default columns, or `CommandOutput.Columns` |
| One value per line (a value with a line break is refused) | `FormatLines` (`Path`) | yes | `List.Output.Formats` |
| Text shaped by a template | `FormatTemplate` (`Text`) | yes | `List.Output.Formats` |
| `KEY=value` lines | `FormatKeyValue` (`Key`, `Value`, `From`, `Style`) | yes | usually one command's `CommandOutput.Define` |
| Anything Go can write | `FormatGo` (`Columns`: the fields it reads) plus `app.Format(name, renderer)` | yes | `List.Output.Formats` and `newApp` |

Formats for every command go in `List.Output.Formats`; formats for one command (and its own `--format` flag) in its `CommandOutput`. The rules are in [Generator reference: output formats](../commands/generator.md#output-formats).

## Decision table: masking

| Situation | Setting | What prints | Guide |
| --- | --- | --- | --- |
| An answer field holds a secret (a password, a token) | `m.Secrets.Fields = []string{"Type.field"}` | the mask (`••••••`) in every format; the real value with `--show-secrets` | [Step 7](../commands/output.md#step-7--mark-secret-answer-fields) |
| Only some rows are secret (a variable flagged `secret: true`) | `m.Secrets.When = map[string]string{"Type.field": "boolField"}` | masked where the Boolean is true or missing | [Step 7](../commands/output.md#step-7--mark-secret-answer-fields) |
| A command exists to hand the values over (an export, a token create) | `Command.Secrets = commandspec.SecretsShow` | real values in every format but the table, which still masks | [Step 7](../commands/output.md#step-7--mark-secret-answer-fields) |
| An agent runs the command line and keeps a transcript | `Options.MaskSecrets` returning true (from an env var or a flag of the app's) | the mask in every format, over `--show-secrets` and `SecretsShow` | [Step 8](../commands/output.md#step-8--mask-every-secret-in-an-agents-mode) |
| A custom command prints an answer with `c.Print`, or writes a value itself | `c.Print` masks on its own; for a value the handler writes, `c.MaskSecrets()` and `c.Mask()` | `c.Print` of a `*Result` masks its command's secret fields; of any other value (a raw `c.Query` answer) every field named like a secret field, aliases followed; real values with `--show-secrets` or `Secrets: SecretsShow` on the command; a handler's own writes are what it writes | [Step 8](../commands/output.md#step-8--mask-every-secret-in-an-agents-mode) |

## If X, then Y

- **If scripts must never parse a table,** change nothing: in a pipe every command prints JSON, but one whose own `Output.Default` names another format (that default holds in a pipe too). Change `List.Output.Default.Pipe` only for a command line whose scripts all want another format.
- **If one command has one obvious output** (an export), give it `CommandOutput.Default`, its own formats in `Define`, and a short `FormatFlag` such as `-f`.
- **If a table shows the wrong columns,** set the fields with `Model.Select` (the default columns follow the selection), or set `CommandOutput.Columns` for titles, paths or computed cells.
- **If a value must leave the tool for another program,** prefer a command that runs that program with the values in its environment (`Passthrough`) over printing them, above all in the agent's mode.
- **If the app has an agent mode,** switch `MaskSecrets` on from something the agent's setup sets (an env var), not from a flag the agent could leave out.

## Pitfalls

- **`lines`, `template`, `keyvalue` and `go` formats get masked secrets too** (`••••••`), as JSON does; real values take `--show-secrets` or `Secrets: SecretsShow`, and the agent's mode masks over both.
- **A pseudo-terminal is a terminal.** An agent harness that uses a pty gets tables, indented JSON and prompts; tell the agent to pass `--json`, which also turns every prompt into an exit.
- **`--jq` prints JSON unless a format is named.** On a terminal a list's default table gives way to JSON, as in a pipe; `-o table --jq '...'` prints a plain result as its text, unquoted, and objects through the command's columns where they have the fields, else as a table of their own.
- **Rows with no plain field print JSON.** When every field of the rows is an object or a list, the terminal's default table gives way to JSON and `-o table` is exit 2; give such a command `Output.Columns` (jq paths into the objects) or `Output.From` in a hook.
- **A `.env` value reads back exactly in `docker compose`:** in single quotes where they hold it, else in double quotes with escapes (a value with a single quote, a carriage return, or a backslash at the end such as `C:\data\`). A dotenv reader that knows no escapes in double quotes reads those with doubled backslashes; use the `json` style for it. A value with a zero byte is exit 12 in the `dotenv` and `shell` styles: no environment variable holds one.
- **YAML reads back as the answer** with a parser of YAML 1.1 (PyYAML) or 1.2: a text that one of them takes for a number, a date or a word such as `yes` is quoted, `1e21` prints as `1.0e+21`, and several values (`--jq '.[]'`, two `c.Print` calls) are separate documents (`---` between them), so read them with a loader of all documents (`yaml.safe_load_all`).
- **Masking happens before `--jq`,** so a filter cannot read a masked value back; `--dry-run` ignores `--jq`.
- **An unknown `-o`, or a `--jq` that does not parse or fails for every answer of the types, is exit 2 before sending,** so nothing runs; a misspelt format name in a hook fails generation.
- **Only `json`, `yaml` and `table` are built in.** A Go format with no renderer registered fails `App.Check` and ends every run with exit 1 (`internal`).

## Related

- [Output and secrets](../commands/output.md): every row above, step by step, with real transcripts.
- [Agents and scripts](../commands/agents.md): stable JSON, the error line and exit codes.
- [How to handle secrets](commands-secrets.md): secret arguments, logs and tokens as well as answer fields.
- [Generator reference: output formats](../commands/generator.md#output-formats) and [secrets](../commands/generator.md#secrets).
