# Changelog — gqlkit (CLI)

All notable changes to the `gqlkit` binary. Format: [Keep a Changelog](https://keepachangelog.com/), versioning: [SemVer](https://semver.org/).

Tagged as `gqlkit@vX.Y.Z`. See releases at <https://github.com/ubgo/gqlkit/releases>.

## [Unreleased]

### Breaking

Why: the command generator wrote a list that the runner read again on every run, and settings that disagreed were settled there, sometimes to a wrong result without a word. It now writes plain, typed Go: one function per command that shows everything the command does. Settings that disagree fail the generation with a message naming both, and a renamed argument no longer compiles. Only `pkg/commandgen` and `pkg/commandspec` change; the Go and TypeScript clients do not. Hooks written for v0.14.4 must change:

- The generated package is `Mount`, a typed `Code` struct for the app's own functions, and one file per group, with `types_gen.go` for the variables, arguments, answers and enums. `Generate` compiles it in a temporary folder before it replaces anything, so the module needs `github.com/ubgo/gqlkit/gqlkit-commands` first, and deletes its own files it no longer writes.
- `Fill` and `FillAll` name a function of `Code` instead of a value; `List.Values`, `Arguments`, `Arg.Source` and `Command.Values` are gone. `FillWhenGiven` leaves an optional object alone that nobody gave; `Set` writes a fixed value.
- `Confirm.If` names a function of `Code` too, given the command's typed arguments, and `Confirm.With` gives words of the question. `Confirm.When` and `Confirm.Match` are gone.
- `Page` takes every part by name (`Limit: "list.limit"`, `Items: "rows"`, `Total: "page.total"`), as field paths and not jq. A part inside an object that has a default in the schema is refused: a page would replace that default.
- `ColumnFromFunc(title, "WidgetTags")` and `Format.Code` name functions of `Code`. The format kind `lines`, `Output.Formats` for the whole list, `Pretty`, `Unwrap`, `YAML`, `Table.Time` and `Output.Default` for a terminal or a pipe are gone.
- `ModeReplace`, named hooks, `Templates`, `ClashPrefix`, `CustomSpec.MoreArgs`, `Arg.SendDefault`, `Arg.HiddenFlag`, `Summary.Changes` and the summary's hints are gone. A default a hook sets is always sent; the git diff of the generated code shows what changed.
- `Arg.Secret` is for one text; for a secret inside JSON name it in `Arg.SecretFields`. `m.Copy` makes a second command of an operation and `m.Document` declares a document of the app's own.
- `Command.Document` is only read; `commandspec.Equal`, `Clone`, `ValidateList` and the functions that read a list for the runner are gone, and so is `pkg/jqshape`.

- `Default`, `Fill` and `Set` are for an argument and the fields right under one. Further down they are refused, as is a value for a secret field, one argument for two parts of a page, a question word the paging writes, and `Config.Flags` without `--yes` where a command asks. Each sent something else than was said, or could not be answered.
- `Config.Scalars` is for custom scalars: an enum or a scalar of GraphQL's own is refused there, since it lost its checks.
- `Arg.Default` is empty while the hooks run, also where the schema has a default (`m.Schema` has it). One a hook sets is sent, the schema's own value too, and checked against `Choices`.
- A field with the name of a secret one, in a type `Secrets.Fields` does not name, fails the generation until a hook puts it in `Secrets.Fields` or the new `Secrets.Public` (`"Note.value"`, or `"*.value"` for all the others); the message has both lines to paste. Who hits it: an app with two types that hold a `token`. The second was printed by `api graphql` or masked for nothing, and nobody was told.
- A scalar that `Config.Scalars` reads as `ArgString` is a Go type of its own (`type ProjectID string`), not `string`: a project's id no longer compiles where a workspace's belongs. The app's Go converts at the edge, `cmdlist.ProjectID(text)`.
- `Config.Flags` holds the settings of the runner's flags, which were `Options.Flags` of the app.
- An age (`7d`) is refused in `Arg.Default` and `Model.Set`: it would be the day of the generation for ever.
- An argument that one command marks `Secret` is secret in every command of its root field, `m.Copy` included, and so is a variable of `m.Document` that fills it (`commands.Secret`). Who hits it: an app whose second login command showed the PIN in the shell history.
- Two hooks that give one setting different values fail, whatever the setting, and so do `m.Set`, `m.Rename`, `m.Select` and `m.Page` called twice with different values in one hook. The last one won, without a word. A later hook may still add to a list or a map, and give an argument its own `Fill` after `FillAll`.
- A page, a `Fill`, a `Set` or a hook's `Default` that makes an optional object whose other fields have defaults in the schema fails until a hook decides each of those fields. Who hits it: `--all` over `jobs(filter: {page, state = RUNNING})` read the running jobs only, and nobody had asked for a filter.
- `Choices` that leave out the schema's default fail unless a hook sets a `Default` that is one of them. The default held where nobody gave the argument.
- Names of the schema that are one name in Go each keep their spelling: `Level_HIGH` and `Level_high`, `UserID_userId` and `UserID_userID`, for enum values, arguments, fields of inputs and answers, types and commands. An app that used the plain name of one of two no longer compiles. The first one had it, so a new one before it changed what the app read.
- `Generate` compares with the `describe.json` it replaces: a flag, or a word, that meant one argument and would mean another, while the first is still there, fails and names the lines that settle it. So does one that was the runner's (`--limit`, `--all`, `--output`) and would be an argument's, or the other way round. Who hits it: the API adds an argument `days` beside `input.days`, and a script's `--days 90` went to the new one. `Build` compares nothing.
- A hook that changes what the generator read from the schema fails, whatever the field: `Kind`, `Field`, `Returns`, `List`, `Selection` and `Paging` of a command, `Name`, `Var`, `Field`, `Type`, `Kind`, `List` and `Required` of an argument, an `Operation` and `m.Schema`. `Kind = "query"` on a mutation was believed: `--dry-run` and `describe` called the change a read.
- `m.Field`, `m.Edit` and `m.Rename` fail for a name that is a query and a mutation, and name `m.Query` and `m.Mutation`. Who hits it: the API adds a query `wipe` beside the mutation, and the question, the filled tenant and the secret of the mutation moved to the query.
- An error of a method of the model fails the generation also where the hook drops it. `m.Fill(c, "tennant", "Tenant")` on a line of its own sent every request without the tenant.
- A name a hook gives a command wins against a default one whatever stands first in the schema, also where it is the name the field has by itself. `m.Rename("deleteTodo", "todo delete")` was lost when `deleteTodos` stood above it, and the question went with the other command.
- `Generate` also refuses a command's name that would call another field than in the last `describe.json`, while its own is still there, and a new enum value that is an old one in another case: `--level high` sent `HIGH` and would send `high`.
- `Choices` beside a fill with a flag are checked against the schema's default too: it holds where the fill answers `ErrNotSet`.
- `m.Page` checks the names of a page's parts against each other and against the style: relay with `last` and `before` is refused (it reads `hasNextPage`, so `--all` gave the last page for the whole list, exit 0), and so are a cursor of the other direction in the style cursor, a page number as `Offset`, a number of pages as `Total` and the like. `Next` is no Boolean.
- A name that members of a union give different types (`owner: String` and `owner: String!`) is `<Member>_<field>` for each of them in the default selection, not for all but the first, and the summary says so. A new member before the old one took the plain name, and a column, a template or `--jq '.[].owner'` found nothing, exit 0. `Generate` fails where the last generated files show that an answer called a field something else; `m.Select` settles it.
- `m.FillAll` reaches a copy that `m.Copy` makes after it, and the summary names the commands it fills and the ones it does not. A second command of a filled one was sent without the tenant.
- The field that `Secrets.When` names is asked for also when the API marks it deprecated, and fails the generation where `FilterFields` drops it or it needs an argument. Without it every value was printed as bullets.
- The summary names arguments and input fields that have the name of a secret one and are not marked themselves.

[Move from v0.1.2 of gqlkit-commands](../docs/commands/upgrading.md) has every step, before and after.

### Added

Why: an author of hooks finds a mistake when the code is generated, not when somebody runs a command.

- A change's generated operation carries sample answers, so that a `--jq` that fits none is refused before it is sent. Name every custom scalar in `Config.Scalars`: where an answer holds one without a kind, a misspelt field cannot be told.
- `Model.RootFlags`, `Copy`, `Document`, `Set` and `FillWhenGiven`; `Confirm.With`; `Arg.SecretFields`; `List.GroupSummaries`, the help line of a group.
- `commandspec.ArgDate`, a scalar that is a day, and flags of the type `duration`, `Required` and `Choices` on a command written in Go.
- `describe.json` beside `llms.txt`, from which the program describes itself.
- The summary lists the changes that run without asking.
- The summary names the fields an answer leaves out because the API marks them deprecated: they still work, and a script that read one gets `null` from one generation to the next.
- `CustomSpec.OwnRequest`, for a wrapper that sends its own request: its command has no `--select` and no `--show-secrets`.
- Made-up answers of each mutation in the generated code (`Samples`), over which the library tries `--jq` before it sends.
- `describe` and `llms.txt` list exit 129 and 143 beside 130, all `interrupted`; `commandspec` has `ExitHangup` and `ExitTerminated`.

### Fixed

- A column or `From` that reads `$ENV` or `env` fails the generation; it was empty in every run.
- A fill hands the check of its argument to the library where the Go type does not say it all, so a value outside an enum or a hook's `Choices`, or a time that is none, is exit 2 and not sent.
- Help, `describe` and `llms.txt` say what a command does: `@file` or `-` alone for JSON that can hold a secret, `-o json` only where that flag is, what a pipe gets where a command has a default format, UTC and full times for days, the API's own text of a page limit, the whole path in "another field of input.style", and that a bare group runs its list.
- `describe --json` gives a `--<name>-stdin` flag as the switch it is, with `stdin` and `requiredWithoutTerminal`, and `requiredWhen` for a field its object needs.
- The usage line of a command that runs a program has `[flags]` before `--`. An argument called `_` has the flag `--arg`, or `--arg-json` for an object.
- A schema in several files is read in the order of the file names. The order was another in each run, so fields that two files add to one type changed places in generated code, and a check that the code is up to date failed now and then. Who hits it: anyone whose files `extend` the same type.
- `GroupVerb` makes a plural the singular people use: `movies` is `movie` and no longer `movy`.
- `Positional` with `Default` on a required argument is a word that may be left out; the code did not compile. An optional word before a required one is refused.
- A hook that uses an argument or a command that is not there is told its line, not a Go trace. A name `Naming.Flag` makes that is no flag name, and `Choices`, `Bool` or `File` beside a fill without a flag, are refused.
- Two columns of `Columns` with one title have the title of their whole path (`OWNER NAME`), and a column of longer jq that of the field it starts from.
- The generator settles its own copies of what a hook hands over. It wrote into the slices and structs themselves, so one `Confirm` without a message on two commands asked about the first on both.
- A short form that is no ASCII letter or digit (`-`, `$`) is refused wherever a hook gives one.
- A field that `FilterFields` drops and the paging reads is asked for and no longer printed; the summary names it.
- A summary made from a name reads its verb first or last (`accessTokenCreate` is "Create an access token") and, where it finds none, says "Run the zone word mutation" instead of an odd sentence.
- `Choices` of a hook hold for the same field in the JSON of its object too, in that command alone. The JSON took any value of the type.
- `--all` and `--limit` on a page inside an object that requires another field are exit 2 without it, naming its flag. The object was made and sent without the field.
- `Choices` on an enum whose values differ in case alone: a value that is left out is refused, where it was sent as the choice it looks like.
- A field of an input type that one command marks secret (`Arg.Secret`, `SecretFields`) is secret in every command and at every depth: its own flag is read from stdin, and JSON around it is refused in the command line. It was the marked command and path alone.
- A command whose `Formats` leave out `json` prints one of them where nobody names a format: the table of a list, else the first. It printed JSON in a pipe.

## [0.14.4] — 2026-12-23

### Added
- `pkg/commandspec`: `FlagGap` and `LlmsOptions.Gaps` let llms.txt list, under a translation flag, the commands of a mounted app that take it otherwise (or not at all); `TranslationFlagList` is `TranslationFlags` with each flag's key; `ShowFlag` formats a flag as both show it; `Everywhere(settings, flag)` reports a flag set Everywhere. The `gqlkit-commands` runner fills the gaps from its command tree, so `describe --llms` matches what each command accepts.

### Fixed
- `pkg/commandspec`: the llms.txt intro said every command prints JSON when piped and nothing ever prompts; it now says it of the commands it lists, since the app's own commands are not the runner's.

## [0.14.3] — 2026-12-23

### Added
- `pkg/commandspec`: `FlagSetting.Everywhere` puts a translation flag on every command; only `--yes` takes it (`EverywhereFlags`), so a script can pass `-y` to any command of an app built with `gqlkit-commands`. `RunnerAddsWith(l, c, flag, settings)` is `RunnerAdds` with the app's settings, the one rule the runner, `describe` and `LlmsWith` read; `RunnerAdds` keeps the default behaviour. `CheckFlagSettings` reports a setting that cannot be mounted.

## [0.14.2] — 2026-12-23

### Added
- `pkg/commandgen`: a Go library that generates command lines from a GraphQL schema, for the `gqlkit-commands` runner module. A project calls `commandgen.Generate(commandgen.Config{Schema, Output, Package, Scalars, Naming}, options...)` from its own `gen/main.go` and runs `go run ./gen`; `Filter`, `FilterArgs` and `FilterFields` choose operations, arguments and fields, `Hook` changes the command model in Go, and `Templates` overrides blocks of the generated code or adds files. The output is Go code (`List() *commandspec.List`) plus `llms.txt`. Nothing is switched on from names; detection only feeds the returned summary's hints. There is no subcommand and no config file for it. Guide: [docs/commands](../docs/commands/README.md).
- `pkg/commandspec`: the command list types shared by the generator and the runner, with `FillList` and `ValidateList`.
- `pkg/commandspec`: a table column can be a Go function (`Column.Func`, `ColumnFromFunc(title, f)`, `f` a `func(row map[string]any) string`) and a confirmation a Go condition (`Confirm.If`, a `func(vars map[string]any) bool`), so an app computes a cell (the slugs of a row's environments, joined) or decides whether to ask in Go instead of a jq string. `Columns(specs...)` builds columns from field names, jq paths and `TITLE=.path` pairs.
- `pkg/commandgen`: `RequireHelp()` fails generation when a visible command has no summary or a visible flag, positional argument or custom flag has no help, naming each one; `MissingHelp(list)` returns the same list for a report. An app turns it on so a new schema argument with no description cannot ship as a flag with an empty help line.
- `pkg/commandspec`: `Secrets.When` makes a secret field conditional on a Boolean field beside it (masked only where that field is true or missing); the generator computes each command's `SecretWhen`. `Arg.Needed()` says whether the person must give an argument (required and not covered by a default, value or lookup).
- `pkg/commandgen`: the generator writes a reference to such a function into the generated code and imports its package (`Model.Imports`; it must be an exported top-level function of an importable package, otherwise `Generate` fails and says why). `commandspec.Equal` compares two command lists for a freshness test (`reflect.DeepEqual` never finds two functions equal). `Model.FillAll(arg, value)` fills an argument on every command that has it.
- `pkg/commandgen`: `Model.Edit(field, f)` and `Model.Rename(field, name)` change the command of a root field and fail naming the field when it has none, where changing the nil `Model.Field` returns would panic. `Page`, `Select`, `Fill` and `Positional` return an error for a nil command.
- `pkg/graphqlclient` and the client in generated Go SDKs: `Client.Do` returns the whole answer (`Response`: data, errors, extensions, HTTP status and headers), which a caller needs for a request id or a rate limit and could not get. `WithRequestFunc` calls a function on every request before it is sent, for a token that is only known then. `Execute`, `RawQuery` and `ExecuteWithPartialData` work as before.

### Documentation
- The examples moved from eleven folders at the repository root (the ten `example-*` folders and `internal/tryit`) into one `examples/` folder: `examples/commands/{acme,start,shaping,output,paging,custom,tryit}` for the command-line examples, `examples/go-chat`, `examples/go-mockapi`, `examples/ts` and `examples/cli` for the SDK and CLI examples. Their `example-*:` tasks are now `examples:*:` tasks named after the path (`task examples:commands:acme:test`, `task examples:ts:build`).

### Changed since the pre-release `gqlkit-commands` branch (breaking for code built on it)
- `commandspec.ArgDuration` is gone: the runner never parsed it, so a scalar mapped to it took any text, as a string does. Leave a duration scalar unmapped (a string flag) or map it to `ArgString`.
- The contract the runner reads at run time moved from `pkg/commandgen` to `pkg/commandspec`, so an app binary no longer links the generator (templates, schema loading, globbing, the gqlparser validator): `Llms`, `LlmsWith`, `FlagFor`, `RunnerAdds`, `TranslationFlags` and `ExitCodes`. `commandgen.FlagName` is now `commandspec.FlagSetting`. `LlmsWith` takes `LlmsOptions{Flags, ClashPrefix}`, and `OwnFlags(l, c)` lists the flags a command mounts itself, so llms.txt applies the clash rule as the runner does. `RunnerAdds` takes the list (`RunnerAdds(l, c, flag)`) because `--no-headers` depends on the formats, and the new `FormatNames` and `FormatDef` give the runner and llms.txt one answer.
- One paging type: `commandspec.PagingSpec` is what `Model.Page` takes and what a command carries; `PagingOverride` is gone. `PagingSpec.Start` is a `*int` (nil means 1), so an API that counts pages from 0 can say so.
- `commandgen.SameList` is now `commandspec.Equal`; the error code names are `commandspec.Code*`, and `ExitNames` is built from them.
- `pkg/commandspec`: every closed set is an exported `*Values` slice (`KindValues`, `ArgKindValues`, `CacheValues`, `SecretsValues`...), and `ValidateList` refuses an argument kind it does not know, which the runner would have read as text.
- How input objects become flags is `commandgen.Config.InputObjects` (`Flatten`, `Prefix`, `WholeFlag`). It was `List.Flags.InputObjects`, which a hook could change with no effect, because the flags are made before the hooks.
- Settings that nothing read are gone: `List.Flags.Case` (flag names are `Config.Naming.Flag`), `List.Flags.Lists.Repeat` (a list flag always repeats), `ListBinding.FlagOverride` (keep the argument's `Flag`, with `HiddenFlag` to leave it out of help), `CustomSpec.Replaces` and `CustomSpec.Wraps` (the command that holds the spec is the one replaced or wrapped); with them the helpers `commandspec.FlagName` and `LowerCamel`.
- `ValidateList` refuses what failed only when the command ran, or did nothing: an unknown name in `Output.Default` or a command's `Output.Default` and `Formats`, `Formats` that leave out the format of a plain run with no `Default` set, mode `replace` or `wrap` on a command that is not generated, and a negative `MaxColumns`, `PageSize` or `MaxItems`.
- The summary no longer says that every paging comes "from hook": `PagingFromHook` and `SummaryPaged.From` are gone.

### Fixed since the pre-release `gqlkit-commands` branch
- `pkg/commandgen`: `Model.Select` now sets a list command's default table columns from the selection (its top-level scalar fields, an alias naming its column). Before, the columns stayed the item type's, so a table kept an empty column for a field no longer fetched and had none for a selected one. Columns a hook set stay as they are.
- `pkg/commandgen`: `Invert.Flag` and `BoolMap.Flag` now name the argument's flag (the generator copies them into `Arg.Flag`). Before, they were never read: `Invert{Flag: "open"}` left the flag `--done`, which then sent the opposite of what its name said. `commandspec.ValidateList` refuses a list whose `Invert.Flag` or `Bool.Flag` differs from `Flag`.
- `pkg/commandspec`: `ValidateList` refuses a command whose `Document` does not contain its selection text (`Command.SelectionText()`, `{ <SelectPlaceholder> }`), so a hook that writes its own selection fails generation instead of making `--select` a silent no-op.
- `commandspec.ValidateList` accepts every base exit code in an error map; it refused `ExitInterrupted` (130).
- `pkg/commandgen`: a union whose members answer one field name with two types generates: the later one is asked for as `<Member>_<field>`. The document was invalid and generation failed.
- `pkg/commandgen`: a list-of-lists argument takes one inner list as JSON per use of its flag; it could not be given.
- `pkg/commandgen`: a default a hook sets on an optional argument is sent (`SendDefault` is set for it); the help showed it and the server never got it. A whole-number default above 2^53 is no longer rounded.
- `pkg/commandgen`: a paging path the document does not select fails generation; at run time it read as "no more pages".
- `pkg/commandgen`: a secret path that two union members share under different `Secrets.When` conditions is masked always.
- `pkg/commandgen`: a hidden flag whose name another argument has is renamed with a note instead of dropped, and the fields of an input argument named `_` get usable flags.
- `pkg/commandspec`: `ValidateList` refuses flags the runner could not mount, naming the setting: two flags or two short forms with one name (an argument, a value, a custom flag, the format flag), `--help` and `-h`, a name with a blank or `=`, positions with a gap or a double. Some made the app panic at start-up, others dropped one of the two. It also refuses `Positional` and `Passthrough` on a wrapped command, which takes the generated command's own arguments.
- `pkg/commandspec`: an entry a hook sets to nil (a value, a format, an argument, a custom flag) is removed, as a nil command already was; it was a panic.
- `pkg/commandspec`: llms.txt no longer tells the reader to pass `--` for a translation flag the app turned off, and it says how JSON is given (`JSON, @file or -`), as the help does. The new `Usage` and `ArgNotes` write those lines for both.
- `pkg/commandgen`: every error of `Generate` and `Build` starts with `commandgen: `, once; only some did. `Generate` refuses an empty `Config.Output` before it reads the schema and runs the hooks.
- `pkg/commandgen`: a page-size, offset or page-number argument the schema requires (`limit: Int!`) gets the first page's value as its default. It showed "(required)", and even `--all` failed without it.
- `pkg/commandgen`: a `Secrets.Fields` or `Secrets.When` entry the schema does not have fails `Generate`; a misspelt one masked nothing. A secret field read through an interface, and a root field that is itself secret (`Mutation.rollToken`), are masked. The new `Command.SelectSecrets` lists the secret fields `--select` could ask for.
- `pkg/commandgen`: a command, alias or `Groups` alias a hook gives a taken name (another command's, a group's, a built-in's, `help`) fails `Generate`; some of these failed only at `Mount`, and an alias of a group that has no command did nothing.
- `pkg/commandgen`: `Output.Table.MaxColumns` set in a hook changes the generated default columns; they were picked before the hooks ran and stayed at 8.
- `pkg/commandspec`: llms.txt could name a `--cli-no-headers` on a command that cannot print a table; it now uses the same `--no-headers` rule as the runner.
- `pkg/commandspec`: `FillList` sets `SendDefault` on a required argument that a hook gave a default, so the runner sends it; `pkg/commandgen`'s llms.txt marks such an argument required no more.

## [0.14.1] — 2026-11-06

### Fixed
- Go: generation no longer fails when a schema type already uses an interface or union wrapper's name. The Shopify Admin schema has union `SubscriptionDiscount` and object `SubscriptionDiscountValue`, and 0.14.0 stopped with `generated Go name collision: wrapper SubscriptionDiscountValue for UNION "SubscriptionDiscount" collides with schema type "SubscriptionDiscountValue"`. The wrapper now gets a `_` suffix (`SubscriptionDiscountValue_`) and the schema type keeps its name, following the existing collision rule. Every reference uses the new name: struct fields, operation results and list elements. `clientgen.ErrGoNameCollision` is no longer returned and is marked deprecated.
- Go: a selector constructor no longer clashes with another type's selector. Object `NewTodo` (selector `NewTodoFields`) next to object `Todo` (constructor `NewTodoFields`) declared `NewTodoFields` twice; `Todo`'s selector is now `TodoFields_` with constructor `NewTodoFields_`, used by `On<Type>`, nested field selectors and `Select`.
- `generate-ts` (TypeScript): with a scalar codec, an encode plan no longer clashes with an input type. Input `F` (plan `FEncodePlan`) next to input `FEncodePlan`, or an input named `InputEncodePlan`, failed `tsc` with duplicate identifiers. The plan now gets a `_` suffix (`FEncodePlan_`) and the runtime `InputEncodePlan` type is imported under an alias when an input takes its name. Input type names never change. A plan's doc comment now names its input type instead of the plan.
- Schemas without such clashes generate exactly what 0.14.0 generated.

## [0.14.0] — 2026-10-13

### Breaking
- Go: results and fields of interface or union type are now `types.<Name>Value` wrappers (were `types.<Iface>` / `interface{}`); read the concrete value from `.Value`.
- Go: generated SDKs require Go 1.24+ (`inputs/opt.go` uses `omitzero`; an older toolchain fails with `undefined: gqlkit_SDK_requires_Go_1_24_or_newer`).
- TypeScript: nullable output fields, list elements and operation results are typed `T | null` (were `T` / `T | undefined`); compare with `== null`.
- TypeScript: an operation returning an object type must call `select()` before `execute()`, `executeRaw()` or `getOpFragment()` (a compile error otherwise).
- TypeScript SDKs generated by this version need gqlkit-ts 0.3.0.

### Added
- `generate-ts` (TypeScript): generated operation builders' `execute()` and `executeRaw()` take an optional `RequestOptions` (`{ signal }`) and pass it to the client, so a request can be cancelled with an `AbortController`. An already-aborted signal sends nothing. `RequestOptions` is re-exported from `builder/index.ts`. This is additive: existing calls are unchanged.
- `generate-ts`: `--prune` deletes leftovers of removed types and operations from the output directory, and `--dry-run` lists what `--prune` would delete without deleting anything. This is the same rule as `generate`: only regular files whose first line is gqlkit's generated banner and that the current run did not write. Hand-written files, symlinks and files from other tools are never touched. Generated subdirectories left empty (e.g. `mutations/` after the schema drops its mutation root) are removed. `--dry-run` without `--prune` is rejected. Every generated `.ts` file, including `builder/index.ts`, now starts with the banner.
- `generate-ts` (TypeScript): `config.jsonc` can loosen how nullable output fields are typed, for code migrating from SDKs that typed them as `field?: T`. Set `"nullable": "null-undefined"` to type nullable output fields, selector results and operation returns as `T | null | undefined`. The default `"null"` keeps `T | null`. `"nullableOverrides"` sets the mode per type (`"Todo"`) or per field (`"Todo.priority"`, `"Query.now"`); a field key beats a type key, and a type key beats the global setting. List elements always stay `T | null`, and inputs and arguments are not affected. An unknown mode, or an override naming no object or interface type or field, is rejected.
- `generate-ts` (TypeScript): scalar codecs. Before, a binding only changed the TS type, so a `DateTime` bound to luxon still arrived as a string. A binding can now name functions that convert values: `"DateTime": { "type": "DateTime", "import": "luxon", "decode": "fromISO", "encode": "toISO", "codecImport": "../../codecs.js" }`. `decode` runs on every value of that scalar in a response: selected fields at any list depth, union and interface fragments, and scalar operation results. `encode` runs on every value sent: scalar arguments and codec fields of input objects, including nested and recursive inputs, through a generated `<Input>EncodePlan`. `codecImport` is a module path resolved from the generated `scalars/` directory, like `import`. A codec without a module, a module without a codec, or a name that is not a plain identifier is rejected when the config loads. When a single operation fails with `GraphQLErrors` that carry partial data, that `err.data` is decoded too before the error is rethrown. If the partial data itself fails to decode, `err.data` is set to `undefined` and `err.decodeError` holds the `ScalarCodecError`. A schema with no codec generates exactly the same SDK as before. Requires the matching gqlkit-ts runtime.
- `generate-ts` (TypeScript): GraphQL unions and interfaces can now be selected. Each one gets a `fields/<type>.ts` selector with an `on<Type>()` method per member or implementation, which adds an inline fragment (`... on Todo { … }`). `__typename` is always requested, so results are a discriminated union you can narrow with `switch (r.__typename)`. Operations and fields returning a union or interface get `select()` / a selector callback like object types. An operation executed without `select()` sends `{ __typename }`, so it is still a valid query (before, `search` with no selection set was rejected by the server). Shared interface fields apply to every member. `types/index.ts` now has `export type SearchResult = Todo | User;` instead of `any`. An interface field that clashes with an `on<Type>()` method gets an `_` suffix.
- `gqlkit generate --prune` deletes files in the output directory that start with the gqlkit generated-code banner but were not produced by this run (e.g. removed types or operations); files without the banner are never touched. It also removes generated subdirectories the prune leaves empty (e.g. `mutations/` after the Mutation root is removed); directories holding anything else are kept. `--dry-run` (with `--prune`) lists them without deleting.
- Generated `graphqlclient.HTTPError{StatusCode, Body}` for non-200 responses whose body is not a GraphQL response.
- `batch.ErrInvalidAlias`, `batch.ErrVariableCollision`, `batch.ErrNilBuilder` returned before any request is sent.
- Nullable input fields can be generated as `inputs.Opt[T]`, which has three states: unset (omitted), `inputs.Null[T]()` (sent as `null`) and `inputs.Some(v)`. It is the only way to clear a field in an update mutation. Configure it in config.jsonc with `"inputs": {"optional": "pointer" | "opt", "overrides": {"Type": mode, "Type.field": mode}}`; a field override beats a type override, which beats the global setting. The default stays `pointer` for this release; `opt` is recommended for new SDKs. Unknown modes, types and fields are rejected. Every SDK now ships `inputs/opt.go`, which needs Go 1.24+ (`omitzero`).
- GraphQL interfaces and unions are now fully usable. Each one gets a `<Name>Value` wrapper whose `Value` is the concrete `*T`, picked by `__typename`. An unknown `__typename` does not fail: `Value` is nil and `Typename` and `Raw` keep the server's JSON. Member types implement `Is<Name>()`. Selectors always request `__typename` and gain `On<Type>(func(*TypeFields))`, which emits an inline fragment `... on Type { ... }`. Query results and fields of these types return the wrapper.
- Generated Go SDKs now enforce Go 1.24+: `builder/` and `inputs/` carry a `go_version_guard.go` (`//go:build !go1.24`) that fails an older toolchain's build with `undefined: gqlkit_SDK_requires_Go_1_24_or_newer` instead of letting `omitzero` be silently ignored.

### Changed
- `generate-ts` (TypeScript): an operation that returns an object type can no longer run without `select()`. The server rejects it ("must have a selection of subfields"), and before this change it compiled and failed at runtime. The builder's result type now starts as `SelectionRequired`, and `execute()`, `executeRaw()` and `getOpFragment()` are a compile error (TS2684) until `select()` is called. An empty selection (`select(f => f)`), plain-JS callers and `batch()` get a clear client-side error before any request is sent. Union and interface returns stay valid without `select()` (they send `{ __typename }`). Operation files no longer import the return type from `../types`.
- `generate-ts` (TypeScript): selections on an interface now always include `__typename`, and the selector's default result type is the discriminated union of its implementations (`{ __typename: "Todo" } | { __typename: "User" }`) instead of `{}`. Code that annotated an interface result without `__typename` still compiles. Code that relied on a union being `any` now gets real types.
- `generate-ts` (TypeScript): generated types now say where the server can send `null`. This is a type-level breaking change; release it as a minor version bump. Nullable output and input fields are `field?: T | null` in `types/index.ts` and `inputs/index.ts` (they were `field?: T`). A field picked with a selector is always present, so its narrowed result is `field: T | null`, not optional. Nullable list elements are `(T | null)[]` (`[Int]` was `number[]`). A non-`select()` operation with a nullable return resolves to `Promise<T | null>`. Nullable arguments and input fields accept an explicit `null`, so a value can be cleared. Code that annotates these values as `T | undefined`, or compares them with `=== undefined`, now fails `tsc`. Use `T | null` or `== null` instead. Binding text that ends in an arrow or conditional type is parenthesised (`(() => string) | null`) so `| null` is not absorbed into it.
- `generate` now fails when the SDK import path cannot be determined (no `--module` and no `go.mod` at or above the working directory), instead of emitting unbuildable `"/types"` imports; `go.mod` is now found in parent directories too.
- `generate` and `generate-ts` reject stray positional arguments (an unquoted `-s ./schema/*.graphql` expanded by the shell) with a hint to quote the glob, and fail when an explicit `-c` file does not exist.
- Every generated Go file now starts with `// Code generated by gqlkit. DO NOT EDIT.` (builder, graphqlclient and batch had no banner; the others wrongly said "ent").
- Type, enum, input and interface descriptions are emitted as attached doc comments; a query/mutation field's description becomes its builder's doc comment.
- In the default `pointer` mode, a non-nil empty slice in a nullable list input field is now sent as `[]` (it used to be dropped) when the SDK is built with Go 1.24+, via a generated `inputs/inputs_json.go` (`//go:build go1.24`). A nil slice is still omitted. With an older toolchain the struct tags are unchanged (`omitempty`), so an unset field is never sent as `null`.
- **Breaking (generated API):** results and fields of interface or union type change from `types.<Iface>` / `interface{}` (which could not be decoded) to `types.<Name>Value`.
- Go identifiers that would collide are suffixed with `_` in schema declaration order, so the SDK compiles. Cases covered: an argument named like a builder method (`select` → `Select_()`, also `execute`, `buildQuery`, `getClient`, ...), two arguments, fields, root operations or files that PascalCase to the same name (`user_name` / `userName` → `UserName` / `UserName_`), a field shadowing a generated `Is<Iface>()` / `On<Type>()` / `MarshalJSON` method, and enum values that differ only by case (`ACTIVE` / `active`) or clash with an enum type name. GraphQL names on the wire are unchanged; schemas without collisions generate exactly as before.

### Fixed
- `generate-ts` (TypeScript): the generated SDK now compiles under Node's native ESM (`"type": "module"` with `moduleResolution` `node16`/`nodenext`). Before, every relative import failed with TS2835. Relative imports now carry explicit `.js` extensions, and directory imports point at the barrel file (`../enums/index.js`, `./user.js`). This works unchanged under `bundler` and `commonjs`/`node10` too. Paths you write yourself in a binding's `import` are emitted verbatim, so under Node ESM write them with the extension (`"./brand.js"`).
- `generate-ts` (TypeScript): a scalar binding with no TypeScript `type` is now rejected with an error that names the scalar and shows the TS form. The usual case is a Go-generator binding such as `{ "model": "time.Time" }` copied into the TS config. Before, it generated `export type DateTime = ;` and exited 0.
- `generate-ts` (TypeScript): a scalar binding that is a union, intersection, function or other compound type (e.g. `"ID": "string | number"`) lost its meaning inside a GraphQL list, because `[]` was appended straight onto the binding text: `[ID!]` rendered as `string | number[]` (a string, or an array of numbers) instead of `(string | number)[]`. Such element types are now parenthesised in object and input fields, field selectors, operation arguments and operation return types, including nullable and nested lists. Simple bindings (`string`, `Record<string, unknown>`, `Array<string | number>`) render unchanged. (old issue #5)
- `generate-ts` (TypeScript): operation arguments and return types of an unbound custom scalar (e.g. `when(at: DateTime!): DateTime` with no `DateTime` binding) were typed `any` while the operation file still imported the `DateTime` alias, which left an unused import that fails `tsc` under `noUnusedLocals`. They now use the scalar alias, the same type object and input fields already used. A binding that is a bare type name without `import` (e.g. `"DateTime": "Date"`) and a redeclared `String` scalar with an `import` binding are rendered the same way.
- `generate-ts` (TypeScript): a schema field, argument or operation whose name matched a member of the generated class no longer breaks the SDK. Before, a field named `constructor` or `selection`, an argument named `builder`, `select`, `execute`, `executeRaw`, `getOpFragment` or `constructor`, or a query named `client` produced duplicate-member or second-constructor errors in `tsc`. Generated classes now keep their state in `#private` fields, and a schema name that equals one of the class's own methods gets an `_` suffix (`select` argument → `select_(v)`, `constructor` field → `constructor_()`). Names that don't clash are unchanged. Generated selectors and `select()` also no longer use `return this as any`; they return a correctly typed instance that shares the same selection.
- Generated SDK did not compile for non-null enum, interface or custom-scalar query results, or scalars bound to non-struct types such as `int16` / `encoding/json.Number` ("invalid composite literal").
- A binding whose package name ends in `types`/`inputs` (e.g. `dbtypes.Money`) added an unused import of the SDK's own `types`/`inputs` package.
- Two scalars bound to the same package (`Time` and `DateTime` → `time.Time`) produced a duplicate import; interface fields and `_` placeholder input fields could leave unused imports.
- Bindings from one `clientgen.New` call leaked into later generators in the same process.
- `Client.RawQuery` always returned an empty payload.
- GraphQL errors sent with a non-200 status (gqlgen's 422 validation errors) are now returned as `GraphQLErrors` instead of an opaque status error.
- `batch.RunQueries`/`RunMutations` silently merged two aliases whose namespaced variables collided (alias `a` + arg `b_c` vs alias `a_b` + arg `c`); invalid aliases and nil builders are now rejected.
- Union-typed fields were generated as leaves without a selection set, so the server rejected every query that selected them.
- Interface-typed query results failed to decode (`cannot unmarshal object into ... types.Node`).
- Bindings with pointer or slice prefixes (`*math/big.Int`, `[]*github.com/x/y.T`) produced an invalid import path (`"*math/big"`); the prefixes now stay on the Go type and the import is the package path. A nullable field of a pointer-bound scalar is no longer double-pointered.

### Removed
- Unused exported Go symbols in `clientgen`: `InputTypeDef`, `InputFieldDef`, `InputTypeDefList`, `TypeDefList`, `ErrSchemaNotFound`, `ErrSchemaParseFailed` (no callers anywhere in the repo).

### Documentation
- New documentation index (`docs/README.md`) with a twelve-step learning path, a "start from your goal" table and an index of every guide and runnable example.
- Step-by-step Go guides (`docs/go/`: client, selecting fields, arguments and inputs, types and scalars, errors, batching, low-level builder), each backed by a runnable program under `examples/go-mockapi/cmd/`.
- CLI guides (`docs/cli/`: generate Go, generate TypeScript, config.jsonc, fetch schema, filter schema, programmatic use) and the `examples/cli/` scripts.
- Decision guides (`docs/choosing/`): query-first vs gqlkit, Go vs TypeScript, schema source, CLI vs Go program, scalar bindings, client setup by app type, which execute method, single vs batch, when to regenerate.
- The README no longer says an unselected field is a compile error in Go (only the TypeScript SDK narrows), no longer tells Go SDK users to `go get` gqlkit or import `gqlkit/pkg/graphqlclient` (the generated SDK is self-contained), passes `-m "$(go list -m)/sdk"`, and documents `batch.RunMutations`.
- The `gqlkit` module README was rewritten: both commands' flags, config, generated layout, Go API and pitfalls.
- Docs cover union/interface selectors, Opt[T] inputs, --prune/--dry-run, and the TypeScript null-mode and codec config.

## [0.13.0] — 2026-10-13

### Changed
- The Go module path is now `github.com/ubgo/gqlkit/gqlkit` (was `github.com/khanakia/gqlkit/gqlkit`). Update imports, `go get` and `go install` lines to the new path. Generated Go SDKs now import `github.com/ubgo/gqlkit/...`.
- Licensed under Apache-2.0 (was MIT).

## [0.10.0] — 2026-07-03

### Fixed
- `generate` (Go): the `-m` / `--module` value was dropped, so cross-package imports in the generated SDK came out as `import ( "" )` / `import ( "/types" )` and the SDK didn't compile. `--module` is now threaded into every local package import (`types`, `enums`, `scalars`, `inputs`, `fields`, `builder`, `graphqlclient`, `batch`), each emitted as `<module>/<pkg>`. `go build ./...` on the generated SDK now succeeds. The `cmd/generate` programmatic API (which sets `Package` directly) was unaffected. (old issue #4)
- `generate` (Go): object-typed struct fields were emitted by value, so any GraphQL object cycle (e.g. Shopify's `ProductVariant` → `QuantityRule` → `ProductVariant`) produced an `invalid recursive type` build error. Object and input-object fields are now always pointers (`*T`, and `[]*T` in lists), which both breaks the value cycle and models nullable objects. (old issue #4)
- `generate` (Go): schemas whose query root is named non-conventionally (e.g. Shopify's `QueryRoot`) leaked the introspection meta-fields `__schema` / `__type` into the generated `types.go`, referencing the ungenerated builtin `__Schema` / `__Type` types (`undefined: __Schema`). All `__`-prefixed meta-fields are now excluded from generated structs and their import collection. (old issue #4)
- `generate` (Go): GraphQL type names that aren't capitalized generated **unexported** Go identifiers, undefined when referenced from another generated package (`undefined: scalars.timestamptz`, `enums.order_by`). Hasura schemas (`timestamptz`, `uuid`, `jsonb`, `order_by`) and Apollo Federation types (`_Service`, `_Entity`) hit this. Generated Go type identifiers are now always exported — the first letter is capitalized and leading underscores are stripped (`timestamptz` → `Timestamptz`, `_Service` → `Service`) at every definition and reference site. GraphQL field/JSON names are unchanged; already-exported names (`JSON`, `DateTime`, `ID`) are untouched. (old issue #4)
- `generate` (Go): placeholder fields named `_` (the Apollo Federation empty-type marker, `_: Int`) produced an empty Go identifier — `func (q *QueryRoot) () *Builder`, a syntax error. Fields whose name yields no valid Go identifier are now skipped. (old issue #4)
- `generate-ts` (TypeScript): the same `_` placeholder field produced a broken operation builder — `queries/_.ts` with a generic `Builder` class (colliding across multiple placeholders) and an empty GraphQL operation name. Such fields are now skipped, mirroring the Go generator. Non-conventional query-root names (e.g. `QueryRoot`) and Hasura/Federation lowercase type names are valid TypeScript and continue to generate as before.
- Generator internals: a scalar binding in `config.jsonc` with an empty or unresolvable `model` used to panic the generator (nil dereference in the Go-type resolver). It now degrades to `any` / a same-package type. `ToSnakeCase` (used for generated file names) is now UTF-8 safe.

### Changed
- `generate` (Go): generated `types.go` now emits object/input-object fields as pointers (see Fixed above). This changes the shape of generated structs — regenerate consumers after upgrading.

## [0.9.0] — 2026-05-10

### Added
- Generated Go SDKs now ship a `batch/` package — `RunQueries` / `RunMutations` merge multiple builders into a single GraphQL operation with aliased root fields, decoded into one struct via `json` tags. One HTTP round trip for N queries.
- `OpFragment` + `BaseBuilder.GetOpFragment(alias)` on the runtime builder so each generated op can be spliced into a batched document.
- `QueryMarker` / `MutationMarker` zero-size embeds emitted by the operation template — give the type system a compile-time discriminator so mixing query + mutation builders in `RunQueries` is rejected at compile time.
- `ExecuteWithPartialData` on the generated `graphqlclient.Client` so partial-success batches still populate the destination struct alongside any GraphQL errors.

### Changed
- Generated query / mutation builders now embed a kind marker (`builder.QueryMarker` for queries, `builder.MutationMarker` for mutations) in addition to `*BaseBuilder`. Existing call sites are unaffected; the marker only matters when passing a builder to the new `batch` package.
- Generator orchestration adds a `generateBatchFiles` step (writes `<sdk>/batch/batch.go`).

### Documentation
- New "Batching multiple queries in one request" section in `docs/getting-started-go.md`.
- New `gqlkit/pkg/batch/README.md` documenting the upstream and generated faces of the package.
- WHY-comments across the new code explaining the marker pattern, partial-tolerant decoding, deterministic alias sort, and the optional `partialExecutor` interface.

## [0.8.0] — 2026-04-27

### Fixed
- Self-referencing object fields (e.g. `Item.parent: Item`, `KpiSnapshot.comparison: KpiSnapshot`) were generating as scalar leaves — `addField("parent")` with no selector callback — producing invalid GraphQL when used. The over-eager `baseName != def.Name` guard in `clientgents/field_sel_gen.go` and `clientgen/field_sel_gen.go` is removed; self-imports remain skipped (the only thing the guard was actually needed for). Affects both Go and TypeScript SDK generators.

## [0.7.0] — 2026-03-22

### Added
- `gqlkit-sdl` companion CLI gains a `--format json` flag for JSON SDL output (paired release).

### Changed
- Documentation clarifies the `--package` flag — passing a full import path (`example/sdk`) sets both the Go package name and the import root.
- `examples/go-chat` updated to track current generator output.

## [0.6.0] — 2026-03-18

### Added
- `--package` flag accepts a full Go import path. The generator splits it into a package name (last segment) and import path (all of it), so generated `import "<root>/builder"` etc. stay consistent across consumers.

## [0.5.0] — 2026-03-18

### Added
- Auto-detect SDK import path from the consumer's `go.mod`. Eliminates the need to pass `--package` for the common case where the generated SDK lives inside the same module that's invoking `go run`.

## [0.4.0] — 2026-03-18

### Added
- `graphqlclient` package is now generated *into* the SDK — generated SDKs are fully self-contained, no runtime dependency on the gqlkit module.
- `--config` flag is now optional. When omitted, gqlkit ships with a sensible default scalar binding set (built-in primitives only).

### Changed
- Generated imports use full GitHub module paths (`github.com/.../sdk/builder`) instead of relative paths.

## [0.3.0] — 2026-03-18

### Added
- `-o` shorthand for `--output`, `-c` shorthand for `--config`.

### Changed
- `--config` flag is optional (default scalar bindings used when absent).

## [0.2.0] — 2026-03-18

### Added
- TypeScript codegen support — `gqlkit generate-ts` emits a typed builder SDK consuming the [`gqlkit-ts`](https://www.npmjs.com/package/gqlkit-ts) npm runtime.
- Custom scalar examples — `Cursor`, `DateTime`, `JSON`, `Metadata` — wired through mockapi and the example SDKs.
- AI-friendly documentation (`docs/ai-friendly.md`) explaining why the builder pattern works well for AI-assisted coding.
- "Comparison vs genqlient / GraphQL Code Generator" section in the README.
- `CONTRIBUTING.md` with development setup.

## [0.1.0] — 2026-03-17

### Added
- Initial release. Cobra CLI with `generate` and `version` commands.
- GoReleaser-driven monorepo release workflow — tags of the form `gqlkit@vX.Y.Z` build via `.goreleaser.yml`; `install.sh` pulls the latest matching release.
- Stable download URLs (no version in artifact names).
- Generated SDK structure: `types/`, `enums/`, `inputs/`, `scalars/`, `fields/`, `queries/`, `mutations/`, `builder/`.

[0.14.3]: https://github.com/ubgo/gqlkit/releases/tag/gqlkit%40v0.14.3
[0.14.2]: https://github.com/ubgo/gqlkit/releases/tag/gqlkit%40v0.14.2
[0.14.1]: https://github.com/ubgo/gqlkit/releases/tag/gqlkit%40v0.14.1
[0.14.0]: https://github.com/ubgo/gqlkit/releases/tag/gqlkit%40v0.14.0
[0.10.0]: https://github.com/ubgo/gqlkit/releases/tag/gqlkit%40v0.10.0
[0.9.0]: https://github.com/ubgo/gqlkit/releases/tag/gqlkit%40v0.9.0
[0.8.0]: https://github.com/ubgo/gqlkit/releases/tag/gqlkit%40v0.8.0
[0.7.0]: https://github.com/ubgo/gqlkit/releases/tag/gqlkit%40v0.7.0
[0.6.0]: https://github.com/ubgo/gqlkit/releases/tag/gqlkit%40v0.6.0
[0.5.0]: https://github.com/ubgo/gqlkit/releases/tag/gqlkit%40v0.5.0
[0.4.0]: https://github.com/ubgo/gqlkit/releases/tag/gqlkit%40v0.4.0
[0.3.0]: https://github.com/ubgo/gqlkit/releases/tag/gqlkit%40v0.3.0
[0.2.0]: https://github.com/ubgo/gqlkit/releases/tag/gqlkit%40v0.2.0
[0.1.0]: https://github.com/ubgo/gqlkit/releases/tag/gqlkit%40v0.1.0
