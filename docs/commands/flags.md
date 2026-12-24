# The library's flags

Beside the flags of its own arguments, a command has flags of the library: for output, paging, questions and dry runs. A command has only those that do something there; `describe` and `--help` list them.

## The flags

| Flag | On | What it does |
|---|---|---|
| `-o, --output FORMAT` | every command that prints an answer | [The format](output.md). |
| `--json` | the same | Compact JSON, short for `-o json` on one line. |
| `--jq EXPR` | the same | A jq expression over the answer, before the format. |
| `--select FIELDS` | commands whose answer has fields | Ask for these fields instead: `--select 'id owner { name }'`. |
| `--no-headers` | commands with a table | No header row. |
| `--show-secrets` | commands that can print a secret field | Print it unmasked. |
| `--all`, `--limit N` | [paged](paging.md) commands | Every item, or the first N. |
| `-y, --yes` | commands that ask | Answer yes. |
| `--dry-run` | generated commands; your own with `DryRun` | Print the request, send nothing. |

A flag that takes one value is refused when it is given twice. `--select` and `--jq` change the fields, so they go with `json`, `yaml` and `table` only: a template or a key-value format reads fields of its own, and naming one beside them is exit 2 before anything is sent. With `--dry-run`, `--jq` is only checked: the request is printed as it is.

A `--jq` that calls a function with an argument no value makes right is exit 2 before anything is sent: `splits(1)`, `ltrimstr(1)`, a pattern that is no regular expression (`test("(")`). One inside `try` or before `?` may fail and is left alone.

Before a change is sent, `--jq` is tried on made-up answers of the command: one that can fit none (`.name | keys`, where the name is a text) is exit 2, since the answer would be lost after the change ran. What depends on the values, such as a name that is no number, is not known before. With `--select`, whose answer is another, this is not checked.

## Rename, shorten or turn them off

The settings are part of the generation, in `Config.Flags`, by the flag's default name:

<!-- ds:block id=custom-config-flags1 -->
**config** · [`examples/commands/custom/gen/main.go:36-52`](../../examples/commands/custom/gen/main.go#L36-L52)

```go
func config(root string) commandgen.Config {
	return commandgen.Config{
		Schema:  []string{filepath.Join(root, "schema.graphqls")},
		Output:  filepath.Join(root, "cmdlist"),
		Package: "cmdlist",
		Naming:  commandgen.Naming{Command: commandgen.GroupVerb()},
		Flags: map[string]commandspec.FlagSetting{
			commandspec.FlagDryRun: {Short: "n"}, // -n as well as --dry-run
			commandspec.FlagJSON:   {Off: true},  // -o json is enough
			// A script passes -y to every command: it answers where one asks
			// and does nothing elsewhere.
			commandspec.FlagYes: {Short: "y", Everywhere: true},
		},
	}
}

// options are the filter and the hooks, in the order they run.
```
<!-- /ds:block hash=f9a339 -->

- `Name` and `Short` rename a flag on every command, `Off` takes it away. `--yes` cannot be off while a command asks.
- `Everywhere`, for `--yes` only, puts it on every command, your own cobra commands and `describe` too. It does nothing where nothing asks, so a script can always pass it.

Help, `describe` and `llms.txt` name the flags as you did. `NoFlags` on a command leaves a flag out there alone.

## When the API has an argument of that name

The argument keeps its name, and the library's flag becomes `--cli-<name>` on that command, with its short form where that is free. `widget export` of the [custom example](../../examples/commands/custom/README.md) takes an argument `output`:

```console
$ widgets widget export w1 --output csv --cli-output json
"id,name,color\nw1,Sprocket,red\n"
```

The summary of `go run ./gen` lists every such case. A page size argument called `limit` is the exception: a paged command has one `--limit`, the library's.

## Flags of your root command

A flag on your cobra root (`--host`, `--profile`) works on every command. `Mount` refuses a generated flag with the same name or letter, since one would hide the other: rename the command's in a hook. A root flag your functions read belongs in [`m.RootFlags`](fills.md#step-4--declare-the-root-flags-it-reads).
