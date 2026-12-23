# Generator reference

`commandgen.Generate` (package `github.com/ubgo/gqlkit/gqlkit/pkg/commandgen`) reads a GraphQL schema and writes Go code that builds the command list your app hands to `commands.Mount`. You call it from a program of your own, `gen/main.go`, run with `go run ./gen`. There is no config file: the config is Go, and so is every change to the generated commands.

This page is the reference: every option, field and check. To learn the hooks step by step on a runnable example, read [Shape the generated commands](hooks.md) first. Paging, values, output, exit codes and the Go side have their own pages: [Paging](paging.md), [Values and lookups](values.md), [Output and secrets](output.md), [Agents and scripts](agents.md#exit-codes), [The runner in Go](runner.md).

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
- [Custom commands](#custom-commands)
- [Templates](#templates)
- [The generated code](#the-generated-code)
- [The summary](#the-summary)
- [Checks after the hooks](#checks-after-the-hooks)
- [Require help text](#require-help-text)
- [Translation flags](#translation-flags)
- [Precedence](#precedence)
- [Try it](#try-it)
- [Pitfalls](#pitfalls)
- [Related](#related)

## The call

acme's [`gen/main.go`](../../examples/commands/acme/gen/main.go); its `config` sets the fields under [Config](#config):

<!-- ds:block id=thecall-74qrwg3s -->
**main** · [`examples/commands/acme/gen/main.go:24-46`](../../examples/commands/acme/gen/main.go#L24-L46)

```go
func main() {
	sum, err := commandgen.Generate(config("."), options()...)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
	fmt.Print(sum.Text())
}

// options are acme's filter, hooks and template.
func options() []commandgen.Option {
	return []commandgen.Option{
		// node(id) is Relay plumbing, not a command anyone types.
		commandgen.Filter(func(op *commandgen.Operation) bool { return op.Name != "node" }),
		commandgen.Hook(app),
		commandgen.Hook(names),
		commandgen.Hook(behaviour),
		commandgen.Hook(inputs),
		commandgen.Hook(errorCodes),
		commandgen.Templates(header),
	}
}

```
<!-- /ds:block hash=904e66 -->

`Generate(cfg, options...) (*Summary, error)` builds one command per Query and Mutation field, runs the options, checks the result and writes the files to `cfg.Output`. `Build(cfg, options...) (*Result, error)` does the same without writing (`Result.Model`, `Result.Files`, `Result.Summary`).

Nothing is switched on from names: paging, a confirmation, a secret argument or a value from the app comes only from a hook. What the generator recognises (a paging shape, a delete-like mutation, a password-like argument) shows as a hint in the [summary](#the-summary).

## Config

| Field | Type | Default | Meaning |
|---|---|---|---|
| `Schema` | `[]string` | required | SDL files, as doublestar globs (`schema/**/*.graphql`), relative to the current folder. A glob that matches nothing fails. |
| `Output` | `string` | required | Folder the files are written to (created when missing). |
| `Package` | `string` | base name of `Output` | Go package name of the generated code. |
| `Scalars` | `map[string]string` | `{}` | Flag kind per custom scalar: one of `commandspec.ScalarKinds` (`ArgString`, `ArgInt`, `ArgFloat`, `ArgBool`, `ArgTime`, `ArgJSON`), e.g. `{"DateTime": commandspec.ArgTime}`. Any other custom scalar is a string flag. |
| `Naming` | `commandgen.Naming` | kebab case | How names become command and flag names. |
| `InputObjects` | `commandgen.InputObjects` | one flag per field | How input-object arguments become flags (here because flags are made before the hooks run). |
| `Flags` | `map[string]commandspec.FlagSetting` | the defaults | The app's [translation flag](#translation-flags) settings, the same value it passes to `Mount` as `Options.Flags` (`commands.FlagName` is this type). The generated `llms.txt` names the flags, their scope and the commands that take them otherwise with it, and the summary's clash notes use the app's names. Refused like `Mount` refuses it. |
| `ClashPrefix` | `string` | `cli-` | The app's `Options.ClashPrefix`, for the same reason. |

| `Naming` field | Default | Meaning |
|---|---|---|
| `Command func(op *Operation) string` | the field in kebab case (`set-variable`) | The command's name; words separated by spaces make groups (`"var set"`). |
| `Flag func(name string) string` | kebab case (`--user-id`) | The flag of an argument or input field, applied to each dash-separated part. |

| `InputObjects` field | Default | Meaning |
|---|---|---|
| `Flatten *int` | 1 | How many levels get a flag per field; deeper objects and lists of objects go through the whole-object flag, and the required ones among them are checked before sending (`Arg.Needs`). `commandspec.Ptr(0)` leaves only that flag. |
| `Prefix bool` | false | Put the argument's name before every field's flag (`--input-title`). Without it a field has the prefix only where its flag would clash. |
| `WholeFlag string` | `<arg>-json` | The flag that takes the whole object as JSON; `<arg>` is the argument's flag name. |

`commandgen.GroupVerb(verbs...)` is a ready `Naming.Command` that names commands "noun verb": a verb at the start or end of the field is the verb and the rest, made singular, the group (`createTodo` is `todo create`, `todosConnection` is `todo list`). A query with no verb is `noun list` when it reads as a list, else `noun get`; a mutation with no verb keeps its kebab-case name. With no verbs given it uses `commandspec.DefaultVerbs`.

A name `Naming` gives that is taken (by another command, a group or a built-in) becomes the field in kebab case, then with its kind, then a number, with a note. A name a hook sets is never changed: a clash fails.

## Filters

| Option | Meaning |
|---|---|
| `Filter(func(op *Operation) bool)` | Keep the operations it returns true for. Several filters must all keep an item. |
| `FilterArgs(func(op *Operation, arg *ast.ArgumentDefinition) bool)` | Keep the arguments it returns true for. A dropped argument has no flag and is not sent (the server's default applies). Dropping a required argument with no default fails. |
| `FilterFields(func(typ *ast.Definition, field *ast.FieldDefinition) bool)` | Keep the fields it returns true for in generated selections and default columns (`typ` holds the field). `--select` can still ask for a dropped field. |

| `Operation` field | Meaning |
|---|---|
| `Name` | The root field (`setVariable`). |
| `Kind` | `commandspec.KindQuery` or `KindMutation`. Subscriptions never become commands. |
| `Field` | The schema's `*ast.FieldDefinition`. |
| `ListLike` | The answer reads as a list: a list, a connection or a recognised page shape. |
| `Paging` | The paging style the answer looks like (`relay`, `cursor`, `offset`), or `""`. A hint only. |

## Hooks and the Model

`Hook(func(m *commandgen.Model) error)` changes the command model before the code is written. Hooks run in order; an error stops generation (`hook: <your error>`). `Model` embeds `*commandspec.List`, so every [list-wide setting](#list-wide-settings) (`m.App`, `m.Values`, `m.Output`, ...) and `m.Commands` (generated ones in schema order, sorted by name after the hooks) are fields a hook changes. `m.Package` is the Go package name and `m.Schema` the parsed `*ast.Schema`.

| Method | Does |
|---|---|
| `m.Field(field)` | The command generated from a root field, or nil. `m.Query(field)` and `m.Mutation(field)` pick one kind, for a query and a mutation of one name. |
| `m.Edit(field, func(c) error)` | Changes that command; fails naming the field when it has none, where using a nil `m.Field` would panic. |
| `m.Rename(field, "todo page")` | Names that command. |
| `m.Command(name)` | The command with that name (`"var set"`), or nil. |
| `m.Operation(c)` | The `*Operation` a command came from (nil for one a hook added). |
| `m.Add(c)`, `m.Remove(c)` | Add a command (usually a custom one) or take one out. |
| `m.Page(c, commandspec.PagingSpec{...})` | Page a command; see [Paging](paging.md). |
| `m.Select(c, "id key value")` | Set the item selection (printed by default, replaced by `--select`); for a paged or connection answer, one item's selection. `""` restores the default. |
| `m.Fill(c, arg, value)` | The argument is filled by the app: no flag; its value comes from the named [value](#values-and-lookups), which is added to `m.Values` with no flag when missing. |
| `m.FillAll(arg, value)` | `Fill` on every command that has the argument. |
| `m.Positional(c, "key", "files...")` | Take arguments by position, in order; they lose their flag. A name ending in `...` is a list and must be last. |
| `c.Arg(name)` | A command's argument (a flattened input field is `"input.title"`), or nil. |
| `c.Whole(name)` | The whole-object flag of an input argument (`--input-json`), or nil; `c.Whole("input").Secret = true` makes the whole object secret. |

acme's `behaviour` hook:

<!-- ds:block id=behaviour-smk5f986 -->
**behaviour** · [`examples/commands/acme/gen/main.go:110-137`](../../examples/commands/acme/gen/main.go#L110-L137)

```go
func behaviour(m *commandgen.Model) error {
	confirm := func(field, message string) error {
		return m.Edit(field, func(c *commandspec.Command) error {
			c.Confirm = &commandspec.Confirm{Message: message}
			return nil
		})
	}
	return errors.Join(
		m.Edit("todos", func(c *commandspec.Command) error {
			if err := m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingOffset}); err != nil {
				return err
			}
			c.Output.Columns = commandspec.Columns("id", "text", "done", "priority", "USER=.user.name")
			return nil
		}),
		m.Edit("todosConnection", func(c *commandspec.Command) error {
			c.Output = &commandspec.CommandOutput{From: "[.edges[].node]", Columns: commandspec.Columns("id", "text", "done", "priority", "createdAt", "metadata")}
			return nil
		}),
		confirm("deleteTodo", "Delete todo {id}?"),
		confirm("completeAllTodos", "Mark every todo done?"),
		m.Edit("echo", func(c *commandspec.Command) error {
			message := c.Arg("message")
			message.Secret, message.Doc = true, "the message, read from stdin"
			return nil
		}),
	)
}
```
<!-- /ds:block hash=41223c -->

## Command fields

Every field is written into the generated code.

| Field | Set by the generator to | Meaning |
|---|---|---|
| `Name` | `Naming.Command` | Full command path (`"var set"`). |
| `Aliases` | `[]` | Other names (`[]string{"ls"}`); a one-word alias stays in its group. |
| `Kind` | `query` or `mutation` | `custom` for a command written in Go. |
| `Field` | the root field | Which operation the command sends. |
| `Summary` | first sentence of the schema description, else built from the name ("Create a todo", "List todos") | One line in help. A deprecated operation says so. |
| `Doc` | the schema description | Long help. |
| `Examples` | none | Shown in `--help`, `describe` and `llms.txt`. |
| `Hidden` | false | Callable, but left out of help and `llms.txt` (still in `describe --json`). A group whose every command is hidden is hidden from help too. |
| `Sensitive` | false | `Request.Sensitive` tells the sender not to log the answer. |
| `Returns` | the field's type | Shown by `describe`. |
| `List` | true for a list answer | Tables, NDJSON. |
| `Document` | `query($a: T) { field(a: $a) { selection } }` | The document sent; a hook may write its own, validated against the schema. |
| `SelectPlaceholder` | the item selection | What `--select` replaces; set with `m.Select`. |
| `Args` | one per argument | See [argument fields](#argument-fields). |
| `Values` | values its arguments use | Values the command reads (their flags are added). |
| `Confirm` | nil | `&commandspec.Confirm{Message: "Delete todo {id}?"}` asks before running (default question `Run <command>?`). `When` (jq over the variables) or `If` (a Go `func(vars map[string]any) bool`, wins over `When`) asks only when true. |
| `Output` | default columns for a list of objects | `Default` (format), `FormatFlag` and `FormatShort` (an extra flag that sets `-o`), `Formats` (allowed names), `Define` (formats for this command only), `Columns`, `From` (jq to the list a table shows). |
| `Secrets` | `mask` | `commandspec.SecretsMask` or `SecretsShow` for this command's secret answer fields. |
| `SecretPaths`, `SecretWhen`, `SelectSecrets` | computed after the hooks | From `m.Secrets`. |
| `Paging` | nil | Set with `m.Page`. |
| `NoFlags` | none | Translation flags (by default name, `commandspec.FlagJQ`...) the runner does not add here. |
| `Custom` | nil | Makes it a [custom command](#custom-commands). |

`commandspec.Columns("key", "updatedAt", "USER=.user.name")` builds table columns (`commandspec.Column{Title, Path, Func, Width}`) from field names (`updatedAt` is titled `UPDATED`), jq paths or `TITLE=.path`. A computed cell is a Go function: `commandspec.ColumnFromFunc("ENVIRONMENTS", columns.Environments)` with a `func(row map[string]any) string`. The generator writes a reference to it, so it must be an exported top-level function of an importable package (not `main`, not a closure); a replaced `header` template must import `.Imports`.

## Argument fields

`commandspec.Arg`, one per GraphQL argument, per flattened input field, plus the whole object as JSON:

| Field | Set by the generator to | Meaning |
|---|---|---|
| `Name` | the argument (`key`), or `input.title` for a field | Used by `c.Arg`, hooks and `--dry-run`. |
| `Var`, `Field` | the variable and the input field path | Where the value goes. |
| `Type`, `Kind`, `List` | from the schema and `Config.Scalars` | How the flag is parsed: `string`, `int`, `float`, `bool`, `enum`, `time`, `json`, `object`. |
| `Required` | non-null with no default | Missing: exit 2. Help says "required" only when nothing else covers it (`a.Needed()`). On a whole-object flag (kind `object`) it means the object must be sent, by that flag or its field flags ("required: this flag or its field flags"); it is set only when no required field flag already says so. |
| `Needs` | the required fields no flag of their own gives | On a whole-object or JSON argument: dotted field paths (`parts`, `owner.name`) that are objects, lists of objects or deeper than `Flatten`. A call that sends the object without one is refused with exit 2 before anything is sent, naming the field and the flag (`needs input.parts: give it in --input-json`); help, `describe --json` (`needs`) and `llms.txt` say "must hold ...", and the summary notes them per command. |
| `Default`, `SendDefault` | the schema default, not sent | A default a hook sets is sent when the flag is not given (`SendDefault`). A default on a `Required` argument is always sent. |
| `Choices` | enum values | Allowed values. |
| `Flag`, `Short` | `Naming.Flag` of the name | The flag and its one-letter alias; `""` means no flag. |
| `Positional`, `Variadic` | 0 | Set with `m.Positional`. |
| `Secret` | false | Read only from `--<flag>-stdin` or a no-echo prompt; a single, non-positional string, JSON or input-object argument. A whole input object is marked with `c.Whole("input").Secret = true`: its JSON comes only from `--input-json-stdin`, its field flags are dropped (with a note) and its required fields join `Needs`. An input object with a secret field (`c.Arg("input.password").Secret = true`) refuses its JSON inline on the command line: `--input-json -` (stdin) or a file gives it. |
| `File` | false | The flag takes a path (`-` for stdin) and sends the file's text. |
| `Bool` | nil | A bool flag mapped to two strings: `&commandspec.BoolMap{Flag: "replace", True: "replace", False: "merge"}`. |
| `Invert` | nil | A bool flag that sends the opposite: `&commandspec.Invert{Flag: "preview"}` sends `apply: false`. |
| `Source` | nil | Filled by a value (`{Value: "workspaceId"}`) or a lookup (`{Resolve: "environmentId"}`). |
| `HiddenFlag` | false | The flag exists but is not in help (a lookup's override). |
| `Global` | set after the hooks | On a paged command, the page-size argument whose flag would be `--limit` takes the runner's `--limit`. |
| `Doc` | the schema description | Flag help. |

Input objects flatten without the argument's prefix (`--text`); a field whose flag would clash keeps it (`--filter-limit`), with a note. Field flags override the whole-object flag. Two arguments whose flags would be one name never fail: the later one gets its own name or a number. An argument named `help` is `--arg-help`.

## List-wide settings

The rest of `commandspec.List`. Every default is filled in before the hooks run, so a hook sees exactly what the binary will do.

| Field | Default | Meaning |
|---|---|---|
| `App.Name` | `""` (the root's name at `Mount`) | Shown by `describe` and `llms.txt`; `[a-z][a-z0-9-]*`. `llms.txt` is written only when set. |
| `App.Summary` | `""` | One line for `describe` and `llms.txt`. |
| `Groups` | none | Group aliases: `map[string][]string{"var": {"vars"}}`. |
| `GroupSummaries` | "Commands for <word>" | A group's line in help, `describe` and `llms.txt`: `map[string]string{"var": "Read and set variables"}`. |
| `ListVerb` | `""` (`list`) | The verb a bare group (`acme todo`) runs. |
| `Flags.Lists.Comma` | `enums` | A list flag repeats (`--tag a --tag b`); which also split at commas: `enums`, `all`, `none`. |
| `Flags.Enums.CaseInsensitive` | true | `--role admin` is `ADMIN`. |
| `Flags.Time.Relative` | true | Time arguments also take ages (`24h`, `7d`). |
| `Flags.FileRef` | `@` | `@path` reads a file in JSON flags and file arguments only; `""` turns it off. |
| `Output.Default.TTY` | table for lists, json otherwise | Format on a terminal. |
| `Output.Default.Pipe` | `json` | Format in a pipe (compact). |
| `Output.Pretty` | `tty` | Indent JSON on a terminal; `always` or `never`. |
| `Output.Unwrap` | true | Print the root field's value; off, JSON and YAML keep the field's name around it. |
| `Output.ListStream` | true | With `--all` in a pipe: NDJSON instead of one array. |
| `Output.Table.MaxColumns` | 8 | Most default columns; a hook's columns are not cut. |
| `Output.Table.Time` | `relative` | Times in tables: `relative`, `local` or `rfc3339`. |
| `Output.Formats` | none | Named [formats](#output-formats) for every command. |
| `Output.YAML` | true | Offer `-o yaml`. |
| `Secrets` | none, mask `••••••` | See [secrets](#secrets). |
| `Paging` | page size 100, at most 10000 items | See [paging](#paging). |
| `Errors` | code path `.extensions.code`, HTTP statuses mapped | See [errors](#errors). |
| `Hooks.Before`, `Hooks.After` | none | [Runner hooks](runner.md#hooks) per command. |
| `Agents.Describe` | true | Mount `describe`. |
| `Agents.LlmsTxt` | `llms.txt` | The generated agent page's file name; `""` writes no file. `describe --llms` stays (it is part of `describe`; `Agents.Describe` turns that off). |
| `Agents.RawAPI` | true | Mount `api graphql`. |
| `Values`, `Arguments` | none | See [values and lookups](#values-and-lookups). |

`commandspec.Ptr(v)` gives a pointer for the optional fields (`m.Output.ListStream = commandspec.Ptr(false)`).

## Values and lookups

Values are named settings many commands share (a workspace id): `m.Values`, filled into arguments with `m.Fill` and `m.FillAll`, with a flag, a `Default` or a `Fallback` query. List lookups (`m.Arguments` with a `Resolve`) turn a value into the id an argument needs, and the app's `Options.Value` with `commands.Query` answers values in Go. All of it, with the order the sources are tried in, is in [Values and lookups](values.md): [values](values.md#values), [list lookups](values.md#list-lookups), [precedence](values.md#precedence).

## Output formats

`m.Output.Formats` (every command) and a command's `Output.Define` (one command) add named formats beside the built-ins (`json`, `yaml`, `table`), of the kinds `keyvalue`, `lines`, `template` and `go`; a command's `Output` also sets its default format, its own format flag and its table columns. Each kind, with its fields and real output, is in [Output and secrets](output.md): [the built-in formats](output.md#step-1--know-the-built-in-formats-and-their-defaults), [tables](output.md#step-3--choose-table-columns), [formats for every command](output.md#step-5--add-formats-every-command-can-use), [one command's formats](output.md#step-6--give-one-command-formats-of-its-own).

## Secrets

A secret argument (`a.Secret = true`, a whole input object `c.Whole("input").Secret = true`) is read only from `--<flag>-stdin` or a no-echo prompt; the whole-object JSON of an object with a secret field is refused inline. The summary hints at input objects whose fields look secret (`password`, `secret`, `token`, a `value` of a type so named) and that only the JSON flag would carry. Secret answer fields (`m.Secrets.Fields`, per row with `m.Secrets.When`), the mask, `--show-secrets`, a command that shows them on purpose (`SecretsShow`) and the app's mask mode are in [Output and secrets](output.md#step-7--mark-secret-answer-fields), with [mask mode](output.md#step-8--mask-every-secret-in-an-agents-mode); what agents can rely on is in [Agents and scripts](agents.md#secrets).

## Paging

A hook pages a command with `m.Page`; the styles and `PagingSpec` are in [Paging](paging.md).

| Field of `m.Paging` | Default | Meaning |
|---|---|---|
| `Relay`, `Cursor`, `Offset` | the [styles](paging.md#styles) table | The names each style is recognised by. |
| `PageSize` | 100 | What `--all` asks for per page, capped by a command's `Max`. |
| `MaxItems` | 10000 | Where `--all` stops, with a note on stderr and exit 0. |

## Errors

`m.Errors` maps your API's errors to exit codes; the error line and the codes are in [Agents and scripts](agents.md#errors-are-one-json-line).

| Field of `m.Errors` | Default | Meaning |
|---|---|---|
| `CodePath` | `.extensions.code` | jq path of the code in a GraphQL error. |
| `Exact` | none | Code to exit: `{"record.not_found": 5}`. |
| `Segment` | none | One `.`-separated part: `{"NOT_FOUND": 5}` matches `todo.NOT_FOUND`, not `TODO_NOT_FOUND`. |
| `Prefix` | none | `{"auth.": 3}`; the longest prefix wins. |
| `HTTP` | `401`: 3, `403`: 4, `404`: 5, `409`: 6, `429`: 7, `5xx`: 8 | Exit per HTTP status of a non-GraphQL answer. |
| `Exits` | none | Names of the app's own exit codes, 64 to 113: `{"70": "key_expired"}`. |
| `Messages` | none | Code to a friendlier message; `{message}` keeps the server's text. |

Matching order: `Exact`, `Segment`, the longest `Prefix`, then `GRAPHQL_VALIDATION_FAILED` as exit 9 (`schema_mismatch`), the HTTP status (of any answer whose code no map named, GraphQL errors included), then exit 1. With `commands.HTTPSender` a non-GraphQL error body keeps its code, so these maps apply to it too. A mapping to an exit code that is neither a base code nor named in `Exits` fails generation.

## Custom commands

A command written in Go is declared in a hook, so it appears in `--help`, `describe` and `llms.txt`, and registered in Go ([the runner](runner.md#the-four-kinds)):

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
| `Mode` | `add` (a new command), `replace` or `wrap` (both set on a generated command; refused on any other). |
| `Positional` | The words a new command takes, in order, for help and `describe`; more words are refused (exit 2) unless `MoreArgs` or `Passthrough`. |
| `MoreArgs` | A new command takes any number of words after its `Positional` ones. |
| `Flags` | `map[string]*CustomFlag{Type (string, bool, int, strings, duration), Doc, Short, Required, Choices}`. The runner refuses a run without a `Required` flag or with a value outside `Choices` (exit 2) before the handler runs, completes `Choices` in the shell, and splits a `strings` value at commas as `Flags.Lists.Comma` says. |
| `Passthrough` | Everything after `--` is handed over untouched. |

A custom command's `Values` lists the values it reads, so their flags are added.

## Templates

The code is rendered with `text/template` from the built-in `template/commands.tmpl`. `Templates(texts...)` parses more after it:

- A `{{define}}` of a built-in block replaces it: `header` (generated-code line, package, imports), `list`, `settings`, `command`, `arg`.
- A `{{define "names_gen.go"}}` (named like a file) is rendered with the Model and written to `Output`. A `.go` file is gofmt'd and must start with `// Code generated by gqlkit commandgen. DO NOT EDIT.`

Beside templater's helpers (`lower`, `pascalCase`, `formatDesc`...) the templates have `lit` (any value as a Go literal), `field "Name" .Value` (`Name: <literal>,`, nothing for a zero value) and `fieldAny`.

A template that fails, or writes Go that does not parse, fails generation.

## The generated code

`Output/commands_gen.go` starts with `// Code generated by gqlkit commandgen. DO NOT EDIT.` and holds one function, `List() *commandspec.List`, which builds a new list on each call: every list-wide setting with its defaults filled in and one `&commandspec.Command{...}` literal per command. Beside it is `Output/llms.txt` (when `App.Name` and `Agents.LlmsTxt` are set). A test keeps both current; see [the freshness test](runner.md#the-start-up-check-and-the-freshness-test).

## The summary

`Summary` says what the generator decided, so a wrong guess shows at once; `Summary.Text()` renders it ([an example](paging.md#the-summary)).

| Part | Lists |
|---|---|
| `Paged` | Paged commands and their style. |
| `Unpaged` | List-like commands left unpaged. |
| `Hints` | What a hook could switch on (`paging`, `table`, `confirm`, `secret`, `scalar`); a hint disappears once acted on. |
| `Notes` | Renamed flags or commands, API arguments that keep a translation flag's name, skipped subscriptions. |

## Checks after the hooks

After the last hook the generator fills defaults and checks the whole list; every problem fails `Generate`, naming the command:

- names: two commands, aliases or a built-in on one path; a command that is also a group;
- flags: a flag or short form used twice, `help` or `-h` taken, a short form that is not one letter;
- positions: a gap, a required one after an optional one, a secret that is positional;
- documents: every command, lookup and fallback document is valid against the schema;
- paging: the document selects what `Items`, `Next`, `HasNext` and `TotalPages` read;
- the closed sets (`commandspec.ValidateList`): kinds, sources, format kinds, paging styles, `NoFlags` names, exit codes, secrets modes, custom modes and flag types;
- custom commands: `replace` and `wrap` only on a generated command, no `Positional` or `Passthrough` on a wrap.

A misspelt `NoFlags` name in the shaping example ([`go run ./gen -mistake bad-noflag`](hooks.md#try-it)):

```
gen: commandgen: command report sales: NoFlags: "dryrun" is not one of output, json, jq, select, all, limit, yes, dry-run, show-secrets, no-headers
```

## Require help text

`commandgen.RequireHelp()` fails generation when a visible group or command has no summary or a command shows a flag, positional argument or custom flag with no help, naming each:

```
$ go run ./gen -mistake no-help
gen: commandgen: RequireHelp: 1 without help (describe it in the schema, or set Doc, Summary or GroupSummaries in a hook):
  widget import: --file has no help
```

Fix it in the schema (`"A note for people." note: String`) or with `a.Doc` / `CustomFlag.Doc` in a hook. Hidden commands, filled arguments, hidden flags, `--<flag>-stdin` and the global `--limit` are not checked. `commandgen.MissingHelp(list)` returns the same list.

## Translation flags

The runner adds these to each generated command (and to a bare group that runs its list command), not the app's own (but `--yes` with [`Everywhere`](runner.md#mount-options)). Every other flag is the app's own.

| Flag | On which commands | Meaning |
|---|---|---|
| `-o, --output FORMAT` | generated commands | Output format. |
| `--json` | generated commands | Compact JSON (`-o json`). |
| `--jq EXPR` | generated commands | jq expression over the answer. |
| `--select FIELDS` | generated commands whose answer has fields | GraphQL selection that replaces the default. |
| `--dry-run` | generated commands | Print the request; send nothing ([details](agents.md#preview-with---dry-run)). |
| `--all` | paged commands | Follow every page. |
| `--limit N` | paged commands | Stop after N items. |
| `-y, --yes` | commands that confirm, custom commands; with [`Everywhere`](runner.md#mount-options) every command | Answer yes to confirmations. |
| `--show-secrets` | commands whose answer has, or `--select` can ask for, secret fields; custom commands and `api graphql` when the list declares secret fields (`Secrets.Fields`); no command when it declares none, and then llms.txt and `describe` say nothing of masking | Print secret fields unmasked. |
| `--no-headers` | commands that can print a table, custom commands | Tables without a header row. |

Each appears only where it fits, and never where the command's `NoFlags` names it. **The API's own arguments keep their names**: on a command whose argument takes one of these names (`searchProducts(limit: Int)` as a price cap), the argument keeps the flag and its value is sent as given; the runner adds its own as `--cli-<name>` (no short form) only where it needs one, and the summary notes it. A paged command whose page-size argument's flag is `--limit` has one `--limit`: that argument. `Options.ClashPrefix` changes the `cli-` prefix.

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

A clash with a flag of the app's root fails at `Mount`, and so do settings that cannot be mounted as written: a `Name` that is not a plain flag name (`"--q"`; give it without the dashes), a `Short` that is not one ASCII letter or digit, and two translation flags with one name or one short form once the defaults are counted (`FlagJSON: {Name: "dry-run"}` while `--dry-run` keeps its name, `FlagLimit: {Short: "o"}` while `--output` keeps `-o`), or `--help` and `-h`, which are cobra's. The generator refuses the same `Config.Flags`. `describe` shows the names the app chose; so does the generated `llms.txt` when `gen/main.go` gets the same settings.

### Share the flag settings with Mount

`llms.txt` is written before any app mounts the list, so it names the flags as the app mounts them only when `Config` has the same settings. Keep them in one variable both programs import:

```go
// names/names.go, imported by gen/main.go and main.go
var Flags = map[string]commandspec.FlagSetting{commandspec.FlagYes: {Everywhere: true}}

// gen/main.go
commandgen.Generate(commandgen.Config{Schema: schema, Output: "cmdlist", Flags: names.Flags}, hooks...)

// main.go
commands.MustMount(root, cmdlist.List(), commands.Options{Send: send, Flags: names.Flags})
```

`ClashPrefix` goes to both the same way. The generated page is then what `describe --llms` prints (one renderer, `commandspec.LlmsWith`, one scope rule), but for a note under a flag set `Everywhere`: the app's own commands are known only to `describe --llms`. The custom example does this; `TestPublishedLlmsMatchesDescribe` compares the pages.

## Precedence

| Setting | 1 (highest) | 2 | 3 | 4 | 5 |
|---|---|---|---|---|---|
| value | its flag | the app's `Options.Value` | `Default` | `Fallback` query | missing required: exit 2 |
| argument | position or its flag | value or lookup (`Source`) | a hook's `Default` | schema default (not sent) | missing required: exit 2 |
| output format | the command's `FormatFlag`, then `-o`, then `--json` | `Output.Default` of the command | `Output.Default.TTY` or `.Pipe` of the list | | |

A generated command runs: parse flags, resolve values, run lookups (cached per run), build variables, read secret and file arguments, check `Confirm`, run before hooks, `Send`, run after hooks, map errors, mask secrets, apply `--jq`, write the format.

## Try it

The shaping example uses most of this page; its tests check every output quoted here and in [the guide](hooks.md):

```
$ cd examples/commands/shaping
$ go run ./gen
paged: none (nothing is paged unless a hook says so)
not paged (fetched once, as the server answers):
  widget ls (widgets)
  widget tag (tagWidgets)
$ grep -n 'Confirm:\|Hidden:\|NoFlags:' cmdlist/commands_gen.go
80:				NoFlags: []string{"jq", "json"},
89:				Hidden:   true,
125:				Confirm: &commandspec.Confirm{Message: "Archive every {color} widget?", When: ".olderThanDays == 0"},
248:				Confirm: &commandspec.Confirm{Message: "Delete widget {id} and the orders that name it?", If: shape.ForcedDelete},
```

Every setting a hook made is a plain field in the generated code, and a Go function (`shape.ForcedDelete`) is a reference the generated file imports. `go run ./gen -bare` prints the summary of the config alone, before any hook.

## Pitfalls

- **Paths are relative to the folder you run in.** `Schema` globs and `Output` are read from the current folder, so the shaping example builds them from a root (`shape.Config(".")` in `go run ./gen`, `shape.Config("..")` in the test under `gen/`). A glob that matches nothing fails rather than writing an empty list.
- **`Package` defaults to the base name of `Output`** and must be a Go package name: an output folder such as `cmd-list` fails until `Package` is set.
- **Nothing is switched on from names.** A `delete` mutation is not confirmed, a `password` argument is not secret and a connection is not paged until a hook says so; the summary's hints list what the generator noticed.
- **Settings the hooks cannot change** are in `Config`: `Naming` and `InputObjects` act before the first hook runs, so a hook that wants other flag names sets `Arg.Flag` itself. `Flags` and `ClashPrefix` are the app's `Mount` settings, read for `llms.txt` and the summary notes; a hook does not change them.
- **`llms.txt` with other flag settings than `Mount`'s** describes another app: pass the variable `Mount` gets, not a copy.
- **Custom scalars are string flags** unless `Config.Scalars` gives their kind; the summary hints at each one.
- **Go functions in the list** (`Confirm.If`, `ColumnFromFunc`) must be exported top-level functions of an importable package, and two packages of one name fail ("move one").
- **A hook's own `Document`** must keep the text `{ <SelectPlaceholder> }`, or generation fails ([why](hooks.md#pitfalls)).
- **`Generate` writes, `Build` does not.** Only the freshness test notices a `cmdlist/` that no longer matches the hooks, so keep it in every app's tests.

## Related

- [Shape the generated commands](hooks.md): the hooks step by step.
- [Getting started](getting-started.md): the first generator program.
- [Paging](paging.md), [Values and lookups](values.md), [Output and secrets](output.md).
- [The runner in Go](runner.md): custom commands, runner hooks, `Options`.
- [Agents and scripts](agents.md): exit codes and the error line.
