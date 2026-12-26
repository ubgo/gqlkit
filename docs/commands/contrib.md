# Extensions

Five extensions come with gqlkit. Each is a package of its own; a program that does not add one has none of its code. Each has a runnable example beside it.

- [confirm](#confirm): ask before a command runs
- [secret](#secret): take a value from stdin, show a field as `****`
- [table](#table): `-o table`
- [fill](#fill): an argument filled by your Go function
- [paging](#paging): `--all`

An extension is added once, and annotated where it applies:

```go
import (
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/confirm"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/table"
	"github.com/ubgo/gqlkit/gqlkit/pkg/cligen"
)

err := cligen.Generate(config,
	cligen.Hooks(cligen.Edit(func(g *cligen.Graph) error {
		g.Op("deleteProject").Annotate(confirm.Ask("Delete project {id}?"))
		g.Op("projects").Annotate(table.Columns("id", "name"))
		return nil
	})),
	cligen.Extensions(confirm.Extension(), table.Extension()),
)
```

Used as described here, they are tested. With templates of your own beside them, [you test the result](customise.md#who-answers-for-what). An argument whose flag has the name of an extension's (`yes`, `output`, `json`, `all`) makes the program panic when it starts: give it another `Flag` in a hook. The same goes for a persistent flag of the root with such a name, or with the letter `-y` (confirm) or `-o` (table).

## confirm

[Example](../../gqlkit-commands/contrib/confirm/example)

```go
g.Op("deleteProject").Annotate(confirm.Ask("Delete project {id}?"))
```

```console
$ acme projects delete --id p1
Delete project p1? [y/N] n
{"code":"declined","message":"not confirmed: nothing was sent","exit":1}
$ acme projects delete --id p1 < /dev/null
{"code":"confirmation_required","message":"acme projects delete asks before it runs, and there is no terminal to ask on: pass -y","exit":2}
```

`{id}` is the value of that argument, `(not given)` without one. A list and JSON are shown as the JSON that is sent (`["a","b"]`), an empty text as `""`. The question is written to stderr: where stdin or stderr is no terminal, nobody can be asked. `-y` answers yes. `--dry-run` does not ask. It is asked last before the request is sent, when wrong use has been refused.

`confirm.Ask("Overwrite {id}?").If("*argForce")` asks only when a Go expression is true. It is code of the generated command: `argForce` is the pointer to the value of `--force`.

## secret

[Example](../../gqlkit-commands/contrib/secret/example)

```go
g.Op("setVariable").Arg("value").Annotate(secret.Stdin())
g.Op("variables").Annotate(secret.Fields("value", "history.value"))
```

`secret.Stdin` replaces the flag `--value` with `--value-stdin`, so a value is never on the command line. The command reads all of stdin (without the last line end), or asks with a hidden prompt when stdin is a terminal (stderr has to be one too, since the prompt is written there). A required secret is asked for on a terminal without the flag too. Any other control key than those that edit the line, Tab too, is refused when the line ends (Ctrl-U starts it again), since it would become part of the secret unseen, and so is a paste of several lines: give those on stdin. What is left of a refused paste is thrown away, so it does not end in the shell. (On Windows neither is done: a paste of several lines is taken up to its first line end, and the rest goes to the next question or the shell.) Ctrl-C cancels, Ctrl-D sends what was typed, and the terminal shows again what is typed after it. `--dry-run` shows it as `****`, and so does an error of the server that quotes it, in its message or its code: as it is, or with the escapes of JSON, a programming language, HTML, an address or SQL, one around another too. A server that sends it in another form (base64, a hash, only a part of it) is not caught. Only a text argument can be one.

An empty secret is refused, so a failed program before the pipe does not replace a value with nothing. Stdin holds one value a run: two secrets of one command can both be typed on a terminal, but not both be piped.

```console
$ printf %s "$VALUE" | acme variables set --key TOKEN --value-stdin
```

`secret.Fields` prints fields of the answer as `****`, always. Name all of an operation's fields in one call. A path is what stands in the answer below the root field, and goes through lists (`history.value` is the value of every entry); `null` stays `null`. An answer that has none of a path's field is not shown and ends with an error, so a misspelt path does not print the secret. Where the answer has another shape than the path, what stands in its place is hidden as well. The fields of a masked answer are printed in alphabetical order.

## table

[Example](../../gqlkit-commands/contrib/table/example)

```go
g.Op("projects").
	Select("id name owner { name } environments { slug }").
	Annotate(table.Columns("id", "name", "OWNER=owner.name", "ENVIRONMENTS=environments.slug"))
g.Op("search").Annotate(table.Rows("hits", "id", "name")) // the rows are in the field hits
```

```console
$ acme projects list -o table
ID  NAME  OWNER  ENVIRONMENTS
p1  Shop  Ann    dev,prod
```

The default stays JSON. A column is a path in the row, with its own title as `TITLE=path`. A path through a list joins the values with commas. Columns line up for wide letters and combining accents too. An answer that is one object is one row. A column has to be in the query: one that is not stays empty.

The root command gets `--json`, which every command inherits, those written by hand too. It is the same as `-o json`, and beside `-o table` it is refused. It is for a program that makes the table its default. Two generated packages on one root share it; a root with a `--json` of its own panics when the program starts.

To make the table the default on a terminal, set the flag in your program, after `AddTo`:

```go
list, _, _ := root.Find([]string{"projects", "list"})
if app.Terminal(os.Stdout) {
	output := list.Flags().Lookup("output")
	_ = output.Value.Set("table")
	output.DefValue = "table" // what the help shows
}
```

## fill

[Example](../../gqlkit-commands/contrib/fill/example)

```go
cligen.Extensions(fill.Extension(
	fill.Every("workspaceId", "WorkspaceID"), // the argument workspaceId of every operation, but where With names another
))
g.Op("exportProject").Arg("project").Annotate(fill.With("Project")) // one argument, in a hook
```

A filled argument has no flag. The generated package has an interface with a method for each, and `AddTo` takes a value of it:

```go
type Fill interface {
	Project(cmd *cobra.Command) (string, error)
	WorkspaceID(cmd *cobra.Command) (string, error)
}
```

```go
cmdlist.AddTo(root, app, values{app})
```

A method reads your own flags (`cmd.Flags().GetString("project")` for a persistent flag of the root), the environment, a file, or the server with `app.Query`. It runs on every run of the command, `--dry-run` included; when it asks the server, check `commands.DryRun(cmd)` first if a dry run should send nothing at all.

## paging

[Example](../../gqlkit-commands/contrib/paging/example)

```go
g.Op("projects").Annotate(paging.All(200)) // 200: the largest page the server gives
```

`--all` reads every page and prints one answer with all the rows. It is for one style of paging: an input argument with `offset` and `limit`, and an answer `{ rows page { total } }`.

```console
$ acme projects list --all --list-json '{"search":"shop"}'
{"page":{"limit":200,"offset":200,"total":214},"rows":[{"id":"p1"}, ...]}
```

`page` is the last page's. An `offset` or `limit` beside `--all` is refused. What else is in the argument stays, from the person or from the default of the schema, whose own `offset` and `limit` give way. An operation without such an argument is an error when generating. When the server gives no `total`, `--all` is an error too, not a short list; so is a `total` below the rows that came, or one that falls while the pages are read. A list that grows meanwhile is read to its new end. Where the argument is required, `--all` stands in for it.
