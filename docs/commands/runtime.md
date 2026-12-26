# Runtime

Generated commands run on `github.com/ubgo/gqlkit/gqlkit-commands`, a small package: it sends the request, prints the answer and turns errors into exit codes.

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

The answer is printed on stdout as JSON, without the root field around it: indented on a terminal, on one line in a pipe. Numbers and the order of fields are as the server sent them. Characters that would move the cursor or turn the direction of a line are written as JSON escapes (`\u009b`). A record that does not exist is what the server answers: often `null`, with exit 0.

`--dry-run` prints the request, `{"document": ..., "variables": ...}`, and sends nothing.

## Errors and exit codes

An error is one JSON line on stderr, and nothing on stdout:

```json
{"code":"not_found","message":"No such project.","exit":5}
```

| Exit | When |
|---|---|
| 0 | it worked, `--dry-run` too |
| 1 | the server answered with an error, or could not be reached |
| 2 | the command was used wrongly; nothing was sent |
| yours | the error's code is in `App.ExitCodes` |

`code` is one of:

| Code | |
|---|---|
| the server's | `extensions.code` of the first GraphQL error |
| `error` | an error without a code, or an answer that is no GraphQL response |
| `unavailable` | no answer came: the server was not reached, the connection ended, the client's timeout ended, or the server redirects (below). "The request was sent and may have been carried out" in the message says that the server may have acted on it: look before you send a mutation again. The message names the host only, since an address may carry a password or a token |
| `http_502` | the server answered with that HTTP status and no GraphQL |
| `usage` | wrong use: exit 2 |
| `interrupted` | Ctrl-C at a hidden prompt: exit 130 |
| `confirmation_required`, `declined` | [confirm](contrib.md#confirm) |

`App.ExitCodes` may give any of them another exit code, 1 to 255, except `declined`, which is always 1, and an error of your own that names its exit code (`commands.Exit(4, ...)`). Leave 2 to wrong use. An answer that has both data and errors is an error.

An error of the program never repeats a value typed behind a flag: it may be a secret in the wrong place. The message and the code of a GraphQL error are the server's and are printed as they came, whatever they quote, but for the value of a [`secret.Stdin`](contrib.md#secret) argument: that is shown as `****` (one of fewer than four characters only where it stands alone, not inside a word).

A server that answers with a redirect 301, 302 or 303 is an error with the code `unavailable` that names the new address: such a redirect loses the request, and trying again does not help. 307 and 308 are followed.

A wrong word is exit 2 below every group, those you made too. A server that uses `usage`, `confirmation_required`, `declined`, `interrupted` or `unavailable` as a code of its own gets exit 1, whatever `ExitCodes` says.

## Commands written by hand

They are plain cobra commands, added to the same root. The generated package has every query as a constant:

```go
open := &cobra.Command{
	Use:  "open ID",
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		data, err := app.Send(cmd, commands.Request{
			Document:  cmdlist.ProjectQuery,
			Variables: map[string]any{"id": args[0]},
			Answer:    "project",
		})
		if err != nil {
			return err
		}
		return app.Print(data)
	},
}
commands.DryRunFlag(open.Flags()) // optional: Send then knows --dry-run
root.AddCommand(open)
```

- `app.Send` sends one request and returns the answer of its root field. With `--dry-run` it prints the request and returns `commands.ErrDryRun`: pass that on, wrapped or not, and the command ends with exit 0.
- Masks and questions belong to the generated command. A command of your own that sends the same query gets the answer as the server gave it.
- `app.Query(cmd, document, variables, &out)` sends a query of your own, on a dry run too, and decodes the whole `data` into `out`.
- `app.Print(v)` prints anything as the generated commands print.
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
