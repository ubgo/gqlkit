# Which output, for people, scripts and agents?

Without a flag a command prints a table or indented JSON on a terminal, and one line of JSON in a pipe. That is right for most commands. This page helps with the rest; the steps are in [Output and secrets](../commands/output.md).

| Who reads it | Give them | With |
|---|---|---|
| A person | A table with the four or five columns that matter | `Output.Columns` |
| A person, one cell that needs code (a link, a joined list) | A column made in Go | `ColumnFromFunc` |
| A script | JSON, and nothing else to learn: `--jq`, `--select` | nothing to set |
| `xargs`, a shell loop | One value per line | a template, `{{range .}}{{.id}}\n{{end}}` |
| `docker compose`, a `.env` file, `eval` | Key-value lines | `FormatKeyValue` with a style |
| A document | Markdown, CSV and the like | a format made in Go (`FormatGo`) |
| An AI agent | JSON, with every secret masked | `Options.MaskSecrets` |

## Default or extra format?

Leave JSON as the default in a pipe: every caller expects it. Change `Output.Default` only where the command exists for another format, as `variable export` does for `.env` lines, and give it a flag people expect there (`FormatFlag: "format"`).

## Template or Go?

A template is one line in a hook, checked against the fields the command asks for. As soon as it needs a condition on two fields, or escaping, write it in Go: the rows have types there, and you can test it.

A null in a template prints as empty text, with a note on stderr; `{{if .value}}` skips it.

## `m.Select` or columns?

Columns choose what a table shows; `m.Select` chooses what is asked of the server, for every format. Leave a big or secret field out with `m.Select`, and people can still ask for it with `--select`.

## Related

- [How to handle secrets](commands-secrets.md)
- [`examples/commands/output/`](../../examples/commands/output/README.md): each of these formats.
