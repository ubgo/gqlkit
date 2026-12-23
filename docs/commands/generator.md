# Generator reference

`commandgen.Generate` (package `github.com/ubgo/gqlkit/gqlkit/pkg/commandgen`) reads a GraphQL schema and writes Go code that builds the command list your app hands to `commands.Mount`. Call it from your `gen/main.go` (`go run ./gen`).

To learn the hooks, read [Shape the generated commands](hooks.md).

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

Nothing is switched on from names: a `delete` mutation is not confirmed, a `password` argument not secret, a connection not paged, until a hook says so. What the generator recognises (`HintConfirmVerbs`, `commandspec.SecretName`) shows as a hint in the [summary](#the-summary).

## Config

| Field | Type | Default | Meaning |
|---|---|---|---|
| `Schema` | `[]string` | required | SDL files, as doublestar globs (`schema/**/*.graphql`), relative to the current folder (the shaping example: `shape.Config(".")` in `go run ./gen`, `shape.Config("..")` in its test). A glob that matches nothing fails. |
| `Output` | `string` | required | Folder the files are written to. |
| `Package` | `string` | base name of `Output` | Go package name of the generated code; needed when `Output` is no such name (`cmd-list`). |
| `Scalars` | `map[string]string` | `{}` | Flag kind per custom scalar: one of `commandspec.ScalarKinds` (`ArgString`, `ArgInt`, `ArgFloat`, `ArgBool`, `ArgTime`, `ArgDate`, `ArgJSON`). `ArgInt` takes any whole number, `ArgTime` RFC 3339, `ArgDate` a day: `{"Date": commandspec.ArgDate}` ([time or date](../choosing/commands-time-arguments.md)). Any other is a string flag; a name the schema lacks fails. |
| `Naming` | `commandgen.Naming` | kebab case | How names become command and flag names. |
| `InputObjects` | `commandgen.InputObjects` | one flag per field | How input-object arguments become flags. `Naming` and `InputObjects` act before the first hook, so a hook that wants other flag names sets `Arg.Flag`. |
| `Flags` | `map[string]commandspec.FlagSetting` | the defaults | The app's [translation flag](#translation-flags) settings, the same value it passes to `Mount` as `Options.Flags` (`commands.FlagName` is this type). The generated `llms.txt` and the summary's clash notes use it; refused as `Mount` refuses it. |
| `ClashPrefix` | `string` | `cli-` | The app's `Options.ClashPrefix`, for the same reason. |

| `Naming` field | Default | Meaning |
|---|---|---|
| `Command func(op *Operation) string` | the field in kebab case (`set-variable`) | The command's name; words separated by spaces make groups (`"var set"`). |
| `Flag func(name string) string` | kebab case (`--user-id`) | The flag of an argument or input field, applied to each dash-separated part. |

| `InputObjects` field | Default | Meaning |
|---|---|---|
| `Flatten *int` | 1 | How many levels get a flag per field; deeper objects and lists of objects go through the whole-object flag ([checked](#list-wide-settings) before sending). `commandspec.Ptr(0)` leaves only that flag (`c.Whole("input")`). |
| `Prefix bool` | false | Put the argument's name before every field's flag (`--input-title`). Without it (`--title`) a field has the prefix only where its flag would clash (`--filter-limit`), with a note. |
| `WholeFlag string` | `<arg>-json` | The flag that takes the whole object as JSON; `<arg>` is the argument's flag name. |

`commandgen.GroupVerb(verbs...)` is a ready `Naming.Command` that names commands "noun verb": a verb at the start or end of the field is the verb and the rest, made singular, the group (`createTodo` is `todo create`, `todosConnection` is `todo list`). A verbless query is `noun list` or `noun get`; a verbless mutation keeps its kebab-case name. Default verbs: `commandspec.DefaultVerbs`.

A name `Naming` gives that is taken (by another command, a group or a built-in) becomes the field in kebab case, then with its kind, then a number, with a note. A name a hook sets never changes: a clash fails.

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

`Hook(func(m *commandgen.Model) error)` changes the model before the code is written, in order; an error stops generation. `Model` embeds `*commandspec.List`: every [list-wide setting](#list-wide-settings) and `m.Commands` (sorted by name after the hooks) are fields. `m.Package` is the Go package name and `m.Schema` the parsed `*ast.Schema`.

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
| `m.FillAll(arg, value)` | `Fill` on every command that has the argument; none is an error. |
| `m.Positional(c, "key", "files...")` | Take arguments by position, in this order (help, `describe` and `llms.txt` show it); each keeps its flag as a second way in (the word or the flag, not both: exit 2; [switches](input.md#words-and-switches)). A name ending in `...` is a list and must be last. |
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

| Field | Set by the generator to | Meaning |
|---|---|---|
| `Name` | `Naming.Command` | Full command path (`"var set"`). |
| `Aliases` | `[]` | Other names (`[]string{"ls"}`); each one word, in the command's group. |
| `Kind` | `query` or `mutation` | `custom` for a command written in Go. |
| `Field` | the root field | The operation sent. |
| `Summary` | first sentence of the schema description, else built from the name ("Create a todo", "List todos") | One line in help. A deprecated operation says so. |
| `Doc` | the schema description | Long help. |
| `Examples` | none | Shown in `--help`, `describe` and `llms.txt`. |
| `Hidden` | false | Callable, but only `describe --json` shows it. A group of hidden commands is hidden too. |
| `Sensitive` | false | `Request.Sensitive` tells the sender not to log the answer. |
| `Returns` | the field's type | Shown by `describe`. |
| `List` | true for a list answer | Tables, NDJSON. |
| `Document` | `query($a: T) { field(a: $a) { selection } }` | The document sent; a hook's own is validated against the schema and must keep `{ <SelectPlaceholder> }` ([why](hooks.md#pitfalls)). |
| `SelectPlaceholder` | the item selection | What `--select` replaces; set with `m.Select`. |
| `Args` | one per argument | See [argument fields](#argument-fields). |
| `Values` | values its arguments use | Values the command reads (their flags are added). |
| `Confirm` | nil | `&commandspec.Confirm{Message: "Delete todo {id}?"}` asks before running (default `Run <command>?`). `When` (jq over the variables and defaults, [checked](#checks-after-the-hooks); failing when run is exit 1, `internal`) or `If` (a Go `func(vars map[string]any) bool`, wins) asks only when true ("May ask" in `llms.txt`). `{name}`: [placeholders](hooks.md#step-5--ask-before-data-is-lost). `Match: "id"` asks for that argument's value typed back; `--yes` does not skip it, `--confirm <value>` answers it without a terminal (a string, int or enum; no secret, list or file). An added command takes only `Message`, asked before its handler. |
| `Output` | default columns for a list of objects | `Default` (format), `FormatFlag` and `FormatShort` (an extra flag that sets `-o`), `Formats` (allowed names), `Define` (formats for this command only), `Columns`, `From` (jq to the list a table shows). |
| `Secrets` | `mask` | `commandspec.SecretsMask` or `SecretsShow` for this command's secret answer fields. |
| `SecretPaths`, `SecretWhen`, `SelectSecrets` | computed after the hooks | From `m.Secrets`. |
| `Answer` | computed likewise | Selected lists and custom scalars, to check answers. |
| `Paging` | nil | Set with `m.Page`. |
| `NoFlags` | none | Translation flags (by default name, `commandspec.FlagJQ`...) the runner does not add here. |
| `Custom` | nil | Makes it a [custom command](#custom-commands). |

`commandspec.Columns("key", "updatedAt", "USER=.user.name")` builds table columns (`commandspec.Column{Title, Path, Func, Width}`) from field names (`updatedAt` is titled `UPDATED`), jq paths or `TITLE=.path`. A computed cell is a Go function: `commandspec.ColumnFromFunc("ENVIRONMENTS", columns.Environments)` with a `func(row map[string]any) string`. Like `Confirm.If`, it must be an exported top-level function of an importable package (not `main`, not a closure): the generator writes a reference; two packages of one name fail. A replaced `header` template must import `.Imports`.

## Argument fields

`commandspec.Arg`: one per GraphQL argument and flattened input field, plus the whole object as JSON:

| Field | Set by the generator to | Meaning |
|---|---|---|
| `Name` | the argument (`key`), or `input.title` for a field | Used by `c.Arg`, hooks and `--dry-run`. |
| `Var`, `Field` | the variable and the input field path | Where it goes. |
| `Type`, `Kind`, `List` | from the schema and `Config.Scalars` | The flag's kind: `string`, `int`, `float`, `bool`, `enum`, `time`, `json`, `object`. |
| `Required` | non-null with no default | Missing: exit 2. Help says "required" when nothing else covers it (`a.Needed()`). On a whole-object flag (kind `object`): the object must be sent, by it or its field flags ("required: this flag or its field flags"); set only when no required field flag says so. |
| `Needs` | the required fields no flag of their own gives | On an input object or list of them: paths with `[]` per list level (`owner.name`, `phones[].number`; `[].sku` in a list argument), at every depth. Help, `describe --json` and `llms.txt` say "must hold ...", under an optional object "when `auth.tls` is given". A call lacking one is exit 2 (`needs input.phones[1].number: give it in --input-json`). Not an object a required field flag already sends. At most 64 are named; all are checked. |
| `Items` | from the schema | On a list of lists of scalars or enums (kind `json`): how its innermost value is read. |
| `Default`, `SendDefault` | the schema default, not sent | A default a hook sets is sent when the flag is not given (`SendDefault`), read as the flag's text (`7d` at each run); one the flag would refuse fails generation. A `Required` argument's is always sent. Help shows both. |
| `Choices` | enum values | The only values taken, by every way in. Not for a bool, JSON or a file. |
| `Flag`, `Short` | `Naming.Flag` of the name | The flag and its one-letter alias; `""` is none. |
| `Positional`, `Variadic` | 0 | Set with `m.Positional`. |
| `Secret` | false | Read only from `--<flag>-stdin` or a no-echo prompt; a single, non-positional string, JSON or input-object argument. With `c.Whole("input").Secret = true` a whole object's JSON comes only from `--input-json-stdin`, its field flags are dropped (with a note) and its required fields join `Needs`. An input object with a secret field (`c.Arg("input.password").Secret = true`) refuses that field in inline JSON: stdin (`--input-json -`), a file or `--password-stdin` gives it. |
| `File` | false | The flag takes a path (`-` for stdin) and sends the file's text. |
| `Bool` | nil | A bool flag mapped to two strings: `&commandspec.BoolMap{Flag: "replace", True: "replace", False: "merge"}`. |
| `Invert` | nil | A bool flag sending the opposite: `&commandspec.Invert{Flag: "preview"}` sends `apply: false`. |
| `Source` | nil | A value (`{Value: "workspaceId"}`) or lookup (`{Resolve: "environmentId"}`) that fills it. |
| `HiddenFlag` | false | The flag is not in help (a lookup's override). |
| `Global` | set after the hooks | On a paged command, the page-size argument whose flag would be `--limit` takes the runner's `--limit`. |
| `Doc` | the schema description | Flag help. |

Input objects flatten without the argument's prefix (`--text`); a field whose flag would clash keeps it (`--filter-limit`), with a note. Field flags override the whole-object flag. Of two flags with one name the later gets its own or a number. An argument named `help` is `--arg-help`.

## List-wide settings

The rest of `commandspec.List`, defaults filled in before the hooks run.

| Field | Default | Meaning |
|---|---|---|
| `App.Name` | `""` (the root's name at `Mount`) | Shown by `describe` and `llms.txt`; `[a-z][a-z0-9-]*`. `llms.txt` is written only when set. |
| `App.Summary` | `""` | One line for `describe` and `llms.txt`. |
| `Groups` | none | Group aliases: `map[string][]string{"var": {"vars"}}`. |
| `GroupSummaries` | "Commands for <word>" | A group's line in help, `describe` and `llms.txt`: `map[string]string{"var": "Read and set variables"}`. |
| `ListVerb` | `""` (`list`) | The verb a bare group (`acme todo`) runs. |
| `Inputs` | from the schema | Input object types the arguments reach, with their fields. At every depth, an unknown field, a wrong kind, a required field left out, `null` or an empty ID where the type takes none is exit 2. |
| `Flags.Lists.Comma` | `enums` | A list flag repeats (`--tag a --tag b`); which also split at commas: `enums`, `all`, `none`. |
| `Flags.Enums.CaseInsensitive` | true | `--role admin` is `ADMIN`. |
| `Flags.Time.Relative` | true | Time and date arguments take ages: `7d` ago, `+7d` ahead. |
| `Flags.FileRef` | `@` | `@path` reads a file in JSON flags and file arguments only; `""` turns it off. |
| `Output.Default.TTY` | table for lists, json otherwise | Format on a terminal. |
| `Output.Default.Pipe` | `json` | Format in a pipe (compact). |
| `Output.Pretty` | `tty` | Indent JSON on a terminal; `always` or `never`. |
| `Output.Unwrap` | true | Print the root field's value; off, JSON and YAML keep the field's name around it. |
| `Output.ListStream` | true | `--all` in a pipe without `--jq`: NDJSON, not one array. |
| `Output.Table.MaxColumns` | 8 | Most default columns; a hook's columns are not cut. |
| `Output.Table.Time` | `relative` | Times in tables: `relative`, `local` or `rfc3339`. |
| `Output.Formats` | none | Named [formats](#output-formats) for every command. |
| `Output.YAML` | true | Offer `-o yaml`. |
| `Secrets` | none, mask `••••••` | See [secrets](#secrets). |
| `Paging` | page size 100, at most 10000 items | See [paging](#paging). |
| `Errors` | code path `.extensions.code`, HTTP statuses mapped | See [errors](#errors). |
| `Hooks.Before`, `Hooks.After` | none | [Runner hooks](runner.md#hooks) per command. |
| `Agents.Describe` | true | Mount `describe`. |
| `Agents.LlmsTxt` | `llms.txt` | The generated agent page's file name (one nothing else is written to); `""` writes no file. `describe --llms` stays while `Agents.Describe` is on. |
| `Agents.RawAPI` | true | Mount `api graphql`. |
| `Values`, `Arguments` | none | See [values and lookups](#values-and-lookups). |

`commandspec.Ptr(v)` gives a pointer for the optional fields (`m.Output.ListStream = commandspec.Ptr(false)`).

## Values and lookups

Values (`m.Values`, filled with `m.Fill` and `m.FillAll`, from a flag, a `Default` or a `Fallback` query), list lookups (`m.Arguments` with a `Resolve`) and the app's `Options.Value` with `commands.Query` are in [Values and lookups](values.md).

## Output formats

`m.Output.Formats` (every command) and `Output.Define` (one command) add formats of the kinds `keyvalue`, `lines`, `template` and `go`: see [Output and secrets](output.md#step-5--add-formats-every-command-can-use), [one command's formats](output.md#step-6--give-one-command-formats-of-its-own) and [table columns](output.md#step-3--choose-table-columns).

## Secrets

Secret arguments: [argument fields](#argument-fields) (`Secret`). The summary hints at input objects whose fields look secret (`password`, `apiKey`, a `value` of a type so named, or a plain field, not an id, whose own or type's description calls it a secret) and that only the JSON flag would carry. Secret answer fields and the mask are in [Output and secrets](output.md#step-7--mark-secret-answer-fields); what agents rely on, in [Agents and scripts](agents.md#secrets).

## Paging

A hook pages a command with `m.Page`; the styles and `PagingSpec` are in [Paging](paging.md).

| Field of `m.Paging` | Default | Meaning |
|---|---|---|
| `Relay`, `Cursor`, `Offset` | the [styles](paging.md#styles) table | The names each style is recognised by. |
| `PageSize` | 100 | What a paged run asks per page, capped by `Max`. |
| `MaxItems` | 10000 | Where a run without `--limit` stops: exit 11 (`paging_capped`) when more follow. |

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

Matching order: `Exact`, `Segment`, the longest `Prefix`, then `GRAPHQL_VALIDATION_FAILED` as exit 9 (`schema_mismatch`), the HTTP status (when no map named the code), then exit 1. With `commands.HTTPSender` a non-GraphQL error body keeps its code, so the maps apply. A mapping to an exit code that is neither a base code nor named in `Exits` fails generation.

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
| `Mode` | `add` (a new command; takes `Positional` and `Flags`, not `Args`), `replace` or `wrap` (on a generated command only). |
| `Positional` | The words a new command takes, in order, shown upper-case in help (`ID`); more words are refused (exit 2) unless `MoreArgs` or `Passthrough`. |
| `MoreArgs` | A new command takes any number of words after its `Positional` ones. |
| `Flags` | `map[string]*CustomFlag{Type (string, bool, int, strings, duration), Doc, Short, Required, Choices}`. The runner refuses a run without a `Required` flag or with a value outside `Choices` (exit 2) before the handler runs, completes `Choices` in the shell, and splits a `strings` value at commas as `Flags.Lists.Comma` says. |
| `Passthrough` | Everything after `--` is handed over untouched. |

A custom command's `Values` lists the values it reads, so their flags are added.

## Templates

The code is rendered with `text/template` from the built-in `template/commands.tmpl`. `Templates(texts...)` parses more after it:

- A `{{define}}` of a built-in block replaces it: `header` (generated-code line, package, imports), `list`, `settings`, `command`, `arg`.
- A `{{define "names_gen.go"}}` (named like a file) is rendered with the Model and written to `Output` itself. A `.go` file is gofmt'd and must start with `// Code generated by gqlkit commandgen. DO NOT EDIT.`

Templates also have `lit` (any value as a Go literal), `field "Name" .Value` (`Name: <literal>,`, nothing for a zero value) and `fieldAny`.

A failing template, any other block no template calls, text outside a block and Go that does not parse fail generation.

## The generated code

`Output/commands_gen.go` holds one function, `List() *commandspec.List`, which builds a new list on each call: every setting with its defaults and one `&commandspec.Command{...}` per command. Beside it is `Output/llms.txt` (when `App.Name` and `Agents.LlmsTxt` are set). [The freshness test](runner.md#the-start-up-check-and-the-freshness-test) keeps both current.

## The summary

`Summary` says what the generator decided; `Summary.Text()` renders it ([an example](paging.md#the-summary)).

| Part | Lists |
|---|---|
| `Paged` | Paged commands and their style. |
| `Unpaged` | List-like queries left unpaged. |
| `Hints` | What a hook could switch on (`paging`, `table`, `confirm`, `secret`, `scalar`); a hint disappears once acted on. |
| `Notes` | Renamed flags or commands, names `Naming` gave verbless fields of two or more words (`daily-report get`), API arguments that keep a translation flag's name, skipped subscriptions. |
| `Changes` | From `Generate`: what scripts may trip on since the list in `Output`: commands, aliases, flags and short forms gone or added; flags and `--input-json` fields now required; types, values, defaults, positions, confirmations, formats, paging; answer fields gone. |

## Checks after the hooks

After the last hook the generator fills defaults and checks the list; a problem fails `Generate`, naming the command:

- names: two commands, aliases or a built-in on one path; a command that is also a group; an alias in another group; a word a shell reads for itself;
- flags: one a hook named that the command already has (two the generator chose are renamed, with a note), a short form used twice, without its flag or not one letter, `help` or `-h` taken;
- positions: a gap, a positional or [flag-filled](values.md#pitfalls) secret;
- documents: every one is valid; a command's answers its `Field`, takes the variable of each argument and needs no other;
- arguments: what one sends (`Kind`, `List`, `File`, `Bool`, `Invert`, `Choices`) fits its type, as does what a lookup picks; `Field` names an input field; a required one can be given (unless `Hidden`);
- lookups: `Pick` reads one plain value the query selects, values give the variables it needs, `NotFound` names `Uses`;
- paging: the document selects what `Items`, `Next`, `HasNext` and `TotalPages` read, each of the right kind, as are the arguments named;
- what `Confirm.When` reads: a variable, input field or enum value the command lacks, or a comparison with a value of another kind (keys jq builds are not checked);
- what `Output` reads: a column, `From`, `Path`, `Key`, `Value` or template field the document does not select (a note where an after hook or a wrapper may add it; for `Output.Formats`, one no command has);
- the closed sets (`commandspec.ValidateList`): kinds, sources, format kinds, paging styles, `NoFlags` names, exit codes, secrets modes, custom modes and flag types;
- custom commands: `replace` and `wrap` only on a generated command, no `Positional` or `Passthrough` on a wrap;
- jq paths and templates parse (`choices` is hinted `.choices`); `Hooks` globs and `ListVerb` name a command (`CheckGlobs`); file names have no folder.

A misspelt `NoFlags` name in the shaping example ([`go run ./gen -mistake bad-noflag`](hooks.md#try-it)):

```
gen: commandgen: command report sales: NoFlags: "dryrun" is not one of output, json, jq, select, all, limit, yes, confirm, dry-run, show-secrets, no-headers
```

## Require help text

`commandgen.RequireHelp()` fails generation when a visible group or command has no summary or a command shows a flag, positional argument or custom flag with no help, naming each:

```console
$ go run ./gen -mistake no-help
gen: commandgen: RequireHelp: 1 without help (describe it in the schema, or set Doc, Summary or GroupSummaries in a hook):
  widget import: --file has no help
exit status 1
```

Fix it in the schema or with `a.Doc` / `CustomFlag.Doc` in a hook. Hidden commands, filled arguments, hidden flags, `--<flag>-stdin` and the global `--limit` are not checked. `commandgen.MissingHelp(list)` returns the same list.

## Translation flags

The flags the runner adds (`-o`, `--json`, `--jq`, `--select`, `--dry-run`, `--all`, `--limit`, `--yes`, `--confirm`, `--show-secrets`, `--no-headers`), where each appears, the API arguments that keep their names, and renaming them with `Options.Flags` and the same `Config.Flags`: [Translation flags](flags.md).

## Precedence

For values and arguments, see [Values and lookups](values.md#precedence). The output format is the one `FormatFlag`, `-o` or `--json` names (two naming different formats: nothing is sent and it is exit 2); with none: the command's `Output.Default`; else the list's `Output.Default.TTY` or `.Pipe`.

## Try it

The shaping example, whose tests check every output quoted here and in [the guide](hooks.md):

```console
$ cd examples/commands/shaping
$ go run ./gen
paged: none (nothing is paged unless a hook says so)
not paged (fetched once, as the server answers):
  widget ls (widgets)
hints (nothing changed; a hook can switch these on):
  reset-demo: resetDemo looks destructive; ask before it runs in a hook: c.Confirm = &commandspec.Confirm{}
$ grep -n 'Confirm:\|Hidden:\|NoFlags:' cmdlist/commands_gen.go
81:				NoFlags: []string{"jq", "json"},
90:				Hidden:   true,
126:				Confirm: &commandspec.Confirm{Message: "Archive every {color} widget?", When: ".olderThanDays == 0"},
252:				Confirm: &commandspec.Confirm{Message: "Delete widget {id} and the orders that name it?", If: shape.ForcedDelete, Match: "id"},
```

A hook's setting is a plain field there, a Go function (`shape.ForcedDelete`) an import. `go run ./gen -bare` summarises the config before any hook.

## Pitfalls

- **`llms.txt` with other flag settings than `Mount`'s** describes another app: pass the variable `Mount` gets, not a copy ([why](flags.md#share-the-flag-settings-with-mount)).
- **`Generate` writes, `Build` does not.** Only the freshness test notices a `cmdlist/` that no longer matches the hooks, so keep it in every app's tests.

## Related

- [Shape the generated commands](hooks.md), step by step; [Getting started](getting-started.md).
- [Paging](paging.md), [Values and lookups](values.md), [Output and secrets](output.md).
- [The runner in Go](runner.md), [Translation flags](flags.md), [Agents and scripts](agents.md).
