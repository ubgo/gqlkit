# Shape the generated commands

The generator gives every Query and Mutation field a command. This guide shapes one small API step by step with config, filters, hooks and templates, showing what each step changes.

You want it when you have run [Getting started](getting-started.md) and the commands work but read like the schema. Every field and method used here is listed in the [Generator reference](generator.md); paging has [its own guide](paging.md).

The program is [`examples/commands/shaping/`](../../examples/commands/shaping/): a shop API with widgets ([`schema/shop.graphqls`](../../examples/commands/shaping/schema/shop.graphqls)), every shaping step in package [`shape`](../../examples/commands/shaping/shape/), and an in-memory store in place of a server, so every command below runs as shown.

## Contents

- [Before you start](#before-you-start)
- [Step 1 — Write the config](#step-1--write-the-config)
- [Step 2 — Drop arguments and fields](#step-2--drop-arguments-and-fields)
- [Step 3 — Name the commands](#step-3--name-the-commands)
- [Step 4 — Take arguments by position](#step-4--take-arguments-by-position)
- [Step 5 — Ask before data is lost](#step-5--ask-before-data-is-lost)
- [Step 6 — Hide, remove and trim](#step-6--hide-remove-and-trim)
- [Step 7 — Send your own document](#step-7--send-your-own-document)
- [Step 8 — Write an extra file](#step-8--write-an-extra-file)
- [Step 9 — Hand it all to the generator](#step-9--hand-it-all-to-the-generator)
- [Try it](#try-it)
- [Pitfalls](#pitfalls)
- [Related](#related)

## Before you start

- Go 1.25 and a clone of this repository. Commands below run from `examples/commands/shaping/`.
- The two halves from [the overview](README.md#how-it-fits): a generator program (`gen/main.go`, run with `go run ./gen`) writes `cmdlist/`, and the app (`main.go`) mounts it.
- The hooks live in their own package, `shape`, not in `gen/`. One of them is called by the generated code at run time ([step 5](#step-5--ask-before-data-is-lost)), and generated code can only refer to a function of a package it can import.

## Step 1 — Write the config

`commandgen.Config` holds what is known before any command exists: the schema, where the code goes, and naming. Flags are made before the hooks, so flag naming and input objects are set here.

<!-- ds:block id=shaping-config-3jqv66x8 -->
**Config** · [`examples/commands/shaping/shape/shape.go:30-50`](../../examples/commands/shaping/shape/shape.go#L30-L50)

```go
func Config(root string) commandgen.Config {
	return commandgen.Config{
		Schema:  []string{filepath.Join(root, SchemaFile)},
		Output:  filepath.Join(root, OutputDir),
		Package: Package,
		Naming: commandgen.Naming{
			// "widget create", "widget list": the noun is the group.
			Command: commandgen.GroupVerb(),
			// --price_cents: the flag style of the shell scripts that
			// already call the shop's older tool.
			Flag: snakeCase,
		},
		InputObjects: commandgen.InputObjects{
			// Two levels: --width and --height of input.size get flags
			// too, not only the whole --input_json.
			Flatten: commandspec.Ptr(2),
			// --input_json, in the same style as the field flags.
			WholeFlag: "<arg>_json",
		},
	}
}
```
<!-- /ds:block hash=19edbf -->

- `GroupVerb()` names commands "noun verb": `createWidget` is `widget create`.
- `Naming.Flag` is called on each dash-separated part of a name; here it keeps the `snake_case` flags of the shop's older scripts (`--price_cents`). It changes the API's flags only: the runner's own flags stay `--dry-run` and `--no-headers`.
- `InputObjects.Flatten` is how many levels of an input object get one flag per field. `WidgetInput.size` is a second level, so `Ptr(2)` gives `--width` and `--height`; `WholeFlag` names the flag that takes the whole object as JSON (`<arg>` is the argument's flag), here in the same style.

Before any hook, ask the generator what it decided. `-bare` builds with the config alone and writes nothing:

```console
$ go run ./gen -bare
paged: none (nothing is paged unless a hook says so)
not paged (fetched once, as the server answers):
  widget list (widgets)
hints (nothing changed; a hook can switch these on):
  archive-widgets: archiveWidgets looks destructive; ask before it runs in a hook: c.Confirm = &commandspec.Confirm{}
  reset-demo: resetDemo looks destructive; ask before it runs in a hook: c.Confirm = &commandspec.Confirm{}
  widget delete: deleteWidget looks destructive; ask before it runs in a hook: c.Confirm = &commandspec.Confirm{}
notes:
  command archive-widgets: mutation archiveWidgets has no known verb (rename it in a hook to choose)
  command help-query: query help would be "help get", which is taken; named "help-query" (rename it in a hook to choose)
  command reset-demo: mutation resetDemo has no known verb (rename it in a hook to choose)
  command sales-report get: --help (argument help) clashes with cobra's --help; named --arg-help (set its Flag in a hook to choose)
  command sales-report get: query salesReport has no known verb (rename it in a hook to choose)
  command tag-widgets: mutation tagWidgets has no known verb (rename it in a hook to choose)
  command widget-count get: query widgetCount has no known verb (rename it in a hook to choose)
```

Read the notes first. `help` is cobra's, so the `help` query fell back to its field name, then to `help-query`; `describe`, `api` and `completion` are taken the same way. An argument named `help` became `--arg-help`. The steps below act on each line.

## Step 2 — Drop arguments and fields

`traceId` is filled by the shop's proxy; nobody should type it. `internalCostCents` is for staff and should not be in the default output. Filters run before the hooks:

<!-- ds:block id=shaping-dropproxyargs-dunbngwb -->
**dropProxyArgs** · [`examples/commands/shaping/shape/shape.go:78-80`](../../examples/commands/shaping/shape/shape.go#L78-L80)

```go
func dropProxyArgs(_ *commandgen.Operation, arg *ast.ArgumentDefinition) bool {
	return arg.Name != "traceId"
}
```
<!-- /ds:block hash=e9b5ae -->

<!-- ds:block id=shaping-dropstafffields-zu3qbrdd -->
**dropStaffFields** · [`examples/commands/shaping/shape/shape.go:85-87`](../../examples/commands/shaping/shape/shape.go#L85-L87)

```go
func dropStaffFields(typ *ast.Definition, field *ast.FieldDefinition) bool {
	return typ.Name != "Widget" || field.Name != "internalCostCents"
}
```
<!-- /ds:block hash=991d5f -->

A dropped argument has no flag and is not sent, so the server's default applies. A dropped field leaves the selection and default columns, but `--select` can still ask for it: it tidies output, it does not protect data ([secrets](generator.md#secrets) do).

```console
$ go build -o shop .
$ ./shop widget get w1
{"archived":false,"color":"RED","id":"w1","name":"Sprocket","priceCents":1200,"size":{"height":40,"width":40},"tags":["metal"]}
$ ./shop widget get w1 --select 'id name internalCostCents'
{"id":"w1","internalCostCents":400,"name":"Sprocket"}
```

`Filter(func(op *Operation) bool)` drops whole operations the same way.

## Step 3 — Name the commands

A hook gets the whole model (`*commandgen.Model`) and changes it in place. This one gives the commands the shop's names:

<!-- ds:block id=shaping-names-vhuznjwr -->
**Names** · [`examples/commands/shaping/shape/hooks.go:18-45`](../../examples/commands/shaping/shape/hooks.go#L18-L45)

```go
func Names(m *commandgen.Model) error {
	for field, name := range map[string]string{
		"widgets":        "widget " + listVerb,
		"tagWidgets":     "widget tag",
		"archiveWidgets": "widget archive",
		"widgetCount":    "widget count",
		"salesReport":    "report sales",
		"help":           "help-topic",
	} {
		// Rename fails naming the field when the schema no longer has it.
		if err := m.Rename(field, name); err != nil {
			return err
		}
	}
	// A bare `shop widget` runs `widget ls`; `shop w ls` is `shop widget ls`.
	m.ListVerb = listVerb
	m.Groups = map[string][]string{"widget": {"w"}}
	return errors.Join(
		m.Edit("widgets", func(c *commandspec.Command) error {
			c.Aliases = []string{commandspec.DefaultQueryList} // widget list still works
			return nil
		}),
		m.Edit("salesReport", func(c *commandspec.Command) error {
			c.Arg("help").Flag = "explain" // --help is cobra's: the generator said --arg-help
			return nil
		}),
	)
}
```
<!-- /ds:block hash=15c933 -->

- `m.Rename(field, name)` and `m.Edit(field, func)` find a command by its root field and fail, naming the field, when the schema no longer has it; `m.Field(field)` returns nil instead.
- `ListVerb` is the verb a bare group runs: `shop widget` runs `widget ls`.
- `Groups` gives a group other names: `shop w ls`.
- `GroupSummaries` gives a group its line in help, `describe` and `llms.txt` (`"widget": "List, read and change widgets"`); without one it says "Commands for widget". `RequireHelp` names a group with none, and a summary for a group no command is in fails generation.
- `Aliases` gives a command other names; a one-word alias stays in its group (`widget list`).
- Setting `Arg.Flag` replaces a name the generator chose. A name a hook gives is never renamed: a clash fails generation, naming both (`go run ./gen -mistake flag-clash`).

```console
$ ./shop w -o table --no-headers
w1  Sprocket   RED    1200  false
w2  Gizmo      BLUE   2500  false
w3  Doohickey  GREEN  800   false
$ ./shop widget list --jq length
3
```

`widget count` has no description in the schema and is deprecated; its summary is built from its name and says so: `Run the widget count query (deprecated: count the rows of widget list)`.

## Step 4 — Take arguments by position

`m.Positional(c, names...)` takes arguments by position, in that order, each still a flag too (`widget get w1` or `widget get --id w1`; both at once is exit 2). A list that comes last takes every remaining word (`...` says so); its flag works too (`--ids w1 --ids w2`):

<!-- ds:block id=shaping-positions-meudztve -->
**Positions** · [`examples/commands/shaping/shape/hooks.go:50-56`](../../examples/commands/shaping/shape/hooks.go#L50-L56)

```go
func Positions(m *commandgen.Model) error {
	return errors.Join(
		m.Edit("widget", func(c *commandspec.Command) error { return m.Positional(c, "id") }),
		m.Edit("deleteWidget", func(c *commandspec.Command) error { return m.Positional(c, "id") }),
		m.Edit("tagWidgets", func(c *commandspec.Command) error { return m.Positional(c, "tag", "ids...") }),
	)
}
```
<!-- /ds:block hash=743d56 -->

```console
$ ./shop widget tag --help | sed -n 3,4p
Usage:
  shop widget tag TAG IDS... [flags]
$ ./shop widget tag sale w1 w2 --jq 'map({id, tags})'
[{"id":"w1","tags":["metal","sale"]},{"id":"w2","tags":["sale"]}]
```

## Step 5 — Ask before data is lost

`Command.Confirm` asks a question before the request is sent. Both ask only when it loses data: `When` is jq over the variables, `If` the same in Go (it wins). Both see what the server acts on: what is left out, at any depth, as its default (`olderThanDays` 30). `When` asks if any result is neither false nor null (`.roles[] == "owner"`: one owner is enough). A `{name}` in `Message` (an argument, else an input field with a flag, or a value; one that fits two fails generation: `{ticket.id}` says which) shows its value (escape codes as `\x1b`), default or `(none)`:

<!-- ds:block id=shaping-safety-stpyuqf6 -->
**Safety** · [`examples/commands/shaping/shape/hooks.go:62-73`](../../examples/commands/shaping/shape/hooks.go#L62-L73)

```go
func Safety(m *commandgen.Model) error {
	return errors.Join(
		m.Edit("deleteWidget", func(c *commandspec.Command) error {
			c.Confirm = &commandspec.Confirm{Message: "Delete widget {id} and the orders that name it?", If: ForcedDelete, Match: "id"}
			return nil
		}),
		m.Edit("archiveWidgets", func(c *commandspec.Command) error {
			c.Confirm = &commandspec.Confirm{Message: "Archive every {color} widget?", When: ".olderThanDays == 0"}
			return nil
		}),
	)
}
```
<!-- /ds:block hash=1576e1 -->

<!-- ds:block id=shaping-forceddelete-6pf4kxcy -->
**ForcedDelete** · [`examples/commands/shaping/shape/hooks.go:78-81`](../../examples/commands/shaping/shape/hooks.go#L78-L81)

```go
func ForcedDelete(vars map[string]any) bool {
	force, _ := vars["force"].(bool)
	return force
}
```
<!-- /ds:block hash=e16691 -->

`Match: "id"` asks for the id (or its default) typed back, read as its flag, which `--yes` does not skip; without a terminal [`--confirm`](flags.md) gives it, and another value is always exit 10:

```console
$ ./shop widget delete w2
true
$ ./shop widget delete w2 --force
{"code":"confirmation_required","message":"widget delete asks for the value of ID (or --id) typed back; pass --confirm with that value to run it without a terminal.","exit":10}
$ ./shop widget delete w2 --force --confirm w2
true
$ ./shop widget delete w2 --force --dry-run
{"operation":"deleteWidget","kind":"mutation","document":"mutation($id: ID!, $force: Boolean = false) { deleteWidget(id: $id, force: $force) }","variables":{"force":true,"id":"w2"},"confirm":"Delete widget w2 and the orders that name it?"}
$ ./shop widget archive --color BLUE
1
$ ./shop widget archive --color BLUE --older_than_days 0 --dry-run
{"operation":"archiveWidgets","kind":"mutation","document":"mutation($color: Color!, $olderThanDays: Int = 30) { archiveWidgets(color: $color, olderThanDays: $olderThanDays) }","variables":{"color":"BLUE","olderThanDays":0},"confirm":"Archive every BLUE widget?"}
```

## Step 6 — Hide, remove and trim

Hide a command, remove it, or drop a needless flag:

<!-- ds:block id=shaping-trim-s8f9bu74 -->
**Trim** · [`examples/commands/shaping/shape/hooks.go:88-108`](../../examples/commands/shaping/shape/hooks.go#L88-L108)

```go
func Trim(m *commandgen.Model) error {
	var undescribed []*commandspec.Command
	for _, c := range m.Commands {
		if op := m.Operation(c); op != nil && op.Kind == commandspec.KindMutation && op.Field.Description == "" {
			undescribed = append(undescribed, c)
		}
	}
	for _, c := range undescribed { // collected first: Remove changes m.Commands
		m.Remove(c)
	}
	return errors.Join(
		m.Edit("resetDemo", func(c *commandspec.Command) error {
			c.Hidden = true
			return nil
		}),
		m.Edit("salesReport", func(c *commandspec.Command) error {
			c.NoFlags = []string{commandspec.FlagJQ, commandspec.FlagJSON}
			return nil
		}),
	)
}
```
<!-- /ds:block hash=05bc8b -->

- `m.Remove(c)` takes a command out. A `Filter` does the same for an operation; `Remove` is for a decision that needs the model, as here (`m.Operation(c)` is the operation a command came from). Collect first: `Remove` changes `m.Commands`.
- `Hidden` leaves a command out of help and `llms.txt`; it still runs and `describe --json` lists it. A group of only hidden commands is hidden; others still run a hidden `ListVerb` command.
- `NoFlags` names translation flags (by their default names, `commandspec.FlagJQ`...) the runner does not add to this command. The report is plain text, so `--jq` and `--json` go.

```console
$ ./shop --help | sed -n 11,13p
  help-topic  Show the shop's help text for a topic.
  report      Reports on the shop
  widget      List, read and change widgets
$ ./shop reset-demo
true
$ ./shop report sales --period 7d --jq .
{"code":"usage","message":"unknown flag: --jq","exit":2}
```

## Step 7 — Send your own document

`Command.Document` is the GraphQL document the command sends. A hook may write its own; the generator checks it against the schema. Here the get gets an operation name, so the server's logs show `WidgetGet`:

<!-- ds:block id=shaping-documents-bvbfazk9 -->
**Documents** · [`examples/commands/shaping/shape/hooks.go:114-119`](../../examples/commands/shaping/shape/hooks.go#L114-L119)

```go
func Documents(m *commandgen.Model) error {
	return m.Edit("widget", func(c *commandspec.Command) error {
		c.Document = "query WidgetGet($id: ID!) { widget(id: $id) { " + c.SelectPlaceholder + " } }"
		return nil
	})
}
```
<!-- /ds:block hash=f47f00 -->

`--select` replaces the text `{ <SelectPlaceholder> }` in the document, so the hook builds the selection from `c.SelectPlaceholder` and `--select` keeps working:

```console
$ ./shop widget get w1 --select 'id name' --dry-run
{"operation":"widget","kind":"query","document":"query WidgetGet($id: ID!) { widget(id: $id) { id name } }","variables":{"id":"w1"}}
```

## Step 8 — Write an extra file

`Templates(texts...)` adds Go templates after the built-in ones. A `{{define}}` named like a file is rendered with the model and written beside the code; this one writes a command table for the repository:

<!-- ds:block id=shaping-commandsmarkdown-gbaagf3b -->
**CommandsMarkdown** · [`examples/commands/shaping/shape/hooks.go:124-131`](../../examples/commands/shaping/shape/hooks.go#L124-L131)

```go
const CommandsMarkdown = `{{define "COMMANDS.md"}}# {{.App.Name}} commands

Generated by gen/main.go from the schema; do not edit.

| Command | Summary |
|---|---|
{{range .Commands}}{{if not .Hidden}}| ` + "`{{$.App.Name}} {{.Name}}`" + ` | {{.Summary}} |
{{end}}{{end}}{{end}}`
```
<!-- /ds:block hash=2b79ac -->

```console
$ head -9 cmdlist/COMMANDS.md
# shop commands

Generated by gen/main.go from the schema; do not edit.

| Command | Summary |
|---|---|
| `shop help-topic` | Show the shop's help text for a topic. |
| `shop report sales` | Report sales for a period. |
| `shop widget archive` | Archive the widgets of one color. |
```

A file ending in `.go` is gofmt'd and must start with `// Code generated by gqlkit commandgen. DO NOT EDIT.`. A `{{define}}` of a built-in block (`header`, `list`, `settings`, `command`, `arg`) replaces that block instead; see [Templates](generator.md#templates).

## Step 9 — Hand it all to the generator

The options run in order: filters, then hooks, then templates. `RequireHelp()` checks after the last hook that every visible group, command and flag has help text:

<!-- ds:block id=shaping-options-y7es6nwr -->
**Options** · [`examples/commands/shaping/shape/shape.go:61-74`](../../examples/commands/shaping/shape/shape.go#L61-L74)

```go
func Options() []commandgen.Option {
	return []commandgen.Option{
		commandgen.FilterArgs(dropProxyArgs),
		commandgen.FilterFields(dropStaffFields),
		commandgen.Hook(App),
		commandgen.Hook(Names),
		commandgen.Hook(Positions),
		commandgen.Hook(Safety),
		commandgen.Hook(Trim),
		commandgen.Hook(Documents),
		commandgen.Templates(CommandsMarkdown),
		commandgen.RequireHelp(),
	}
}
```
<!-- /ds:block hash=1610b6 -->

`gen/main.go` passes them to `commandgen.Generate(shape.Config("."), shape.Options()...)` and prints the summary. The app mounts the result as any other:

<!-- ds:block id=shaping-newapp-p4esbppe -->
**newApp** · [`examples/commands/shaping/main.go:25-29`](../../examples/commands/shaping/main.go#L25-L29)

```go
func newApp(opts commands.Options) *commands.App {
	root := &cobra.Command{Use: "shop", Short: "Widgets of the shop API"}
	opts.Send = store.New().Send
	return commands.MustMount(root, cmdlist.List(), opts)
}
```
<!-- /ds:block hash=3a0886 -->

```console
$ go run ./gen
paged: none (nothing is paged unless a hook says so)
not paged (fetched once, as the server answers):
  widget ls (widgets)
hints (nothing changed; a hook can switch these on):
  reset-demo: resetDemo looks destructive; ask before it runs in a hook: c.Confirm = &commandspec.Confirm{}
```

The notes are gone: each was acted on. The hint on `reset-demo` stays: this example lets it run without asking. A [freshness test](runner.md#the-start-up-check-and-the-freshness-test) (`gen/main_test.go`) fails when `cmdlist/` no longer matches the hooks.

## Try it

```
cd examples/commands/shaping
go run ./gen            # write cmdlist/
go test ./...           # every output on this page, the summaries and the errors below
go run . widget --help
```

`go run ./gen -mistake <name>` makes one mistake and prints the error generation fails with; nothing is written. The last line, `exit status 1`, is printed by `go run`. A filter that drops a required argument:

```console
$ go run ./gen -mistake drop-required
gen: commandgen: mutation deleteWidget: FilterArgs drops id, which is required and has no default
exit status 1
```

<!-- ds:block id=shaping-dropdeleteid-vpevbhrj -->
**dropDeleteID** · [`examples/commands/shaping/shape/mistakes.go:57-59`](../../examples/commands/shaping/shape/mistakes.go#L57-L59)

```go
func dropDeleteID(op *commandgen.Operation, arg *ast.ArgumentDefinition) bool {
	return op.Name != "deleteWidget" || arg.Name != "id"
}
```
<!-- /ds:block hash=0627d2 -->

Two commands one name (a name a hook gives never falls back):

```console
$ go run ./gen -mistake name-clash
gen: commandgen: command "widget ls" is given by both query widgets and query widgetCount; rename one in a hook
exit status 1
```

<!-- ds:block id=shaping-nameclash-y9yhsaus -->
**nameClash** · [`examples/commands/shaping/shape/mistakes.go:63-65`](../../examples/commands/shaping/shape/mistakes.go#L63-L65)

```go
func nameClash(m *commandgen.Model) error {
	return m.Rename("widgetCount", "widget ls")
}
```
<!-- /ds:block hash=a5d284 -->

A custom command whose flag has no help, caught by `RequireHelp`:

```console
$ go run ./gen -mistake no-help
gen: commandgen: RequireHelp: 1 without help (describe it in the schema, or set Doc, Summary or GroupSummaries in a hook):
  widget import: --file has no help
exit status 1
```

<!-- ds:block id=shaping-importwithouthelp-76zytfjp -->
**importWithoutHelp** · [`examples/commands/shaping/shape/mistakes.go:77-86`](../../examples/commands/shaping/shape/mistakes.go#L77-L86)

```go
func importWithoutHelp(m *commandgen.Model) error {
	m.Add(&commandspec.Command{
		Name: "widget import", Kind: commandspec.KindCustom,
		Summary: "Create widgets from a CSV file",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{
			"file": {Type: commandspec.CustomFlagString},
		}},
	})
	return nil
}
```
<!-- /ds:block hash=6bd3af -->

A misspelt translation flag in `NoFlags`, caught by the checks after the hooks:

```console
$ go run ./gen -mistake bad-noflag
gen: commandgen: command report sales: NoFlags: "dryrun" is not one of output, json, jq, select, all, limit, yes, confirm, dry-run, show-secrets, no-headers
exit status 1
```

<!-- ds:block id=shaping-badnoflag-h8en58bp -->
**badNoFlag** · [`examples/commands/shaping/shape/mistakes.go:90-95`](../../examples/commands/shaping/shape/mistakes.go#L90-L95)

```go
func badNoFlag(m *commandgen.Model) error {
	return m.Edit("salesReport", func(c *commandspec.Command) error {
		c.NoFlags = append(c.NoFlags, "dryrun")
		return nil
	})
}
```
<!-- /ds:block hash=d9ac51 -->

## Pitfalls

- **A hook's own document must keep the selection text.** `--select` replaces `{ <SelectPlaceholder> }` in the document as written. A hook that writes another selection (`{ id name }`) fails generation, and `Mount` refuses such a list. Use `c.SelectPlaceholder` ([step 7](#step-7--send-your-own-document)) or `m.Select`.
- **`m.Field` returns nil** when the schema renames a field, and using it panics. `m.Edit` and `m.Rename` fail naming it.
- **Names from `Naming` fall back; names from a hook fail.** A taken generated name falls back, with a note. A hook's name that clashes fails generation, as does a `Groups` entry for a group no command is in.
- **`Naming.Flag` does not touch the runner's flags**, and the default whole-object flag is `<arg>-json` whatever the style: set `WholeFlag` too.
- **`FilterArgs` cannot drop a required argument with no default**, and **`FilterFields` is not access control**: `--select` still reaches the field.
- **`Confirm.If` must be an exported top-level function of an importable package**: a closure, a method or a function in `gen`'s `main` package fails generation.
- **A question is skipped without a terminal only with `--yes`**; otherwise the command exits 10, not run. `--dry-run` shows the question, or [cannot tell](agents.md#preview-with---dry-run).
- **`Hidden` is not secret.** A hidden command runs and is listed by `describe --json`.
- **Collect before `m.Remove`**: removing while ranging over `m.Commands` skips the next command.
- **Settings of one argument mean the same in any order.** Two that cannot both hold (a position and `m.Fill`) fail generation, naming both. A `...` name must be the last position; a secret cannot be positional.

## Related

- [Generator reference](generator.md): every Config, Model, Command and Arg field.
- [Paging](paging.md): `m.Page` and the paging styles.
- [The runner in Go](runner.md): custom commands, hooks around `Send`, the freshness test.
- [Agents and scripts](agents.md): exit codes, `--dry-run`, `describe`.
- [Example walkthrough](example-walkthrough.md): the acme example, end to end.
