# Extensions

Eight extensions come with gqlkit. Each is a package of its own, [made of what every project has](customise.md#write-an-extension); a program that does not add one has none of its code. Each has a runnable example beside it.

- [confirm](#confirm): ask before a command runs
- [dryrun](#dryrun): `--dry-run`
- [secret](#secret): take a value from stdin or a hidden prompt
- [table](#table): `-o table`
- [fill](#fill): an argument filled by your Go function
- [paging](#paging): `--all`
- [textfile](#textfile): a text from a file or stdin
- [describe](#describe): every command as JSON, for programs and AI agents

An extension is added once, and annotated where it applies. When the first one goes into the generator program, run `go mod tidy` before you generate: what it needs may not be in your go.mod yet.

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

With templates of your own beside them, [you test the result](customise.md#who-answers-for-what). An argument whose flag has the name of an extension's (`yes`, `dry-run`, `output`, `json`, `all`, and `value-stdin` for a secret `value`) makes the program panic when it starts: give it another `Flag` in a hook. The same goes for a persistent flag of the root with such a name, or with the letter `-y` (confirm) or `-o` (table), and for a command of the schema called `describe` beside [describe](#describe).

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

`{id}` is the value of that argument, `(not given)` without one. It is the name in the schema (`{projectId}`), not that of the flag. A name that is no argument of the operation ends the generation, and so does any other `{` or `}`. A list and JSON are shown as the JSON that is sent (`["a","b"]`), an empty text as `""`. The question is written to stderr: where stdin or stderr is no terminal, nobody can be asked. `-y` answers yes. It is asked last before the request is sent; `--dry-run` of [dryrun](#dryrun) does not ask. `App.ExitCodes` may give `confirmation_required` another exit code; `declined` is always 1.

`confirm.Ask("Overwrite {id}?").If("*argForce")` asks only when a Go expression is true. It is code of the generated command: `argForce` is the pointer to the value of `--force`, and `false`, `0` or an empty text when the flag is not given, also where the schema has a default. The server applies that default without a question, so name it: for `purge: Boolean = true` write `.If("*argPurge || !flags.Changed(\"purge\")")`.

## dryrun

[Example](../../gqlkit-commands/contrib/dryrun/example)

```go
cligen.Extensions(dryrun.Extension()) // every command, no annotation
```

```console
$ acme projects get --id p1 --dry-run
{"document":"query Project($id: ID!) {\n  project(id: $id) {\n    id name\n  }\n}","variables":{"id":"p1"}}
```

`--dry-run` prints the request and does not send it. Your own blocks after it do not run. What makes the request complete does: a method of [fill](#fill) that asks the server asks it. A command written by hand has the same with `dryrunrun.Flag(cmd.Flags())`, and before it sends:

```go
if dryrunrun.On(cmd) {
	return dryrunrun.Print(app, request)
}
```

## secret

[Example](../../gqlkit-commands/contrib/secret/example)

```go
g.Op("setVariable").Arg("value").Annotate(secret.Stdin())
```

`secret.Stdin` replaces the flag `--value` with `--value-stdin`, so a value is never on the command line. The command reads all of stdin (without the last line end, `\n` or `\r\n`), or asks with a hidden prompt when stdin is a terminal (stderr has to be one too, since the prompt is written there). A required secret is asked for on a terminal without the flag too; in a pipe it takes the flag. Any other control key than those that edit the line, Tab too, is refused when the line ends (Ctrl-U starts it again), since it would become part of the secret unseen, and so are several lines pasted in one go: give those on stdin. What is left of such a paste is thrown away, so it does not end in the shell. What comes while no prompt stands, before it or after its line has ended, the terminal shows as always. (On Windows a paste is not refused: one of several lines is taken up to its first line end, and the rest goes to the next question or the shell.) Ctrl-C cancels (code `interrupted`, exit 130 or what `App.ExitCodes` gives it), Ctrl-D sends what was typed, and the terminal shows again what is typed after it. `--dry-run` of [dryrun](#dryrun) and the question of [confirm](#confirm) show it as `****`. The help says `(required)` of one that is. Annotate a text argument only: the value is sent as text, and nothing checks the argument's type for you.

An empty secret is refused, so a failed program before the pipe does not replace a value with nothing. Stdin holds one value a run: two secrets of one command can both be typed on a terminal, but not both be piped.

```console
$ printf %s "$VALUE" | acme variables set --key TOKEN --value-stdin
```

The value is hidden where the program shows what it sends. What the server answers is printed as it came, an error that repeats the value too: what a server may say is decided in the server. To hide a field of an answer, leave it out of the query ([Select](customise.md#change-the-graphql)).

## table

[Example](../../gqlkit-commands/contrib/table/example)

```go
g.Op("projects").
	Select("id name owner { name } environments { slug }").
	Annotate(table.Columns("id", "name", "OWNER=owner.name", "ENVIRONMENTS=environments.slug"))
g.Op("search").Select("hits { id name }").Annotate(table.Rows("hits", "id", "name")) // the rows are in the field hits
```

```console
$ acme projects list -o table
ID  NAME  OWNER  ENVIRONMENTS
p1  Shop  Ann    dev,prod
```

The default stays JSON: the server's whole answer, as without the extension. An error is printed as the server sent it, with `-o table` too. A column is a path in the row, with its own title as `TITLE=path`. A path through a list joins the values with commas. Columns line up for wide letters and combining accents too; a value of more than 200 places moves its own row only. An answer that is one object is one row, and a `null` in a list gives none. Rows and columns have to be in the query ([Select](customise.md#change-the-graphql) asks for them): a column that is not stays empty, one that goes on below a plain value too, and without the rows `-o table` is an error. A command written by hand prints a table of a JSON list with `tablerun.Table(app, rows, "id", "OWNER=owner.name")`; `rows` is the list as JSON, a `[]byte`. A list of plain values has one column of any name.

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

A text that is not UTF-8 is refused, as that of a flag is. A method reads your own flags (`cmd.Flags().GetString("project")` for a persistent flag of the root), the environment, a file, or the server with [`app.Send`](runtime.md#commands-written-by-hand). It runs on every run of the command, `--dry-run` included; when it asks the server, check `dryrunrun.On(cmd)` first if a dry run should send nothing at all.

## paging

[Example](../../gqlkit-commands/contrib/paging/example)

```go
op := g.Op("projects")
op.Command = "projects list" // it answers one object, so its name would be "projects get"
op.Annotate(paging.All(200)) // 200: the largest page the server gives
```

`--all` reads every page and prints the body of each, one after the other, as the server sent them. It is for one style of paging: an input argument with `offset` and `limit`, and an answer `{ rows page { total } }`.

```console
$ acme projects list --all --list-json '{"search":"shop"}'
{"data":{"projects":{"rows":[{"id":"p1"}, ...],"page":{"offset":0,"limit":200,"total":214}}}}{"data":{"projects":{"rows":[{"id":"p201"}, ...],"page":{"offset":200,"limit":200,"total":214}}}}
$ acme projects list --all | jq -r '.data.projects.rows[].id'
```

`jq` reads them in turn. With [`-o table`](#table) and `table.Rows("rows", "id", "name")` it is one table of all the rows. An `offset` or `limit` beside `--all` is refused. What else the person gives in the argument stays. A default the schema has for the argument does not count with `--all`, since the argument is sent then: give what you need of it. The query has to ask for `rows` and `page { total }`: where the answer has plain fields beside them, or `rows` needs an argument, say so with `op.Select("rows { id } page { total }")`. An operation without such an argument, such an answer or such a query is an error when generating. When the server gives no `total`, `--all` is an error too, after what came was printed; so is a `total` below the rows that came, or one that falls while the pages are read. A list that grows meanwhile is read to its new end. It prints when the last page is there: Ctrl-C before that prints nothing. Where the argument is required, `--all` stands in for it.

## textfile

[Example](../../gqlkit-commands/contrib/textfile/example)

```go
g.Op("createPage").Arg("markdown").Annotate(textfile.File())

cligen.Extensions(textfile.Extension())
```

```console
$ acme pages create --title Home --markdown '# Home'
$ acme pages create --title Home --markdown @home.md
$ generate-page | acme pages create --title Home --markdown -
$ acme pages create --title @@home --markdown @home.md   # the title is "@home"
```

The flag keeps its name and takes the text itself, `@path` for the text of a file, or `-` for all of stdin (`@-` and `@/dev/stdin` too). A text that really begins with `@` is written with one more: `@@home` sends `@home`, `@@` sends `@`. An `@` or `-` anywhere else is part of the text. A text that is exactly `-` is given through a file or stdin. A file or stdin is sent byte for byte, its last line end too. The help of the flag says `(text, @file, or - for stdin)`.

Empty stdin is refused, since the program before the pipe may have failed and an empty page would replace the old one; an empty text is `--markdown ""`, or an empty file. Stdin holds one value a run: of two flags given `-`, the second finds it empty. A file that cannot be read, `@` without a path, and a text that is not UTF-8 are wrong use: exit 2, and nothing is sent. Annotate a text argument (`String`, `ID`, an enum or a scalar sent as text); a number, a list, JSON (which takes `@file` already), an operation, and an argument with [secret](#secret) or [fill](#fill) end the generation with an error. A command written by hand reads a flag the same way with `textfilerun.Read(app, "markdown", value)`.

## describe

[Example](../../gqlkit-commands/contrib/describe/example)

```go
cligen.Extensions(describe.Extension()) // every command, no annotation
```

`AddTo` adds the command `describe`, which prints every command of the program as JSON: a program or an AI agent learns the command line as data, not from the help.

```console
$ acme describe | jq -r '.commands[].path'
pages create
pages delete
...
version
$ acme describe pages create   # one command; "describe pages" gives the commands of the group
{"name":"acme","flags":[{"name":"profile","type":"string","default":"default","help":"the profile to sign in with"}],"commands":[{"path":"pages create","short":"Create a page.","operation":"createPage","kind":"mutation","dryRun":true,"flags":[{"name":"dry-run","type":"bool","help":"print the request, send nothing"},{"name":"markdown","type":"string","help":"The page's text, in Markdown (required) (text, @file, or - for stdin)","argument":"markdown","graphqlType":"String!","required":true,"file":"@path","stdin":"-"},{"name":"title","type":"string","help":"The title (required)","argument":"title","graphqlType":"String!","required":true}]}],"exitCodes":{"error":1,"not_found":5,"unavailable":1,"usage":2}}
```

The output is the same each run: commands sorted by path, flags by name. It is one line in a pipe and indented on a terminal, as the other output.

- `name`, `flags`: the root command and its persistent flags, which every command takes.
- `commands`: each command that runs, those of the program's own too; groups, hidden commands, `help`, `completion` and `describe` are left out. `path` are its words below the root, `short` and `long` its help, `operation` and `kind` the GraphQL root field and `query` or `mutation`. `confirm`: it asks before it runs ([confirm](#confirm), `-y` answers). `dryRun`: it takes `--dry-run` ([dryrun](#dryrun)). `filled`: the arguments [fill](#fill) gives, without a flag.
- A flag: `name`, `shorthand`, `type` (pflag's word: `string`, `int`, `bool`, `string,...` for a list), `default` (the flag's own), `help`. A flag of an argument adds `argument`, `graphqlType`, `required` (the server refuses the request without it), `schemaDefault` (what the server takes without it), `enum`, `file` (`@path`: it reads a file), `stdin` (how it reads stdin: `-` of [textfile](#textfile), `@/dev/stdin` of a JSON flag, or the flag itself, `--pin-stdin` of [secret](#secret)) and `secret`.
- `exitCodes`: the exit code of each error code, those of `App.ExitCodes` included.

Words that name no command are wrong use (exit 2). describe reads the annotations of the extensions that come with gqlkit by their names, and `--dry-run` from the command; an extension of your own is seen in its flags. A command written by hand is listed with its flags; to say what it sends, mark it:

```go
describerun.Mark(cmd, describerun.Operation{Name: "exportPage", Kind: "query", Args: []describerun.Arg{
	{Name: "id", Type: "ID!", Flag: "id", Required: true},
}})
```

The Go types are `describerun.Description`, for a program that reads the output, and `describerun.Describe(root, app)` gives it without the command.
