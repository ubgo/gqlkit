# Changelog — gqlkit (CLI)

All notable changes to the `gqlkit` binary. Format: [Keep a Changelog](https://keepachangelog.com/), versioning: [SemVer](https://semver.org/).

Tagged as `gqlkit@vX.Y.Z`. See releases at <https://github.com/ubgo/gqlkit/releases>.

## [Unreleased]

Why: an app that mounts with its own flag settings published an `llms.txt` that disagreed with `describe --llms` (it said `-y` only on commands that confirm, where the app puts it everywhere). A gap hunt over build-time vs run-time, claims vs behaviour, settings not honoured and asymmetries found 48 such gaps across both modules; these are the generator and list halves.

### Added
- `pkg/commandgen`: `Config.Flags` (the same `map[string]commandspec.FlagSetting` as the runner's `Options.Flags`) and `Config.ClashPrefix`, so the generated `llms.txt` and the summary's clash notes use the app's flag names, shorts, `Off` and `Everywhere`. Keep one variable for both (see `examples/commands/custom/names`). A flag on every command notes that the app's own commands are not known at generation time.
- `pkg/commandspec`: `ListFlagGaps` names, from the list alone, the commands that take a translation flag otherwise (`--cli-output` beside an API argument `output`), so the generated page lists them as `describe --llms` does; `CheckFlagSettings` refuses a bad flag name, a short that is not one ASCII letter or digit, and two flags with one name or short form (defaults and cobra's help counted).
- `pkg/commandspec`: `List.GroupSummaries` gives a group its line in help, `describe` and `llms.txt` (new Groups section, with the group's other names); `RequireHelp` names a visible group without one, so an app that turned it on fails generation until its groups have summaries (a line set on the cobra tree after `Mount` does not count: move it here).
- `pkg/commandspec`: a `date` argument kind (`YYYY-MM-DD`, or an age), and `TimeForms` naming the forms a time or date flag takes, in help, describe and `llms.txt`.
- `pkg/commandspec`: `CustomSpec.MoreArgs`; `CustomFlag.Required`, `Choices` and the `duration` type, so an added command's input is checked before its handler runs.
- `pkg/commandspec`: `Arg.Needs` lists the required fields of an input object that have no flag of their own; `Arg.Secret` is allowed on a JSON argument and a whole input object (`Command.Whole`); `HasSecretFields` and `ListTranslationFlags` show `--show-secrets` only when the list declares secret fields.
- `pkg/commandgen`: `Model.Query(name)` and `Model.Mutation(name)` tell a query and a mutation of one name apart.
- `pkg/commandspec`: `Confirm.Match` names an argument whose value the person types back to confirm (`--yes` does not skip it); `FlagConfirm` (`--confirm`) answers it without a terminal; `Command.MatchArg`, `MatchLabel`, `HasMatch` and `MatchKinds`. Generation refuses a Match that names no argument, a secret, list or file one, or one that is not a string, int or enum. `llms.txt` says per command "type the value of ... back to confirm" and lists `--confirm` only when some command has a Match.
- `pkg/commandspec`: exit 12 `output_failed` (`ExitOutputFailed`, `CodeOutputFailed`): the request was answered, but printing its answer failed; `describe` and `llms.txt` list it.
- `pkg/commandspec`: `Command.PageSizeArg` and `PageSizeHelp`: where the runner's `--limit` fills a paged command's page-size argument, `llms.txt` lists it among the command's flags (`--limit` int, page size and stop: API argument limit, default 20: the API's own text) and its Paged line says `--limit N is the page size and stops after N items`.
- `pkg/commandgen`: the summary notes the name `Config.Naming` gave each field of two or more words with no known verb (`command daily-report get: query dailyReport has no known verb (rename it in a hook to choose)`), so `-bare` shows names such as `daily-report get` or `invite-user` before `RequireHelp` or a user meets them; one-word fields, hidden commands, names a hook set and the default kebab naming are not noted.
- `pkg/commandspec`: `PositionalArgs` (a command's positionals in the order taken), `CommandFormatFlag` (a command's own format flag as mounted, with its formats), `Expressions`, `CheckExpressions` and `CheckExpression` (every jq path and template of a list), `FieldHint` (the dotted path a bare word meant), `CheckGlobs` and `GlobMatch` (hook globs and `ListVerb` that name no command), `SecretName`, `DestructiveVerb` and `HintSecretKeys` (the hints' words). Why: help, describe, `llms.txt`, the generator and the runner each read these from one place, so they cannot disagree.
- `pkg/commandspec`: `Placeholder` (a `{name}` in a message), `ConfirmNames` (what `Confirm.Message` may name: arguments, input fields, values) and `NoValue` (`(none)`, shown for a placeholder not given); `APIFlagVarStdin`.
- `pkg/commandspec`: `CodePagingCut` (`paging_cut`, exit 11): `--all` stopped where the server said more pages follow but gave no way to read them; `CodePagingLoop` is exit 11 too.
- `pkg/commandspec`: `List.Inputs` holds each input object type the commands' arguments reach, with its fields (`InputType`, `InputField`: type, kind, an enum's values); `pkg/commandgen` fills it from the schema after the hooks, so the runner checks an input object's JSON at every field and depth (blind test 4, E2). `NamedType` gives a GraphQL type's name.
- `pkg/commandspec`: `Clone` deep-copies a list (Go functions shared); the runner's `Mount` works on a clone (blind test 4, E8).
- `pkg/commandspec`: `Command.NoArg` ("no argument id; the command has widgetId, verbose"), and `ChoicesNote`, `ShownChoices` and `MaxChoicesShown`, which cap a "one of" note (blind test 4, E15).
- `pkg/commandspec`: `CodePagingCapped` (`paging_capped`, exit 11) and `ExitSubCodes`, the runner's codes under each base exit code; `llms.txt` lists them beside exit 11.
- `pkg/commandgen`: `Summary.Changes` (`SummaryChange`, kinds `ChangeCommandRemoved`, `ChangeCommandAdded`, `ChangeFlagRemoved`, `ChangeFlagAdded`, `ChangeRequired`, `ChangePositional`, `ChangePaged`, `ChangeUnpaged`): on a regeneration, `Generate` reads back the list it wrote into `Output` last time and the summary lists what changed that a script calling the app may trip on: commands removed or added, flags removed or added (a renamed argument is both), flags and words now required, positional words, paging switched on or off. A previous file it cannot read back is a note, never a guess; `Build` compares nothing. Before, regenerating after an upgrade said nothing about a removed command or a renamed flag (blind test 4, E9).
- `pkg/commandspec`: `Arg.Items` (how the innermost value of a list of lists is read) and `InputField.HasDefault`; the runner checks required fields, null and list items from the types in `List.Inputs`, at every depth and with no cap.
- `pkg/commandspec`: `SecretsIn` finds what a GraphQL document passes to the list's secret arguments (variables and values written into it), read by the list's checks and the runner; `CommandKind` and `DocumentKind` (blind test 5, F6, F7).
- `pkg/commandspec`: `Command.Answer` (`AnswerTypes`: `Lists`, `Any`) names the list fields and custom scalars of a command's selection, one line per command; `pkg/commandgen` fills it after the hooks, so the runner refuses a nested field of another shape instead of printing what is in it. Regenerate to get it (blind test 5).
- `pkg/commandspec`: what a flag is, beside its argument: `Arg.Switch`, `FlagKind`, `Sends`, `FlagDefault`, `LeftOut` and `FalseForm`; `NeedsOf` (a `Need` with the optional object it goes with), `RequiredWhen`, `HasFieldFlags` and `Confirm.Condition`. The mounted flag, help, `describe` and `llms.txt` read these, so none of them speaks of the schema type where a person gives a flag (blind test 5).
- The generator summary's `Changes` lists what else breaks a script after a schema or a hook changed: a value's, a short or a runner flag gone, an alias gone, input-object fields gone or now required at any depth, another type or default, enum values and formats no longer taken, fields gone from the answer, and a confirmation added, dropped or changed. New kinds: `type`, `values`, `default`, `confirm`, `answer`, `format`. A renamed command whose old name is an alias is no longer listed as removed. Someone who upgraded an API used to find these in failing scripts.
- `pkg/commandspec`: `List.Outputs` holds the type of each answer field the commands select, and `InputField.Default` an input field's default. The generated file gains one line; `Changes` reads them. The first regeneration over an older list cannot name an answer field's new type or a field's new default, since that list does not hold them (blind test 7, I11).
- `pkg/commandgen`: `Changes` names an answer whose type changed, at the root and at each field (`count in the answer is String, was Int`), one that may be null now, a table column gone, an answer field secret now, another exit code of an error (new kind `exit`) and another default of the argument a paged command's `--limit` fills. Who hits it: a script that reads the answer of an API that changed; the summary was silent (blind test 7, I11, I12).
- `pkg/commandgen`: `SummaryChange.Breaks`, and a second part of the summary, "scripts keep working", for a command or an optional flag added and a type that takes all it took before. Someone who gates a release on `Changes` reads `Breaks` (blind test 7, I13).
- `pkg/commandspec`: a list of input objects can be secret (`c.Arg("logins").Secret = true`): its JSON comes only from `--logins-stdin`. The summary's hint said to do it and generation refused it (blind test 7, I8).
- `commandspec.ReadWord`, `ReadTime`, `ReadAge`, `TakesChoice`, `ListItems`, `SplitItems`, `Arg.PlainList` and `Command.ValueRepeats`: how a text is read as a kind and as a list's items, used by the runner and by `ValidateList`, so a list never holds a default the runner refuses.

### Changed
- The generated `llms.txt` says what an error line's `code` is: the server's when it gave one, beside data too (exit 11), else a name of the exit list.
- `pkg/commandspec`: a format setting its kind does not read (`From` on a `FormatLines` or `FormatTemplate` format, `Style` on a table) fails generation and `Mount`, naming it. The runner ignored it without a word, so an app author who set `From` to reach the rows got every row refused with no hint why (blind test 5).
- `pkg/commandgen`: `Model.Positional` keeps the argument's flag (a second way in, shown in help, describe and `llms.txt`); a list generated before keeps its old behaviour until regenerated.
- `pkg/commandspec`: `llms.txt` follows the list: the pipe format (`Output.Default.Pipe`), whether `--all` streams, each command's own formats and default, mask mode (`LlmsOptions.MaskAll`) and `SecretsShow`; a command's first sentence is said once.
- `pkg/commandgen`: a paged command's default selection keeps the page's nested objects beside the items (a total count is in the answer); a page-size argument keeps its own `--limit` flag where the runner's is off.
- `pkg/commandgen`: the summary hints at rows with no plain field, input fields that look secret (by name, or by a description that calls a plain field (not an id or an object), or a `value` field's type, a secret), and required object fields.
- `pkg/commandspec`: `api graphql` (`BuiltinAPIGraphQL`) gets no `--yes` unless it is set `Everywhere`: it asks nothing. `llms.txt` and `ListFlagGaps` follow.
- `pkg/commandspec`: `llms.txt` no longer contradicts a command's own flags. The intro names `--confirm VALUE` (which `--yes` does not skip) when a command asks for a value typed back; each entry lists the runner flags whose scope line cannot say it takes them (`Runner flags here: --select, --show-secrets, --no-headers`, and `--yes` on a custom command); `api graphql` has an entry when the list turns it on; an `--input-json` whose object has a secret field says inline JSON may not hold it (`SecretFields`, in help too). `APIGraphQL` is the built-in as a command, which the runner mounts and `ListFlagGaps` reads.
- `pkg/commandspec`: `TimeForms` (help, `describe` `forms`, `llms.txt`, the error of a wrong value) says that a bare day on a time flag is UTC midnight, that a date flag also takes RFC 3339 (its day) and which age units there are: `RFC 3339, or YYYY-MM-DD (UTC midnight), or an age: 7d ago, +7d ahead (units s, m, h, d, w)`.
- `pkg/commandspec`: `Usage` shows a custom command's `Positional` words upper-case (`EnvName`) and a `MoreArgs` tail as `[ARGS...]`; `ExitCodes` is in numeric order with the app's codes among the base ones; `llms.txt` heads its flag list `LlmsFlagsHeading` (Runner flags) with a line on which commands take each, and a command's line of scoped flags starts `LlmsScopedFlagsLine`.
- `pkg/commandspec`: `llms.txt` says what `--jq` runs over (the answer; with `--all`, the list of every item), the same on a terminal and in a pipe, and that `--all` with `--jq` prints one list instead of NDJSON.
- `pkg/commandspec`: `ListFlagGaps` (the generated `llms.txt`) gives a flag moved aside by a clash of its long name with its short form where the command leaves it free (`-y, --cli-yes`), as the runner now mounts it.
- `pkg/commandspec`: `MountFlags` is the one function that decides which translation flags a command takes and under which name and short form (`FlagMount`, `MountedFlag`: scope, `NoFlags`, the clash prefix, a short form a command's own flag takes, a flag set `Everywhere` on a command outside the list). The runner mounts what it returns; `describe`, `llms.txt` and `ListFlagGaps` read it, and `commandgen` decides by it whether the runner's `--limit` fills a page size. `RunnerAdds`, `RunnerAddsWith`, `FlagInScope` and `OwnFlags` are removed: read `MountFlags` (`Get`, `Mounted`, `MountedFlag.Claimed`, `Gap`).
- `pkg/commandgen`: generation fails, naming the setting, on a jq path that does not parse or uses a `$variable` it cannot see (`Confirm.When`, formats, columns, `Output.From`, `Errors.CodePath`, `Fallback.Pick`, a resolver's `Pick`, the paging paths), a template format that does not parse, a `Hooks` glob that matches no command, a `Hooks` entry with no glob, a `ListVerb` no grouped command ends with, and a template file name or `Agents.LlmsTxt` with a folder, a blank or only dots (these were dropped). A jq setting that is one bare word (`Output.From: "choices"`, a jq function call) fails naming the field path it meant (`.choices`), as does a paging path. Why: each passed and then failed every run, or did nothing, in silence. The module now requires `github.com/itchyny/gojq`, the runner's jq.
- `pkg/commandgen`: the summary hints at more destructive verbs (`purge`, `archive`, `cancel`, `destroy`, `drop`, `erase`, `wipe`, `truncate`, `terminate`, `reset`), read from the field's first or last word even when it is no naming verb, and at more secret names (`pin`, `passphrase`, `passcode`, `credentials`, `apikey`, `key` alone or after `api`, `access`, `private`, `signing`...). Why: a freight API's `purgeWarehouse` and `apiKey` got no hint.
- `pkg/commandspec`: `ValidateList` (generation, `Mount`, `app.Check`) refuses a `Confirm.Message` placeholder that names no argument, input field or value of the command; it printed as typed (`Cancel {idd} s1?`) (blind test 3, D14).
- `pkg/commandspec`: `llms.txt` says the commands never prompt without a terminal or with JSON output, as the runner now does (blind test 4, E3).
- `pkg/commandspec`: an enum argument's or a custom flag's "one of" note in help, `describe` and `llms.txt` names at most 12 values and counts the rest (`one of V0|V1|...|V11|... (588 more; shell completion or describe --json lists them all)`); a 600-value enum was a 2,922-character line. `describe --json` and completion still list every value (blind test 4, E15).
- `pkg/commandgen`: `m.Positional`, `m.Fill`, `m.Page` and `Confirm.Match` given an argument the command does not have (renamed in the schema) name the arguments it has (`Positional widget get: no argument id; the command has widgetId, verbose`); `Positional` of an argument a `Fill` or resolver set says so. It said `"id" is not an argument that takes a flag` (blind test 4, E15).
- `pkg/commandspec`: `llms.txt` says `--limit N` gives the first N items (pages followed), what a paged command prints with and without `--all` or `--limit`, and names `Paging.MaxItems` with its exit 11, so a count of that many reads as "at least" (blind test 4, E4, E5).
- `pkg/commandgen`: `Arg.Needs` is filled for a list of input objects and a list of lists of them too (`[].sku`), so help, `describe --json` and `llms.txt` say what each item must hold. `commandspec.ValidateList` allows it on a list and refuses `Needs` whose type `List.Inputs` lacks, which nothing would check.
- `pkg/commandspec`: `ValidateList` (so generation and the runner's `Mount`) refuses a value with a flag that fills a secret: as the `Source` of a secret argument or of a field of a secret object, or as a variable that a resolver's or a fallback's document passes to a secret argument. An app that did this took the secret on the command line (`--project-key K`); give the value no flag (`commandspec.Ptr("")`) and let the app, a default or a lookup give it (blind test 5, F7).
- Breaking, `pkg/commandgen`: with `Config.InputObjects.Flatten` 0 an input object's one flag is the whole-object flag (`--input-json`, or the name `WholeFlag` gives) and a hook finds it with `c.Whole("input")`, as at every other level. It was `--input` whatever `WholeFlag` said, and `c.Whole` was nil, so a hook written for another level panicked. An app that sets `Flatten` 0 gets a renamed flag; `c.Arg("input").Flag = "input"` becomes `c.Whole("input").Flag = "input"` to keep the old name (blind test 5, F66).
- `pkg/commandspec`: an agent that reads `llms.txt` is told what the command does with what it writes. A `BoolMap` or `Invert` switch says what `--replace` and `--replace=false` send (F5, F9); a plain switch says how false is given; every flag shows its default (F16); a required field of an optional object is "must hold auth.tls.privateKey when auth.tls is given", its own flag "required when input.auth.tls is given" (F13); a conditional confirmation is "May ask before running" with the condition, and says that it runs at once when it does not ask (F10); the list note says when items are one per line (a pipe) and when one array (a terminal, `--jq`) (F12). Before, an agent sent the opposite mode, took a server-side dry run for a purge, asked its user for a key nobody needed, or broke on an array.
- `pkg/commandgen`: the texts of an input object marked secret, or with no field flags beside it, hold: help no longer speaks of field flags, the summary's note names `--input-json-stdin`, notes a field of an optional object with that object, and no hint asks to mark a field secret whose object already is; every required field of an optional secret object joins `Needs` (blind test 5, F13, F18).

### Fixed
- `pkg/commandgen`: `Changes` no longer calls breaking what no script notices: an input type renamed, a required argument that gained a default, a required field made optional (blind test 7, I13).
- `pkg/commandgen`: `Changes` tells a change of an input type's field once per command, naming the first place and up to three more, not once for each path of the JSON: one field removed from a filter that holds itself gave over 130 lines (blind test 7, I14). Runner flags that went with a page, a confirmation or an answer are named in its line.
- `pkg/commandgen`: every line of Go a hint gives generates. Where a hook's other settings stand in the way (a secret given by position), the hint says so instead (blind test 7, I8).
- Generation and `Mount` refuse values whose fallback queries need each other, a circle of any length, and name it (`shop > team > shop`): a run that asked for one recursed until it crashed. Only a non-null variable (`$team: ID!`) needs its value, so a list in which either value may be given and leads to the other keeps working with nullable ones (`$team: ID`); one written with `ID!`, which worked as long as one of the two was given, must change to that.
- `pkg/commandgen`: a command gets the item type's table columns only where its rows are of that type. A page of strings or a list of lists (`[[Item]]`) got the page object's or the item's columns, so every terminal run failed with exit 12; its columns are now the rows' own (`value`), or none and the command prints JSON. Regenerate to get it (blind test 5, F62).
- `pkg/commandgen`: with several template file names refused, generation names the first by name on every run; before, the one named depended on map order, so a golden of the failure flickered.
- `pkg/commandgen`: `Arg.Needs` and the secret-field hints stop at 64 paths, so input objects that reach one type twice, nested deep, no longer run generation out of memory.
- `pkg/commandgen`: the generated code now writes every field of the list; a test fails when a field of `List`, `Command` or `Arg` is missing from the template.
- `pkg/commandspec`: `llms.txt` described a secret's `--<flag>-stdin` as a flag of the value's kind ("`--key-stdin` string, required"), so an agent wrote `--key-stdin VALUE`. `ArgNotes` now says it takes no value and the value is piped on stdin (`StdinValue` names it: text, JSON or JSON object), and a required one is "required without a terminal; a terminal asks for it".
- `pkg/commandgen`: `Arg.Needs` lists the required fields at every depth: inside list items (`phones[].number`, a list inside an item, lists of lists) and under an optional object (checked only where the object is sent, with its field flags too); before, list items and optional objects were not walked, so a create without a required field of an item was sent and refused by the server. The walk stays bounded (64 paths, 1024 objects).
- `pkg/commandgen`: a flag name a hook sets that another flag of the command has (an argument's, a secret's `-stdin`, a value's, cobra's `--help`) fails generation naming both, as the hooks guide says; it was renamed back with only a summary note, so the hook's choice was lost. Only names the generator chose are renamed.
- Docs: the generator reference's `Scalars` row names `ArgDate` (a `Date` scalar mapped to `ArgTime` sent timestamps the server refused), and a new guide, [Time or date argument](../docs/choosing/commands-time-arguments.md), says which kind a time scalar gets and what each form sends.
- `pkg/commandspec`: `ListFlagGaps` lists a `NoFlags` drop of any translation flag (it listed only a flag set `Everywhere`), the bare group that runs such a list command, and `api graphql` for every flag, so the generated `llms.txt` names every command that takes a flag otherwise.
- `pkg/commandspec`: the usage line and `llms.txt` heading show positionals in the order the runner takes them (`relabel CARRIER IDS...`), not the schema's; words typed as shown were exit 2.
- `pkg/commandspec`: `llms.txt` names a command's own format flag with its short form and formats, and a clash-renamed runner flag's short form (`--cli-output` (-o)).
- `pkg/commandgen`: `Arg.Needs` leaves out an object a required field flag below it already sends (`input.from` with `--input-from-name` at `Flatten` 2), so help, describe, `llms.txt` and the summary no longer say only `--input-json` gives it.
- `pkg/commandgen`: the summary's "not paged" part lists queries only; a mutation answering a list was listed.
- `pkg/commandgen`: a Relay command's default selection keeps the connection's own fields (`totalCount`) beside `pageInfo`, as the other paging styles do (blind test 4, E6).
- `pkg/commandspec`: `llms.txt` gives an added command's positional words (`CustomSpec.Positional`) and its `MoreArgs` or `Passthrough` tail a line each, as a generated command's arguments have (blind test 4, E15).
- `pkg/commandspec`: the doc of `Llms` says the page is also the instructions of an agent skill (`SKILL.md`), as the agents guide shows (blind test 4).
- A schema change could switch a confirmation off without a word: `Confirm.When` reading an argument the schema renamed (`.force`, now `hard`) is false at every run, so a command that asked before ran unasked. Generation now fails on a `Confirm.When` that names a variable, an input field at any depth or an enum value the command does not have, or compares a value with one of another kind, saying what is there; what jq works out only at a run (a key it builds, `..`, a function of its own) is taken as written. Who hits it: anyone regenerating after an API renamed an argument a question depends on (blind test 6, H1).
- A table column, `Output.From`, or a format's `Path`, `Key`, `Value`, `From`, column or template field that the command's own document does not select fails generation, naming the setting and what is selected. Before, a schema that renamed or deprecated a field left every default table of the command with an empty column and exit 0, and a wrong `From` or `Path` failed at every run. A format in `Output.Formats` serves many commands, so it fails only when no command's answer (nor `api graphql`'s) could ever hold what it reads. A command an after hook or a wrapper may change gets a note instead, and a replaced or added one is not checked. Columns the generator chose are never refused: the ones a hook's own document, or paging turned off, no longer gives are dropped (blind test 6, H4).
- A document a hook wrote is checked against the command as well as the schema: a flag whose variable it leaves out (it was sent for nothing, or refused by a strict server), a variable it needs that no argument sends (every run failed), no answer under the command's `Field`, or a list where `Returns` says one value. It also catches an old document after the schema gained an argument, whose flag appeared by itself and did nothing. Where a before hook may change the document it is a note (blind test 6, H11).
- Lookups that can never answer fail generation instead of telling every user that nothing was found: a `Fallback.Pick` or `Resolve.Pick` of a field the query does not select or of an object, a variable of the query that no value gives, a `NotFound` placeholder outside `Uses`. A value a lookup needs whose flag the command does not take, an optional variable nothing gives and a lookup no argument uses are notes (blind test 6, H16).
- An argument setting that cannot fit its GraphQL type fails generation: `File` on an Int, `Invert` on a String, a `Bool` value or a `Choices` entry the enum does not have (after the schema renamed one, say), a `Kind` or `List` the server would refuse on every use (blind test 6, H17).
- A required argument that nothing can give (its flag taken away, no position, value or default, or an empty `Source`) fails generation; every run was refused with no way named. A `Hidden` command, which only Go code calls, may keep one. `HiddenFlag` on a required argument is a note (blind test 6, H18).
- Paging that cannot work fails generation: `Items` that is not a list, `Next`, `HasNext` or `TotalPages` of the wrong kind, `Limit`, `Offset` or `Page` naming a text argument, two parts naming one argument, a negative `Max`. Only whether the paths exist was checked (blind test 6, H27).
- `Model.FillAll` with an argument no command has, and `Config.Scalars` with a name that is no scalar of the schema, are errors that name what there is. Both did nothing without a word, so after the API renamed an argument the app's main value quietly filled nothing, and a misspelt `Datetime` sent times unchecked (blind test 6, H20). `Model.Positional`'s doc says each argument keeps its flag, as it does (H25).
- An app that gives a command an alias in another group or of two words (`"berth ship"`), or a group an alias of two words, is told so at generation; help, `describe` and `llms.txt` used to advertise a name that did not run. An alias is one word in the command's own group (the full path of that group may stand before it).
- A hook that names a command like a group of generated commands (`m.Rename("login", "vessel")` beside `vessel get`) fails generation as the guide says ("is also the group of"). The generated commands used to be left behind it, unreachable, or renamed out of the group; name them or the command apart.
- Names nobody can type are refused at generation: a command, alias, group or format name that is empty, starts with a dash or holds a blank, a control character or a sign a shell reads for itself, and a short form that is a dash, a blank or a control character. So are a short form without its flag, a negative column `Width`, `Arg.Global` other than `limit`, and `Mode: add` on a generated command, whose arguments were dropped (use `replace` or `wrap`).
- `Agents.LlmsTxt` with the name of another generated file (`commands_gen.go`, or a file of `Templates`) or ending in `.go` fails generation; the page used to be written over the code and the package no longer compiled.
- A Go keyword as `Config.Package`, as the last folder of `Output` or as `m.Package` gets one line naming the setting, instead of the whole generated file; Go a template wrote that does not parse is shown around its first bad line.
- `Templates` refuses what did nothing without a word: a block that is no built-in one, no file name and called by no template (`{{define "heder"}}`), an empty block over a built-in one (write `{{""}}` in it for no text) and text outside a block.
- A hook that sets an argument's `Field` to one its input object lacks, or a first page (`Paging.Start`) below 0, is refused at generation; a command whose `Kind` is not its document's operation gets a note in the summary, since a run reads an empty answer by it.
- More that could never work is refused at generation: a lookup whose `Pick` is true or false for an argument that is no Boolean, a jq path into an ID (`.id.name`), and `Output.FormatFlag` on an added command, which has only its `Custom.Flags`.
- `Confirm.When`, `If` and `Match` on an added command (`ModeAdd`) are refused at generation (only `Match` was): they read the request's variables, which it does not have, so nothing asked while `describe` said it may. Its plain `Confirm` is asked by the runner before the handler; a question that depends on a flag is the handler's (`Ctx.Confirm`). `Mount` refuses such a list too, so take the setting out when you upgrade (blind test 6, H12).
- `llms.txt` says of a conditional confirmation with `Match` that another `--confirm` value is exit 10 also when it does not ask (blind test 6, H61).
- Generation (and `Mount`) refuses a `Default` a hook sets, or a value's `Default` that fills an argument, when the argument's flag would refuse it: a text that is no time, a value the enum does not have, `ten` for a whole number, null in a list that takes none. It names the setting. Who hit it: every plain run of every person failed at the API, also after the schema dropped an enum value the default named (blind test 6, H2).
- Generation (and `Mount`) refuses two of `Bool`, `Invert` and `File` on one argument: each says how its flag is read, and one of them did nothing without a word.
- Generation refuses `Choices` on an argument they cannot limit (a bool, JSON, an input object, a file), a choice that is no value of the argument's kind, and one the enum does not have (blind test 6, H3).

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
