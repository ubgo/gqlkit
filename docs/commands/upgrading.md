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
| `Confirm.Match` (type a value back) | gone: `Confirm.Message` with the value in it |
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
| `Arg.Secret` on an argument given as JSON | `Arg.SecretFields`, the paths of the secret fields in it |

With `InputObjects.Flatten` of 2 or more, a nested field keeps its object's name: `--size-width` where it was `--width`. Set `c.Arg("input.size.width").Flag = "width"` to keep the old flag.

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
| `c.Call("widget get", vars)` and `res.Decode(&v)` | `commands.Do(c, cmdlist.WidgetGetOp, cmdlist.WidgetGetVars{...})`, which gives the typed answer |
| `c.CallAll("todo list", nil)` | a loop over `commands.Do` ([an example](runner.md#send-a-request-from-go)) |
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
| `Summary.Changes` | the git diff of `cmdlist/` |

## What has no successor

List lookups and values as settings, named hooks around requests, templates of the generated code, a typed-back confirmation (`--confirm`), `lines` formats, `Output.Pretty`, `Unwrap` and `YAML`, `Errors.Messages` and `CodePath`, `Arg.HiddenFlag`, other prefixes than `cli-`. Nobody's program needed them that could not say the same in a line of Go.

## What people and scripts notice

- A flag of your root that a command does not use is exit 2, once it is in `m.RootFlags`. It was ignored before.
- A field the app fills is refused in `--input-json` too.
- `--select` and `--jq` beside a template or a key-value format are exit 2; without `-o` they print JSON.
- A paged run may send one more request: a short page no longer ends it, only the total or an empty page.
- `--dry-run` has `"confirmUnsure": true` where it had a list.
- The answer is checked: a field that must be there and is missing is exit 1, where it printed as empty.
- `describe --json` keeps its keys but those of the features above. `values` is gone, and `filled` names the arguments the app gives; how a flag is read stands in its `doc`.
- A question names itself in the error of exit 10: `Delete todo 1? There is no terminal to ask: pass --yes for yes.`

## Related

- [Changelog of gqlkit-commands](../../gqlkit-commands/CHANGELOG.md) and [of gqlkit](../../gqlkit/CHANGELOG.md): the whole list.
- [Getting started](getting-started.md): the new shape in two files.
