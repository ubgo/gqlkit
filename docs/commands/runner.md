# The app's Go

The generated package needs three things from you: a root command, a Sender, and the functions of `cmdlist.Code`. This page shows each with the `widgets` app ([`examples/commands/custom/`](../../examples/commands/custom/README.md)); [Values the app gives](fills.md) has the fills. The library is `github.com/ubgo/gqlkit/gqlkit-commands`, imported as `commands`.

## Contents

- [Mount the commands](#mount-the-commands)
- [Send the requests](#send-the-requests)
- [Run Go around a generated command](#run-go-around-a-generated-command)
- [Write a command in Go](#write-a-command-in-go)
- [Send a request from Go](#send-a-request-from-go)
- [Ask, and read a secret](#ask-and-read-a-secret)
- [Secrets in Go](#secrets-in-go)
- [Run another program](#run-another-program)
- [Fail with an exit code](#fail-with-an-exit-code)
- [Ctx and Options](#ctx-and-options)
- [Try it](#try-it)
- [Test the app](#test-the-app)
- [What the types do not catch](#what-the-types-do-not-catch)
- [Related](#related)

## Mount the commands

<!-- ds:block id=custom-newapp-kjz3yan4 -->
**newApp** · [`examples/commands/custom/main.go:42-52`](../../examples/commands/custom/main.go#L42-L52)

```go
func newApp(getenv func(string) string, opts commands.Options) *commands.App {
	root := &cobra.Command{Use: "widgets", Short: "Widgets of a workspace"}
	root.PersistentFlags().StringP("workspace", "w", "", "workspace id (also "+envWorkspace+"; default: the API key's)")
	root.PersistentFlags().String("project", "main", "project slug")

	a := &app{getenv: getenv}
	opts.Send = a.send
	// An agent sees no secret, whatever flags it passes.
	opts.MaskSecrets = func() bool { return getenv(envAgent) == "1" }
	return cmdlist.MustMount(root, a.code(), opts)
}
```
<!-- /ds:block hash=bb736b -->

`main` runs one command line and ends with its exit code: `commands.End(newApp(...).Execute(os.Args[1:]))`. Use `End` and not `os.Exit`: after Ctrl-C it ends the program by the signal, so a shell loop around it stops too. SIGTERM and SIGHUP end a run the same way, with exit 143 and 129; each ends `c.Context`, so give that to what your Go waits for. An app runs once: mount one for each `Execute`.

The app's functions are fields of one generated struct. Methods work, so they can share what the app knows:

<!-- ds:block id=custom-code-7rk2mwq9 -->
**app.code** · [`examples/commands/custom/main.go:60-70`](../../examples/commands/custom/main.go#L60-L70)

```go
func (a *app) code() cmdlist.Code {
	return cmdlist.Code{
		// Values the commands are filled with.
		WorkspaceID: a.workspaceID, ProjectID: a.projectID, Me: me,
		// Around the generated commands.
		WorkspaceTitle: a.workspaceTitle, AroundDelete: aroundDelete, WidgetURL: widgetURL,
		// Commands written in Go.
		WhereamiCommand: a.whereami, WidgetExistsCommand: a.widgetExists,
		WidgetRotateKeyCommand: a.rotateKey, WidgetEnvCommand: a.widgetEnv, ExecCommand: a.exec,
	}
}
```
<!-- /ds:block hash=f9521a -->

`Mount` returns an error, and `MustMount` panics, when a function is missing or a command's flag is also a flag of your root. Your own cobra commands (`login`, `version`) go on the root as usual.

## Send the requests

`Options.Send` sends every request, those of lookups and of `api graphql` too. `commands.HTTPSender(url, prepare)` is a small default: one POST, no retry and no timeout of its own; `prepare` adds the headers. Wrap it for what should happen around every request. This one logs, and makes an error of a change the API refuses inside its answer:

<!-- ds:block id=custom-send-592k85gm -->
**app.send** · [`examples/commands/custom/main.go:75-88`](../../examples/commands/custom/main.go#L75-L88)

```go
func (a *app) send(ctx context.Context, cmd *cobra.Command, req commands.Request) (*commands.Response, error) {
	if a.getenv(envAudit) == "1" {
		// Never the variables: they hold real secrets here.
		if _, err := fmt.Fprintf(cmd.ErrOrStderr(), "audit: %s (%s)\n", req.Command, req.Kind); err != nil {
			return nil, err
		}
	}
	host := cmp.Or(strings.TrimRight(a.getenv(envHost), "/"), defaultHost)
	resp, err := commands.HTTPSender(host+"/query", nil)(ctx, cmd, req)
	if err != nil {
		return nil, err
	}
	return refused(resp)
}
```
<!-- /ds:block hash=1923fd -->

<!-- ds:block id=custom-refused-4tq8vn2c -->
**refused** · [`examples/commands/custom/main.go:93-107`](../../examples/commands/custom/main.go#L93-L107)

```go
func refused(resp *commands.Response) (*commands.Response, error) {
	var answer map[string]json.RawMessage // by root field
	if err := json.Unmarshal(resp.Data, &answer); err != nil || len(resp.Errors) > 0 {
		return resp, nil // no data, or the server says itself what is wrong
	}
	for _, field := range answer {
		var payload struct {
			UserErrors []struct{ Message string }
		}
		if json.Unmarshal(field, &payload) == nil && len(payload.UserErrors) > 0 {
			return nil, commands.Exit(commands.ExitConflict, commands.CodeConflict, "the API refused the change: "+payload.UserErrors[0].Message)
		}
	}
	return resp, nil
}
```
<!-- /ds:block hash=b3a064 -->

`req.Variables` is JSON with the real values, secrets too. `cmd` is the running command, so a Sender can read a flag of the root, as [acme's](example-walkthrough.md#maingo) does for `--host`. More in [HTTPSender or your own?](../choosing/commands-sender.md)

## Run Go around a generated command

A hook says which command, with `Custom: &CustomSpec{Mode: ModeWrap}`:

<!-- ds:block id=custom-around-84v74mxr -->
**aroundDelete** · [`examples/commands/custom/gen/main.go:115-129`](../../examples/commands/custom/gen/main.go#L115-L129)

```go
func aroundDelete(m *commandgen.Model) error {
	remove, list := m.Field("deleteWidget"), m.Field("widgets")
	remove.Confirm = &commandspec.Confirm{
		Message: "Delete widget {id} of {workspace}?",
		With:    map[string]string{"workspace": "WorkspaceTitle"},
	}
	remove.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap, Code: "AroundDelete"}
	list.Output = &commandspec.CommandOutput{
		Columns: append(commandspec.Columns("id", "name", "color"), commandspec.ColumnFromFunc("WEB", "WidgetURL")),
	}
	// A refused change is told from the answer's userErrors (main.go), which
	// --select could leave out.
	m.Field("renameWidget").NoFlags = []string{commandspec.FlagSelect}
	return nil
}
```
<!-- /ds:block hash=05fc5a -->

The function runs after the flags are read, checked and filled and the question is answered. `next` sends the request and prints the answer:

<!-- ds:block id=custom-arounddelete-nq7jstpu -->
**aroundDelete** · [`examples/commands/custom/handlers.go:24-30`](../../examples/commands/custom/handlers.go#L24-L30)

```go
func aroundDelete(c *commands.Ctx, args cmdlist.WidgetDeleteArgs, next func() error) error {
	if err := next(); err != nil {
		return err // commands.ErrDryRun too
	}
	_, err := fmt.Fprintf(c.Stderr, "deleted widget %s; its reports stay for 30 days\n", args.ID)
	return err
}
```
<!-- /ds:block hash=f07350 -->

Leave `next` out and nothing is sent. Call it twice and the second call is an error, so a change is never sent twice. A wrapper does not see the answer, and a paged command takes none: write a command of your own for that.

`--select` and `--show-secrets` change the request of `next`, not one the wrapper sends itself with `commands.Do`. Say so in the hook with `OwnRequest: true`, and the command has neither flag. Without it, `Do` before `next` is exit 2 while one of them is typed. A `commands.Lookup` is not concerned.

## Write a command in Go

Declare it in a hook ([the fields](generator.md#commands-written-in-go)), and `go run ./gen` adds its function to `Code` with a typed input. `widget exists ID` gets `WidgetExistsInput{ID string}`:

<!-- ds:block id=custom-widgetexists-f7n2ddwx -->
**app.widgetExists** · [`examples/commands/custom/handlers.go:56-69`](../../examples/commands/custom/handlers.go#L56-L69)

```go
func (a *app) widgetExists(c *commands.Ctx, in cmdlist.WidgetExistsInput) error {
	ws, err := a.workspaceID(c)
	if err != nil {
		return err
	}
	// The request of the generated `widget get`. No such widget is an error
	// with exit 5.
	_, err = commands.Do(c, cmdlist.WidgetGetOp, cmdlist.WidgetGetVars{WorkspaceID: ws, ID: commands.ID(in.ID)})
	var e *commands.Error
	if errors.As(err, &e) && e.Exit == commands.ExitNotFound {
		return commands.SilentExit(commands.ExitNotFound)
	}
	return err
}
```
<!-- /ds:block hash=eeb8db -->

`commands.Print` writes a value of your own in the format the person chose, after `--jq`:

<!-- ds:block id=custom-whereami-mbdsmfs7 -->
**app.whereami** · [`examples/commands/custom/handlers.go:41-51`](../../examples/commands/custom/handlers.go#L41-L51)

```go
func (a *app) whereami(c *commands.Ctx, _ cmdlist.WhereamiInput) error {
	ws, err := a.workspaceID(c)
	if err != nil {
		return err
	}
	name, err := a.workspaceTitle(c)
	if err != nil {
		return err
	}
	return commands.Print(c, whereabouts{Workspace: ws, WorkspaceName: name, Project: c.RootFlag("project")})
}
```
<!-- /ds:block hash=3cc61a -->

The input has a field for every word and flag; `Passthrough` is what stood after `--`. Unlike an argument of the API, an optional flag that was not given is its zero value.

## Send a request from Go

| Call | What it does |
|---|---|
| `commands.Do(c, cmdlist.TodoListOp, cmdlist.TodoListVars{...})` | Sends a request and gives its typed answer. |
| `commands.Lookup(c, cmdlist.ViewerOp, cmdlist.ViewerVars{})` | The same for a query that finds a value: sent once per run. |

Every generated command has its operation (`TodoListOp`), and `m.Document` in a hook declares others. A document in a string is not possible.

`Do` sends one request. Pages are a loop of your own, as in acme's `todo stats`:

<!-- ds:block id=acme-todostats-3nq8vx5r -->
**todoStats** · [`examples/commands/acme/main.go:92-117`](../../examples/commands/acme/main.go#L92-L117)

```go
func todoStats(c *commands.Ctx, in cmdlist.TodoStatsInput) error {
	var total counts
	per := map[string]*counts{}
	for offset := 0; ; {
		page := cmdlist.PaginationInput{Limit: commands.Ptr(statsPage), Offset: commands.Ptr(offset)}
		rows, err := commands.Do(c, cmdlist.TodoListOp, cmdlist.TodoListVars{Pagination: &page})
		if err != nil {
			return err // an answer with errors too: a count of some is no count
		}
		if len(rows) == 0 {
			break
		}
		offset += len(rows)
		for _, t := range rows {
			if per[t.User.Name] == nil {
				per[t.User.Name] = &counts{}
			}
			per[t.User.Name].add(t.Done)
			total.add(t.Done)
		}
	}
	if in.ByUser {
		return commands.Print(c, per)
	}
	return commands.Print(c, total)
}
```
<!-- /ds:block hash=48885b -->

- Return the error of `Do` as it is. It has the exit code already, and an answer with data and errors is an error too (exit 11), with the data beside it. A dropped error of a change still ends the run, unless you looked at it with `errors.As` ("not found is fine") or a later change succeeded ("create, else update").
- On `--dry-run` `Do` prints the request and returns `commands.ErrDryRun`; returned, that is exit 0. A handler that wants to show later requests too checks for it with `errors.Is` and goes on.
- An answer that lacks a field the schema says is there is an error, not an empty value. Under `--select` that holds for the fields the paging reads.

## Ask, and read a secret

<!-- ds:block id=custom-rotatekey-389qb98a -->
**app.rotateKey** · [`examples/commands/custom/handlers.go:80-97`](../../examples/commands/custom/handlers.go#L80-L97)

```go
func (a *app) rotateKey(c *commands.Ctx, in cmdlist.WidgetRotateKeyInput) error {
	key, err := c.ReadSecret("New key:", in.KeyStdin)
	if err != nil {
		return err
	}
	ws, err := a.workspaceID(c)
	if err != nil {
		return err
	}
	if err := c.Confirm("Rotate the key of widget " + in.ID + "? The old one stops working at once."); err != nil {
		return err
	}
	vars := cmdlist.WidgetSetKeyVars{WorkspaceID: ws, ID: commands.ID(in.ID), Key: key}
	if _, err := commands.Do(c, cmdlist.WidgetSetKeyOp, vars); err != nil {
		return err // on a dry run commands.ErrDryRun: it ends with exit 0
	}
	return commands.Print(c, rotation{Widget: in.ID, RotatedAt: c.Now().UTC().Format(time.RFC3339)})
}
```
<!-- /ds:block hash=741a30 -->

`c.Confirm` is answered by `--yes`; without that and without a terminal it is exit 10. Declare the command with `Asks: true`, which gives it the flag, or `Risky: true`, which asks for `--force` too. `c.ReadSecret(prompt, fromStdin)` reads from stdin, or asks on a terminal without showing what is typed.

After a question without a yes no change is sent, whatever it was about, until a later one gets its yes. A secret that could not be read cannot be sent.

## Secrets in Go

A secret argument or answer field is a `commands.Secret`. However it is printed, logged or encoded, it reads `[redacted]`. Two calls give its text:

| Call | For |
|---|---|
| `c.Show(secret)` | What a person may see: the text where the command shows its secrets or `--show-secrets` was given, else the mask. In [the agent's mode](output.md#step-6--mask-every-secret-for-an-agent) always the mask. |
| `secret.Reveal()` | A program or a file that needs the real text. |

<!-- ds:block id=custom-widgetenv-wubjchvn -->
**app.widgetEnv** · [`examples/commands/custom/handlers.go:112-119`](../../examples/commands/custom/handlers.go#L112-L119)

```go
func (a *app) widgetEnv(c *commands.Ctx, in cmdlist.WidgetEnvInput) error {
	key, err := a.key(c, in.ID)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(c.Stdout, "WIDGET_KEY=%s\n", c.Show(key))
	return err
}
```
<!-- /ds:block hash=8ad2cd -->

A secret from elsewhere, such as a token of your keychain, becomes one with `c.MarkSecret(text)`, in a Sender with `commands.MarkSecret(ctx, text)`. No error line shows it from then on.

## Run another program

<!-- ds:block id=custom-exec-une5amye -->
**app.exec** · [`examples/commands/custom/handlers.go:125-137`](../../examples/commands/custom/handlers.go#L125-L137)

```go
func (a *app) exec(c *commands.Ctx, in cmdlist.ExecInput) error {
	if len(in.Passthrough) == 0 {
		return commands.Missing("a program after --")
	}
	key, err := a.key(c, in.ID)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(c.Context, in.Passthrough[0], in.Passthrough[1:]...)
	cmd.Env = append(os.Environ(), "WIDGET_KEY="+key.Reveal())
	cmd.Stdin, cmd.Stdout, cmd.Stderr = c.Stdin, c.Stdout, c.Stderr
	return commands.PassExit(cmd.Run())
}
```
<!-- /ds:block hash=4e0a5d -->

`PassExit` ends your program with the exit code of the other one, silently. With `Passthrough` the streams of `c` are the real ones, so it has the terminal. Ctrl-C is its own too: yours waits for it.

## Fail with an exit code

`commands.Exit(commands.ExitNotFound, commands.CodeNotFound, "no such widget")` is an error with an exit code, `commands.SilentExit(5)` one that prints nothing, and `commands.Missing("--name")` the usual exit 2. Any other error is exit 1. Every failure is one JSON line on stderr, with the run's secrets hidden; never print an error yourself.

## Ctx and Options

| `Ctx` | |
|---|---|
| `Context`, `Cmd`, `Stdin`, `Stdout`, `Stderr` | The run's streams and command. Write to these, not to `os.Stdout`. |
| `RootFlag(name)` | A flag of your root ([`m.RootFlags`](fills.md#step-4--declare-the-root-flags-it-reads)). |
| `DryRun()`, `IsTerminal()`, `MaskSecrets()`, `Mask()`, `Now()` | What the run knows. |
| `Confirm`, `ReadSecret`, `Show`, `MarkSecret` | Above. |

| `Options` | |
|---|---|
| `Send` | Required. |
| `MaskSecrets` | [The agent's mode](output.md#step-6--mask-every-secret-for-an-agent). |
| `Version` | Shown by `describe`. |
| `Stdin`, `Stdout`, `Stderr`, `Terminal`, `Now` | For tests. |

## Try it

```console
$ widgets whereami -o yaml
workspace: ws_acme
workspaceName: Acme
project: main
$ widgets widget exists w9; echo "exit $?"
exit 5
$ widgets widget delete w3 --yes
true
deleted widget w3; its reports stay for 30 days
$ widgets widget rename w2 Sprocket; echo "exit $?"
{"code":"conflict","message":"the API refused the change: the name is taken","exit":6}
exit 6
$ echo new-key | widgets widget rotate-key w1 --key-stdin; echo "exit $?"
{"code":"confirmation_required","message":"Rotate the key of widget w1? The old one stops working at once. There is no terminal to ask: pass --yes for yes. (only lookups were sent)","exit":10}
exit 10
$ echo new-key | widgets widget rotate-key w1 --key-stdin --yes
{"widget":"w1","rotatedAt":"2026-01-02T03:04:05Z"}
$ widgets widget env w1
WIDGET_KEY=key-of-w1
$ WIDGETS_AGENT=1 widgets widget env w1
WIDGET_KEY=••••••
$ widgets exec w1 -- sh -c 'echo "the key has ${#WIDGET_KEY} letters"; exit 3'; echo "exit $?"
the key has 9 letters
exit 3
$ WIDGETS_AUDIT=1 widgets widget get w1 --jq .name
audit: lookup (query)
audit: widget get (query)
"Sprocket"
```

## Test the app

Run it in the test's own process, with its streams, terminal and clock:

<!-- ds:block id=custom-session-run-4s8qpt7y -->
**session.run** · [`examples/commands/custom/main_test.go:57-74`](../../examples/commands/custom/main_test.go#L57-L74)

```go
func (s *session) run(c call) (string, int) {
	var out tryit.Screen
	getenv := func(k string) string {
		if k == envHost {
			return s.url
		}
		return c.env[k]
	}
	app := newApp(getenv, commands.Options{
		Stdin:    strings.NewReader(c.stdin),
		Stdout:   &out,
		Stderr:   &out,
		Terminal: &commands.Terminal{In: c.terminal, Out: c.terminal, Err: c.terminal},
		Now:      func() time.Time { return fixedNow },
	})
	code := app.Execute(c.args)
	return out.String(), code
}
```
<!-- /ds:block hash=a58980 -->

`tryit.Screen` is one writer with a lock: use that, or a buffer each, since a program your command starts writes to both streams at once. Point the Sender at an `httptest` server and check the requests. One more test keeps the generated files fresh: [`gen/main_test.go`](../../examples/commands/start/gen/main_test.go) of the start example, to copy.

## What the types do not catch

- **A handler that reads a flag and then ignores it.** The library cannot see that. Refuse senseless combinations with `commands.Exit(commands.ExitUsage, ...)`.
- **One ID for another.** Every `ID` is a `commands.ID`; [a scalar such as `ProjectID`](fills.md#what-the-types-do-not-catch) is caught.
- **A root flag nobody declared** in `m.RootFlags`: a command that ignores it says nothing.
- **What `Reveal` gives** is an ordinary string from then on.

## Related

- [Which extension point?](../choosing/commands-extension-point.md)
- [Values the app gives](fills.md)
- [Agents and scripts](agents.md): what callers rely on.
