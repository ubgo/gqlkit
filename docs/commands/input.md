# How a command reads its input

One set of rules reads a word, a flag, a field of an input object's JSON, `Ctx.Call`'s variables, `api graphql --var`, a hook's default. A value they refuse is exit 2 before anything is sent, lookups included, naming the flag, the word or the place in the JSON (`input.phones[1].number`), never the value.

A `Ctx.Call` variable may be any Go value (a struct, a pointer, a slice, a `json.RawMessage` such as `Result.Raw`), read as `encoding/json` writes it, then checked as above. A nil slice is an empty list, a `[]byte` (its JSON is base64) is refused for a `String`, an `ID` or a number, and a value that is no JSON (a channel) is exit 1, `internal`.

## Contents

- [Words and switches](#words-and-switches)
- [Numbers](#numbers)
- [Text](#text)
- [What the JSON of an input object holds](#what-the-json-of-an-input-object-holds)
- [What a flag left out means](#what-a-flag-left-out-means)
- [Secrets in a document](#secrets-in-a-document)
- [Values the type does not take](#values-the-type-does-not-take)
- [Related](#related)

## Words and switches

A positional argument is a word or its flag, not both; a list takes all words left. Flags and words mix in any order, before the command's name too (`app --json widget list`), and after `--` every word is a word. Before the name, a flag that takes a value on another command may need `=` (`--archived=true`): the error says so.

A switch (a Boolean, one [mapped to two strings](generator.md#argument-fields), an inverted one, `--json`, `--<flag>-stdin`) is on when given and takes a value with `=` only. A word right after it that is `true`, `false` or one of its two strings is refused, not taken as positional:

```console
$ acme todo get 1 --json true
{"code":"usage","message":"--json takes no word after it: give --json=true, or put the word after -- if it is one of its own","exit":2}
```

After `--` it is a word: `--replace -- p1 merge` passes `merge`. Any other word is ordinary (`--replace p1`).

A flag that takes one value is given once: a second is refused. A switch may come twice, not with two values (`--all --all=false`). A list flag repeats, once per item; [`Flags.Lists.Comma`](generator.md#list-wide-settings) says which split at commas too, as help, `describe` (`listForm`) and `llms.txt` do. A JSON list as one `ID` (`--ids '["a","b"]'`) is refused. JSON never splits (`--sizes '{"w":1,"h":2}'`). A list of input objects takes JSON lists too, adding their items (`--sizes @sizes.json`); a list of lists or of any JSON takes one item each time.

An empty item is refused (`--levels "$UNSET"`, `a,,b`, `a,`), where the list splits at commas or takes enum values, `Choices`, numbers, switches or times: an empty filter may mean every row. `[]` alone (`--levels '[]'`) sends an empty list. A list of text that does not split takes both as text; `--input-json` or `api graphql --var 'tags=[]'` sends it none.

## Numbers

Numbers are sent with every digit. Forms JSON lacks are sent as the number:

| Typed | Sent |
|---|---|
| `.5`, `00.5` | `0.5` |
| `5.` | `5` |
| `+1.5` | `1.5` |
| `007` | `7` |

`0x10` and `1_000` are refused, as is a number past 32 bits for an `Int`.

## Text

Text is sent byte for byte, a NUL and byte order mark included; a secret read from stdin loses one last newline, a file argument none. Text that is not UTF-8 is refused from every source, since JSON cannot carry it (`iconv -f latin1 -t utf-8` converts). So is half of an emoji in JSON (`"\ud83d"`). A byte order mark before JSON is skipped. JSON from stdin whose first character starts none is refused there, the rest unread.

An enum value or a choice is taken in any case (`--role admin` is `ADMIN`), unless the app turned that off. Written exactly it is that; `Low`, of both `low` and `LOW`, is refused; so is one the app left out.

At most 4 MiB for a secret that is no JSON and a typed answer, 256 MiB for the rest. Longer input is exit 2.

## What the JSON of an input object holds

Help and `llms.txt` name, on the JSON's flag, the fields it must hold and the values of the enums in it that no other flag gives: `Color at style.color, other.color and 1 more: one of RED|BLUE`. A later flag with the same enum points there: `Color at cut: as --input-json`. At most 8 enums of a flag and 3 places of each are named: write the JSON from [`describe --json`](agents.md#discover-commands-with-describe), which has every field and value.

## What a flag left out means

The server applies the schema's defaults (or your own document's). Of `purge(opts: Opts = {days: 0})` with `days: Int = 30` in `Opts`, the first field flag typed drops the whole default object: `purge` uses days 0, `purge --force` 30. A field that a value, a lookup, the app, a hook's default or paging fills drops nothing, at any depth: the default is sent under it. Help says so: `default 0, or 30 once another field of opts is given`, and `which any field flag replaces` on `--opts-json`. Without a default object, a field's default counts once its object is given.

## Secrets in a document

A [secret argument](generator.md#argument-fields)'s value written into the text of a GraphQL document (in the argument, a field of its input object, or a variable's default) is refused in `api graphql --query`, as in `--var`: others see the command line. Use `--var-stdin NAME`, or give the document with `--file`. A document from a file, stdin or your handler's `c.Query` is sent as it is; `--dry-run` and hooks without `NeedsSecrets` see each such value as `"[redacted]"`, and so any text in it that holds [a secret the run knows](../choosing/commands-secrets.md#what-a-hook-and-a-dry-run-hide).

## Values the type does not take

An argument is checked as an input object's field of the same type is, at every depth and list item: a wrong kind, an unknown field, a required field left out, `null` where the type takes none and an empty required ID are refused. A custom scalar with a [kind](generator.md#config) takes that kind only (`ArgString` takes text, no number and no object); with none it takes any JSON (`describe` says `(any JSON)`), which the server checks.

A variable of `api graphql`, and a value a lookup's document takes, is read likewise by its type there: `--var state=open` sends `OPEN` for an enum, `--var since=7d` a time for a scalar of kind `time`, `--var zip=12345` the text `"12345"` for one of kind `string`, broken JSON is refused for kind `json`. `null` and a JSON list stay so. A hook that changes an argument's choices or kind does not change it. With no kind, it is sent as JSON, else text.

## Related

- [Values and lookups](values.md): values nobody types.
- [Agents and scripts](agents.md#secrets): secrets in input.
- [Generator reference](generator.md#argument-fields): the argument settings.
