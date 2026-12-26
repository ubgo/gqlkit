# Runtime

Generated commands run on `github.com/ubgo/gqlkit/gqlkit-commands`, a small package: it sends the request, prints what the server sent and turns errors into exit codes.

- [App](#app)
- [Output](#output)
- [Errors and exit codes](#errors-and-exit-codes)
- [Commands written by hand](#commands-written-by-hand)
- [Tests](#tests)

## App

```go
app := &commands.App{
	Client: func(cmd *cobra.Command) (*graphqlclient.Client, error) {
		token := os.Getenv("ACME_TOKEN")
		if token == "" {
			return nil, commands.Exit(3, "signed_out", "not signed in: set ACME_TOKEN")
		}
		host, _ := cmd.Flags().GetString("host")
		return graphqlclient.NewClient(host+"/graphql", graphqlclient.WithAuthToken(token)), nil
	},
	ExitCodes: map[string]int{"not_found": 5, "http_401": 3, commands.CodeUnavailable: 8},
}
```

`Client` is asked once per request. The server's address, the sign-in, headers and a timeout (`graphqlclient.WithHTTPClient`) are yours. A persistent flag of the root command (`--host`) is read from `cmd`; a generated command with a flag of the same name or the same letter makes the program panic when it starts, so the two are never confused. Declare the root's flags before `AddTo`.

## Output

The whole body of the server's response is printed on stdout, as the server sent it: `data`, `errors`, `extensions` and whatever else is in it, or a body that is no JSON at all. In a pipe or a file it is the same bytes. On a terminal JSON is indented, and nothing else about it changes.

```console
$ acme projects get --id p1 | jq .data.project.name
"Shop"
```

`--dry-run` prints the request, `{"document": ..., "variables": ...}`, and sends nothing.

## Errors and exit codes

What the server sent is on stdout, whole, also when it is an error. Beside it one line on stderr says in the program's own words what went wrong, and the exit code is not 0:

```console
$ acme projects delete --id p9
{"errors":[{"message":"No such project.","path":["deleteProject"],"extensions":{"code":"not_found"}}],"data":null}
{"code":"not_found","message":"the server answered with errors","exit":5}
```

The first line is stdout, the second stderr. A script looks at the exit code before it uses stdout.

| Exit | When |
|---|---|
| 0 | the HTTP status is 2xx and the body has no `errors`; `--dry-run` too |
| 1 | the status is not 2xx, the body has `errors`, or no whole answer came |
| 2 | the command was used wrongly; nothing was sent |
| yours | the error's code is in `App.ExitCodes` |

`code` is one of:

| Code | |
|---|---|
| the server's | `extensions.code` of the first GraphQL error, read for the exit code. The rest of the errors is only on stdout |
| `error` | errors without a code, or an answer without the data a table or your own Go needs |
| `unavailable` | no whole answer came: the server was not reached, the connection ended, the client's timeout ended, or the server redirects (below). "The request was sent and may have been carried out" in the message says that the server may have acted on it: look before you send a mutation again. What did come of a cut answer is on stdout. The message names the host only, since an address may carry a password or a token |
| `http_502` | the server answered with that HTTP status, and with no code of its own |
| `usage` | wrong use: exit 2 |
| an extension's | [confirm](contrib.md#confirm) and [secret](contrib.md#secret) have codes of their own |

`App.ExitCodes` may give any of them another exit code, 1 to 255, except an error of your own that names its exit code (`commands.Exit(4, ...)`). Leave 2 to wrong use. An answer that has both data and errors is an error; an empty list of errors is none.

An error of the program never repeats a value typed behind a flag: it may be a secret in the wrong place. What the server sent is printed as it came, whatever it quotes ([who answers for what](customise.md#who-answers-for-what)).

A server that answers with a redirect 301, 302 or 303 is an error with the code `unavailable` that names the new address: such a redirect loses the request, and trying again does not help. 307 and 308 are followed.

A wrong word is exit 2 below every group, those you made too. A server that uses `usage` or `unavailable` as a code of its own gets exit 1, or what `ExitCodes` gives that code.

## Commands written by hand

They are plain cobra commands, added to the same root. The generated package has every query as a constant:

```go
open := &cobra.Command{
	Use:  "open ID",
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		response, err := app.Send(cmd, commands.Request{
			Document:  cmdlist.ProjectQuery,
			Variables: map[string]any{"id": args[0]},
			Answer:    "project",
		})
		if err != nil {
			return err
		}
		return app.PrintBody(response.Body)
	},
}
commands.DryRunFlag(open.Flags()) // optional: Send then knows --dry-run
root.AddCommand(open)
```

- `app.Send` sends one request and returns the response: `Body`, every byte the server sent, and `Data`, the value of the root field `Answer`. `response.Decode(&project)` reads `Data` into Go of your own. With `--dry-run` it prints the request and returns `commands.ErrDryRun`: pass that on, wrapped or not, and the command ends with exit 0.
- Questions belong to the generated command. A command of your own that sends the same query does not ask.
- `app.Query(cmd, document, variables, &out)` sends a query of your own, on a dry run too, and decodes the whole `data` into `out`.
- `app.PrintBody(body)` prints what the server sent, as the generated commands do; `app.Print(v)` prints a value of your own as JSON.
- An error of `Send` or `Query` is a `*commands.Error` with the server's `Body`, and `Run` prints that to stdout. To give it other words and keep the body, return `&commands.Error{Code: e.Code, Message: "...", Body: e.Body}`.
- `commands.Usage("give a name")` is an error with exit 2; `commands.Exit(4, "refused", "...")` one with a code of your own. An `Exit` with an empty message ends the program without a word, for a command that ran another program.
- `commands.Add(root, "projects open", open)` puts the command into a generated group; its `Use` starts with the last word.

A generated command is reached with `root.Find([]string{"projects", "list"})`, to give it an alias or [another output](contrib.md#table).

## Tests

`App` takes its streams (`@/dev/stdin` reads its `Stdin`), so a test runs the program without a process:

```go
var out, errOut bytes.Buffer
app := &commands.App{Client: client, Stdin: strings.NewReader("y\n"), Stdout: &out, Stderr: &errOut,
	IsTerminal: func(stream any) bool { return true }}
code := app.Run(root, []string{"projects", "delete", "--id", "p1"})
```

A root command holds the flags of its run, a `-y` too, so build a new root for each run. A hidden prompt reads a line from `Stdin` too.
