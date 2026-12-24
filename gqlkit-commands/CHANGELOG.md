# Changelog — gqlkit-commands (Go module)

All notable changes to the `github.com/ubgo/gqlkit/gqlkit-commands` Go module, the runner for command lines generated from a GraphQL schema. Format: [Keep a Changelog](https://keepachangelog.com/), versioning: [SemVer](https://semver.org/).

Tagged as `gqlkit-commands/vX.Y.Z` (the path-prefixed form Go requires for a nested module); there is no binary and no GitHub Release asset. The generator half lives in the `github.com/ubgo/gqlkit/gqlkit` module (`pkg/commandgen`, `pkg/commandspec`); see its [changelog](../gqlkit/CHANGELOG.md).

## [Unreleased]

### Breaking

Why: the runner read a command list at run time and settled there what its settings meant together. Settings that disagreed gave wrong results without a word. The generator now writes plain, typed Go for each command, and this module holds only what a run can know, so most mistakes no longer compile and the rest are refused. Code written for v0.1.2 must change:

- `cmdlist.Mount(root, cmdlist.Code{...}, commands.Options{...})` replaces `commands.Mount` with `cmdlist.List()`, and `App.Execute` replaces `App.Run`.
- `Options.Value`, `Values`, `Ctx.Value`, `RequireValue` and list lookups are gone: a function in `cmdlist.Code` gives a value, with `commands.Lookup` for one the API knows.
- `App.Handle`, `Wrap`, `Hook` and `Format` are gone: every function of the app is a typed field of `cmdlist.Code`. Named hooks and the mode `replace` have no successor but the app's `Sender` and a wrapper.
- `Ctx.Call`, `CallAll` and `Query` are gone: `commands.Do` sends a generated operation. A document of the app's own is declared in a hook and generated too.
- A secret is a `commands.Secret`, which prints `[redacted]`; `Reveal` gives its text and `Ctx.Show` what the command may print.
- `Request.Variables`, `Response.Extensions`, `GraphQLError.Path`, `GraphQLError.Extensions` and `Error.Path` are `json.RawMessage`; `GraphQLError` has `Code`.
- `--confirm`, `Confirm.When`, `lines` formats, `Options.Flags` and `ClashPrefix` are gone; the runner's flags are named in the generator's `Config.Flags`.
- A field the command itself fills is exit 2 when it is given in JSON too.
- A short page no longer ends a paged run: offset paging ends at the total it is told of, else on an empty page.
- An answer that lacks a field the schema says is always there, or has another kind of value there, is exit 1 instead of an empty value.
- `--select` and `--jq` go with `json`, `yaml` and `table` only, and a table then shows the plain fields of its rows.
- Half of a surrogate pair in an answer prints as U+FFFD.

- `--limit N` without `--all` gives the first N items, not the server's page of N. A run that reaches `Paging.MaxItems` with more to come, and a server that repeats a cursor (exit 1 before), are exit 11 with the codes `paging_capped` and `paging_loop`.
- An age with a minus is in the past: `-7d` is `7d`, and `+7d` is in seven days. `-7d` meant the future.
- A flag for one value given twice is exit 2, where the last one counted. So is an empty ID.
- A flag of the app's root that is named in the generator's `RootFlags` and that a command does not use, or that is typed empty (`--workspace ""`), is exit 2. One that is not named there is ignored as before.
- An answer that came and cannot be printed is exit 12, `output_failed`, and not exit 1, since the request had run.
- `api graphql` takes no `--yes` unless it is on every command: it asks nothing.
- A plain value as a table has no header row.
- The error of exit 10 is the question itself. A command written in Go has only the flags it says it uses.
- The runner's flags stand after the command's words, as before: `acme --json todo list` is exit 2.
- `describe --json` has another shape: `describe --json COMMAND` gives a list of one under `commands` and not `command`, `exitCodes` is a list of `{exit, name, codes}`, the runner's flags are `runnerFlags`, words are objects, and `values`, `custom` and a flag's `except` are gone. [Every key](../docs/commands/upgrading.md#what-people-and-scripts-notice).

- After `Ctx.Confirm` without a yes no change is sent, and `Do` gives that error back. An app that asks an optional question first and goes on without its yes sends nothing; ask what the change itself needs last.
- A command in Go that drops the error of a change ends with it (exit 0 before), and so does a wrapper that drops the error of `next`, of a query or a refused `--jq` too. One the app looks at with `errors.As`, or that a later change makes up for (after a query, any later request), does not count.
- `App.Execute` runs an App once; a second call is refused, since the flags of the first, a `--yes` too, were still set. Mount one for each run.
- `Request.Sensitive` is true for every request whose answer may hold a secret field, masked or not. It was true for the commands a hook calls `Sensitive` alone.
- `Secret.IsZero` is gone: `omitzero` read an empty secret as none.
- A later page of a list that fails is exit 11 with its own code and reason, not that failure's exit code, and every format prints what came.
- A page equal to the one before is exit 11, `paging_loop`, unless two of its rows are equal. A null `hasNextPage` or object of a cursor, a total that becomes null, and an end mark that is missing are exit 11, `paging_cut`; it was the end of the list, exit 0.
- A flag typed where a flag wants its value (`--name --dry-run`) is exit 2, for the root flags of the hook too. `--name=--dry-run` means it.
- A null in a template prints as empty text, with a note on stderr, and no longer as `<no value>`.

What the types cannot catch: every `ID` is one Go type; a handler that reads a flag and ignores it.

[Move from v0.1.2](../docs/commands/upgrading.md) has every step, before and after.

### Added

Why: a program that reads a command line needs to know what it takes, what it sends and what became of a change; an app needs its own Go to be checked.

- `describe --json GROUP`; `runnerFlags`, `groups`, `filled`, `inputs`, `enums` and `appFlags` in the description.
- `api graphql --var-stdin NAME` reads a variable, a secret one, from stdin.
- `commands.Lookup`, `Do`, `Print`, `ErrNotSet` and `Missing` for the app's Go, and `MarkSecret` for a Sender that does not use `HTTPSender`.
- A `--jq` that fits no answer of a mutation (`.name | keys` of a text) is exit 2 before anything is sent; the change ran and its answer was lost to exit 12. `--select` asks for another answer, which is not checked.
- `commands.Do` in a wrapper is exit 2 while `--select` or `--show-secrets` is typed, which it does not reach; `Custom.OwnRequest` in the hook takes both flags away.
- `commands.End` ends the program by the signal after Ctrl-C, so a shell loop around it stops.
- `paging_cut` (exit 11): the server says that more follows and gives no way to it.
- A failure after a mutation was sent says `(the change had run)` or `(the change was sent and may have run)`; not where a proxy answered with an HTTP error and no GraphQL, which is exit 8 alone. A run that ends before its own request says `(only lookups were sent)` where the app looked something up.

- `commands.As` reads the flag of a custom scalar as the scalar's own Go type; generated code calls it.

### Fixed

- An empty word where a command stands (`acme "$CMD"` with `CMD` unset, `acme "" todo list`) is exit 2. At the root it printed the help with exit 0, and so did any word after `--` (`acme -- todo`).
- `$ENV`, `env` and `modulemeta` in `--jq` are exit 2 before anything is sent, as `input` is. `$ENV` was empty, so `select(.id == $ENV.ID)` found nothing, with exit 0.
- A byte order mark at the start of stdin is no part of a secret.
- A program a command runs (`Passthrough`) has the real stdin and stdout, so it has the terminal, and the run ends when it ends. It hung on an open stdin, and `psql` or a shell could not work. Ctrl-C is that program's, and the run ends as it does (Linux and macOS; elsewhere it still ends both).
- An empty `Secret` that is there is sent by `Do` and printed by `Print`. A change that cleared a password left the old one and said it worked.
- A `Secret` whose reading failed cannot be sent; the empty text was.
- "No value" from a function of `Code` whose own lookup failed is that failure. A list lost its scope and showed every workspace, exit 0.
- What a function of `Code` gives for an argument is checked as a typed value is: the values of an enum, a hook's `Choices`, the form of a time, also in lists and objects. It was sent as it came.
- An age on a day (`0d`, `7d`) counts in the zone of the app's clock and by the calendar. It counted in UTC, so `0d` was tomorrow in New York in the evening.
- A lookup that failed with an HTTP status and gave data all the same ends with the exit code of the status, not with 1.
- A second `next()` in a wrapper gives the error of the first when that failed. It said that `next` was called twice, and the reason was lost.
- An error of the server that quotes a big secret whole is printed at once. Hiding it took the square of its length: 1 MB was not done after two minutes.
- `api graphql` tells a public field from a secret one of the same name by its type, as `--select` does; a note's `value` was masked beside a variable's. It is safe since the generator wants a word about every such field ([changelog](../gqlkit/CHANGELOG.md)).
- The shell offers the choices of a word (`user roles ada <Tab>`), as it does those of its flag, and `describe <Tab>` the names of commands and groups, one word at a time. `CompleteWords` is what the generated code calls.
- `commands.ErrNotSet` that a command written in Go returns is exit 2, as it is where the same function fills an argument; it was exit 1.
- A question shows a typed `null` as `null` and an empty text as `""`; both looked like the default, which is not what was sent. The question of `--dry-run` is the run's where only a lookup gives an object.
- `--jq` that calls a function with an argument no value makes right (`splits(1)`, `ltrimstr(1)`, `test("(")`) is exit 2 before anything is sent, also in a query, and the line names the call. It blamed the answer, or ended in cut text, after the request. An error after the answer is a whole sentence: `cannot divide number by: number`.
- JSON on stdin (`--input-json -`) that starts wrong is refused at its first character. It was read to its end first, so a wrong program that never ends was waited for.
- An app that was mounted and has run is let go of. cobra keeps every completion it is told for the life of the process, so they are told only when a shell asks for one: 200 apps in one process, as in tests, left 54 MB.
- `--jq` on a change that reads a field no answer of the command has (`.nmae`) is exit 2 before it is sent, and the names there are are listed. The change ran and printed `null`. Commands whose answer holds JSON of any shape are not checked.
- A server that sends its last page again and again, past the end by its own count (a total, a number of pages), ends the run with `paging_loop`, exit 11, and the repeated items are not printed. Equal pages without that are no fault.
- `api graphql --var-stdin` refuses the JSON of an input object at its first wrong character, as `--input-json -` does.
- A nil list or nil JSON from a function of `Code` is "no value" in an input object too, as it is for an argument.
- A secret that an optional object requires is asked for on a terminal once the object is given, and a missing field of such an object is named with its flag.
- A total, or a number of pages, that is smaller than what already came no longer ends a paged run with a cut list and exit 0: the run goes on until an empty page.
- `--jq` that gives plain values prints them with `-o table`; it was exit 1.
- `api graphql --var` of an enum takes a value of the schema in any case, and refuses any other before sending.
- JSON that can hold a secret field below a type that holds itself is taken from a file or stdin only, and what is in it is hidden at every depth.
- An unknown word after a group the app adds to `App.Root()` once the commands are mounted is exit 2; it printed help with exit 0.
- Calls of one lookup at a time share its failure too, where each sent the request again.
- What a server sends past its `Content-Length` is no longer written to stderr by Go's logger, which printed it as it came, secrets too.
- A secret that an error quotes as HTML entities is hidden, by name or number, and escaped twice too.
- `-o table` with a `--select`, or a document of `api graphql`, that asks for objects and lists alone is exit 2 before anything is sent; the request ran and then failed to print, a change too. A field that is an object in one row is no column for a null in another.
- An answer with thousands of secrets takes a time that grows with their number, not with its square, and Ctrl-C ends the run while they are read.
- A page that lacks a field the paging reads (`pageInfo`, the next cursor, has-next, the total, the list itself) is exit 1 under `--select` too. It was taken for the last page: a cut list with exit 0.
- A change whose answer is broken (`null` where the schema allows none, no such field, a list) fails with the note that it may have run.
- Whole data under a failing HTTP status prints and is exit 11, and the message names the status; `Do` gives the data and that error. It was exit 0.
- A flag of the root named in `RootFlags` and given twice, also once before the command and once after, is exit 2; the last one counted.
- SIGTERM and SIGHUP end a run as Ctrl-C does: with the error line and what became of a change, and exit 143 and 129. The program died by the signal with nothing on stderr. `Ctx.Context` ends on them too, so a command in Go that waits for something else than it goes on until a second signal.
- A line break in an argument shows as `\n` in a question, where the rest passed for a line of it; a dry run asks for no secret; `describe` refuses a declared root flag, as other commands that do not use it; and where JSON output is why nobody is asked, the message says so.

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
- A step-by-step guide for every part of a generated command line, so it can be learned from the repository alone: [getting started](../docs/commands/getting-started.md), [shaping the commands with hooks](../docs/commands/hooks.md), [output and secrets](../docs/commands/output.md), values and lookups, [paging](../docs/commands/paging.md), [agents and scripts](../docs/commands/agents.md), [the runner in Go](../docs/commands/runner.md) and the [example walkthrough](../docs/commands/example-walkthrough.md). Each guide goes from what the feature is for, through numbered steps with complete code, to the real output and the traps to avoid.
- A [commands learning path](../docs/README.md#commands-learning-path) of twelve steps, from a first generated command to a production command line with its own sign-in and `Send`, values and lookups, paging, output and secrets, the agent mode, release and the regression and matrix tests.
- Decision pages for the choices an app makes: [Send or HTTPSender](../docs/choosing/commands-sender.md), [which paging style](../docs/choosing/commands-paging-style.md), flags, values or lookups, [output format and masking](../docs/choosing/commands-output.md), [secrets](../docs/choosing/commands-secrets.md) and [which extension point](../docs/choosing/commands-extension-point.md).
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
