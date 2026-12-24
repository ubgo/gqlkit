# Which extension point for a generated command line?

You want a generated command line to do something the schema does not say. Most of it is a hook in `gen/main.go`, which changes the code that is written; the rest is a Go function of yours that the generated code calls by name. Take the first row that fits: the higher ones need less code.

| You want | Use | Guide |
|---|---|---|
| Another name, flag, help text, default, fixed value, question | a generator hook | [Hooks](../commands/hooks.md) |
| Other fields, columns, formats | a hook: `m.Select`, `Command.Output` | [Output](../commands/output.md) |
| A value nobody types: a workspace, a project by its name | `m.Fill` and a function | [Fills](../commands/fills.md) |
| A question only sometimes | `Confirm.If` and a function | [Hooks, Step 6](../commands/hooks.md#step-6--ask-before-data-is-lost) |
| A column or a format made in Go | `ColumnFromFunc`, `FormatGo` | [Output, Step 3](../commands/output.md#step-3--choose-columns-and-add-formats) |
| Something around **every** request: a header, a log, a retry, an error made from the answer | your Sender | [HTTPSender or your own?](commands-sender.md) |
| Something before or after **one** command | a wrapper (`ModeWrap`) | [Wrap](../commands/runner.md#run-go-around-a-generated-command) |
| Two requests in one command, or an answer you compute with | a command written in Go (`ModeAdd`) | [Write a command](../commands/runner.md#write-a-command-in-go) |
| Something without the API: `login`, `version` | a plain cobra command on your root | |

## Wrapper or command of your own?

A wrapper keeps the generated command as it is, its flags, checks and output, and runs your code before and after. It does not see the answer. As soon as you need the answer, write a command: it sends the generated request with `commands.Do` and gets the typed result. Take the generated one out with `m.Remove`, or leave it out of help with `Hidden`, if yours takes its place.

## Sender or wrapper?

The Sender runs for every request, lookups and `api graphql` too, and sees them as JSON. A wrapper runs for one command, with its typed arguments. A log of all requests in wrappers would miss the lookups; a message after one delete in the Sender would have to guess the command from a name.

## Not an extension point

- **Editing `cmdlist/`.** The next generation writes over it.
- **A flag of the root that a command should use.** The command does not know it. Make it a [fill](../commands/fills.md), or an argument of the command.

## Related

- [The app's Go](../commands/runner.md), and [`examples/commands/custom/`](../../examples/commands/custom/README.md), which uses each of these.
- [Generator reference](../commands/generator.md)
