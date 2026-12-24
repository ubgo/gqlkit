# Move from v0.1.2

Up to `gqlkit-commands` v0.1.2 the generator wrote a list, and the library read that list on every run and settled there what its settings meant together. The next release writes plain, typed Go instead. Your schema, your commands' names and what people type stay as they are, but the hooks, `main.go` and some tests change. The next release is a patch version, so `go get -u=patch` picks it up: plan the move before you update.

## Contents

- [The order that works](#the-order-that-works)
- [In the hooks](#in-the-hooks)
- [In main.go](#in-maingo)
- [In your own commands](#in-your-own-commands)
- [In the tests](#in-the-tests)
- [What has no successor](#what-has-no-successor)
- [What people and scripts notice](#what-people-and-scripts-notice)
- [Related](#related)

## The order that works

1. Update both modules together.
2. Change the hooks until `go run ./gen` passes. Each error names the command and the setting.
3. Look at `cmdlist/`: the old `commands_gen.go` is gone, and one file per group is there. An extra file that a template of yours wrote stays; delete it.
4. Change `main.go`. The compiler lists the functions `cmdlist.Code` wants, with their types.
5. Compare the old and the new program: `--help` of every command, and `--dry-run` of the ones you care about.

## In the hooks

| Before | Now |
|---|---|
| `m.Values["workspaceId"] = ...` and `m.FillAll("workspaceId", "workspaceId")` | `m.FillAll("workspaceId", "WorkspaceID")`: the last name is a function of `Code`, which asks the flag, the environment or the API, [in the order you write](fills.md) |
| `m.Arguments` with a `Resolve` (a list lookup) | the same function, with `commands.Lookup` |
| A value's flag (`Flag: "workspace"`) | a flag of your root command, named in `m.RootFlags` |
| `Confirm.When` in jq, `Confirm.If` with a function of a map | `Confirm.If: "DeletesOrders"`, a function of `Code` with typed arguments |
| `m.Page(c, PagingSpec{Style: PagingOffset})` | every part by name: `Limit`, `Offset`, `Items`, `Total` ([Paging](paging.md#step-2--name-the-parts)) |
| `Items: ".rows"`, `Next: ".page.next"` | field paths without the dot: `rows`, `page.next` |
| `ColumnFromFunc("TAGS", columns.Tags)` | `ColumnFromFunc("TAGS", "WidgetTags")`, a function of the typed row |
| `m.Output.Formats` for every command | `Output.Define` on the commands that need it |
| `FormatLines` | a template: `{{range .}}{{.key}}\n{{end}}` |
| `Custom.Mode` replace | `ModeWrap` without a call of `next`, or a command of your own |
| `m.Hooks.Before`, `m.Hooks.After` | your Sender, or a wrapper |
| `c.Document = ...` for a request of your own | `m.Document("Name", "query ...")` and `commands.Do` |
| `Arg.SendDefault` | gone: a default a hook sets is always sent |
| `Command.Values` on a command written in Go | gone: call your function |
| `Options.Flags` and `Config.Flags` | `Config.Flags` alone |
| A secret inside an argument given as JSON | `Arg.SecretFields`, the paths of the secret fields in it |

## In main.go

| Before | Now |
|---|---|
| `commands.MustMount(root, cmdlist.List(), opts)` | `cmdlist.MustMount(root, cmdlist.Code{...}, opts)` |
| `app.Run(os.Args[1:])` | `app.Execute(os.Args[1:])` |
| `app.Handle("widget exists", f)`, `app.Wrap`, `app.Format` | fields of `cmdlist.Code` |
| `app.Hook("audit", f)` | code in the Sender |
| `Options.Value` with a switch over names | one function per value, in `cmdlist.Code` |
| `Options.Flags`, `Options.ClashPrefix` | `Config.Flags` in the generator; the prefix is `cli-` |
| `app.Check()` | gone: the compiler and `Mount` check it |
| `req.Variables` as a map | `json.RawMessage` |
| `resp.Errors[0].Extensions["code"]` | `resp.Errors[0].Code` |

## In your own commands

| Before | Now |
|---|---|
| `c.Args[0]`, `c.Flags.Bool("force")`, `c.Passthrough` | `in.ID`, `in.Force`, `in.Passthrough` of the generated input |
| `c.Call("widget get", vars)` and `res.Decode(&v)` | `commands.Do(c, cmdlist.WidgetGetOp, cmdlist.WidgetGetVars{...})`, which gives the typed answer. It sends one request: [a loop](runner.md#send-a-request-from-go) reads every page |
| `c.Query(text, vars, &v)`, `commands.Query` | `commands.Do` or `commands.Lookup` with an operation of `m.Document` |
| `c.Value(name)`, `c.RequireValue(name)` | a call of your function; `commands.ErrNotSet` says that there is no value |
| `c.Print(v)` | `commands.Print(c, v)` |
| `res == nil` on a dry run | the error `commands.ErrDryRun`: return it |
| `c.ReadSecret("Key:", "key-stdin")` | `c.ReadSecret("Key:", in.KeyStdin)`, which gives a `commands.Secret` |
| a secret as a string | `secret.Reveal()` for a program, `c.Show(secret)` for a person |
| `cmd.Flags().GetString("project")` for a flag of the root | `c.RootFlag("project")` |

A command of your own says which flags it has: `DryRun: true`, `Asks: true`, and `Output` for the output flags. Without them it has none.

## In the tests

| Before | Now |
|---|---|
| `commandspec.Equal(cmdlist.List(), res.Model.List)` | gone: comparing the files is enough ([the test](../../examples/commands/start/gen/main_test.go)) |
| reading `cmdlist.List()` | `commandgen.Build(config, options...)` and its `Model` |
| building a list in the test and mounting it | a small package generated for the test |

## What has no successor

List lookups and values as settings, named hooks around requests, templates of the generated code, `lines` formats, `Output.Pretty`, `Unwrap` and `YAML`, `Errors.Messages` and `CodePath`, `Arg.HiddenFlag`, a prefix other than `cli-`. Each can be said in a line of Go or a hook, or was used by nobody we know of.

## What people and scripts notice

Look through this list for the scripts that call your program.

| What | v0.1.2 | Now |
|---|---|---|
| `--limit N` without `--all` | the server's page of N, with its page object | the first N items, one JSON item per line in a pipe |
| `--all` that reaches `MaxItems` | a note, exit 0 | exit 11, `paging_capped` |
| A server that repeats a cursor | exit 1 | exit 11, `paging_loop` |
| Offset paging | ends at a short page | ends at `Total` or an empty page: perhaps one request more |
| An age with a minus, `--since -7d` | in seven days | seven days ago, as `7d`; `+7d` is in seven days |
| A flag for one value given twice | the last one counts | exit 2 |
| An empty ID, `todo get ""` | sent | exit 2 |
| `api graphql --yes` | taken | exit 2, unless `--yes` is on every command |
| A flag of the root in `m.RootFlags` that is not used, empty, or given twice | ignored | exit 2 |
| A field the app fills, in `--input-json` | taken | exit 2 |
| `--select` or `--jq` beside a template or key-value format | often blank output | exit 2; without `-o` they print JSON |
| A field missing that the schema says is there | printed as empty | exit 1 |
| An answer that cannot be printed | exit 1 | exit 12, `output_failed`: the request had run |
| A plain value as a table | with a header `VALUE` | the value alone |
| Exit 10 | `todo delete changes data; pass --yes ...` | the question itself: `Delete todo 1? There is no terminal to ask: pass --yes for yes.` |

The runner's flags stand after the command's words: `acme todo list --json`. `acme --json todo list` is exit 2, as it was in v0.1.2. After a group's name they are taken.

`describe --json` has another shape. Programs that read it change:

| What | v0.1.2 | Now |
|---|---|---|
| `describe --json COMMAND` | the command under `command` | a list with that one under `commands`; a group's name gives the commands of the group |
| `exitCodes` | an object, `{"2":"usage"}` | a list, `[{"exit":2,"name":"usage"}]`, with the other error `codes` of that exit |
| The runner's flags | `flags` at the top, as `-o, --output` | `runnerFlags`: `key`, `flag`, `short`, `doc`; each command names those it takes in its own `runnerFlags` |
| `positional` | names of arguments | objects: `word`, `flag`, `arg`, `type`, `required`, `list` |
| A flag | `list`; `type` without `!` | `repeat`; `type` as in the schema |
| `confirm` of a command that never asks | `null` | not there |
| `output` | `columns` with `title` and `path`, `secretPaths`, `secrets` | `columns` are the titles; which fields are secret is not there |
| `paging` | the names of its arguments | `style`, `items`, `pageSize`, `max`, `maxItems` |
| `values`, `except`, `custom`, hidden commands | there | not there |
| `groups`, `filled`, `inputs`, `enums`, `appFlags` | not there | new |

## Related

- [Changelog of gqlkit-commands](../../gqlkit-commands/CHANGELOG.md) and [of gqlkit](../../gqlkit/CHANGELOG.md): the whole list.
- [Getting started](getting-started.md): the new shape in two files.
