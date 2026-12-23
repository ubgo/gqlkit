# How a command reads its input

What a generated command does with the words, flags, files and JSON it is given. A value is read by one set of rules whichever way it comes in: a word, a flag, a field of an input object's JSON, `Ctx.Call`'s variables, `api graphql --var`, a default the app's hook sets. A value the rules refuse ends the run with exit 2 before anything is sent, lookups included, naming the flag, the word or the place in the JSON (`input.phones[1].number`), never the value.

A `Ctx.Call` variable may be any Go value: a struct, a pointer, a named type, a slice, a `json.RawMessage` such as another call's `Result.Raw`. It is read as the JSON `encoding/json` writes for it, then checked as above. But a nil slice is an empty list where a list goes, a `[]byte` is refused where text or a number goes (its JSON is base64), and a value that is no JSON (a channel) is exit 1, `internal`.

## Contents

- [Words and switches](#words-and-switches)
- [Numbers](#numbers)
- [Text](#text)
- [What the JSON of an input object holds](#what-the-json-of-an-input-object-holds)
- [Secrets in a document](#secrets-in-a-document)
- [Values the type does not take](#values-the-type-does-not-take)
- [Related](#related)

## Words and switches

A positional argument is a word or its flag, not both; a list takes every word left. Flags and words mix in any order, before the command's name too (`app --json widget list`), and `--` ends the flags: every word after it is a word.

A switch (a Boolean, one [mapped to two strings](generator.md#argument-fields), an inverted one, `--json`, `--<flag>-stdin`) is on when given and takes a value with `=` only. A word right after it that is `true`, `false` or one of its two strings is refused, since it would otherwise be taken as a positional word:

```console
$ acme todo get 1 --json true
{"code":"usage","message":"--json takes no word after it: give --json=true, or put the word after -- if it is one of its own","exit":2}
```

Write `--json=true`. After `--` the word is a word: `--replace -- p1 merge` passes `merge` as an argument. Any other word after a switch is an ordinary word (`--replace p1`).

A flag that takes one value is given once; twice is refused, since only the last would count. A switch given twice with the same value is taken, with two values (`--all --all=false`) refused. A list flag repeats, once per item; [`Flags.Lists.Comma`](generator.md#list-wide-settings) says which split at commas too. An item that is JSON never splits (`--sizes '{"w":1,"h":2}'`).

## Numbers

A number is sent with every digit that was typed. The forms people write that JSON does not know are sent as the number they mean:

| Typed | Sent |
|---|---|
| `.5`, `00.5` | `0.5` |
| `5.` | `5` |
| `+1.5` | `1.5` |
| `007` | `7` |

Hex (`0x10`) and `1_000` are refused, as is a number past 32 bits where the API's type is `Int`.

## Text

Text is sent byte for byte, a NUL and a byte order mark in it included; a secret read from stdin loses one last newline, a file argument none. Text that is not UTF-8 is refused from every source (a word, a file, stdin, a prompt, JSON, a document), since JSON cannot carry it and another text would be sent; convert it first (`iconv -f latin1 -t utf-8`). A byte order mark before JSON is skipped. JSON from stdin whose first character starts none is refused there, the rest unread.

An enum value or a choice is taken in any case (`--role admin` is `ADMIN`), unless the app turned that off. Written exactly it is always that value; `Low`, where the enum has both `low` and `LOW`, is refused.

Reading stops at a limit, so a wrong stream (`/dev/zero`) cannot fill the memory: 4 MB (4194304 bytes) for a secret that is no JSON and for a typed answer, 256 MB (268435456 bytes) for other input and files. Longer input is exit 2, nothing sent.

## What the JSON of an input object holds

Help and `llms.txt` name, on the JSON's flag, the fields it must hold and the values of the enums in it that no other flag gives: `Color at style.color, other.color and 1 more: one of RED|BLUE`. A later flag with the same enum points there: `Color at cut: as --input-json`. At most 8 enums of a flag and 3 places of each are named; write the JSON from [`describe --json`](agents.md#discover-commands-with-describe), which has every field and value.

## Secrets in a document

A [secret argument](generator.md#argument-fields)'s value written into the text of a GraphQL document (in the argument, a field of its input object, or a variable's default) is refused in `api graphql --query`, as in `--var`: the command line is visible to other users and in the shell's history. Use a variable with `--var-stdin NAME`, or give the document with `--file`. A document from a file, stdin or your handler's `c.Query` is sent as it is; `--dry-run` and hooks without `NeedsSecrets` see each such value as `"[redacted]"`, and so any text in it that holds [a secret the run knows](../choosing/commands-secrets.md#what-a-hook-and-a-dry-run-hide).

## Values the type does not take

An argument is checked as an input object's field of the same type is, at every depth and in every item of a list: a wrong kind, a field the type does not have, a required field left out, `null` where the type takes none and an empty required ID are refused. The server checks what only it knows: the format of a custom scalar with no [kind](generator.md#config).

A variable of `api graphql`, and a value a lookup's document takes, is read by its type in the document likewise: `--var state=open` sends `OPEN` for an enum, `--var since=7d` a time for a scalar of kind `time`. A hook that changes an argument's choices or kind does not change it. A variable of a custom scalar with no kind is sent as the JSON it is, else as text.

## Related

- [Values and lookups](values.md): where a value comes from when nobody types it.
- [Agents and scripts](agents.md#secrets): secrets in input.
- [Generator reference](generator.md#argument-fields): what each argument setting does.
