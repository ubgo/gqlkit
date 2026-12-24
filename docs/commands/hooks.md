# Shape the commands with hooks

A **hook** is a Go function in `gen/main.go` that changes the commands before their code is written: names, words, flags, questions. This page builds the hooks of `shop`, a small shop's command line ([`examples/commands/shaping/`](../../examples/commands/shaping/README.md)), one step each.

After a hook, run `go run ./gen` and read `git diff cmdlist`: the generated Go shows exactly what the hook did, and nothing else decides anything later.

## Contents

- [Before you start](#before-you-start)
- [Step 1 — Write the config](#step-1--write-the-config)
- [Step 2 — Leave out arguments and fields](#step-2--leave-out-arguments-and-fields)
- [Step 3 — Name the commands](#step-3--name-the-commands)
- [Step 4 — Take arguments as words](#step-4--take-arguments-as-words)
- [Step 5 — Change single flags](#step-5--change-single-flags)
- [Step 6 — Ask before data is lost](#step-6--ask-before-data-is-lost)
- [Step 7 — Hide, remove and trim](#step-7--hide-remove-and-trim)
- [Step 8 — Hand it all to the generator](#step-8--hand-it-all-to-the-generator)
- [Try it](#try-it)
- [When a hook is wrong](#when-a-hook-is-wrong)
- [Pitfalls](#pitfalls)
- [Related](#related)

## Before you start

You have a `gen/main.go` as in [Getting started](getting-started.md). The example needs no server: its requests are answered from memory. Run its commands from its folder, `examples/commands/shaping`.

Without any hook you get this. `-bare` is a flag of the example's own program, which prints the summary and writes nothing:

```console
$ go run ./gen -bare
not paged (fetched once, as the server answers):
  widget list (widgets)
changes that run without asking:
  archive-widgets (archiveWidgets)
  legacy export (legacyExport)
  reset-demo (resetDemo)
  tag-widgets (tagWidgets)
  widget create (createWidget)
  widget delete (deleteWidget)
notes:
  command help-query: query help would be "help get", which is taken; rename it in a hook to choose
  command sales-report get: --help is cobra's help, so argument help is --arg-help
```

## Step 1 — Write the config

<!-- ds:block id=shaping-config-3jqv66x8 -->
**Config** · [`examples/commands/shaping/shape/shape.go:26-36`](../../examples/commands/shaping/shape/shape.go#L26-L36)

```go
func Config(root string) commandgen.Config {
	return commandgen.Config{
		Schema:  []string{filepath.Join(root, SchemaFile)},
		Output:  filepath.Join(root, OutputDir),
		Package: Package,
		// "widget create", "widget list": the noun is the group.
		Naming: commandgen.Naming{Command: commandgen.GroupVerb()},
		// Two levels: the fields of input.size get flags too (--width).
		InputObjects: commandgen.InputObjects{Flatten: commandspec.Ptr(2)},
	}
}
```
<!-- /ds:block hash=4308cc -->

`GroupVerb` names commands "noun verb": `createWidget` is `widget create`. `Flatten` is how many levels of an input object get a flag per field: one by default (`--name`), here two (`--width` for `size.width`). A flag is the field's own name; the names above it (`--input-size-width`) come before it only where two flags would be one.

## Step 2 — Leave out arguments and fields

<!-- ds:block id=shaping-dropproxyargs-dunbngwb -->
**dropProxyArgs** · [`examples/commands/shaping/shape/shape.go:56-58`](../../examples/commands/shaping/shape/shape.go#L56-L58)

```go
func dropProxyArgs(_ *commandgen.Operation, arg *ast.ArgumentDefinition) bool {
	return arg.Name != "traceId"
}
```
<!-- /ds:block hash=e9b5ae -->

`FilterArgs` drops an argument: no flag, never sent. `FilterFields` keeps a field out of what the commands ask for and print; `--select` can still ask for it, so it is no protection for a secret ([mark it secret](output.md#step-5--mark-secret-answer-fields)):

<!-- ds:block id=shaping-dropstafffields-zu3qbrdd -->
**dropStaffFields** · [`examples/commands/shaping/shape/shape.go:63-65`](../../examples/commands/shaping/shape/shape.go#L63-L65)

```go
func dropStaffFields(typ *ast.Definition, field *ast.FieldDefinition) bool {
	return typ.Name != "Widget" || field.Name != "internalCostCents"
}
```
<!-- /ds:block hash=991d5f -->

`Filter` does the same for whole operations, as in Getting started.

## Step 3 — Name the commands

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

- `m.Rename` takes the field of the schema, so a field the API team renames fails the next generation instead of losing its command.
- A command's `Aliases` are other names of its last word, `m.Groups` other names of a group.
- A group called alone (`shop widget`) runs its list. `ListVerb` names that verb, `list` by default; `-` turns it off.
- `m.GroupSummaries` gives a group its line in help.

## Step 4 — Take arguments as words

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

A list that comes last takes all the words left. Every word keeps its flag as a second way in (`widget get --id w1`); both at once is exit 2.

## Step 5 — Change single flags

<!-- ds:block id=shaping-flags-k2v7qd4m -->
**Flags** · [`examples/commands/shaping/shape/hooks.go:61-74`](../../examples/commands/shaping/shape/hooks.go#L61-L74)

```go
func Flags(m *commandgen.Model) error {
	return errors.Join(
		m.Edit("widgets", func(c *commandspec.Command) error {
			c.Arg("color").Short = "c"
			sort := c.Arg("sort")
			sort.Bool = &commandspec.BoolMap{Flag: "newest", True: "NEWEST", False: "NAME"}
			return nil
		}),
		m.Edit("createWidget", func(c *commandspec.Command) error {
			c.Arg("input.color").Default = "GREEN"
			return nil
		}),
	)
}
```
<!-- /ds:block hash=43abd7 -->

`c.Arg(name)` is an argument, or a field of an input object by its path (`input.color`); `c.Whole("input")` is the flag that takes the whole object as JSON. What you can set on it:

| Field | What it does |
|---|---|
| `Flag`, `Short`, `Doc` | The flag's name, its letter and its help. An empty `Flag` takes the flag away. |
| `Default` | A value that is sent when the person gives none, also when it is the schema's own. That one is otherwise only shown, since the server applies it, and is not in `Default` while the hooks run. |
| `Choices` | The only values taken. The schema's default is one of them, or set a `Default` that is. |
| `Bool` | One switch for two values: `--newest` and `--newest=false`. |
| `Invert` | A switch that sends the opposite: `--open` for `done: false`. |
| `File` | The flag names a file, or `-` for stdin, and its text is sent. |
| `Secret` | The value is read from stdin (`--key-stdin`) or a prompt, never from the command line. |
| `SecretFields` | The secret fields inside an argument given as JSON: the JSON is then taken from a file or stdin only. A field that one command marks, here or with `Secret`, is secret in every command that takes its type, at every depth; so is an argument in every command of its operation. |

`Choices` hold for the flag, the word and the same field inside `--input-json`, in the command they are set on.

## Step 6 — Ask before data is lost

<!-- ds:block id=shaping-safety-stpyuqf6 -->
**Safety** · [`examples/commands/shaping/shape/hooks.go:80-91`](../../examples/commands/shaping/shape/hooks.go#L80-L91)

```go
func Safety(m *commandgen.Model) error {
	return errors.Join(
		m.Edit("archiveWidgets", func(c *commandspec.Command) error {
			c.Confirm = &commandspec.Confirm{Message: "Archive the {color} widgets?"}
			return nil
		}),
		m.Edit("deleteWidget", func(c *commandspec.Command) error {
			c.Confirm = &commandspec.Confirm{Message: "Delete widget {id} and the orders that name it?", If: "DeletesOrders"}
			return nil
		}),
	)
}
```
<!-- /ds:block hash=eb0007 -->

`{color}` is an argument of the command. Where nobody gives it, the question shows what the server takes: the schema's default, else `(none)`. A typed `null` shows as `null` and an empty text as `""`. For a word the command does not know, such as a workspace's name, `Confirm.With` names a function of yours (`With: map[string]string{"workspace": "WorkspaceTitle"}`).

`If` names a function too, which says whether to ask. It gets a generated struct with every argument, the schema's defaults filled in:

<!-- ds:block id=shaping-deletesorders-6pf4kxcy -->
**deletesOrders** · [`examples/commands/shaping/main.go:34`](../../examples/commands/shaping/main.go#L34-L34)

```go
func deletesOrders(args cmdlist.WidgetDeleteArgs) bool { return *args.Force }
```
<!-- /ds:block hash=9e868f -->

Rename `force` in the schema and this no longer compiles. The question comes after every check, right before the request. `--yes` answers it; without that and without a terminal the run ends with exit 10 and nothing is sent.

## Step 7 — Hide, remove and trim

<!-- ds:block id=shaping-trim-s8f9bu74 -->
**Trim** · [`examples/commands/shaping/shape/hooks.go:98-118`](../../examples/commands/shaping/shape/hooks.go#L98-L118)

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

A hidden command still runs; it is only left out of help and `llms.txt`. `NoFlags` takes flags of the library off a command. One that a setting needs (`--yes` on a command that asks) cannot be dropped: generation fails.

## Step 8 — Hand it all to the generator

<!-- ds:block id=shaping-options-y7es6nwr -->
**Options** · [`examples/commands/shaping/shape/shape.go:40-52`](../../examples/commands/shaping/shape/shape.go#L40-L52)

```go
func Options() []commandgen.Option {
	return []commandgen.Option{
		commandgen.FilterArgs(dropProxyArgs),
		commandgen.FilterFields(dropStaffFields),
		commandgen.Hook(App),
		commandgen.Hook(Names),
		commandgen.Hook(Positions),
		commandgen.Hook(Flags),
		commandgen.Hook(Safety),
		commandgen.Hook(Trim),
		commandgen.RequireHelp(),
	}
}
```
<!-- /ds:block hash=c2ffc3 -->

Hooks run in this order, and two that give one setting different values fail. `RequireHelp` fails the generation while a command, a flag or a group has no help text, so a new field of the API cannot reach your users without a description.

## Try it

```console
$ go run ./gen
not paged (fetched once, as the server answers):
  widget ls (widgets)
changes that run without asking:
  reset-demo (resetDemo)
  widget create (createWidget)
  widget tag (tagWidgets)
$ go build -o shop .
$ ./shop w
[{"archived":false,"color":"RED","id":"w1","name":"Sprocket","priceCents":1200,"size":{"height":40,"width":40},"tags":["metal"]},{"archived":false,"color":"BLUE","id":"w2","name":"Gizmo","priceCents":2500,"size":null,"tags":[]},{"archived":false,"color":"GREEN","id":"w3","name":"Doohickey","priceCents":800,"size":null,"tags":["sale"]}]
$ ./shop widget create --name Gadget --price-cents 999 --width 10 --height 20 --jq '{id, color, size}'
{"color":"GREEN","id":"w4","size":{"height":20,"width":10}}
$ ./shop widget tag sale w1 w2 --jq 'map({id, tags})'
[{"id":"w1","tags":["metal","sale"]},{"id":"w2","tags":["sale"]}]
$ ./shop widget ls --newest=false --dry-run
{"operation":"widgets","kind":"query","document":"query($color: Color, $sort: WidgetSort) { widgets(color: $color, sort: $sort) { id name color tags priceCents size { width height } archived } }","variables":{"sort":"NAME"}}
$ ./shop widget delete w2 --force
{"code":"confirmation_required","message":"Delete widget w2 and the orders that name it? There is no terminal to ask: pass --yes for yes.","exit":10}
$ ./shop widget delete w2 --force --yes
true
$ ./shop report sales --period 7d --jq .
{"code":"usage","message":"unknown flag: --jq","exit":2}
```

## When a hook is wrong

Two settings that disagree, or one the schema cannot carry out, fail the generation, and the message names both. Nothing is written then. The example makes some mistakes on purpose:

```console
$ go run ./gen -mistake drop-required
gen: commandgen: mutation deleteWidget: FilterArgs drops id, which is required and has no default
exit status 1
$ go run ./gen -mistake name-clash
gen: commandgen: command "widget ls" is given by both query widgets and query widgetCount; rename one in a hook
exit status 1
$ go run ./gen -mistake flag-clash
gen: commandgen: command widget create: --name is given by both argument input.size.height and argument input.name; give one another name in a hook
exit status 1
$ go run ./gen -mistake no-help
gen: commandgen: RequireHelp: 1 without help (describe it in the schema, or set Doc, Summary or GroupSummaries in a hook):
  widget import: --file has no help
exit status 1
$ go run ./gen -mistake bad-noflag
gen: commandgen: command report sales: NoFlags: "dryrun" is not one of output, json, jq, select, all, limit, yes, dry-run, show-secrets, no-headers
exit status 1
```

The whole list is in [What fails the generation](generator.md#what-fails-the-generation).

What a hook decided is in the model, where a test can hold your own rules:

<!-- ds:block id=shaping-testmodel-8hw3nz6c -->
**TestModel** · [`examples/commands/shaping/gen/main_test.go:33-43`](../../examples/commands/shaping/gen/main_test.go#L33-L43)

```go
func TestModel(t *testing.T) {
	res, err := commandgen.Build(shape.Config(".."), shape.Options()...)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range res.Model.Commands {
		if strings.HasPrefix(c.Field, "delete") && c.Confirm == nil {
			t.Errorf("%s deletes without asking", c.Name)
		}
	}
}
```
<!-- /ds:block hash=136058 -->

## Pitfalls

- **`m.Field` gives nil** for a field that has no command. Use `m.Edit(field, func...)`, which returns an error with the field's name.
- **`m.Positional` called twice** for one command is an error: name every word in one call.
- **`Remove` inside a loop over `m.Commands`** changes the list you walk. Collect first, as Step 7 does.
- **An edit of `cmdlist/`.** The next generation writes over it. Every change is a hook or a function of `Code`.

## Related

- [Values the app gives](fills.md): arguments nobody types.
- [Output and secrets](output.md): columns, formats, secret fields.
- [Paging](paging.md): `--all` and `--limit`.
- [Generator reference](generator.md): every setting in one place.
