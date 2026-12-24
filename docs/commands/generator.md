# Generator reference

`commandgen.Generate` (package `github.com/ubgo/gqlkit/gqlkit/pkg/commandgen`) reads a GraphQL schema and writes Go code that builds the command list your app hands to `commands.Mount`. Call it from `gen/main.go` (`go run ./gen`). Learn the hooks: [Shape the generated commands](hooks.md).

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

`Generate(cfg, options...) (*Summary, error)` builds one command per Query and Mutation field, runs the options, checks the result and writes the files. `Build(cfg, options...) (*Result, error)` writes none (`Result.Model`, `Result.Files`, `Result.Summary`).

Nothing is switched on from names: a `delete` mutation is not confirmed, a `password` argument not secret, a connection not paged, until a hook says so. What the generator recognises (`HintConfirmVerbs`, `commandspec.SecretName`) is a [hint](#the-summary).

## Config

| Field | Type | Default | Meaning |
|---|---|---|---|
| `Schema` | `[]string` | required | SDL files, as doublestar globs (`schema/**/*.graphql`), relative to the current folder (`shape.Config("..")` in the shaping test). One that matches nothing fails. |
| `Output` | `string` | required | Folder of the generated files. |
| `Package` | `string` | base name of `Output` | Go package name of the generated code; needed when that is no such name (`cmd-list`). |
| `Scalars` | `map[string]string` | `{}` | Flag kind per custom scalar: one of `commandspec.ScalarKinds` (`ArgString`, `ArgInt`, `ArgFloat`, `ArgBool`, `ArgTime`, `ArgDate`, `ArgJSON`). `ArgString` takes text only, `ArgInt` any whole number, `ArgTime` RFC 3339, `ArgDate` a day: `{"Date": commandspec.ArgDate}` ([time or date](../choosing/commands-time-arguments.md)). One not named is a string flag, any JSON in JSON; a name the schema lacks fails. |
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

`commandgen.GroupVerb(verbs...)` is a ready `Naming.Command` that names commands "noun verb": a verb at the start or end of the field is the verb and the rest, made singular, the group (`createTodo` is `todo create`, `todosConnection` is `todo list`; an odd plural is read as the word the schema has). A verbless query is `noun list` or `noun get`; a verbless mutation keeps its kebab-case name. Default verbs: `commandspec.DefaultVerbs`.

A taken name (another command, a group or a built-in has it) becomes the field in kebab case, then with its kind, then a number, with a note; `c.Name` says so only after the hooks. A hook's never changes: a clash fails.

## Filters

| Option | Meaning |
|---|---|
| `Filter(func(op *Operation) bool)` | Keep the operations it returns true for. With several, all must. |
| `FilterArgs(func(op *Operation, arg *ast.ArgumentDefinition) bool)` | Keep the arguments it returns true for. A dropped argument has no flag and is not sent (the server's default applies). Dropping a required argument with no default fails. |
| `FilterFields(func(typ *ast.Definition, field *ast.FieldDefinition) bool)` | Keep the fields it returns true for in generated selections and default columns. `--select`, or [paging](paging.md) that reads it, still asks for a dropped field. |

| `Operation` field | Meaning |
|---|---|
| `Name` | The root field (`setVariable`). |
| `Kind` | `commandspec.KindQuery` or `KindMutation`. Subscriptions never become commands. |
| `Field` | The schema's `*ast.FieldDefinition`. |
| `ListLike` | The answer is a list, a connection or a recognised page shape. |
| `Paging` | The paging style the answer looks like (`relay`, `cursor`, `offset`), or `""`. A hint only. |

## Hooks and the Model

`Hook(func(m *commandgen.Model) error)` changes the model before the code is written, in order; an error stops generation. `Model` embeds `*commandspec.List`: every [list-wide setting](#list-wide-settings) and `m.Commands` (sorted by name after the hooks) are fields. `m.Package` is the Go package name and `m.Schema` the parsed `*ast.Schema`.

| Method | Does |
|---|---|
| `m.Field(field)` | The command generated from a root field, or nil. `m.Query(field)` and `m.Mutation(field)` pick one kind, for a query and a mutation of one name. |
| `m.Edit(field, func(c) error)` | Changes that command; fails naming a field without one (a nil `m.Field` panics). |
| `m.Rename(field, "todo page")` | Names that command. |
| `m.Command(name)` | The command the summary prints by that name (`"var set"`, a clash's `"api-query"`), or nil. |
| `m.Operation(c)` | The `*Operation` a command came from (nil for one a hook added). |
| `m.Add(c)`, `m.Remove(c)` | Add (usually custom) or take out. |
| `m.Page(c, commandspec.PagingSpec{...})` | Page a command; see [Paging](paging.md). |
| `m.Select(c, "id key value")` | Set the item selection (printed by default, replaced by `--select`); for a paged or connection answer, one item's selection (unpaged, `nodes { id }` works too). `""` restores the default. |
| `m.Fill(c, arg, value)` | Filled by the app, with no flag (a secret keeps `--<argument>-stdin`): its value comes from the named [value](#values-and-lookups), added to `m.Values` with no flag when missing. |
| `m.FillAll(arg, value)` | `Fill` on every command that has it; none is an error. |
| `m.Positional(c, "key", "files...")` | Take arguments by position, in this order; each keeps its flag too (word or flag, not both: exit 2; [switches](input.md#words-and-switches)), unless [the name is taken](flags.md#the-apis-own-arguments-keep-their-names). A last list takes every word left (`...` optional). |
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
| `Summary` | first sentence of the schema description, else built from the name ("Create a todo", "List todos") | One line in help; a deprecated operation says so. |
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
| `Confirm` | nil | `&commandspec.Confirm{Message: "Delete todo {id}?"}` asks before running (default `Run <command>?`). `When` (jq over the variables and defaults, [checked](#checks-after-the-hooks); failing when run is exit 1, `internal`) or `If` (a Go `func(vars map[string]any) bool`, wins) asks only when true ("May ask" in `llms.txt`). `{name}`: [placeholders](hooks.md#step-5--ask-before-data-is-lost). `Match: "id"` asks for that argument's value; `--yes` does not skip it, `--confirm <value>` answers it without a terminal (a string, int or enum; no secret, list or file). An added command takes only `Message`, asked first. |
| `Output` | default columns for a list of objects | `Default` (format), `FormatFlag` and `FormatShort` (an extra flag that sets `-o`), `Formats` (allowed names), `Define` (formats for this command only), `Columns`, `From` (jq to the list a table shows). |
| `Secrets` | `mask` | `commandspec.SecretsMask` or `SecretsShow` for this command's secret answer fields. |
| `SecretPaths`, `SecretWhen`, `SelectSecrets` | computed after the hooks | From `m.Secrets`. |
| `Answer` | computed likewise | Selected lists and custom scalars, to check answers. |
| `Paging` | nil | Set with `m.Page`. |
| `NoFlags` | none | Translation flags (by default name, `commandspec.FlagJQ`...) the runner does not add here. |
| `Custom` | nil | Makes it a [custom command](#custom-commands). |

`commandspec.Columns("key", "updatedAt", "USER=.user.name")` builds columns (`commandspec.Column{Title, Path, Func, Width}`) from field names (`updatedAt` is titled `UPDATED`) or jq, with `TITLE=` before either. A computed cell is a Go function: `commandspec.ColumnFromFunc("ENVIRONMENTS", columns.Environments)` with a `func(row map[string]any) string`. Like `Confirm.If`, it is an exported top-level function of an importable package (not `main`, no closure), as the generator writes a reference; two packages of one name fail. A replaced `header` template must import `.Imports`.

## Argument fields

`commandspec.Arg`: one per GraphQL argument and flattened input field, plus the whole object as JSON:

| Field | Set by the generator to | Meaning |
|---|---|---|
| `Name` | the argument, or `input.title` for a field | Used by `c.Arg`, hooks and `--dry-run`. |
| `Var`, `Field` | the variable and the input field path | Where it goes. |
| `Type`, `Kind`, `List` | from the schema and `Config.Scalars` | The flag's kind: `string`, `int`, `float`, `bool`, `enum`, `time`, `date`, `json`, `object`. |
| `Required` | non-null with no default | Missing: exit 2. Help says "required" when nothing else covers it (`a.Needed()`). On a whole-object flag (kind `object`): it or a field flag must send the object. |
| `Needs` | the required fields no flag of their own gives | On an input object or list: paths at every depth, `[]` per list level (`phones[].number`; `[].sku` in a list argument). Help, `describe --json` and `llms.txt` say "must hold ...", under an optional object "when `auth.tls` is given". A call lacking one is exit 2 (`needs input.phones[1].number`). At most 64. |
| `Items` | from the schema | On a list of lists of scalars or enums (kind `json`): how an innermost value is read. |
| `Default`, `SendDefault` | the schema default, not sent | A hook's default is sent without the flag (`SendDefault`), read as its text (`7d` at each run, JSON for a JSON argument); one the flag refuses, or not UTF-8, fails generation. A `Required` argument's is always sent. Help shows both, a field's [as its object's default gives it](input.md#what-a-flag-left-out-means). |
| `Choices` | enum values | The only values taken, by every way in, in any case. Not for a bool, JSON, a file or a secret. |
| `Flag`, `Short` | `Naming.Flag` of the name | The flag and its one-letter alias; `""` is none. |
| `Positional`, `Variadic` | 0 | Set with `m.Positional`. |
| `Secret` | false | Read only from `--<flag>-stdin` or a no-echo prompt; a non-positional string, JSON, input object or list of them. With `c.Whole("input").Secret = true` an object's JSON comes only from `--input-json-stdin`, its field flags go (with a note) and its required fields join `Needs`. A secret field (`c.Arg("input.password").Secret = true`) is refused in inline JSON: stdin (`--input-json -`), a file or `--password-stdin` gives it. |
| `File` | false | Takes a path (`-`: stdin), sends the file's text. Not with `Secret`: pipe the file (`--key-stdin < server.pem`). |
| `Bool` | nil | A switch (not on a list) for two strings of its `Choices`: `&commandspec.BoolMap{Flag: "replace", True: "replace", False: "merge"}`. |
| `Invert` | nil | A bool flag sending the opposite: `&commandspec.Invert{Flag: "preview"}` sends `apply: false`. |
| `Source` | nil | A value (`{Value: "workspaceId"}`) or lookup (`{Resolve: "environmentId"}`) that fills it, with its own text beside a `Bool` or `Invert` (`merge`). |
| `HiddenFlag` | false | Not in help (a lookup's override). |
| `Global` | set after the hooks | A paged command's page-size argument whose flag would be `--limit` takes the runner's `--limit`. |
| `Doc` | the schema description | Help. |

Input objects flatten without the argument's prefix (`--text`); a clashing field keeps it (`--filter-limit`), with a note. Field flags override the whole-object flag. Of two same-named flags the later is renamed. An argument `help`: `--arg-help`.

## List-wide settings

The rest of `commandspec.List`, defaults set before the hooks.

| Field | Default | Meaning |
|---|---|---|
| `App.Name` | `""` (the root's name at `Mount`) | Shown by `describe` and `llms.txt`; `[a-z][a-z0-9-]*`. `llms.txt` is written only when set. |
| `App.Summary` | `""` | One line for `describe` and `llms.txt`. |
| `Groups` | none | Group aliases: `map[string][]string{"var": {"vars"}}`. |
| `GroupSummaries` | "Commands for <word>" | A group's line in help, `describe` and `llms.txt`: `map[string]string{"var": "Read and set variables"}`. |
| `ListVerb` | `""` (`list`) | What a bare group (`acme todo`) runs. |
| `Inputs` | from the schema | The arguments' input object types, with their fields. At every depth, an unknown field, a wrong kind, a required field left out, `null` or an empty ID where the type takes none is exit 2. |
| `Flags.Lists.Comma` | `enums` | A list flag repeats (`--tag a --tag b`); which also split at commas: `enums`, `all`, `none`. |
| `Flags.Enums.CaseInsensitive` | true | `--role admin` is `ADMIN`; `Choices` too. |
| `Flags.Time.Relative` | true | Time and date arguments take ages: `7d` ago, `+7d` ahead. |
| `Flags.FileRef` | `@` | `@path` reads a file in JSON flags and file arguments only; `""` turns it off. |
| `Output.Default.TTY` | table for lists, json otherwise | Format on a terminal. |
| `Output.Default.Pipe` | `json` | Format in a pipe (compact). |
| `Output.Pretty` | `tty` | Indent JSON on a terminal; `always` or `never`. |
| `Output.Unwrap` | true | Print the root field's value; off, JSON and YAML keep the field's name around it. |
| `Output.ListStream` | true | `--all` in a pipe without `--jq`: NDJSON, not one array. |
| `Output.Table.MaxColumns` | 8 | Most default columns; a hook's columns are not cut. |
| `Output.Table.Time` | `relative` | Times in tables: `relative`, `local` or `rfc3339`. |
| `Output.Formats` | none | [Formats](#output-formats) for every command. |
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

Secret arguments: [argument fields](#argument-fields) (`Secret`). The summary hints at input fields that look secret (`password`, `apiKey`, a `value` of a type so named, or a plain field, not an id, described as a secret) and have no flag. Secret answer fields and the mask are in [Output and secrets](output.md#step-7--mark-secret-answer-fields); what agents rely on, in [Agents and scripts](agents.md#secrets).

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
| `CodePath` | `.extensions.code` | jq path of the code in a GraphQL error, read over all the server sent of it: `.code` beside `message` works. |
| `Exact` | none | Code to exit: `{"record.not_found": 5}`. |
| `Segment` | none | One `.`-separated part: `{"NOT_FOUND": 5}` matches `todo.NOT_FOUND`, not `TODO_NOT_FOUND`. |
| `Prefix` | none | `{"auth.": 3}`; the longest prefix wins. |
| `HTTP` | `401`: 3, `403`: 4, `404`: 5, `409`: 6, `429`: 7, `5xx`: 8 | Exit per HTTP status of a non-GraphQL answer. |
| `Exits` | none | Names of the app's exit codes, 64 to 113: `{"70": "key_expired"}`. |
| `Messages` | none | Code to a friendlier message; `{message}` keeps the server's text. |

Matching order: `Exact`, `Segment`, the longest `Prefix`, then `GRAPHQL_VALIDATION_FAILED` as exit 9 (`schema_mismatch`), the HTTP status (when no map named the code), then exit 1. With `commands.HTTPSender` a non-GraphQL error body keeps its code whatever `CodePath` is, so the maps apply. A mapping to 0, or to a code neither base nor named in `Exits`, fails generation.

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

`text/template` renders the built-in `template/commands.tmpl`; `Templates(texts...)` parses more after it:

- `{{define}}` of a built-in block replaces it: `header` (generated-code line, package, imports), `list`, `settings`, `command`, `arg`.
- A `{{define "names_gen.go"}}` (named like a file) is rendered with the Model and written to `Output` itself. A `.go` file is gofmt'd and must start with `// Code generated by gqlkit commandgen. DO NOT EDIT.`

Templates also have `lit` (any value as a Go literal), `field "Name" .Value` (`Name: <literal>,`, nothing for a zero value) and `fieldAny`.

A failing template, any other block no template calls, text outside a block and invalid Go fail generation.

## The generated code

`Output/commands_gen.go` holds one function, `List() *commandspec.List`, new on each call. Beside it is `Output/llms.txt` (when `App.Name` and `Agents.LlmsTxt` are set). [The freshness test](runner.md#the-start-up-check-and-the-freshness-test) keeps both current.

## The summary

`Summary` says what the generator decided; `Summary.Text()` renders it ([an example](paging.md#the-summary)).

| Part | Lists |
|---|---|
| `Paged` | Paged commands and their style. |
| `Unpaged` | List-like queries left unpaged. |
| `Hints` | What a hook could switch on (`paging`, `table`, `confirm`, `secret`, `scalar`), gone once acted on. Its line of Go works as is, or it says why none would. |
| `Notes` | Renamed flags and commands, names given to verbless fields of two or more words (`daily-report get`), API arguments that keep a translation flag's name, commands with only `__typename` to select, skipped subscriptions, files no longer generated. |
| `Changes` | From `Generate`: what changed since the list in `Output`, once per command or app setting: first what may break a script (`Breaks`: names gone, runner flags renamed or off, inputs now required, other types, values, defaults, lookups, positions, confirmations, formats (a table's columns by title), paging, exit codes; answer fields gone, retyped, nullable, masked or unmasked), then additions, a second way to give an argument and wider types. Not compared: facts an older list lacks, help texts, your Go code. |

## Checks after the hooks

Each fails `Generate`:

- names: two commands, aliases or built-ins (`help`, `completion`), or a command and a group, on one path; an alias in another group; a word shells read for themselves;
- flags: one a hook named that the command has (the generator renames its own, with a note), a short form twice, flagless or not one letter, `help` or `-h` taken;
- positions: a gap, a positional or [flag-filled](values.md#pitfalls) secret;
- documents: each is valid and one operation; a command's answers its `Field`, takes each argument's variable, needs none a run may not send;
- arguments: what one sends (`Kind`, `List`, `File`, `Bool`, `Invert`, `Choices`, `Default`) fits its type, as does a `Pick`; `Field` names an input field; a required one can be given, unless `Hidden`;
- lookups: one query; `Pick` reads one plain value the query selects, values give the variables it needs, `NotFound` names `Uses`;
- paging: the style has its parts, the document selects what `Items`, `Next`, `HasNext` and `TotalPages` read, of the right kind, as are the arguments;
- what `Confirm.When` reads: a variable, input field or enum value the command lacks, a comparison of two kinds (an ID or time is text; not keys jq builds), what never holds;
- what `Output` reads: a column with no `Path` or `Func`; a column, `From`, `Path`, `Key`, `Value` or template field the document lacks (a note where an after hook or wrapper may add it; in `Output.Formats`, one no command has);
- closed sets (`commandspec.ValidateList`): kinds, sources, format kinds, paging styles, `NoFlags`, exit codes, secrets modes, custom modes, flag types;
- custom commands: `replace` and `wrap` on a generated command, a wrap with no `Positional` or `Passthrough`;
- jq paths and templates parse (`choices` is hinted `.choices`), and `CodePath` can read something of an error; `Hooks` globs and `ListVerb` name a command (`CheckGlobs`); file names have no folder.

A misspelt `NoFlags` name ([`go run ./gen -mistake bad-noflag`](hooks.md#try-it)):

```
gen: commandgen: command report sales: NoFlags: "dryrun" is not one of output, json, jq, select, all, limit, yes, confirm, dry-run, show-secrets, no-headers
```

## Require help text

`commandgen.RequireHelp()` fails generation, naming each visible group or command with no summary and each flag, positional or custom flag shown with no help:

```console
$ go run ./gen -mistake no-help
gen: commandgen: RequireHelp: 1 without help (describe it in the schema, or set Doc, Summary or GroupSummaries in a hook):
  widget import: --file has no help
exit status 1
```

Fix it in the schema or with `Doc` in a hook. Not checked: hidden commands, flags, filled arguments, `--<flag>-stdin`, the global `--limit`. `commandgen.MissingHelp(list)` returns the same list.

## Translation flags

The flags the runner adds (`-o`, `--json`, `--jq`, `--select`, `--dry-run`, `--all`, `--limit`, `--yes`, `--confirm`, `--show-secrets`, `--no-headers`), where each appears, API arguments of the same name, and renaming with `Options.Flags` and `Config.Flags` alike: [Translation flags](flags.md).

## Precedence

Values and arguments: [Values and lookups](values.md#precedence). The output format is the one `FormatFlag`, `-o` or `--json` names (two naming different formats: exit 2, nothing sent); with none: the command's `Output.Default`; else the list's `Output.Default.TTY` or `.Pipe`.

## Try it

The shaping example (its tests check every output quoted here and in [the guide](hooks.md)):

```console
$ cd examples/commands/shaping
$ go run ./gen
paged: none (nothing is paged unless a hook says so)
not paged (fetched once, as the server answers):
  widget ls (widgets)
hints (nothing changed; a hook can switch these on):
  reset-demo: resetDemo looks destructive; ask before it runs in a hook: c.Confirm = &commandspec.Confirm{}
$ grep -n 'Confirm:\|Hidden:\|NoFlags:' cmdlist/commands_gen.go
83:				NoFlags: []string{"jq", "json"},
92:				Hidden:   true,
128:				Confirm: &commandspec.Confirm{Message: "Archive every {color} widget?", When: ".olderThanDays == 0"},
255:				Confirm: &commandspec.Confirm{Message: "Delete widget {id} and the orders that name it?", If: shape.ForcedDelete, Match: "id"},
```

A hook's setting is a plain field there, a Go function (`shape.ForcedDelete`) an import. `go run ./gen -bare` summarises the config without hooks.

## Pitfalls

- **`llms.txt` with other flag settings than `Mount`'s** describes another app: pass `Mount`'s variable, not a copy ([why](flags.md#share-the-flag-settings-with-mount)).
- **`Generate` writes, `Build` does not.** Only the freshness test notices a stale `cmdlist/`: keep it in every app's tests.

## Related

- [Shape the generated commands](hooks.md), step by step; [Getting started](getting-started.md).
- [Paging](paging.md), [Values and lookups](values.md), [Output and secrets](output.md).
- [The runner in Go](runner.md), [Translation flags](flags.md), [Agents and scripts](agents.md).
