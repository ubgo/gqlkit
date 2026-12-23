# Changelog — gqlkit-commands (Go module)

All notable changes to the `github.com/ubgo/gqlkit/gqlkit-commands` Go module, the runner for command lines generated from a GraphQL schema. Format: [Keep a Changelog](https://keepachangelog.com/), versioning: [SemVer](https://semver.org/).

Tagged as `gqlkit-commands/vX.Y.Z` (the path-prefixed form Go requires for a nested module); there is no binary and no GitHub Release asset. The generator half lives in the `github.com/ubgo/gqlkit/gqlkit` module (`pkg/commandgen`, `pkg/commandspec`); see its [changelog](../gqlkit/CHANGELOG.md).

## [Unreleased]

Why: the runner's own claims (help, `describe`, `llms.txt`, the docs) and its behaviour disagreed in many places, and some settings were accepted but not honoured, so an AI agent or a script reading them was misled. A gap hunt found 48 such gaps across both modules; these are the runner's. Requires the `github.com/ubgo/gqlkit/gqlkit` release made from the same branch.

### Breaking
- Every output format masks secret fields (key-value, dotenv, lines, templates and Go renderers too), unless `--show-secrets` or the command is `SecretsShow`. `api graphql` and a custom command's raw `c.Print` mask by field name by default.
- A time age means the past (`7d`, `-7d`); `+7d` is the future. `-7d` meant the future before.
- An added command refuses words beyond its `Positional` (exit 2); set `CustomSpec.MoreArgs` or `Passthrough` to take more.
- A plain value's table has no header row.
- `--show-secrets` is mounted on custom commands and `api graphql` only when the app declares secret fields.
- `api graphql` no longer takes `--yes` (unless `Everywhere`): it asks nothing, so the flag only suggested a confirmation that never came; a script that passed it gets exit 2. The agents guide says a mutation sent through it runs unconfirmed. The other built-ins (`describe`, `api`, `completion`, `help`) take no translation flag but an `Everywhere` one.

### Added
- A confirmation can ask for an argument's value typed back (`Confirm.Match`), for a change a plain yes should not cover: at a terminal the person types the value, anything else cancels with exit 10; `--yes` does not skip it; without a terminal only `--confirm <value>` with the same value runs the command, so a script or an agent must name exactly what it changes. `--confirm` is a translation flag (`FlagConfirm`) on those commands only, renamed, turned off or moved aside by a clash as the others. Help, `describe --json` (the confirmation's `match`) and `llms.txt` say so.
- A positional argument keeps its flag as a second way in: `run-job abc` and `run-job --id abc` send the same, and giving both is exit 2 naming the argument; a variadic list keeps its list flag. Help, `describe --json` (the flag with `positional`) and `llms.txt` show both. Before, `m.Positional` dropped the flag, so a script that passed `--id` was refused.
- `describe --json` lists each command's `runnerFlags` and the groups; `describe --json COMMAND` describes any mounted command (a group, a built-in, the app's own).
- A group shows its `List.GroupSummaries` line in help.
- Custom flags: `Required`, `Choices` (completed in the shell), the `duration` type (`Flags.Duration`) and the list's comma rule for strings.
- Shell completion of enum values, custom `Choices` and `-o` formats, registered by `App.Run` only when the shell asks (cobra keeps registered functions for the whole process).
- Exit 12 `output_failed`: the request was answered (a mutation ran), but its answer could not be printed (a key the style cannot write, a renderer's error, a `--jq` result the table cannot show). It was exit 1 or 2 before, which read as "nothing happened".
- `Ctx.CallAll(name, vars)`: a handler gets every item of a paged generated command through the command's own paging (offset, cursor, page number), as `--all` does, without paging code of its own; the acme example's `todo stats` uses it. `Ctx.Call` sends one request and its docs now say a paged command answers with one page: a handler that counted with it saw only the first page (20 of 25 users) without a hint.

### Changed
- A paged command without `--all` gives every format (lines, templates, key-value, Go renderers) its items, as `-o table` does; only JSON and YAML print the page object.
- `--jq` has one meaning wherever stdout goes: it runs once over the answer, and with `--all` over the list of every item, so `--all --jq length` prints the count on a terminal, in a pipe and under every `-o`. In a pipe it ran once per streamed item before (`length` printed each item's field count, `map(.id)` failed with exit 2 after the request ran); a `--jq` run now collects the pages instead of streaming NDJSON. With `Output.Unwrap` off, `--jq` sees the field's value in JSON and YAML too, as it did in the other formats.

### Fixed
- A format the answer cannot fill is refused with exit 2 before the request is sent, so a mutation never runs when its answer cannot print: a lines `Path`, key-value `Key`/`Value` or template field the rows lack, a template range over one object or a plain value, a table of rows with no plain field. The check reads the request document (with `--select`, fragments and `api graphql` documents) and is skipped under `--jq`.
- `describe --llms` follows `Options.MaskSecrets` and each command's output settings; describe gives the runner's text for `--limit`.
- A required input object and its required object fields are checked before sending (exit 2) instead of failing on the server (exit 9); a secret JSON or input object is read only from `--<flag>-stdin` and never shown in a dry run.
- A table of rows with no plain field prints JSON, and `-o table` there is exit 2; a `--jq` result the table cannot show is exit 12, not exit 1.
- A bare group takes its list command's own flags; a group of only hidden commands is hidden; `help <unknown>` is exit 2 with the JSON error line.
- `--all --dry-run` shows the first page's real variables; `Ctx.Call` of a replaced command pages and limits; a wrapper sees the items under `--all`; after hooks see the variables that were sent.
- `Mount` refuses flag settings that cannot be mounted as written, and a page-size argument filled by `--limit` where that flag is off.
- An unknown word under any command with subcommands, cobra's `completion` and a group the app adds after `Mount` included, is exit 2 with the JSON error line, not help with exit 0.
- `describe --help` says it prints JSON by default (indented on a terminal, one line with `--json`). Flags that exclude each other are exit 2 before anything is sent instead of one being dropped: `describe --json --llms`, `api graphql --query` with `--file`, and `--json` with another `-o` format (or a command's format flag with a different `-o`).
- Usage errors never repeat a value: a `--jq` error says what failed (a parse error with its place in the expression) without the expression or the answer's value, a flag's wrong value is no longer quoted through its reason (`--secret=x`), and `describe` repeats only a command path. An unknown command, help topic or describe path is named back when it is shaped like a command name (`unknown command "lst" for acme todo`); any other word is not.
- `describe --json` of a bare group lists the same flag objects as the list command it runs (`arg`, `type`, `kind`, `choices`, `forms`, clash flags), not cobra's flag types. Its help no longer says a flag can be given as a word ("or the word ROLE"): a group takes no words.
- The guides name no version that is not released yet; `task commands:lint` refuses a doc that names a module version missing from that module's CHANGELOG.
- Ctrl-C at a prompt ends the prompt's line before the error. A table the runner makes from the rows (a single object, a list under `--select`) takes its columns in the order of the selection that was sent, as the generated list columns do, not in the order a server sent the keys. Getting started says to generate before the first `go mod tidy`.
- Two inputs that read stdin in one run (a `--<flag>-stdin`, or `-` for a JSON, input-object or file argument, as a flag or a word) are exit 2 "both read stdin" before stdin is read; before, `--input-json -` parsed what `--password-stdin` was meant to read and its error quoted the secret's first character. JSON that does not parse is named by flag and byte offset, never quoted.
- An input object's JSON that is not an object (`--input-json '[1]'`, a string, a number) is exit 2 "takes a JSON object" from argv, a file, stdin or `--<flag>-stdin`; from stdin it was sent as it was. The secret-field refusal of inline JSON comes only when the JSON holds the field (broken JSON: when the field's name shows in it); before, any inline JSON that was not an object got it, `--password-stdin` given or not.
- `describe --json` gives a secret's `--<flag>-stdin` as the switch it is: `kind` `bool`, the value's kind as `valueKind`, and `requiredWithoutTerminal` in place of `required` (a terminal asks for the value). Help shows the argument's description and the same notes as `llms.txt` (no value, required without a terminal, secret) instead of only "read key from stdin (secret)".
- `describe --llms` (the same renderer as the generated `llms.txt`) names `--confirm VALUE` in its intro when a command asks for a value typed back, lists per command the runner flags a scope line cannot place (custom commands' `--yes` and `--show-secrets` included), describes `api graphql`, and says which secret fields an `--input-json` may not hold inline. `api graphql` is mounted from `commandspec.APIGraphQL`, so its help says it asks nothing.
- A required field inside list items of an input object (`phones[].number`) or under an optional object it is given is checked before sending (exit 2), naming the item (`input.phones[1].number`) and the flags that give it; it was sent and the server refused it.
- Help, `describe` and `llms.txt` name every form a time or date flag takes: a bare day on a time flag is UTC midnight, a date flag takes a full time (its day), and ages use s, m, h, d or w; the docs add that an age is the past (`+7d` for an expiry).
- Where `--limit` fills a paged command's page-size argument, help and `describe` say it is the page size and the stop, with the API argument's name, default and own text (`page size and stop: API argument limit, default 20: Most users per page.`), so a plain run stopping at the API's default page is explained; they said only "stop after N items".
- `describe --json COMMAND` reached through a group alias, a command alias or both (`widgets ls`) describes the list's command as its own name does; it gave a generated or custom command as the app's own (`kind` `app`, cobra's flag types, no positional, required or confirmation).
- `describe --json` (`except`) and `describe --llms` list under each translation flag every command its scope covers that does not take it as shown: a `NoFlags` drop of any flag (`NoFlags: [jq]`), a bare group that runs such a list command, and `api graphql` beside a clash. Only a flag set `Everywhere` listed its `NoFlags` drops before.
- The runner guide's Mount options `Flags` row and the generator guide's Translation flags list name `FlagConfirm` / `--confirm`; a test fails when either list misses a translation flag.
- A custom command's positional words show upper-case in help, usage errors and `llms.txt` (`widget card ID`), as a generated command's do, and a `MoreArgs` command's usage ends in `[ARGS...]`. Exit codes in `describe` and `llms.txt` are in numeric order (an app's 70 before 130). The `llms.txt` flag list is headed Runner flags and says which commands take each flag: every listed command (custom ones and `api graphql` too) takes one with no note, each section names the scoped ones it takes (`Scoped runner flags here:`), and `describe` takes none but an `Everywhere` flag.
- Shell completion offers file names only where a flag or word takes a file (a `File`, JSON or input-object argument, `api graphql --file`, a custom string or list flag without `Choices`): date, time and every other argument flag, values, `--confirm` and the other translation flags, and a generated command's positional words no longer fall back to file names. `describe` completes command paths word by word.
- No error line repeats a value of the answer, secrets included: a `--jq` that fails at run time (`tonumber`, `fromjson`, `@base64d` quoted the value through gojq's wrapped reason), a lines `Path`, key-value `Key`/`Value` path or table column over the wrong kind (`expected an object but got: string ("...")`), a template action (`range can't iterate over ...`), a key a style cannot write (it quoted the key) or a value with a line break (it named the key), and a Go renderer's own error. Each names the path or field and the kind of value (`expected an object but got: string (details not shown)`); a Go renderer's error is replaced by one naming the format.
- A custom command's `c.Print` and every `--jq` result get the format checks a request document gets before sending: a lines `Path`, key-value `Key`/`Value` or template field the value does not have, a field of a plain value or of a list, is exit 12 naming what the format reads ("it reads .id, which the rows do not have"). `c.Print` printed nothing with exit 0, or failed with exit 1 or 2 after the handler's requests ran; every `c.Print` failure is now exit 12. An empty list prints nothing with exit 0 in every format but JSON and YAML (`[]`), a table included. One object of objects (counts per user) is a row per key in a table through `--jq` too.
- The output guide and the agents guide said a `--jq` result the table cannot show is exit 2; it is exit 12 (`output_failed`), as the binary and this changelog say. Every exit code the command-line guides and `llms.txt` state is now bound to a run in the runner's tests that ends with it, so a guide cannot name a wrong exit again unnoticed.

## [0.1.2] — 2026-12-23

Requires `github.com/ubgo/gqlkit/gqlkit` v0.14.4.

### Fixed
- `Options.Flags[commandspec.FlagYes].Everywhere` now reaches every command, as it says. In 0.1.1 only the generated commands and `api graphql` took `-y`; the app's own commands (`login`, `version`), groups that are no command themselves (`api`, `catalog`), `describe` (`describe --llms -y` too), `help`, `completion` and the bare root refused it with exit 2, while `describe --json` and `--llms` said every command takes it. An app whose scripts pass `-y` to every command, its own commands and `describe` included, can now do so. `Mount` adds the flag, with the same name, short form and help, to every command under the root it did not generate; `App.Run` adds it once more before it runs, so commands added after `Mount` get it too. A command that already has a flag of that name or short form keeps its own and gets none.
- `describe --json` and `describe --llms` now say exactly which commands take each translation flag: under the flag (`except` in JSON, a list under it in llms.txt) they name every command that takes it otherwise, read from the mounted commands (what help prints): one whose `NoFlags` drops it, one whose own `-y` leaves it `--yes` only, `--cli-yes` beside an API argument named `yes`, and an app command with its own `-y` or `--yes`.
- The llms.txt intro no longer says every command prints JSON and never prompts: that holds for the generated commands, not for the app's own.

## [0.1.1] — 2026-12-23

Requires `github.com/ubgo/gqlkit/gqlkit` v0.14.3.

### Added
- `Options.Flags[commandspec.FlagYes] = commands.FlagName{Everywhere: true}` mounts `-y, --yes` on every command, not only on the ones that confirm. An app whose command line runs in scripts and CI can then pass `-y` to any command without knowing which ones ask: on a command that asks nothing the flag is accepted and changes nothing. A renamed or shortened `--yes`, the `--cli-yes` clash name next to an API argument named `yes`, and `NoFlags` work as before; help, `describe --json` and `describe --llms` show the flag on every command from the same rule. `Mount` refuses `Everywhere` on any other flag, together with `Off`, or with a short form the app's own flags take.

## [0.1.0] — 2026-12-23

First release. Requires `github.com/ubgo/gqlkit/gqlkit` v0.14.2 or newer, the first release with `pkg/commandgen` and `pkg/commandspec`.

### Added
- `Mount` / `MustMount`: mount a generated command list (`cmdlist.List()`, written by `commandgen.Generate` from your `gen/main.go`) as commands under the app's own cobra root command. The runner only translates: command-line input into a GraphQL request, and the answer into output and exit codes. The app keeps its own flags, sign-in, token storage and version. `App.Run(args)` returns the exit code.
- `Options.Send` sends every request (`HTTPSender` and `HTTPSenderWith` are small defaults: one POST, with a function that adds headers). `Options.Value` fills the values the app owns (a workspace, a project), with lookups through `Query`.
- Output as JSON, YAML, tables, key-value lines (dotenv, shell), plain lines, Go templates or Go renderers (`App.Format`), globally or per command; `--jq` and `--select` built in; secret fields masked.
- `--all` and `--limit` on the commands the list pages (Relay, cursor, offset and page-number styles, or an API's own names), streamed as NDJSON, with safety stops.
- One JSON error line on stderr and fixed, documented exit codes, mapped from GraphQL error codes and HTTP statuses; `Exit`, `PassExit` and `SilentExit` for custom commands.
- Confirmations for commands that change data (`--yes`, exit 10 without a terminal), `--dry-run` (prints the request with secrets redacted, sends nothing), and secret arguments that never travel in argv.
- `describe --json`, `describe --llms` and `api graphql` for AI agents and for calls the list does not cover.
- Custom commands and hooks in Go: `App.Handle`, `Wrap`, `Hook`, and `App.Check` as a start-up check.
- Translation flags only where they fit, renameable or switched off through `Options.Flags`; an API argument with the same name keeps it, and a clash with the app's own flags or commands fails at `Mount`.
- Table columns computed by a Go function (`commandspec.Column.Func`) and confirmations decided by a Go condition (`commandspec.Confirm.If`), in place of jq strings.
- `Options.MaskSecrets`: a mask mode an app switches on from its own flag or environment variable, for AI agents. While it is on, every secret field prints as the mask in every format (key-value exports and `--show-secrets` included), `api graphql` masks fields named like a secret field, and custom commands ask `Ctx.MaskSecrets()` and print `Ctx.Mask()`. A tool that hands values to other programs (an `export`) can then run in an agent's session without putting a secret into its transcript.
- Conditional secret fields (`Secrets.When`, a command's `SecretWhen`): a value is masked only where the Boolean field beside it is true or missing, so an export masks its secret values and prints its plain ones.
- `App.Check` also parses every jq path and template of the list (columns, `From`, format paths, paging, `Confirm.When`, lookups, `CodePath`), so a test finds a broken one. `Run` still compares only the registrations.

### Documentation
- Guides in [docs/commands](../docs/commands/README.md): getting started, the generator reference, paging, agents and scripts, custom commands, hooks and formats, and a walkthrough of the `acme` example in [examples/commands/acme](../examples/commands/acme/README.md).
- The examples moved from eleven folders at the repository root (the ten `example-*` folders and `internal/tryit`) into one `examples/` folder: `examples/commands/{acme,start,shaping,output,paging,custom,tryit}` for the command-line examples, `examples/go-chat`, `examples/go-mockapi`, `examples/ts` and `examples/cli` for the SDK and CLI examples. Their `example-*:` tasks are now `examples:*:` tasks named after the path (`task examples:commands:acme:test`, `task examples:ts:build`).
- A step-by-step guide for every part of a generated command line, so it can be learned from the repository alone: [getting started](../docs/commands/getting-started.md), [shaping the commands with hooks](../docs/commands/hooks.md), [output and secrets](../docs/commands/output.md), [values and lookups](../docs/commands/values.md), [paging](../docs/commands/paging.md), [agents and scripts](../docs/commands/agents.md), [the runner in Go](../docs/commands/runner.md) and the [example walkthrough](../docs/commands/example-walkthrough.md). Each guide goes from what the feature is for, through numbered steps with complete code, to the real output and the traps to avoid.
- A [commands learning path](../docs/README.md#commands-learning-path) of twelve steps, from a first generated command to a production command line with its own sign-in and `Send`, values and lookups, paging, output and secrets, the agent mode, release and the regression and matrix tests.
- Decision pages for the choices an app makes: [Send or HTTPSender](../docs/choosing/commands-sender.md), [which paging style](../docs/choosing/commands-paging-style.md), [flags, values or lookups](../docs/choosing/commands-values.md), [output format and masking](../docs/choosing/commands-output.md), [secrets](../docs/choosing/commands-secrets.md) and [which extension point](../docs/choosing/commands-extension-point.md).
- Five new example modules, each with a README and a test that runs every command its guide shows against an in-process fake API: `examples/commands/start`, `examples/commands/shaping`, `examples/commands/output`, `examples/commands/custom` and `examples/commands/paging`. `examples/commands/acme` now also checks every transcript of the agents page and the walkthrough.
- The code snippets in the guides are bound to the example programs with `docsync` (`ds check`), so a snippet that drifts from the code fails the check; the transcripts are compared with real runs by the examples' tests.
- Every command-line row of the [feature reference](../docs/reference/features.md#command-lines-commandgen-gqlkit-commands) links a guide step and a runnable example.

### Changed since the pre-release `gqlkit-commands` branch (breaking for code built on it)
- `App.List` and `Ctx.NoInput` are gone: nothing called the first, and the second was `!Ctx.IsTerminal()`.
- A dry run's stand-in for a value its fallback would look up is `$fallback:<value>` (was `$fallback`), like `$lookup:<value>` and `$resolved:<resolver>`.
- `Ctx.Value(name)` returns `(value, source string, err error)`: an error from the app's `Options.Value`, a failed fallback lookup or an unknown value name comes back instead of reading as "not set".
- The runner no longer imports `pkg/commandgen`: an app binary stops linking the generator and its dependencies. `commands.FlagName` is now an alias of `commandspec.FlagSetting` (same fields), and llms.txt and `describe` read the shared `commandspec` helpers.
- `App.Handle(name, handler)` replaces `App.Add` and `App.Replace`, which did the same: the list says whether the command is new or takes over a generated one.
- The error code names (`CodeUsage`, `CodeNotFound`...) are in `commandspec` beside the exit codes; the copies here are gone.
- The hook phases are `PhaseBefore` and `PhaseAfter` (were `Before` and `After`).
- The hidden `commands` command, a second name for `describe`, is gone, so an API field called `commands` keeps its name.
- `HTTPSender` sends through `graphqlclient.Client.Do` of the gqlkit module in place of a second HTTP client of its own. A request with no variables leaves `variables` out of the body.

### Fixed since the pre-release `gqlkit-commands` branch
- `Ctx.Query` sent its request under `--dry-run`, a mutation included. It now prints the request like `Ctx.Call`, sends nothing and leaves `out` untouched.
- `Ctx.Call` on a query for one object that answers `null` returned a `Result` of `null` and exit 0. It now returns the same exit-5 `not_found` error as the generated command.
- `--jq` on a list on a terminal pushed each jq result through the table's columns and failed. With no format named, a default table now prints the results as JSON, as in a pipe; `-o table` still uses the command's columns.
- A table run with `--select` kept the command's own columns, with empty cells for fields not fetched; it now shows the fields `--select` asked for.
- Messages that name a translation flag (the exit-10 confirmation from a generated command and `Ctx.Confirm`, `--jq`, `--select`, `--all` and the `--limit` hint) said its default name; they now name it as `Options.Flags` renamed it, and the confirmation says to run on a terminal when `--yes` is turned off.
- `--select` on a command whose document lacks the selection text is an error instead of sending the old selection (`Mount` already refuses such a list).
- `Mount` fails when a translation flag of `api graphql` clashes with one of the app's persistent flags; the clash was ignored and the command half-mounted.
- A time given as an age refuses `NaNd`, `Infw` and numbers too large for a duration (`1e300d`); they gave an arbitrary time.
- An app command with a persistent pre-run of its own that failed was reported as "invalid arguments for ..." with exit 2; it now prints its own error (exit 1, or the exit of a returned `*Error`).
- An unknown `-o` format and a `--jq` expression that does not parse are refused before anything is sent. A mutation used to run first and the command then failed with exit 2.
- Numbers print and travel in full. An id above 2^53 was rounded in tables, `--jq`, YAML, key-value, lines and template output, in lookups, in JSON arguments and in `api graphql --var`; a smaller one could print as `1.23456789e+08`, and a lookup that answered a number of a million or more failed with "takes a whole number".
- `--dry-run` of a command whose number, Boolean or enum argument comes from a lookup prints the request; it failed with "takes a whole number".
- `--limit` takes 1 or more; 0 and negative numbers were ignored and printed everything. A number flag refuses `NaN` and `Inf`, which JSON cannot carry.
- `Ctx.Call` with an argument the command does not have fails; it left the argument out of the request without a word. That, an unknown command in `Ctx.Call` and an unknown value name end with the code `internal`, not `api_error`: they are mistakes in the app's Go code.
- `Mount` refuses a command whose own flag has the name or short form of one of the app's persistent flags (an API argument `host` beside the app's `--host`). The command's flag hid the app's, so a `Send` that reads `--host` got the argument's value; a shared short form panicked at run time.
- `--all` starts at the `--offset`, `--page` or cursor given and reads pages of the size given; it always started at the first page. A run of numbered pages keeps one page size, so nothing is repeated or skipped with `--limit`. `--limit` above the page size given, or on an API with no page-size argument, follows pages.
- A page with data and errors during `--all` keeps its items; the run goes on and ends with exit 11. It used to print nothing.
- A list flag's items arrive as typed: `--tags ""` sent `null`, and a carriage return inside an item was lost.
- The confirmation question shows a secret argument as `[redacted]`, and `HiddenFlag` hides a secret's `--<flag>-stdin`.
- A fallback's `Pick` reads a value that is not set as null; it failed.
- The `lines` format ends with an error when the output cannot be written or holds a value JSON cannot carry; it ended with exit 0, or printed an empty line.
- The flags a wrapped command declares (`CustomSpec.Flags`) and the short form of a secret argument are mounted. The help left them out while llms.txt and `describe` named them.
- A table whose rows are at a path (`Output.From: ".rows"`) prints them with `--all` and with `--jq .rows`; both have the rows already, and the table was empty.
- A table of 1,000 rows takes 4 ms in place of 10: a jq expression is compiled once per process.
- The `shell` key-value style wrote any key as it came, so `eval "$(acme env export)"` could run a command hidden in an answer's key. A key the chosen style (`shell`, `dotenv`, `plain`) cannot hold is now refused with exit 2 and nothing is printed; `yaml` quotes it.
- Table cells keep to their line: line breaks and tabs in a value print as spaces, and other control characters (terminal escape codes) are dropped, there and in the readable error line.
- Ctrl-C at a prompt, or while a command waits for stdin, ends the run at once with exit 130; it waited for Enter. A second Ctrl-C always kills the program.
- Two prompts in one run each read their own line when stdin is not a real terminal, and `Ctx.ReadSecret` for the same flag twice gives the same text; the second read was empty.
- Secrets that could print unmasked: with `--select`, a secret field under an alias, one the default selection does not have, or one whose value is an object; in the mask mode, an aliased field in `api graphql`; with `Output.Unwrap` off, every secret field; an answer that is itself a secret string.
- A before hook that ran on a command with a secret inside an input object (`input.password`) made the runner send the text `[redacted]` in place of the secret.
- A secret typed at the prompt is sent as typed; spaces around it were cut.
- `--select` works on a generated command whose handler replaces it (it was in the help and ignored), and a selection that does not parse is refused before anything is sent.
- With `Output.Unwrap` off, `--all` prints the items (it found none), and tables and named formats read the value as they do with it on.
- `--all` on a page-number API whose first page is 0 starts at page 0 (`PagingSpec.Start: commandspec.Ptr(0)`); it became 1 and the first page was never fetched.
- An argument the schema requires but a hook gives a default (`apply: Boolean!`, true unless `--preview`) showed "(required)" in help and "required" in `describe` and llms.txt, though the person never passes it; with only `Default` set (no `SendDefault`), the call was refused. It is marked required only when nothing covers it (`Arg.Needed`), and its default is always sent.
- A hook, wrapper or Sender that wraps a `commands.Exit` error with `%w` keeps its exit code (it was exit 1, `hook_failed`, for a hook).
- A custom command that prints a partial `Ctx.Call` result with `Ctx.Print` exits 11, as a generated command does (it exited 0).
- `Ctx.Query` sends a mutation that starts with a newline or a comment as `Kind: mutation` (it read the first bytes untrimmed and said `query`).
- `describe --llms` uses `Options.ClashPrefix` (it always printed `--cli-<name>`), and `describe --json` names a paged command's page-size flag as the app renamed it. `Mount` refuses a `ClashPrefix` that is not a plain flag prefix.
- `describe --json` now lists a command's translation flags that took the clash name (`--cli-output` where the API's own argument is `--output`), each with the runner flag it stands for (`"runner": "output"`). Before, an agent reading `describe` could not find them.

[0.1.1]: https://github.com/ubgo/gqlkit/tree/gqlkit-commands/v0.1.1/gqlkit-commands
[0.1.0]: https://github.com/ubgo/gqlkit/tree/gqlkit-commands/v0.1.0/gqlkit-commands
