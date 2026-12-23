# Translation flags

The runner's own flags on the generated commands: where each appears, how an API argument keeps a name the runner also uses, and how the app renames them. The app sets them in `commands.Options` ([Mount options](runner.md#mount-options)); the generator gets the same settings in `commandgen.Config` ([Config](generator.md#config)).

## Contents

- [The flags](#the-flags)
- [The API's own arguments keep their names](#the-apis-own-arguments-keep-their-names)
- [Rename, shorten or turn them off](#rename-shorten-or-turn-them-off)
- [Share the flag settings with Mount](#share-the-flag-settings-with-mount)
- [Related](#related)

## The flags

The runner adds these to the list's commands, generated and custom, `api graphql` (and to a bare group that runs its list command), each only where it fits and never where the command's `NoFlags` names it. The app's own commands get none, but `--yes` with `Everywhere`. `describe` and `llms.txt` list under each flag every command in its scope that takes it otherwise, a `NoFlags` drop included.

| Flag | On | Meaning |
|---|---|---|
| `-o, --output FORMAT` | every command of the list, `api graphql` | Output format. |
| `--json` | every command of the list, `api graphql` | Compact JSON (`-o json`); not with another `-o`. |
| `--jq EXPR` | every command of the list, `api graphql` | jq expression over the answer. |
| `--select FIELDS` | answers with fields | GraphQL selection that replaces the default. |
| `--dry-run` | every command of the list, `api graphql` | Print the request; send nothing ([details](agents.md#preview-with---dry-run)). |
| `--all` | paged commands | Follow every page. |
| `--limit N` | paged commands | Stop after N items. |
| `-y, --yes` | commands that confirm, custom commands; every command with `Everywhere` | Answer yes to confirmations, not to a value typed back. |
| `--confirm VALUE` | commands whose confirmation asks for a value typed back (`Confirm.Match`) | That value, without a terminal; another is exit 10. |
| `--show-secrets` | answers that have, or `--select` can ask for, secret fields; custom commands and `api graphql` when the list declares `Secrets.Fields`. With none declared, no command, and `llms.txt` and `describe` say nothing of masking | Print secret fields unmasked. |
| `--no-headers` | commands that can print a table, custom commands | Tables without a header row. |

## The API's own arguments keep their names

An argument that takes one of these names (`searchProducts(limit: Int)` as a price cap) keeps the flag and its value is sent as given; the runner adds its own as `--cli-<name>` (no short form) only where it needs one, with a summary note. A paged command whose page-size argument's flag is `--limit` has one `--limit`: that argument. `Options.ClashPrefix` changes the `cli-` prefix.

## Rename, shorten or turn them off

The app renames, shortens or turns off any of them with `Options.Flags`, keyed by the default name:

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

`Everywhere` on `FlagYes` puts `-y, --yes` on every command, the app's own and `describe` too (a no-op where nothing asks); a command's own flag of that name or short form wins, `Run` repeats it for commands added after `Mount`, and `describe` names the exceptions.

`Mount` fails on a clash with a flag of the app's root, a `Name` that is not a plain flag name (`"--q"`), a `Short` that is not one ASCII letter or digit, two translation flags with one name or short form once the defaults are counted (`FlagLimit: {Short: "o"}` while `--output` keeps `-o`), and cobra's `--help` or `-h`. The generator refuses the same `Config.Flags`. `describe` shows the names the app chose; so does the generated `llms.txt` when `gen/main.go` gets the same settings.

## Share the flag settings with Mount

`llms.txt` is written before any app mounts the list, so it names the flags as mounted only when `Config` has the same settings. Keep them in one variable both programs import:

```go
// names/names.go, imported by gen/main.go and main.go
var Flags = map[string]commandspec.FlagSetting{commandspec.FlagYes: {Everywhere: true}}

// gen/main.go
commandgen.Generate(commandgen.Config{Schema: schema, Output: "cmdlist", Flags: names.Flags}, hooks...)

// main.go
commands.MustMount(root, cmdlist.List(), commands.Options{Send: send, Flags: names.Flags})
```

`ClashPrefix` goes to both the same way. The generated page is then what `describe --llms` prints (one renderer, `commandspec.LlmsWith`, one scope rule), but for a note under a flag set `Everywhere`: the app's own commands are known only to `describe --llms`. The custom example does this; `TestPublishedLlmsMatchesDescribe` compares the pages.

## Related

- [The runner in Go](runner.md#step-10--rename-translation-flags-and-keep-the-apis-names): the `widgets` example renames flags and sets `ClashPrefix`.
- [Generator reference](generator.md): `Config.Flags`, `Config.ClashPrefix` and a command's `NoFlags`.
- [Agents and scripts](agents.md#llmstxt): what `llms.txt` and `describe` say of the flags.
- [Paging](paging.md#arguments-named-like-the-runners-flags): `--limit` and a page-size argument.
