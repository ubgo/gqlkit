# How a command reads its input

The rules every generated command follows for what a person types. What they refuse is exit 2, before anything is sent, and the message names the flag or the place in the JSON (`input.parts[0].name`). Examples run `acme` ([`examples/commands/acme/`](../../examples/commands/acme/README.md)).

## Words and switches

- An argument taken as a word keeps its flag: `todo get 1` or `todo get --id 1`, not both.
- A switch is on when it is given and takes a value with `=` only: `--done=false`. A word right after it that is `true` or `false` is refused, since it would be taken for an argument.
- After `--` every word is a word.
- A flag for one value is given once. A list flag is repeated, once per item; lists of enum values also split at commas, and every list does with [`CommaAll`](generator.md#settings-of-the-whole-list). `'[]'` alone is the empty list, but on a list of texts that does not split, where it is a text.

```console
$ acme todo update 1 --done false
{"code":"usage","message":"--done takes no word after it: write --done=false, or put the word after -- if it is one of its own","exit":2}
$ acme todo list --offset 1.5
{"code":"usage","message":"--offset is not a whole number","exit":2}
```

## Values

| Kind | What is taken |
|---|---|
| Whole number | `7`, `-7`, `007`; at most 32 bits for an `Int`. |
| Decimal | `1.50`, `.5`, `+1.5`, `1e3`, sent with the digits typed. |
| ID | Any text that is not blank. |
| Text | Sent as it is. It must be UTF-8. |
| Enum | The value in any case, unless two values differ in case alone. |
| Time | `2026-01-31T12:00:00Z`, a day (its start in UTC), or an age in `s`, `m`, `h`, `d` or `w`: `7d` is a week ago, `+2h` in two hours. |
| Date | A day, a full time (the day it names is sent), or an age, counted in the zone of the machine. |
| File | A path, or `-` for stdin. |
| JSON | The JSON itself, `@path`, or `-` for stdin. A key given twice is refused. On stdin a first character that starts no JSON is refused at once, without waiting for the end. |

Two arguments cannot both read stdin.

A flag is no value of the flag before it: with `NAME` unset, `--name $NAME --dry-run` is exit 2. Write `--name=--dry-run` to mean it. After `=` and after `--` everything is taken as it is.

## Input objects

An input object can be given by the flags of its fields, as a whole by its JSON flag, or both, for different fields. A field given both ways is refused:

```console
$ acme todo create --input-json '{"text":"Buy milk","userId":"1"}' --text Tea
{"code":"usage","message":"--input-json and --text both give input.text; keep one","exit":2}
$ acme todo create --input-json '{"text":"Buy milk","userId":"1","colour":"red"}'
{"code":"usage","message":"--input-json: input has no field colour; it has priority, tags, text, userId","exit":2}
$ acme todo create --text "Buy milk"
{"code":"usage","message":"missing --user-id (or userId in --input-json)","exit":2}
```

`null` in the JSON is sent as `null`, which clears a field; a field left out is left out. `Choices` a hook set hold for the flag, the word and the same field in the JSON, in this command alone.

## Defaults

The schema's defaults are shown in help and applied by the server: a value nobody gave is not sent. A default a hook sets is sent, and so is a [fill](fills.md).

## Secrets

A [secret argument](../choosing/commands-secrets.md) has no flag that takes its value. `--<name>-stdin` reads it from stdin, less a byte order mark at the start and one line break at the end; a required one is asked for on a terminal, showing nothing, and one that an optional object requires once that object is given. JSON for an object that has a secret field in it is taken from a file or stdin only.

```console
$ acme echo --message hunter2
{"code":"usage","message":"--message is secret and cannot be given on the command line; use --message-stdin or run on a terminal to be asked","exit":2}
$ echo hunter2 | acme echo --message-stdin
"hunter2"
```
