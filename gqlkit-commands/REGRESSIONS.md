# Regressions

Every bug found in the generator or the runner, and the test that rebuilds it from nothing. Run them all with `task commands:test` from the repository root (hermetic: temporary folders, servers in-process, no network). Each test was seen failing with its fix removed.

| Bug | Fix | Test |
|---|---|---|
| A command whose operation has no description in the schema had an empty summary (`todo create`, `ping`). | The generator falls back to the schema's first sentence, then to a sentence from the operation's name and kind ("Create a todo", "List todos", "Run the ping query"). | `gqlkit/pkg/commandgen` `TestEveryCommandHasASummary`; example `TestHelpGolden` |
| Input-object field flags carried the argument as a prefix (`--input-text`, `--input-user-id`). | `flags.inputObjects.prefix` defaults to `none`: `--text`, `--user-id`; a clash keeps the prefix and `generate-commands` prints a note naming it. `--<arg>-json` stays. | `TestFlattenedFlagsHaveNoPrefix`; `cmd/gqlkit` `TestGenerateCommandsWriteCheckPrint` |
| The whole-object flag's help said "as JSON, a file path or - for stdin" and then "(JSON, @file or -)". | The generated doc no longer repeats what the runner adds. | example `TestHelpGolden` (`todo_create.txt`) |
| A paging override with `items: ".items"` selected the item fields on the page type: an invalid document. | The item selection goes inside the items field, beside the page's other scalars. | `TestShapes` (`gadget pages`) |
| Default selections read deprecated fields. Deprecated operations gave no sign of it. | Deprecated fields leave default selections; a deprecated operation's summary says "(deprecated: reason)". | `TestShapes`, `TestEveryCommandHasASummary` |
| An unpaged connection's table showed only `TOTAL COUNT`. | The generator tables its nodes (`[.edges[].node]`). | `TestShapes`; example `TestTables` |
| A union list's table showed only the first row's fields; a row with empty trailing cells broke the alignment of the others. | Columns are every row's scalar fields in order of first appearance; every cell ends with a tab. | `internal/output` `TestTableOfMixedTypes`; example `TestTables` |
| `todo get 999` printed `null` and exited 0. | A query for one nullable object that answers null exits 5 (`not_found`) without echoing the arguments. | example `TestExitCodes` ("not found (null get)") |
| `api <anything>` printed help and exited 0; `todo <word>` echoed the word. | Every group refuses an unknown word with exit 2 and never echoes it. | example `TestExitCodes` |
| `api graphql` with every root field null and an error exited 11 (partial) and printed `{"field":null}`. | Partial only when some root field has data; else the mapped error. | example `TestExitCodes` ("raw failure is not partial") |
| Values whose fallbacks share one lookup query sent it once each. | Lookup answers are cached per run by document and variables. | `TestFallbacksShareOneLookup` |
| A translation flag could clash with the app's own flag or command (after the restructure). | `Mount` refuses a clash and names it; `Options.Flags` renames or turns a flag off. | `TestMountRefusesClashes`, `TestTranslationFlagsRenamedAndOff` |
| A secret prompt without a terminal said "value: needs input". | "no terminal to ask for the value; pass it with --value-stdin". | `TestCustomSecretAndConfirm` |
