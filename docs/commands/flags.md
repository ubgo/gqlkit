# Translation flags

The runner's own flags: where each appears, who keeps a name two want, and renaming them, in `commands.Options` ([Mount options](runner.md#mount-options)) and, alike, in `commandgen.Config` ([Config](generator.md#config)).

## Contents

- [The flags](#the-flags)
- [The API's own arguments keep their names](#the-apis-own-arguments-keep-their-names)
- [Rename, shorten or turn them off](#rename-shorten-or-turn-them-off)
- [Share the flag settings with Mount](#share-the-flag-settings-with-mount)
- [Related](#related)

## The flags

The runner adds these to the list's commands and `api graphql` (and a bare group running its list), where they fit and the command's `NoFlags` allows (`describe` lists them); the app's own get only `--yes` with `Everywhere`. A one-value flag given twice is exit 2.

| Flag | On | Meaning |
|---|---|---|
| `-o, --output FORMAT` | every command | Output format. |
| `--json` | every command | Compact JSON (`-o json`); not with another `-o`. |
| `--jq EXPR` | every command | jq expression over the answer. |
| `--select FIELDS` | answers with fields ([replaced](runner.md#step-4--take-over-a-generated-command): with `CustomSpec.Select`) | Fields without outer braces, replacing the default. |
| `--dry-run` | every command | Print the request; send nothing ([details](agents.md#preview-with---dry-run)). |
| `--all` | paged commands | Follow every page. |
| `--limit N` | paged commands | The first N items. |
| `-y, --yes` | commands that confirm, custom commands; every command with `Everywhere` | Answer yes to confirmations, not to a value typed back. |
| `--confirm VALUE` | commands whose confirmation asks for a value typed back (`Confirm.Match`) | That value, without a terminal; another is exit 10, even where nothing asks or with `--dry-run`. |
| `--show-secrets` | answers that have, or `--select` can ask for, secret fields; custom commands and `api graphql` when the list declares `Secrets.Fields`. With none declared, no command, and `llms.txt` and `describe` say nothing of masking | Print secret fields unmasked. |
| `--no-headers` | commands that can print a table, custom commands | Tables without a header row. |

## The API's own arguments keep their names

An argument that takes one of these names (`searchProducts(limit: Int)` as a price cap) keeps the flag and its value is sent as given; the runner adds its own as `--cli-<name>` only where it needs one. It keeps its short form unless the command uses it. A value's or app command's flag or short form wins too; the summary notes each. A paged command whose page-size argument's flag is `--limit` has one `--limit`: that argument. `Options.ClashPrefix` changes the `cli-` prefix.

The flag beside a positional argument's word gives way instead: a flag of that name on the command, the runner or your root keeps its meaning, and the word alone gives the argument (`llms.txt` cannot know your root's flags; `describe` does). A name set in a hook (`c.Arg("key").Flag = "item-key"`) stays.

## Rename, shorten or turn them off

With `Options.Flags`, keyed by the default name:

```go
app := commands.MustMount(root, cmdlist.List(), commands.Options{
	Send: send,
	Flags: map[string]commands.FlagName{
		commandspec.FlagOutput: {Short: "O"},    // the app uses -o itself
		commandspec.FlagYes:    {Name: "force"}, // --force instead of --yes
		commandspec.FlagJQ:     {Off: true},     // no --jq
	},
})
```

`Everywhere` on `FlagYes` puts `-y, --yes` on every command, the app's own and `describe` too (no-op where nothing asks); a command's own flag of that name or short form wins, and `describe` names the exceptions.

`Mount` fails on a clash with a flag of the app's root, a `Name` that is not a plain flag name (`"--q"`), a `Short` but one ASCII letter or digit, two translation flags with one name or short form once the defaults are counted (`FlagLimit: {Short: "o"}` while `--output` keeps `-o`), and cobra's `--help` or `-h`. The generator refuses the same `Config.Flags`. `describe` shows the app's names.

## Share the flag settings with Mount

The generated `llms.txt` names the flags as mounted only when `Config` has the same settings: share one variable:

```go
// names/names.go, imported by gen/main.go and main.go
var Flags = map[string]commandspec.FlagSetting{commandspec.FlagYes: {Everywhere: true}}

// gen/main.go
commandgen.Generate(commandgen.Config{Schema: schema, Output: "cmdlist", Flags: names.Flags}, hooks...)

// main.go
commands.MustMount(root, cmdlist.List(), commands.Options{Send: send, Flags: names.Flags})
```

`ClashPrefix` goes to both the same way. The generated page is then what `describe --llms` prints (`commandspec.LlmsWith` writes both from `commandspec.MountFlags`, which the mount uses too), but for a note under a flag set `Everywhere`: only `describe --llms` knows the app's commands. See the custom example (`TestPublishedLlmsMatchesDescribe`).

## Related

- [The runner in Go](runner.md#step-11--rename-translation-flags-and-keep-the-apis-names): the `widgets` example renames flags.
- [Generator reference](generator.md): `Config.Flags` and `NoFlags`.
- [Agents and scripts](agents.md#llmstxt): `llms.txt` and `describe`.
- [Paging](paging.md#arguments-named-like-the-runners-flags): `--limit` and a page-size argument.
