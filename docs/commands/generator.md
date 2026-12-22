# Generator reference

`commandgen.Generate` (package `github.com/ubgo/gqlkit/gqlkit/pkg/commandgen`) reads a GraphQL schema and writes Go code that builds the command list your app hands to `commands.Mount`. You call it from a small program of your own, `gen/main.go`, and run it with `go run ./gen`, the way ent projects run `entc.go`. There is no config file and no subcommand: the config is Go, and so is every change to the generated commands.

This page lists everything: the `Config`, the options (`Filter`, `FilterArgs`, `FilterFields`, `Hook`, `Templates`), the `Model` hooks change and every field of it, the generated code, the translation flags, the precedence rules and the exit codes.

## Contents

- [The call](#the-call)
- [Config](#config)
- [Filters](#filters)
- [Hooks and the Model](#hooks-and-the-model)
- [Command fields](#command-fields)
- [Argument fields](#argument-fields)
- [List-wide settings](#list-wide-settings)
- [Values and lookups](#values-and-lookups)
- [Output formats](#output-formats)
- [Secrets](#secrets)
- [Paging](#paging)
- [Errors](#errors)
- [Custom commands and runner hooks](#custom-commands-and-runner-hooks)
- [Templates](#templates)
- [The generated code](#the-generated-code)
- [The summary](#the-summary)
- [Checks after the hooks](#checks-after-the-hooks)
- [Require help text](#require-help-text)
- [Translation flags](#translation-flags)
- [Precedence](#precedence)
- [Exit codes](#exit-codes)

## The call

```go
sum, err := commandgen.Generate(commandgen.Config{
	Schema:  []string{"../api/schema/*.graphql"},
	Output:  "cmdlist",
	Package: "cmdlist",
},
	commandgen.Filter(func(op *commandgen.Operation) bool { return op.Name != "node" }),
	commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		return m.Positional(m.Field("todo"), "id")
	}),
)
if err != nil {
	log.Fatal(err)
}
fmt.Print(sum.Text())
```

`Generate(cfg, options...) (*Summary, error)` reads the schema, builds one command per Query and Mutation field, runs the options, checks the result and writes the files to `cfg.Output`. `Build(cfg, options...) (*Result, error)` does the same without writing: `Result.Model` is the model after the hooks, `Result.Files` the rendered files (name to content) and `Result.Summary` the summary. Tests use `Build` to check the committed code is fresh.

Nothing is switched on from names. A command is paged, asks for confirmation, has a secret argument or gets a value from the app only when a hook says so. What the generator recognises (a paging shape, a delete-like mutation, a password-like argument, a custom scalar) only shows as a hint in the summary.

## Config

`Config` holds only what every project needs. Anything else is a hook.

| Field | Type | Default | Meaning |
|---|---|---|---|
| `Schema` | `[]string` | required | SDL files, as globs (`schema/**/*.graphql`, doublestar). A glob that matches no file fails. Relative to the current folder: run `go run ./gen` from the folder your paths are written for. |
| `Output` | `string` | required | Folder the files are written to (created when missing). |
| `Package` | `string` | base name of `Output` | Go package name of the generated code. |
| `Scalars` | `map[string]string` | `{}` | Flag kind per custom scalar: `commandspec.ArgString`, `ArgInt`, `ArgFloat`, `ArgBool`, `ArgTime`, `ArgDuration` or `ArgJSON` (`{"DateTime": commandspec.ArgTime}`). |
| `Naming` | `commandgen.Naming` | kebab case | How names become command and flag names; see below. |
| `InputObjects` | `commandgen.InputObjects` | one flag per field, `--<arg>-json` for the whole | How input-object arguments become flags; see below. |

GraphQL's own `String` and `ID` are string flags, `Int` int, `Float` float, `Boolean` bool. Every custom scalar (`DateTime`, `JSON`, `Int64`, `Upload`...) is a string flag unless `Scalars` names its kind; the summary hints at each one an argument uses.

`Naming` has two functions; a nil one is the default:

| Field | Default | Meaning |
|---|---|---|
| `Command func(op *Operation) string` | the field in kebab case (`setVariable` is `set-variable`) | The command's name. Words separated by spaces make groups: `"var set"` is the command `set` in the group `var`. |
| `Flag func(name string) string` | kebab case (`userId` is `--user-id`) | The flag of an argument or input field, applied to each dash-separated part. |

`InputObjects` is here and not in a hook because the flags are made before the hooks run:

| Field | Default | Meaning |
|---|---|---|
| `Flatten *int` | 1 | How many levels of an input object get a flag per field. Deeper objects are given through the whole-object flag; `commandspec.Ptr(0)` leaves only that flag. |
| `Prefix bool` | false | Put the argument's name before every field's flag (`--input-title`). Without it a field has it only where its own flag would clash. |
| `WholeFlag string` | `<arg>-json` | Name of the flag that takes the whole object as JSON; `<arg>` is the argument's flag name. |

`commandgen.GroupVerb(verbs...)` is a ready `Naming.Command` that names commands "noun verb": a verb at the start or end of the field is the verb and the rest, made singular, the group (`createTodo` is `todo create`, `messageSend` is `message send`, `todosConnection` is `todo list`). A query with no verb is `noun list` when it reads as a list, else `noun get`; a mutation with no verb keeps its kebab-case name (`completeAllTodos` is `complete-all-todos`). With no verbs given it uses `commandspec.DefaultVerbs` (create, update, delete, set, add, remove, get, list, import, export, restore, reveal, roll, revoke, enable, disable, send, start, stop, cancel, move, copy).

A name Naming gives that is taken (by another command, a group, a built-in such as `describe`, `api`, `help`, `completion`) is renamed to the field in kebab case at the top level, then with its kind, then a number, with a note in the summary. A name a hook sets is never changed: a clash fails, naming both commands.

## Filters

Filters choose what becomes a command. Several filters of one kind must all keep an item.

| Option | Meaning |
|---|---|
| `Filter(func(op *Operation) bool)` | Keep the operations it returns true for; the others get no command. |
| `FilterArgs(func(op *Operation, arg *ast.ArgumentDefinition) bool)` | Keep the arguments it returns true for. A dropped argument has no flag and is not in the document, so the server's default applies. Dropping a required argument with no default fails generation, naming it. |
| `FilterFields(func(typ *ast.Definition, field *ast.FieldDefinition) bool)` | Keep the fields it returns true for in generated selections and default table columns (`typ` is the type that holds the field). A command can still ask for a dropped field with `--select`. |

`Operation` describes one root field:

| Field | Meaning |
|---|---|
| `Name` | The root field (`setVariable`). |
| `Kind` | `commandspec.KindQuery` or `KindMutation`. Subscriptions never become commands (a note says so). |
| `Field` | The schema's `*ast.FieldDefinition`: arguments, type, description, directives. |
| `ListLike` | The answer reads as a list: a list, a connection or a page shape the generator recognises. |
| `Paging` | The paging style the answer looks like (`relay`, `cursor`, `offset`), or `""`. A hint only. |

```go
// Only what an access key may call.
allowed := map[string]bool{"projects": true, "variables": true, "setVariable": true}
commandgen.Filter(func(op *commandgen.Operation) bool { return allowed[op.Name] })

// Never put audit fields in default selections or tables.
commandgen.FilterFields(func(t *ast.Definition, f *ast.FieldDefinition) bool { return f.Name != "auditLog" })
```

## Hooks and the Model

`Hook(func(m *commandgen.Model) error)` changes the command model before the code is written. Hooks run in order; an error stops generation (`hook: <your error>`).

`Model` embeds the command list (`*commandspec.List`), so every list-wide setting and every command is a field a hook reads and changes:

| Field | Meaning |
|---|---|
| `m.Commands` | Every command (`[]*commandspec.Command`), generated ones first in schema order; sorted by name after the hooks. Append to add one, or use `Add` and `Remove`. |
| `m.App`, `m.Values`, `m.Arguments`, `m.Flags`, `m.Output`, `m.Secrets`, `m.Paging`, `m.Errors`, `m.Hooks`, `m.Agents`, `m.Groups`, `m.ListVerb` | The [list-wide settings](#list-wide-settings). |
| `m.Package` | The Go package name. |
| `m.Schema` | The parsed schema (`*ast.Schema`). |

Helpers do the changes that need the schema or touch several fields at once:

| Method | Does |
|---|---|
| `m.Field(name)` | The command generated from a root field (`m.Field("setVariable")`), or nil. |
| `m.Edit(name, func(c) error)` | Changes that command, and fails naming the field when it has none (a renamed schema field), where changing a nil `m.Field` would panic. |
| `m.Rename(name, "todo page")` | Names that command. |
| `m.Command(name)` | The command with that name (`m.Command("var set")`), or nil. |
| `m.Operation(c)` | The `*Operation` a command was generated from (nil for one a hook added). |
| `m.Add(c)`, `m.Remove(c)` | Add a command (usually a custom one) or take one out. |
| `m.Page(c, commandspec.PagingSpec{...})` | Page a command; the document, item selection and default columns follow the new shape. A zero `PagingSpec` turns paging off. See [Paging](#paging). |
| `m.Select(c, "id key value")` | Set the item selection (the fields printed by default, and what `--select` replaces); for a paged or connection answer, the selection of one item, with the page's own fields kept around it. `""` goes back to the default. |
| `m.Fill(c, "workspaceId", "workspaceId")` | The argument is filled by the app: no flag, and its value comes from the named value (the app's `Options.Value`, then the value's default and fallback). The value is added to `m.Values` with no flag of its own when missing. |
| `m.FillAll("workspaceId", "workspaceId")` | `Fill` on every command that has the argument. |
| `m.Positional(c, "key", "files...")` | Take arguments by position, in order; they lose their flag. A name ending in `...` is a list and must be last. |
| `c.Arg("value")` | A command's argument by name (a flattened input field is `"input.title"`), or nil. |

```go
commandgen.Hook(func(m *commandgen.Model) error {
	set := m.Field("setVariable")
	set.Name = "var set"
	set.Arg("value").Secret = true
	if err := m.Positional(set, "key"); err != nil {
		return err
	}
	del := m.Field("deleteVariable")
	del.Name = "var delete"
	del.Confirm = &commandspec.Confirm{Message: "Delete {key}?"}
	return m.Positional(del, "key")
})
```

## Command fields

Every field of `commandspec.Command` is written into the generated code, so a hook can change any of them.

| Field | Set by the generator to | Meaning |
|---|---|---|
| `Name` | `Naming.Command` | Full command path (`"var set"`), one word for a top-level command. |
| `Aliases` | `[]` | Other names: `[]string{"ls"}`. A one-word alias of a grouped command stays in its group. |
| `Kind` | `query` or `mutation` | `custom` for a command written in Go. |
| `Field` | the root field | Which operation the command sends. |
| `Summary` | first sentence of the schema description, else built from the name and kind ("Create a todo", "List todos", "Run the ping query") | One line in help and the command list. A deprecated operation says so in it. |
| `Doc` | the schema description | Long help. |
| `Examples` | none | Shown in `--help`, `describe` and `llms.txt`. |
| `Hidden` | false | Callable, but left out of help and `llms.txt` (still in `describe --json`). |
| `Sensitive` | false | The answer holds secrets: the request reaches `Send` with `Request.Sensitive` set, so the app's sender does not log the answer. |
| `Returns` | the field's type | Shown by `describe`. |
| `List` | true for a list answer | The answer is a list (tables, NDJSON). |
| `Document` | `query($a: T) { field(a: $a) { selection } }` | The GraphQL document sent. A hook may write its own (aliases, fragments); it is validated against the schema. |
| `SelectPlaceholder` | the item selection | What `--select` replaces inside `Document`; set it with `m.Select`. |
| `Args` | one per argument, input objects flattened | See [argument fields](#argument-fields). |
| `Values` | values its arguments use | Values the command reads (their flags are added). `m.Fill` adds to it. |
| `Confirm` | nil | `&commandspec.Confirm{Message: "Delete todo {id}?"}` asks before running; `If: app.ReplaceAndApply` (a Go `func(vars map[string]any) bool` over the request's variables) asks only when it returns true (`When` is the same as a jq expression; `If` wins). Without a message the question is `Run <command>?`. |
| `Output` | default columns for a list of objects | `Default` (format), `FormatFlag` (an extra flag that sets `-o`), `FormatShort` (its one-letter alias), `Formats` (allowed names; others exit 2), `Define` (formats for this command only), `Columns`, `From` (jq to the list a table shows). |
| `Secrets` | `mask` | `mask` or `show` for this command's secret answer fields. |
| `SecretPaths`, `SelectSecrets` | computed after the hooks | Paths of the secret fields in the selection, and the secret fields `--select` could ask for, from `m.Secrets.Fields`. |
| `Paging` | nil | Set with `m.Page`; see [Paging](#paging). |
| `NoFlags` | none | Translation flags (by default name: `commandspec.FlagJQ`, `FlagDryRun`...) the runner does not add to this command, beside the ones that do not fit it. |
| `Custom` | nil | Makes it a command written in Go; see [custom commands](#custom-commands-and-runner-hooks). |

Table columns are `commandspec.Column{Title, Path, Func, Width}`; `commandspec.ColumnFromPath("updatedAt")` gives `{UPDATED, .updatedAt}` (the words in upper case, a trailing `At` dropped) and `commandspec.Columns("key", "updatedAt", "USER=.user.name")` does it for each, with `TITLE=.path` where the title is yours. A cell that needs computing is a Go function, not a jq string: `commandspec.ColumnFromFunc("ENVIRONMENTS", columns.Environments)`, where `columns.Environments` is a `func(row map[string]any) string` over the item as plain JSON values (objects `map[string]any`, numbers `float64`). The generator writes a reference to the function into the generated code and imports its package, so it must be an exported top-level function of a package the generated code can import (not `main`, not a closure or a method value); anything else fails `Generate`. A replaced `header` template must import `.Imports`. A confirmation on a terminal asks `[y/N]`; `--yes` (`-y`) skips it. **Without a terminal and without `--yes`, nothing is sent and the exit code is 10.**

## Argument fields

`commandspec.Arg`, one per GraphQL argument, per flattened field of an input-object argument, plus the whole object as JSON:

| Field | Set by the generator to | Meaning |
|---|---|---|
| `Name` | the argument (`key`), or `input.title` for a field | Name used by `c.Arg`, hooks and `--dry-run`. |
| `Var`, `Field` | the variable and the input field path | Where the value goes in the variables. |
| `Type`, `Kind`, `List` | from the schema and `Config.Scalars` | How the flag is parsed: `string`, `int`, `float`, `bool`, `enum`, `time`, `duration`, `json`, `object` (the whole input object). |
| `Required` | non-null with no default | Missing: exit 2. Help, `describe` and llms.txt say "required" only when nothing else covers it (`a.Needed()`): no default, no value or lookup. |
| `Default`, `SendDefault` | the schema default, not sent | A default a hook sets with `SendDefault: true` is sent when the flag is not given. A default on a `Required` argument is always sent (the server has none for it), so the argument is neither marked required nor refused: `apply: Boolean!` with `Default: true` and `Invert{Flag: "preview"}` runs without `--preview`. |
| `Choices` | enum values | Allowed values. |
| `Flag`, `Short` | `Naming.Flag` of the name | The flag and its one-letter alias. `""` means no flag. |
| `Positional`, `Variadic` | 0 | Set with `m.Positional`. |
| `Secret` | false | Read only from `--<flag>-stdin` or a no-echo prompt; `--<flag> VALUE` is refused. Only a single string argument that is not positional can be secret. |
| `File` | false | The flag takes a path (`-` for stdin; `@file` too) and sends the file's text. |
| `Bool` | nil | A bool flag mapped to two string values: `&commandspec.BoolMap{Flag: "replace", True: "replace", False: "merge"}` (set `Flag` to the same name). |
| `Invert` | nil | A bool flag that sends the opposite: `&commandspec.Invert{Flag: "preview"}` sends `apply: false` when given. |
| `Source` | nil | Filled by a value (`{Value: "workspaceId"}`, see `m.Fill`) or a lookup (`{Resolve: "environmentId"}`, a key of `m.Arguments`). |
| `HiddenFlag` | false | The flag exists but is left out of help (a lookup's override). |
| `Global` | set after the hooks | On a paged command, the page-size argument whose flag would be `--limit` takes the runner's `--limit`. |
| `Doc` | the schema description | Flag help. |

Input objects flatten into field flags without the argument's prefix (`--text`, `--user-id`); a field whose flag would clash keeps the prefix (`--filter-limit`), with a note. The whole object is `--<arg>-json` (JSON, `@file` or `-`); field flags override its fields. Two arguments whose flags would be one name (`user_id` and `userId` both give `--user-id`), including after a hook renamed one, never fail: the later one takes its own name (`--userId`), else a number, with a note. An argument named `help` is `--arg-help`. An API argument named like a translation flag keeps its flag ([below](#translation-flags)).

## List-wide settings

The rest of `commandspec.List`. Every default is filled in before the hooks run, so a hook sees (and the generated code holds) exactly what the binary will do.

| Field | Default | Meaning |
|---|---|---|
| `App.Name` | `""` (the root command's name at `Mount`) | Shown by `describe` and at the top of `llms.txt`; lower case, `[a-z][a-z0-9-]*`. `llms.txt` is written only when it is set. |
| `App.Summary` | `""` | One line for `describe` and `llms.txt`. |
| `Groups` | none | Group aliases: `map[string][]string{"var": {"vars"}}`. |
| `ListVerb` | `""` (`list`) | The verb a bare group (`acme todo`) runs. |
| `Flags.Lists.Comma` | `enums` | A list flag repeats (`--tag a --tag b`); `Comma` says which also split one value at commas: `enums`, `all` or `none`. |
| `Flags.Enums.CaseInsensitive` | true | `--role admin` is `ADMIN`. |
| `Flags.Time.Relative` | true | Time arguments also take ages (`24h`, `7d`) as "now minus". |
| `Flags.FileRef` | `@` | `--text @notes.txt` reads a file for a `File` argument. `""` turns the prefix off. |
| `Output.Default.TTY` | table for lists, json otherwise | Format on a terminal. |
| `Output.Default.Pipe` | `json` | Format when stdout is not a terminal; always compact, one line. |
| `Output.Pretty` | `tty` | Indent JSON on a terminal; `always` or `never`. |
| `Output.Unwrap` | true | Print the root field's value (`{"id":...}`); off, JSON and YAML keep the field's name around it (`{"todo":{"id":...}}`). |
| `Output.ListStream` | true | With `--all` in a pipe: NDJSON instead of one array. |
| `Output.Table.MaxColumns` | 8 | Most default columns; columns a hook sets are not cut. |
| `Output.Table.Time` | `relative` | Times in tables: `relative` (`3h ago`), `local` or `rfc3339`. JSON keeps the server's text. |
| `Output.Formats` | none | Named formats for every command; see [output formats](#output-formats). |
| `Output.YAML` | true | Mount `-o yaml`. |
| `Secrets.Fields`, `Secrets.Mask` | none, `••••••` | See [secrets](#secrets). |
| `Paging` | the style names below, page size 100, at most 10000 items | See [paging](#paging). |
| `Errors` | code path `.extensions.code`, HTTP statuses mapped | See [errors](#errors). |
| `Hooks.Before`, `Hooks.After` | none | Runner hooks switched on per command; see below. |
| `Agents.Describe` | true | Mount `describe [--json] [--llms] [COMMAND]`. |
| `Agents.LlmsTxt` | `llms.txt` | File name of the agent page written beside the code; `""` turns it off. |
| `Agents.RawAPI` | true | Mount `api graphql` for calls the list does not cover, sent through the same `Send`. |
| `Values`, `Arguments` | none | See [values and lookups](#values-and-lookups). |

`commandspec.Ptr(v)` gives a pointer for the optional fields (`m.Output.ListStream = commandspec.Ptr(false)`).

## Values and lookups

**Values** are named settings many commands share (a workspace id, a project slug). An argument filled by a value has no flag of its own; the value may have one.

`m.Values[name]` is a `*commandspec.Value`:

| Field | Default | Meaning |
|---|---|---|
| `Flag` | kebab case of the name; `m.Fill` creates values with `Ptr("")` (no flag) | Flag added to every command that uses the value. `Ptr("")` means none: the app gives it. |
| `Short` | none | One-letter alias. |
| `Default` | none | Fixed fallback. |
| `Fallback` | none | `&commandspec.Fallback{Query, Pick}`: a query run (through the app's `Send`) when nothing else gave a value; `Pick` is jq that must yield exactly one value. Values whose fallbacks share one query send it once per run. |
| `Doc` | `""` | Help text of the flag. |

A value is taken from, first hit wins: its flag, the app's `Options.Value` (its own config, env vars, a project file, a saved login), `Default`, `Fallback`. A required value that ends up missing fails with exit 2 and names every source it tried. The simplest design leaves values flag-less and lets the app's `Value` function answer them in Go, with whatever lookups the app needs:

```go
commandgen.Hook(func(m *commandgen.Model) error {
	return m.FillAll("workspaceId", "workspaceId") // Fill on every command that has the argument
})
```

When a value needs a lookup (the workspace of the signed-in key, an environment id from a project and environment slug), the app's `Value` makes it with `commands.Query(ctx, document, vars)`: the query goes through the app's `Send` with the runner's hooks and error mapping (a GraphQL error comes back as a `*commands.Error` with its mapped exit), one request per document and variables per run. In `--dry-run` `Query` sends nothing and returns `commands.ErrDryRun`, which `Value` returns as it is: the lookup is listed under `lookups`. A `*commands.Error` that `Value` returns (exit 5, "no environment dev in project shop") stops the command with its exit.

```go
Value: func(ctx context.Context, cmd *cobra.Command, name string) (string, bool, error) {
	if name != "workspaceId" {
		return "", false, nil
	}
	data, err := commands.Query(ctx, "query { currentAccessKey { workspaceId } }", nil)
	if err != nil {
		return "", false, err // ErrDryRun included
	}
	var a struct{ CurrentAccessKey struct{ WorkspaceID string } }
	if err := json.Unmarshal(data, &a); err != nil {
		return "", false, err
	}
	return a.CurrentAccessKey.WorkspaceID, true, nil
},
```

The list can also hold lookups itself, with no Go. A value's `Fallback` is one. A **list lookup** fills an argument from values by a query: put `&commandspec.ListBinding{Resolve: &commandspec.Resolve{Uses, Query, Pick, NotFound, Cache}}` in `m.Arguments[key]` and set the argument's `Source = &commandspec.ArgSource{Resolve: key}` (and `HiddenFlag = true` to keep its flag, hidden, so the id can be given directly). `Query` is validated against the schema; `Pick` is jq over the answer with the values as `$vars`; `NotFound` (exit 5) may use `{value}` placeholders; `Cache` is `run` (one lookup per process, the default) or `none`. In `--dry-run` a lookup is listed under `lookups` and not sent.

## Output formats

`m.Output.Formats[name]` (every command) and `c.Output.Define[name]` (one command) are `*commandspec.Format`. A name is looked up in the command's `Define` first, then in `Output.Formats`, then among the built-ins, so `Define` may reuse a built-in name (an export whose `json` is one object of key and value); `Output.Formats` may not (it would change `json` for every command).

| `Kind` | Fields | Writes |
|---|---|---|
| `json` | none | The answer. |
| `yaml` | none | The answer as YAML. |
| `table` | `Columns`, `From` | Aligned columns with a header row (`--no-headers` drops it). A single object is one row; a map of objects is one row per key with a `KEY` column first. |
| `keyvalue` | `From` (jq to a list), `Key`, `Value` (jq over each item), `Style` | One line per item. `Style`: `dotenv` (default; bare when safe, single quotes when there is no `'`, else double quotes with `\ " $ \r \n` escaped; readable by dotenv and compose `env_file`), `plain` (`KEY=value`; refuses a line break), `json` (one object), `yaml` or `shell` (`export KEY='value'`). A key the style could not hold as a name (a shell variable, a dotenv name) is refused with exit 2 and nothing is printed; `yaml` and `json` take any key. |
| `lines` | `Path` (jq over each item) | One value per line, for `xargs`. |
| `template` | `Text` (Go `text/template`) | Anything; the answer is `.`. |
| `go` | `Name` (default: the format's name) | A renderer registered with `app.Format(name, fn)`; see [custom commands](custom-commands.md#format-a-go-renderer). |

```go
m.Output.Formats = map[string]*commandspec.Format{
	"ids":     {Kind: commandspec.FormatLines, Path: ".id"},
	"summary": {Kind: commandspec.FormatTemplate, Text: "{{len .}} todos\n"},
}
todos := m.Field("todos")
todos.Output.FormatFlag, todos.Output.FormatShort = "format", "f"
```

```
$ acme todo list -o ids
1
2
$ acme todo list -f summary
2 todos
```

Data goes to stdout only; notes, warnings and errors go to stderr. `--jq` runs before the format; `--select` replaces the selection sent to the server.

## Secrets

| Setting | Meaning |
|---|---|
| `a.Secret = true` | The argument is read only from `--<flag>-stdin` or a no-echo prompt. `--<flag> VALUE` is refused with exit 2, and the value is not echoed. |
| `m.Secrets.Fields` | `Type.field` names whose values are secret in answers (`[]string{"RevealedValue.value"}`); a name the schema does not have fails generation. A field is secret through an interface too (`Item.value` when `Vault.value` is), and a root field can be named (`Mutation.rollToken`) when its whole answer is secret. Each command's `SecretPaths` is computed from its document after the hooks. |
| `m.Secrets.When` | Makes a secret field conditional: `map[string]string{"ExportedValue.value": "secret"}` masks `value` only in objects whose Boolean field `secret` is true or missing; a row whose `secret` is false prints as it is. Each command's `SecretWhen` is computed with its `SecretPaths`. The key must also be in `Fields`. |
| `m.Secrets.Mask` | What replaces a secret value in `json`, `yaml` and `table` (`••••••`). |
| `c.Secrets = commandspec.SecretsShow` | This command prints its secret fields (an export made to hand values to other programs). |

A secret answer field is masked in `json`, `yaml` and `table` unless `--show-secrets` is given, also when `--select` asks for it under an alias or at a depth the default selection does not reach; `keyvalue`, `lines`, `template` and `go` formats exist to hand values to other programs, so they always get real values. Nothing is secret unless a hook says so; the summary hints at string arguments named like `password`, `secret` or `token`.

An app can add a mask mode for AI agents with the runner's `Options.MaskSecrets` (a `func() bool` the app answers from its own flag or environment variable): while it returns true, every secret field is masked in every format, over `--show-secrets` and `SecretsShow`, and fields named like a secret field are masked in `api graphql` answers. Custom commands ask `ctx.MaskSecrets()` and print `ctx.Mask()`. See [agents.md](agents.md#secrets).

## Paging

Nothing is paged unless a hook pages it with `m.Page(c, commandspec.PagingSpec{...})`:

- **A style alone** (`{Style: "relay", Max: 250}`, `cursor`, `offset`) finds the parts by the names in `m.Paging.Relay`, `m.Paging.Cursor` and `m.Paging.Offset`, and fails, naming what is missing, when the answer lacks that whole shape. A name alone never matches: each style needs its arguments and its answer shape together.
- **Naming the parts** states them all: `{Style: "cursor", Limit: "maxResults", Cursor: "nextToken", Next: ".nextToken", Items: ".items"}`, `{Style: "page", Page: "pageNo", Limit: "pageSize", TotalPages: ".totalPages", Items: ".rows"}` (or `HasNext: ".hasMore"`; `Start: commandspec.Ptr(0)` for an API whose first page is 0), `{Style: "offset", Limit: "limit", Offset: "offset"}`. Argument names may be dotted input fields (`pagination.limit`); `Next`, `HasNext`, `TotalPages` and `Items` are jq paths.
- **A zero `PagingSpec`** turns paging off.

To page every query that has a shape, loop over the hints: `if op := m.Operation(c); op != nil && op.Paging != "" { err = m.Page(c, commandspec.PagingSpec{Style: op.Paging}) }`.

`m.Paging.PageSize` (100) is what `--all` asks for per page (capped by a command's `Max`); `m.Paging.MaxItems` (10000) stops `--all` with a note on stderr and exit 0. Without `--all` one page is fetched with the server's defaults; `--all` follows every page; `--limit N` stops after N items. The whole story: [Paging](paging.md).

## Errors

Every error is one JSON line on stderr: `{"code","message","exit","path","requestId"}` (`path` and `requestId` only when known). On a terminal a short human line comes first.

| Field of `m.Errors` | Default | Meaning |
|---|---|---|
| `CodePath` | `.extensions.code` | jq path of the code in a GraphQL error. |
| `Exact` | none | Code to exit: `{"record.not_found": 5}`. |
| `Segment` | none | Matches one `.`-separated part: `{"NOT_FOUND": 5}` matches `todo.NOT_FOUND`, not `TODO_NOT_FOUND`. |
| `Prefix` | none | `{"auth.": 3}`; the longest prefix wins. |
| `HTTP` | `401`: 3, `403`: 4, `404`: 5, `409`: 6, `429`: 7, `5xx`: 8 | Exit per HTTP status of a non-GraphQL answer. |
| `Exits` | none | Names of the app's own exit codes, 64 to 113: `{"70": "key_expired"}`. |
| `Messages` | none | Code to a friendlier message; `{message}` keeps the server's text. |

Matching order: `Exact`, `Segment`, the longest `Prefix`, the HTTP status, then exit 1. With `commands.HTTPSender`, an answer that is not GraphQL keeps its code and message when the body is `{"error":{"code","message"}}`, `{"error":"message"}`, `{"code","message"}` or `{"message"}`, so these maps apply to it too. A mapping to an exit code that is neither a [base code](#exit-codes) nor named in `Exits` fails generation.

## Custom commands and runner hooks

A command written in Go is declared in a hook, so it appears in the list, `--help`, `describe` and `llms.txt`, and registered at run time with `app.Handle` or `app.Wrap` ([custom commands](custom-commands.md)):

```go
m.Add(&commandspec.Command{
	Name: "todo stats", Kind: commandspec.KindCustom,
	Summary: "Count open and done todos",
	Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{
		"by-user": {Type: commandspec.CustomFlagBool, Doc: "count per user"},
	}},
})
```

| `CustomSpec` field | Meaning |
|---|---|
| `Mode` | `add` (a new command), `replace` (set on a generated command, which keeps its document for `ctx.Call`) or `wrap` (set on a generated command, which still runs). `replace` and `wrap` on a command that is not generated are refused. |
| `Positional` | Positional argument names for help and `describe`. |
| `Flags` | `map[string]*CustomFlag{Type: string, bool, int or strings; Doc; Short}`; read them with `ctx.Flags`. |
| `Passthrough` | Everything after `--` is handed over untouched (`ctx.Passthrough`). |

A custom command's `Values` lists the values it reads (`ctx.Value`), so their flags are added.

Runner hooks are Go functions registered with `app.Hook(name, fn)` and switched on per command in `m.Hooks.Before` and `m.Hooks.After`: `[]commandspec.HookRef{{Hook: "trace", Commands: []string{"*", "!var *"}}}`. `Before` runs before each request is handed to `Send` (each page, each lookup) and may change variables or stop the call; `After` runs on each answer before output. `Commands` takes globs; `!glob` excludes. A hook sees variables with secrets redacted unless registered with `commands.NeedsSecrets`, and never sees headers or tokens (those are the sender's).

## Templates

The code is rendered with `text/template` through gqlkit's `pkg/templater`, from the built-in `template/commands.tmpl`. `Templates(texts...)` parses more template text after it:

- A `{{define "name"}}` of a built-in block replaces it: `header` (the generated-code line, package clause and imports), `list` (the `List` function), `settings` (the list-wide fields), `command` (one command), `arg` (one argument).
- A `{{define}}` whose name is a file name (`names_gen.go`, `commands.md`) is rendered with the Model and written to `Output` as that file. A `.go` file is gofmt'd and must start with `// Code generated by gqlkit commandgen. DO NOT EDIT.`

The data is the `Model`. Beside templater's helpers (`lower`, `upper`, `pascalCase`, `camelCase`, `formatDesc`...) the templates have `lit` (any value as a Go literal), `field "Name" .Value` (`Name: <literal>,` or nothing for a zero value) and `fieldAny` (the same for an `any`; nil is left out).

```go
commandgen.Templates(`{{define "header"}}// Code generated by gqlkit commandgen. DO NOT EDIT.

// Package {{.Package}} is acme's command list.
package {{.Package}}

import "github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
{{end}}`, `{{define "names_gen.go"}}// Code generated by gqlkit commandgen. DO NOT EDIT.

package {{.Package}}

// Names lists every command.
var Names = []string{ {{range .Commands}}{{printf "%q" .Name}}, {{end}} }
{{end}}`)
```

A template that fails, or writes Go that does not parse, fails generation with the line-numbered output.

## The generated code

`Output/commands_gen.go`:

```go
// Code generated by gqlkit commandgen. DO NOT EDIT.

package cmdlist

import "github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"

// List returns the command list for commands.Mount. Each call builds a new
// list, so a caller may change it.
func List() *commandspec.List {
	return &commandspec.List{
		App: commandspec.App{Name: "acme", Summary: "Todos and users of the mock API"},
		// ... every list-wide setting, defaults filled in
		Commands: []*commandspec.Command{
			{
				Name:     "todo get",
				Kind:     "query",
				Field:    "todo",
				Document: "query($id: ID!) { todo(id: $id) { id text done priority createdAt } }",
				Args: []*commandspec.Arg{
					{Name: "id", Var: "id", Type: "ID!", Kind: "string", Required: true, Positional: 1},
				},
				// ...
			},
		},
	}
}
```

and `Output/llms.txt` (when `App.Name` and `Agents.LlmsTxt` are set). Both are committed, so a schema change shows as a reviewable diff. The app mounts it with `commands.MustMount(root, cmdlist.List(), opts)`.

A freshness test keeps the committed files current (see [example-commands/gen/main_test.go](../../example-commands/gen/main_test.go)):

```go
res, err := commandgen.Build(config(".."), options()...)
// compare res.Files with the files in cmdlist, and cmdlist.List() with res.Model.List:
if !commandspec.Equal(cmdlist.List(), res.Model.List) { /* stale */ }
```

`commandspec.Equal` is `reflect.DeepEqual` except that two Go functions (a column's `Func`, a confirm's `If`) are the same when they are the same function; `reflect.DeepEqual` never finds two non-nil functions equal.

## The summary

`Summary` says what the generator decided, so a wrong guess shows at once; `Summary.Text()` renders it:

```
paged:
  todo list (todos): offset
not paged (fetched once, as the server answers):
  search (search)
  todo page (todosConnection)
hints (nothing changed; a hook can switch these on):
  todo page: todosConnection looks like offset paging; page it in a hook: m.Page(m.Field("todosConnection"), commandspec.PagingSpec{Style: "offset"})
notes:
  command todo page: --limit is the API's argument pagination.limit, sent as given; the runner adds no --limit here (where it needs one, it is --cli-limit)
```

| Part | Lists |
|---|---|
| `Paged` | Paged commands and their style. |
| `Unpaged` | List-like commands left unpaged: each fetches once, as the server answers. |
| `Hints` | What a hook could switch on (`paging`, `table`, `confirm`, `secret`, `scalar`); a hint disappears once a hook acts on it. |
| `Notes` | Renames (a flag or command whose name was taken), API arguments that keep a translation flag's name, skipped subscriptions. |

## Checks after the hooks

After the last hook the generator fills defaults and checks the whole list; every problem fails `Generate`, naming the command:

- names: two commands, aliases or a built-in on one path; a command that is also a group;
- flags: duplicates are renamed with a note (never a failure); a short form used twice is dropped with a note;
- documents: every command, lookup and fallback document is valid against the schema (`invalid document`);
- the closed sets (`commandspec.ValidateList`): one-letter shorts, a secret that is positional or not a single string, `Source` values and lookups that exist, format kinds and their fields, paging styles, `NoFlags` names, exit codes in range, `Secrets` mode, custom modes and flag types.

## Require help text

`commandgen.RequireHelp()` fails generation when a visible command has no summary or shows a flag, a positional argument or a custom flag with no help of its own, and names each one:

```
commandgen: RequireHelp: 2 without help (describe the argument in the schema or set Doc in a hook):
  note set: --note has no help
  widget sync: --force has no help
```

Fix it where the words belong: a description on the schema argument (`"A note for people." note: String`), or `a.Doc` / `CustomFlag.Doc` in a hook (an inverted or mapped flag usually needs its own words, since the schema describes the API's argument). Hidden commands, arguments filled by a value or lookup, hidden flags, a secret's `--<flag>-stdin` and the global `--limit` (the runner writes their help) are not checked. Without the option nothing fails; `commandgen.MissingHelp(list)` returns the same list for a report of your own.

```go
sum, err := commandgen.Generate(cfg, commandgen.Hook(app), commandgen.RequireHelp())
```

## Translation flags

The runner adds these flags to each generated command (and to a bare group that runs its list command), never to the app's root. They are the only flags it adds; `--host`, `--profile`, a token flag, `--verbose` and the like are the app's own.

| Flag | On which commands | Meaning |
|---|---|---|
| `-o, --output FORMAT` | every command | Output format: `json`, `table`, `yaml` and named formats. |
| `--json` | every command | Compact JSON (same as `-o json`). |
| `--jq EXPR` | every command | jq expression over the answer. |
| `--select FIELDS` | generated commands whose answer has fields | GraphQL selection that replaces the default. |
| `--dry-run` | every command | Print the request; send nothing. |
| `--all` | paged commands | Follow every page. |
| `--limit N` | paged commands | Stop after N items, 1 or more (and the page size). |
| `-y, --yes` | commands that confirm, custom commands | Answer yes to confirmations. |
| `--show-secrets` | commands whose answer has secret fields or whose `--select` can ask for one, custom commands | Print secret fields unmasked. |
| `--no-headers` | commands that can print a table, custom commands | Tables without a header row. |

Each one appears only where it fits, and never where the command's `NoFlags` names it. **The API's own arguments keep their names**: on a command whose argument already takes one of these names (`searchProducts(limit: Int)` as a price cap, `approveRefund(yes: Boolean)`), the argument keeps the flag and its value is sent as given; the runner adds its own there as `--cli-<name>` (no short form) only where it needs one, and the summary notes it. A paged command whose page-size argument's flag is `--limit` has one `--limit`: that argument. `Options.ClashPrefix` changes the `cli-` prefix (lowercase letters, digits and hyphens, starting with a letter); `describe --json` and `describe --llms` use it too. The generator's summary notes name the default prefix, since the prefix is the app's run-time choice.

The app renames, shortens or turns off any of them with `Options.Flags`, keyed by the default name:

```go
app := commands.MustMount(root, cmdlist.List(), commands.Options{
	Send: send,
	Flags: map[string]commands.FlagName{
		commandspec.FlagOutput: {Short: "O"},    // the app uses -o itself
		commandspec.FlagYes:    {Name: "force"}, // --force instead of --yes
		commandspec.FlagJQ:     {Off: true},     // no --jq
	},
})
```

A translation flag that clashes with a flag of the app's root fails at `Mount` and names it; so does a generated command or group that clashes with one of the app's commands. `describe --json` and `describe --llms` show the names the app chose; the generated `llms.txt` shows the defaults.

## Precedence

Highest first.

| Setting | 1 | 2 | 3 | 4 | 5 |
|---|---|---|---|---|---|
| value | its flag | the app's `Options.Value` | `Default` | `Fallback` query | missing required: exit 2 |
| argument | position or its flag | value or lookup (`Source`) | a hook's `Default` with `SendDefault` | schema default (not sent) | missing required: exit 2 |
| output format | the command's `FormatFlag`, then `-o`, then `--json` | `Output.Default` of the command | `Output.Default.TTY` or `.Pipe` of the list | | |

One generated command runs in this order: parse flags, resolve values, run lookups (cached per run), build variables, read secret and file arguments, check `Confirm`, run `before` hooks, hand the request to the app's `Send`, run `after` hooks, map errors, mask secrets, apply `--jq`, write the format, exit.

## Exit codes

The same for every app. `describe --json` lists them under `exitCodes`, and `llms.txt` at the end.

| Exit | Name | When |
|---|---|---|
| 0 | `ok` | Success. |
| 1 | `api_error` | The API refused the request and no mapping is more specific; a hook failed; the answer is not GraphQL. |
| 2 | `usage` | An unknown flag or command, a wrong number of arguments, a bad or missing value, a prompt needed without a terminal, a secret given on the command line. The message never repeats the arguments' values. |
| 3 | `unauthenticated` | HTTP 401, mapped codes, or a `*commands.Error` with exit 3 from the app's `Send`. |
| 4 | `forbidden` | HTTP 403, mapped codes. |
| 5 | `not_found` | Mapped codes, a lookup found nothing, a single nullable object answered `null`. |
| 6 | `conflict` | HTTP 409, mapped codes. |
| 7 | `rate_limited` | HTTP 429, mapped codes. |
| 8 | `unavailable` | The app's `Send` returned an error that is not a `*commands.Error` (server unreachable, timeout), HTTP 5xx. |
| 9 | `schema_mismatch` | The server does not know a field or argument (`GRAPHQL_VALIDATION_FAILED`). |
| 10 | `confirmation_required` | A confirmation was needed and `--yes` was missing without a terminal, or the answer was no. |
| 11 | `partial` | The answer has both `data` and `errors`; the data is printed. |
| 64 to 113 | app | The app's own codes, named in `Errors.Exits`. |
| 130 | `interrupted` | Ctrl-C. |
| 128+n | | A custom command passed on the exit of a child killed by signal n (`commands.PassExit`). |

Every failure writes the one-line JSON error, except a custom command that ends with `commands.SilentExit(code)` or passes on a child's exit with `commands.PassExit`. Command-line mistakes are exit 2 and name the flag or command, never the values given:

```
$ acme --bogus-flag secretvalue ping
{"code":"usage","message":"unknown flag: --bogus-flag","exit":2}
$ acme sum 2
{"code":"usage","message":"sum: B is required","exit":2}
```
