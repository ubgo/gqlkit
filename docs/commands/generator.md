# Generator reference

Everything `gen/main.go` can set, and what is written from it. For a first program see [Getting started](getting-started.md); for hooks step by step, [Shape the commands](hooks.md). The packages are `github.com/ubgo/gqlkit/gqlkit/pkg/commandgen` and `.../pkg/commandspec`.

## Contents

- [The call](#the-call)
- [Config](#config)
- [Options](#options)
- [The model](#the-model)
- [Command fields](#command-fields)
- [Argument fields](#argument-fields)
- [Commands written in Go](#commands-written-in-go)
- [Settings of the whole list](#settings-of-the-whole-list)
- [Errors and exit codes](#errors-and-exit-codes)
- [What is generated, and where to read it](#what-is-generated-and-where-to-read-it)
- [The types](#the-types)
- [What fails the generation](#what-fails-the-generation)
- [Related](#related)

## The call

<!-- ds:block id=thecall-74qrwg3s -->
**main** · [`examples/commands/acme/gen/main.go:22-43`](../../examples/commands/acme/gen/main.go#L22-L43)

```go
func main() {
	sum, err := commandgen.Generate(config("."), options()...)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
	fmt.Print(sum.Text())
}

// options are acme's filter and hooks.
func options() []commandgen.Option {
	return []commandgen.Option{
		// node(id) is Relay plumbing, not a command anyone types.
		commandgen.Filter(func(op *commandgen.Operation) bool { return op.Name != "node" }),
		commandgen.Hook(app),
		commandgen.Hook(names),
		commandgen.Hook(behaviour),
		commandgen.Hook(inputs),
		commandgen.Hook(errorCodes),
	}
}

```
<!-- /ds:block hash=386881 -->

`Generate` reads the schema, runs the hooks, checks the result, compiles the new package in a temporary folder beside `Output` and only then replaces its own files there. With an error nothing changes. It needs the `go` command, and the library in your `go.mod` (`go get github.com/ubgo/gqlkit/gqlkit-commands`).

`Build` does the same without compiling and writing. It returns the model, the files and the summary, for [tests](hooks.md#when-a-hook-is-wrong).

`Summary.Text()` lists facts: what is paged or fetched once, which changes run without asking, what each `FillAll` fills, and what the generator settled by itself.

## Config

| Field | Default | What it is |
|---|---|---|
| `Schema` | required | The SDL files, as globs (`schema/**/*.graphql`). |
| `Output` | required | The folder of the generated package. |
| `Package` | the base name of `Output` | Its Go package name. |
| `Scalars` | none | How a custom scalar is read (an enum and GraphQL's own scalars are known): `"DateTime": commandspec.ArgTime`, `ArgDate`, `ArgJSON`, `ArgInt`, `ArgFloat`, `ArgBool` or `ArgString`. One without a kind is text on its flag, and any JSON inside an object. |
| `Naming.Command` | the field in kebab case | How an operation becomes a command's name. `commandgen.GroupVerb()` gives "noun verb" names: `createTodo` is `todo create`, a query for a list is `todo list`, any other query `todo get`. |
| `Naming.Flag` | kebab case | How one name of an argument's path becomes a flag; the parts are joined with `-`. |
| `InputObjects.Flatten` | 1 | How many levels of an input object get a flag per field. 0 leaves only the JSON flag. |
| `InputObjects.Prefix` | off | `--input-title` instead of `--title`. |
| `InputObjects.WholeFlag` | `<arg>-json` | The name of the flag that takes the whole object. |
| `Flags` | none | Rename, shorten or turn off the library's own flags ([how](flags.md)). |

## Options

| Option | What it does |
|---|---|
| `Filter(func(op) bool)` | Keeps the operations it returns true for. |
| `FilterArgs(func(op, arg) bool)` | Drops arguments: no flag, never sent. |
| `FilterFields(func(typ, field) bool)` | Drops fields from what the commands ask for; `--select` can still name them. |
| `Hook(func(m *Model) error)` | Changes the model. Hooks run in order. |
| `RequireHelp()` | Fails when a visible command, flag or group has no help text. |

## The model

A hook gets the `*Model`: the list of commands with every field open, `m.Schema` (the parsed schema), and these helpers.

| Call | What it does |
|---|---|
| `m.Query("todos")`, `m.Mutation("addTodo")`, `m.Field`, `m.Command("todo list")` | Find a command, or nil. `m.Field`, `m.Edit` and `m.Rename` refuse a name that is both. |
| `m.Edit("todos", func(c) error)` | Change a command; an error where there is none. |
| `m.Rename("todos", "todo ls")` | Name it. |
| `m.Positional(c, "id", "tags...")` | Take arguments as words. |
| `m.Fill`, `m.FillAll`, `m.FillWhenGiven` | Take a value [from the app](fills.md). |
| `m.Set(c, "input.source", "cli")` | Write a fixed value into the code. |
| `m.Select(c, "id name owner { name }")` | Choose the fields it asks for; of one item where it is paged. |
| `m.Page(c, commandspec.PagingSpec{...})` | [Page it](paging.md). |
| `m.Document("Viewer", "query { me { id } }")` | Declare a request of your own: `ViewerOp`, `ViewerVars` and `ViewerResult` are generated. |
| `m.Copy(c, "variable export")` | A second command of the operation; `m.FillAll` reaches it. |
| `m.Add(&commandspec.Command{...})`, `m.Remove(c)` | Add a [command written in Go](#commands-written-in-go), or drop one. |
| `m.Operation(c)` | The operation behind a command, with its directives and description. |

## Command fields

| Field | What it is |
|---|---|
| `Name`, `Aliases` | `"todo list"`; the aliases are of its last word. |
| `Summary`, `Doc`, `Examples` | Help. By default the field's description in the schema. |
| `Hidden` | Runs, and is left out of help. |
| `Args` | [Its arguments](#argument-fields); `c.Arg("input.title")`, `c.Whole("input")`. |
| `Confirm` | Ask first: `Message`, `If`, `With` ([Step 6 of the hooks guide](hooks.md#step-6--ask-before-data-is-lost)). |
| `Output` | [Columns and formats](output.md). |
| `Secrets` | `SecretsShow` for a command that is there to print its secrets. |
| `Sensitive` | Its answer holds a secret no field is marked for: `Request.Sensitive` tells your Sender not to log it. |
| `NoFlags` | Flags of the library it does not take. |
| `Custom` | [Go of the app](#commands-written-in-go) around it (`ModeWrap`) or instead of a request (`ModeAdd`). |
| `Kind`, `Field`, `Returns`, `List`, `Document`, `Selection`, `Paging` | The generator's, to read. |

## Argument fields

`Flag`, `Short`, `Doc`, `Default`, `Choices`, `Bool`, `Invert`, `File`, `Secret` and `SecretFields` are yours to set; [the hooks guide](hooks.md#step-5--change-single-flags) says what each does. `Name`, `Var`, `Field`, `Type`, `Kind`, `List` and `Required` come from the schema. `Positional`, `Fill` and `Set` are set with the helpers above.

## Commands written in Go

A command of your own is declared here and written in the app:

<!-- ds:block id=custom-own-qatb5sd9 -->
**ownCommands** · [`examples/commands/custom/gen/main.go:131-160`](../../examples/commands/custom/gen/main.go#L131-L160)

```go
func ownCommands(m *commandgen.Model) error {
	m.Add(&commandspec.Command{
		Name: "whereami", Summary: "Show the workspace and project in use",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd},
		Output: &commandspec.CommandOutput{Columns: commandspec.Columns("workspace", "workspaceName", "project")},
	})
	m.Add(&commandspec.Command{
		Name: "widget exists", Summary: "Exit 0 when the widget exists, 5 when it does not; print nothing",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"ID"}},
	})
	m.Add(&commandspec.Command{
		Name: "widget rotate-key", Summary: "Set a new signing key on a widget, asking first",
		Custom: &commandspec.CustomSpec{
			Mode: commandspec.ModeAdd, Positional: []string{"ID"}, Asks: true, DryRun: true,
			Flags: map[string]*commandspec.CustomFlag{
				"key-stdin": {Type: commandspec.CustomFlagBool, Doc: "read the new key from stdin"},
			},
		},
		Output: &commandspec.CommandOutput{},
	})
	m.Add(&commandspec.Command{
		Name: "widget env", Summary: "Print a widget's key as a line for the shell",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"ID"}},
	})
	m.Add(&commandspec.Command{
		Name: "exec", Summary: "Run a program with a widget's key in WIDGET_KEY",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"ID"}, Passthrough: true},
	})
	return nil
}
```
<!-- /ds:block hash=840615 -->

| Field of `CustomSpec` | What it is |
|---|---|
| `Mode` | `ModeAdd` for a command of your own, `ModeWrap` for Go around a generated one. |
| `Code` | The name of its function in `Code`; by default from the command's name (`WidgetExistsCommand`). |
| `OwnRequest` | The wrapper sends [its own request](runner.md#run-go-around-a-generated-command). |
| `Positional` | Its words: `KEY` is required, `[KEY]` optional, `KEY...` a list. |
| `Passthrough` | Everything after `--` is another program's command line. |
| `Flags` | Its flags: `string`, `bool`, `int`, `strings` or `duration`, with `Doc`, `Short`, `Required`, `Choices`. |
| `DryRun`, `Asks` | Give it `--dry-run` and `--yes`. The output flags come with `Command.Output`. |

[The app's Go](runner.md) shows the handlers.

## Settings of the whole list

| Field | What it is |
|---|---|
| `m.App` | The program's name and summary. |
| `m.RootFlags` | The flags of your root command your Go reads ([why](fills.md#step-4--declare-the-root-flags-it-reads)). |
| `m.Groups`, `m.GroupSummaries`, `m.ListVerb` | Other names of a group, its help line, and the verb a group runs when it is called alone. |
| `m.Flags.Lists.Comma` | `CommaAll`: every list flag also splits at commas. By default only lists of enum values do. |
| `m.Output.Table.MaxColumns` | The most columns of a table nobody chose columns for (8). |
| `m.Secrets` | [Secret answer fields](output.md#step-5--mark-secret-answer-fields). |
| `m.Paging.PageSize`, `.MaxItems` | What `--all` asks for per page (100) and where it stops (10000). |
| `m.Agents` | Turns off `describe`, `api graphql` or `llms.txt`: `m.Agents.RawAPI = commandspec.Ptr(false)`. |

## Errors and exit codes

<!-- ds:block id=errorcodes-acz8vdjd -->
**errorCodes** · [`examples/commands/acme/gen/main.go:150-159`](../../examples/commands/acme/gen/main.go#L150-L159)

```go
func errorCodes(m *commandgen.Model) error {
	m.Errors.Exact = map[string]int{
		"UNAUTHENTICATED": commandspec.ExitUnauthenticated, "FORBIDDEN": commandspec.ExitForbidden,
		"CONFLICT": commandspec.ExitConflict, "RATE_LIMITED": commandspec.ExitRateLimited,
	}
	m.Errors.Segment = map[string]int{"NOT_FOUND": commandspec.ExitNotFound} // in any part of a dotted code
	m.Errors.HTTP = map[string]int{"404": exitWrongEndpoint}
	m.Errors.Exits = map[string]string{strconv.Itoa(exitWrongEndpoint): "wrong_endpoint"}
	return nil
}
```
<!-- /ds:block hash=a45b83 -->

The first that matches decides: the exact code, a part of a dotted code (`Segment`), the longest `Prefix`, the HTTP status, then the [rules every app shares](agents.md#exit-codes). Your own exit codes are 64 to 113 and need a name in `Exits`. All of it becomes one `switch`, `exitFor` in `mount_gen.go`.

## What is generated, and where to read it

```console
$ ls cmdlist
describe.json
inputs_gen.go
llms.txt
mount_gen.go
report_gen.go
root_gen.go
types_gen.go
widget_gen.go
```

| File | What is in it |
|---|---|
| `mount_gen.go` | `Code`, `Mount`, `MustMount`, the settings and `exitFor`. |
| `<group>_gen.go`, `root_gen.go` | One function per command, and its request (`WidgetDeleteOp`). |
| `types_gen.go` | The types below. |
| `inputs_gen.go` | One check per input object: its fields, their kinds, which are required. |
| `documents_gen.go` | The requests of `m.Document`. |
| `describe.json`, `llms.txt` | What `describe` prints. |

Every command function has the same order: read every flag, check, fill, ask, send, print. To know what a command does, read it from the top:

```console
$ sed -n '/^func widgetDeleteCommand/,/^}/p' cmdlist/widget_gen.go
func widgetDeleteCommand(app *commands.App, code Code) *cobra.Command {
	cmd := &cobra.Command{Use: "delete ID", Short: "Delete a widget.", Args: commands.Words(1)}
	idFlag := commands.IDFlag(cmd, "id", "(required: the word ID or this flag) The widget's id.")
	forceFlag := commands.BoolFlag(cmd, "force", "Delete it even when orders still name it. (default false)")
	app.Asks(cmd)
	out := app.Output(cmd, commands.OutputSpec{
		Formats: []commands.Format{
			commands.JSON,
			commands.Table(),
			commands.YAML,
		},
		Without: []string{commands.FlagNoHeaders},
	})
	app.DryRun(cmd)
	app.Run(cmd, func(c *commands.Ctx, words []string) error {
		var vars WidgetDeleteVars
		idValue, given, err := idFlag.Word(words, 0)
		if err != nil {
			return err
		}
		if !given {
			return commands.Missing("ID (or --id)")
		}
		vars.ID = idValue
		if vars.Force, err = forceFlag.Optional(); err != nil {
			return err
		}
		if err := commands.Fits(c, WidgetDeleteOp); err != nil {
			return err
		}

		args := WidgetDeleteArgs{ID: vars.ID, Force: vars.Force}
		if commands.When(c, args.withDefaults(), code.DeletesOrders) {
			if err := c.Confirm("Delete widget " + commands.Word(c, "id", vars.ID) + " and the orders that name it?"); err != nil {
				return err
			}
		}
		return commands.Run(c, out, WidgetDeleteOp, vars)
	})
	return cmd
}
```

Never edit these files. Commit them: the git diff reviews a hook or a schema change.

## The types

| Type | What it is |
|---|---|
| `TodoListVars` | The variables of a request. |
| `TodoGetResult`, `TodoListRow` | Its answer, and one row of a list, with exactly the fields the command asks for. |
| `WidgetDeleteArgs` | What a person gave, for `Confirm.If` and a wrapper. |
| `NewTodo`, `Role` | The schema's input objects and enums (`RoleAdmin`; `Role_admin` and `Role_ADMIN` where both exist). |

A required value is a value and an optional one a pointer. A nullable field of an input object is a `commands.Opt[T]`, since JSON can say `null` there, which clears a field, and a pointer cannot tell that from a field left out: `commands.Some(v)`, `commands.Null[T]()`, `v.Get()`. An ID is a `commands.ID`, a time a `commands.Time`, a decimal a `json.Number` with every digit kept, an `ArgString` scalar its own type, one without a kind a `json.RawMessage`, and a secret a `commands.Secret`, which prints `[redacted]`.

## What fails the generation

The message names the command and both settings.

| What | For example |
|---|---|
| Two sources for one argument | `Fill` with `Set` or `Default` or `Positional`; `FillAll` after `Fill`; a value for an argument the paging writes |
| An object and its fields | `Default`, `Fill` or `Set` on an input object whose fields have flags |
| A field further down | `Default`, `Fill`, `FillWhenGiven` or `Set` on a field [more than one object deep](fills.md#what-a-filled-argument-accepts) |
| A secret in the code | `Set` or `Default` with a value for a secret field |
| Two shapes for one flag | two of `File`, `Bool`, `Invert`; `Secret` with `Positional`, `Default`, `File` or `Choices` |
| A setting with nothing to do | `Choices`, `File` or `Bool` beside a fill without a flag |
| A question that misleads | `{nme}`, a secret, a word the paging writes; no `--yes` where a command asks (`Config.Flags`, `NoFlags`) |
| One name for two | two commands, flags or aliases; a function of `Code` in two roles or with two types |
| A name the schema does not have | an argument, a secret field, a column, a part of the paging, a field of a template |
| A secret's namesake in neither list | `Fields: "Variable.value"`, and a `Note.value` |
| A value that does not fit | `Default: "ten"` on an `Int`; an age (`7d`); `Choices` without the schema's default |
| A required argument nobody can give | dropped by `FilterArgs`, or left without flag, word, fill and default |
| An optional object the app or a page makes | another field is [required or has a default](fills.md#what-a-filled-argument-accepts) |
| Two hooks | one setting, two values |
| A refusal the hook drops | `m.Fill(c, "nope", "Nope")` without its error |
| A changed fact of the schema | `c.Kind`, `Arg.Type`, `m.Schema` |
| A command, flag, word, enum value or answer field that meant something else in the last generation | the message says how to settle it |

A clash that the schema alone makes does not fail in a new package: an argument `output` keeps `--output`, the library's flag is `--cli-output` there, and the summary says so.

`Mount` checks the rest: a missing function in `Code`, and a command's flag your root has.

## Related

- [Shape the commands with hooks](hooks.md), [Values the app gives](fills.md), [Paging](paging.md), [Output and secrets](output.md).
- [The app's Go](runner.md): the other half, in your `main.go`.
