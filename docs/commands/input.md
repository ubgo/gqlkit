# How a command reads its input

What a generated command does with the words, flags, files and JSON it is given. A value is read by one set of rules whichever way it comes in: a word, a flag, a field of an input object's JSON, `Ctx.Call`'s variables, `api graphql --var`. A value the rules refuse ends the run before anything is sent, naming the flag, the word or the place in the JSON (`input.phones[1].number`), never the value.

## Contents

- [Numbers](#numbers)
- [Values the type does not take](#values-the-type-does-not-take)
- [Related](#related)

## Numbers

A number is sent with every digit that was typed. The forms people write that JSON does not know are sent as the number they mean:

| Typed | Sent |
|---|---|
| `.5`, `00.5` | `0.5` |
| `5.` | `5` |
| `+1.5` | `1.5` |
| `007` | `7` |

Hex (`0x10`) and `1_000` are refused, as is a number past 32 bits where the API's type is `Int`.

## Values the type does not take

An argument is checked as an input object's field of the same type is, at every depth and in every item of a list: a wrong kind, a field the type does not have, a required field left out, `null` where the type takes none and an empty required ID are refused. The server checks what only it knows: the format of a custom scalar with no [kind](generator.md#config).

## Related

- [Values and lookups](values.md): where a value comes from when nobody types it.
- [Agents and scripts](agents.md#secrets): secrets in input.
- [Generator reference](generator.md#argument-fields): what each argument setting does.
