# The runner in Go

The runner's Go side, the `commands` package: mount the generated list under your own command, then extend it in Go where the generated commands are not enough. A command written in Go gets the same `Send`, values, hooks, error mapping, output formats and exit codes as the generated ones. It is declared in a generator hook too, so it shows in `--help`, `describe` and `llms.txt`, and the app checks at start-up that both sides agree.

Every snippet is from [`examples/commands/custom`](../../examples/commands/custom), a `widgets` app for a synthetic API that uses every extension point; the outputs are its test files in [`tryit/`](../../examples/commands/custom/tryit). Which extension point fits which job is in [Which extension point?](../choosing/commands-extension-point.md).

## Contents

- [Before you start](#before-you-start)
- [Mount: the app and the runner](#mount-the-app-and-the-runner)
- [The four kinds](#the-four-kinds)
- [Add a command](#add-a-command)
- [Replace a generated command](#replace-a-generated-command)
- [Wrap a generated command](#wrap-a-generated-command)
- [Hooks](#hooks)
- [Format: a Go renderer](#format-a-go-renderer)
- [Ctx reference](#ctx-reference)
- [Errors and exit codes from Go](#errors-and-exit-codes-from-go)
- [Mount options](#mount-options)
- [The start-up check and the freshness test](#the-start-up-check-and-the-freshness-test)
- [Try it](#try-it)
- [Pitfalls](#pitfalls)
- [Related](#related)

## Before you start

- A generated list (`cmdlist.List()`), as in [Getting started](getting-started.md), and the [generator reference](generator.md) for the hook side.
- To run the example: `go run ./cmd/fakeapi` in `examples/commands/custom` (an in-memory API on `127.0.0.1:8099`), then `go build -o widgets .` and run `./widgets` in another terminal.
- Values (`c.Value`, `Options.Value`, `commands.Query`) have their own guide: [Values and lookups](values.md).

## Mount: the app and the runner

### Step 1 — Mount the list under your root command

The app builds its own cobra root (its flags, sign-in and `version` commands stay its own), mounts the list with `commands.MustMount` and registers its Go code by the names the list declares:

<!-- ds:block id=custom-newapp-kjz3yan4 -->
**newApp** · [`examples/commands/custom/main.go:45-68`](../../examples/commands/custom/main.go#L45-L68)

```go
func newApp(getenv func(string) string, opts commands.Options) *commands.App {
	root := &cobra.Command{Use: "widgets", Short: "Widgets of a workspace"}
	host := strings.TrimRight(getenv(envHost), "/")
	if host == "" {
		host = defaultHost
	}
	opts.Send = commands.HTTPSender(host+"/query", nil)
	opts.Value = appValue(getenv)
	// The generator gets the same two settings (gen/main.go), so the
	// generated llms.txt and describe --llms agree.
	opts.Flags = names.Flags
	opts.ClashPrefix = names.ClashPrefix
	app := commands.MustMount(root, cmdlist.List(), opts)
	app.Handle(names.CommandWhereami, whereami)
	app.Handle(names.CommandShow, showWidget)
	app.Handle(names.CommandExists, widgetExists)
	app.Handle(names.CommandRotateKey, rotateKey)
	app.Handle(names.CommandExec, execProgram)
	app.Wrap(names.CommandDelete, deleteWidget)
	app.Hook(names.HookAudit, audit(getenv, app))
	app.Hook(names.HookCheckKey, checkKey, commands.NeedsSecrets)
	app.Hook(names.HookSpelling, spelling)
	return app
}
```
<!-- /ds:block hash=9714c8 -->

`main` is `os.Exit(newApp(os.Getenv, commands.Options{}).Run(os.Args[1:]))`. `app.Run` runs the root command and returns the exit code; every failure, the app's own included, is one JSON line on stderr. The names are constants in [`names/names.go`](../../examples/commands/custom/names/names.go), shared with `gen/main.go`, so a typo does not compile; so are the flag settings (`names.Flags`, `names.ClashPrefix`), which `gen/main.go` gives the generator so the generated `llms.txt` names the flags as `Mount` mounts them.

`Options.Send` sends every request. `commands.HTTPSender(url, prepare)` makes one POST of `{query, variables}` with the run's context; `prepare` adds headers to each `*http.Request` and may refuse it. `commands.HTTPSenderWith(client, url, prepare)` takes an `*http.Client`. A non-GraphQL error body (`{"error":{"code","message"}}`, `{"error":"..."}`, `{"code","message"}`, `{"message"}`) keeps its code and message for the error mapping. Retries, timeouts, logging and reading the app's own flags (acme's `--host` in [`examples/commands/acme/main.go`](../../examples/commands/acme/main.go)) belong in a `Sender` of your own:

| Type | Fields |
|---|---|
| `commands.Request` | `Command` (the running command's name; `"lookup"` for a value's fallback or a `Query` lookup, `"resolve <key>"` for a list lookup, `"api graphql"` for a raw document), `Operation` (the root field, `""` for a raw document), `Kind` (`query` or `mutation`), `Document`, `Variables` (real values, secrets included), `Sensitive` (the answer holds secrets: do not log it). |
| `commands.Response` | `Data` (raw JSON), `Errors` (`[]commands.GraphQLError`), `Extensions`, `Status` (the HTTP status when known, for `List.Errors.HTTP`), `RequestID` (shown in error lines). |

A GraphQL error belongs in `Response.Errors`, where the list's `Errors` mapping applies. An error returned from `Send` that is a `*commands.Error` keeps its exit and code (`commands.Exit(3, "unauthenticated", "run widgets login first")`); any other error is exit 8 (`unavailable`), or 130 after Ctrl-C.

## The four kinds

| Kind | Declared in a generator hook | Registered in Go | Use it for |
|---|---|---|---|
| Add | `m.Add(&commandspec.Command{Kind: KindCustom, Custom: &CustomSpec{Mode: ModeAdd}})` | `app.Handle(name, Handler)` | A new command. |
| Replace | `c.Custom = &CustomSpec{Mode: ModeReplace}` on the generated command | `app.Handle(name, Handler)` | Take over a generated command, keeping its flags and document. |
| Wrap | `c.Custom = &CustomSpec{Mode: ModeWrap}` on the generated command | `app.Wrap(command, Wrapper)` | Run code before and after a generated command, which still runs. |
| Hook | `m.Hooks.Before` / `m.Hooks.After` | `app.Hook(name, Hook)` | Look at or change every request or answer of a set of commands. |

Plus `app.Format(name, Renderer)` for an output format written in Go.

## Add a command

### Step 2 — Declare the command in a generator hook

`m.Add` puts the command in the list: its name, summary, positional arguments, flags (`CustomFlag{Type, Doc, Short, Required, Choices}`, `Type` one of `string`, `bool`, `int`, `strings`, `duration`; the runner checks `Required` and `Choices` before the handler runs), the values it reads and, with `Passthrough`, everything after `--`:

<!-- ds:block id=custom-custom-qatb5sd9 -->
**custom** · [`examples/commands/custom/gen/main.go:170-198`](../../examples/commands/custom/gen/main.go#L170-L198)

```go
func custom(m *commandgen.Model) error {
	m.Add(&commandspec.Command{
		Name: names.CommandWhereami, Kind: commandspec.KindCustom,
		Summary: "Show the workspace and project, and where each came from",
		Values:  []string{names.ValueWorkspace, names.ValueProject},
		Custom:  &commandspec.CustomSpec{Mode: commandspec.ModeAdd},
	})
	m.Add(&commandspec.Command{
		Name: names.CommandExists, Kind: commandspec.KindCustom,
		Summary: "Exit 0 when the widget exists, 5 when it does not; print nothing",
		Values:  []string{names.ValueWorkspace},
		Custom:  &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"id"}},
	})
	m.Add(&commandspec.Command{
		Name: names.CommandRotateKey, Kind: commandspec.KindCustom,
		Summary: "Set a new signing key on a widget, asking first",
		Values:  []string{names.ValueWorkspace},
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"id"}, Flags: map[string]*commandspec.CustomFlag{
			names.FlagKeyStdin: {Type: commandspec.CustomFlagBool, Doc: "read the new key from stdin"},
		}},
	})
	m.Add(&commandspec.Command{
		Name: names.CommandExec, Kind: commandspec.KindCustom,
		Summary: "Run a program with WIDGETS_WORKSPACE and WIDGETS_PROJECT set",
		Values:  []string{names.ValueWorkspace, names.ValueProject},
		Custom:  &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Passthrough: true},
	})
	return nil
}
```
<!-- /ds:block hash=c91ea6 -->

### Step 3 — Write the handler

A handler is a `func(c *commands.Ctx) error`. `widget exists` answers with its exit code only, so a script can write `widgets widget exists w1 && ...`. It sends its own document with `c.Query` and ends with `commands.SilentExit` when the widget is missing:

<!-- ds:block id=custom-widgetexists-f7n2ddwx -->
**widgetExists** · [`examples/commands/custom/handlers.go:96-113`](../../examples/commands/custom/handlers.go#L96-L113)

```go
func widgetExists(c *commands.Ctx) error {
	if len(c.Args) != 1 {
		return usage("widget exists takes one widget id")
	}
	ws, err := c.RequireValue(names.ValueWorkspace)
	if err != nil || c.DryRun() {
		return err
	}
	var answer struct{ Widget *struct{ ID string } }
	doc := "query($workspaceId: ID!, $id: ID!) { widget(workspaceId: $workspaceId, id: $id) { id } }"
	if err := c.Query(doc, map[string]any{"workspaceId": ws, "id": c.Args[0]}, &answer); err != nil {
		return err
	}
	if answer.Widget == nil {
		return commands.SilentExit(commandspec.ExitNotFound)
	}
	return nil
}
```
<!-- /ds:block hash=6049b2 -->

<!-- ds:block id=custom-out-exists-7jcqdnee title="output" -->
**output** · [`examples/commands/custom/tryit/exists.txt:1-2`](../../examples/commands/custom/tryit/exists.txt#L1-L2)

```text
$ widgets widget exists w9; echo "exit $?"
exit 5
```
<!-- /ds:block hash=e112d8 -->

`exec` runs another program with the workspace and project in its environment, and hands back the program's exit code with `commands.PassExit`. Pass `c.Context` where a `context.Context` is needed: it is cancelled on Ctrl-C.

<!-- ds:block id=custom-execprogram-une5amye -->
**execProgram** · [`examples/commands/custom/handlers.go:151-170`](../../examples/commands/custom/handlers.go#L151-L170)

```go
func execProgram(c *commands.Ctx) error {
	if len(c.Passthrough) == 0 {
		return usage("exec needs a program after --")
	}
	ws, err := c.RequireValue(names.ValueWorkspace)
	if err != nil {
		return err
	}
	project, err := c.RequireValue(names.ValueProject)
	if err != nil {
		return err
	}
	if c.DryRun() {
		return c.Print(map[string]any{"run": c.Passthrough, envWorkspace: ws, envProject: project})
	}
	cmd := exec.CommandContext(c.Context, c.Passthrough[0], c.Passthrough[1:]...)
	cmd.Env = append(os.Environ(), envWorkspace+"="+ws, envProject+"="+project)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = c.Stdin, c.Stdout, c.Stderr
	return commands.PassExit(cmd.Run())
}
```
<!-- /ds:block hash=2a32be -->

<!-- ds:block id=custom-out-exec-g3yac2cx title="output" -->
**output** · [`examples/commands/custom/tryit/exec.txt:1-3`](../../examples/commands/custom/tryit/exec.txt#L1-L3)

```text
$ widgets exec -- sh -c 'echo "$WIDGETS_WORKSPACE/$WIDGETS_PROJECT"; exit 3'; echo "exit $?"
ws_acme/main
exit 3
```
<!-- /ds:block hash=c11b57 -->

<!-- ds:block id=custom-out-exec-dry-run-6j67c57r title="output" -->
**output** · [`examples/commands/custom/tryit/exec-dry-run.txt:1-2`](../../examples/commands/custom/tryit/exec-dry-run.txt#L1-L2)

```text
$ widgets exec --project docs -n -- make deploy
{"WIDGETS_PROJECT":"docs","WIDGETS_WORKSPACE":"$fallback:workspaceId","run":["make","deploy"]}
```
<!-- /ds:block hash=bb61fa -->

The dry run prints the stand-in `$fallback:workspaceId`: a dry run sends no lookup, so the value a real run would find is not known.

## Replace a generated command

### Step 4 — Take over a generated command

`replace` hands a generated command to Go under its name, keeping its flags, positional arguments and document. Calling the replaced name with `c.Call` runs the original operation. The hook ([`gen/main.go`](../../examples/commands/custom/gen/main.go), `extensions`) renames `widget` to `widget show` and sets `Custom: &commandspec.CustomSpec{Mode: commandspec.ModeReplace}`; the handler adds the widget's web address:

<!-- ds:block id=custom-showwidget-wubjchvn -->
**showWidget** · [`examples/commands/custom/handlers.go:77-91`](../../examples/commands/custom/handlers.go#L77-L91)

```go
func showWidget(c *commands.Ctx) error {
	res, err := c.Call(names.CommandShow, map[string]any{"id": c.Args[0]})
	var e *commands.Error
	if errors.As(err, &e) && e.Code == commandspec.CodeNotFound { // a null answer: exit 5
		return commands.Exit(commandspec.ExitNotFound, commandspec.CodeNotFound, "no widget "+c.Args[0])
	}
	if err != nil || res == nil { // res is nil on --dry-run
		return err
	}
	var w widget
	if err := res.Decode(&w); err != nil {
		return err
	}
	return c.Print(shown{widget: w, URL: webBase + w.ID})
}
```
<!-- /ds:block hash=332b4f -->

<!-- ds:block id=custom-out-show-kr6w22xy title="output" -->
**output** · [`examples/commands/custom/tryit/show.txt:1-2`](../../examples/commands/custom/tryit/show.txt#L1-L2)

```text
$ widgets widget show w2
{"id":"w2","name":"Gear","color":"gray","paintedBy":null,"url":"https://widgets.example.com/w/w2"}
```
<!-- /ds:block hash=b18bf5 -->

<!-- ds:block id=custom-out-show-missing-n9gdqb5k title="output" -->
**output** · [`examples/commands/custom/tryit/show-missing.txt:1-3`](../../examples/commands/custom/tryit/show-missing.txt#L1-L3)

```text
$ widgets widget show w9; echo "exit $?"
{"code":"not_found","message":"no widget w9","exit":5}
exit 5
```
<!-- /ds:block hash=28785a -->

## Wrap a generated command

### Step 5 — Run code around a generated command

`wrap` keeps the generated command (it parses its flags, asks its confirmation and sends its request in `next`) and runs Go code before and after it. The hook sets `Custom: &commandspec.CustomSpec{Mode: commandspec.ModeWrap}` on `deleteWidget`:

<!-- ds:block id=custom-deletewidget-nq7jstpu -->
**deleteWidget** · [`examples/commands/custom/handlers.go:175-188`](../../examples/commands/custom/handlers.go#L175-L188)

```go
func deleteWidget(c *commands.Ctx, next func() (*commands.Result, error)) (*commands.Result, error) {
	if c.DryRun() {
		return next()
	}
	if _, err := fmt.Fprintf(c.Stderr, "deleting widget %s\n", c.Args[0]); err != nil {
		return nil, err
	}
	res, err := next()
	if err != nil {
		return nil, err
	}
	_, err = fmt.Fprintf(c.Stderr, "deleted widget %s\n", c.Args[0])
	return res, err
}
```
<!-- /ds:block hash=0760f9 -->

<!-- ds:block id=custom-out-delete-76mtqh52 title="output" -->
**output** · [`examples/commands/custom/tryit/delete.txt:1-4`](../../examples/commands/custom/tryit/delete.txt#L1-L4)

```text
$ widgets widget delete w3
deleting widget w3
deleted widget w3
true
```
<!-- /ds:block hash=721938 -->

A wrapper that returns a nil `*Result` and a nil error prints nothing.

## Hooks

A hook runs before each request is handed to `Send`, or after each answer, for the commands the list names. It is registered by name in Go and switched on by glob in a generator hook ([`gen/main.go`](../../examples/commands/custom/gen/main.go), `extensions`):

<!-- ds:block id=custom-extensions-ndnsgb3a lines=15-19 title="extensions (the hooks)" -->
**extensions (the hooks)** · [`examples/commands/custom/gen/main.go:160-164`](../../examples/commands/custom/gen/main.go#L160-L164)

```go
	m.Hooks.Before = []commandspec.HookRef{
		{Hook: names.HookAudit, Commands: []string{"*"}},
		{Hook: names.HookCheckKey, Commands: []string{names.CommandSetKey}},
	}
	m.Hooks.After = []commandspec.HookRef{{Hook: names.HookSpelling, Commands: []string{"widget *"}}}
```
<!-- /ds:block hash=08928c -->

`HookRef.Commands` takes globs: `["*"]` is every command, `["widget *"]` a group, `"!glob"` excludes (`["*", "!widget *"]`); only exclusions means every other command. A lookup matches `lookup` or `resolve <key>`.

### Step 6 — Look at every request before it is sent

`audit` prints each request's command and variables on stderr when `WIDGETS_AUDIT=1`. A hook sees a copy of the variables with secret ones as `[redacted]`:

<!-- ds:block id=custom-audit-592k85gm -->
**audit** · [`examples/commands/custom/hooks.go:21-33`](../../examples/commands/custom/hooks.go#L21-L33)

```go
func audit(getenv func(string) string, app *commands.App) commands.Hook {
	return func(h *commands.HookCtx) error {
		if getenv(envAudit) != "1" {
			return nil
		}
		b, err := json.Marshal(map[string]any{"command": h.Command, "variables": h.Variables})
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(app.Root().ErrOrStderr(), "audit:", string(b))
		return err
	}
}
```
<!-- /ds:block hash=16323d -->

<!-- ds:block id=custom-out-set-key-audit-uvvfuj2j title="output" -->
**output** · [`examples/commands/custom/tryit/set-key-audit.txt:1-4`](../../examples/commands/custom/tryit/set-key-audit.txt#L1-L4)

```text
$ echo the-new-key-1234567 | WIDGETS_AUDIT=1 widgets widget set-key w1 --key-stdin
audit: {"command":"lookup","variables":{}}
audit: {"command":"widget set-key","variables":{"id":"w1","key":"[redacted]","workspaceId":"ws_acme"}}
true
```
<!-- /ds:block hash=48d266 -->

The first line is the workspace fallback: hooks see lookups too.

### Step 7 — See real secrets when the hook needs them

`checkkey` refuses a signing key shorter than 16 characters, so it must see the real value: it is registered with `app.Hook(names.HookCheckKey, checkKey, commands.NeedsSecrets)`. A hook that returns an error stops the command with exit 1 (`hook_failed`), or with the exit of a `commands.Exit` error:

<!-- ds:block id=custom-checkkey-ssurm5kx -->
**checkKey** · [`examples/commands/custom/hooks.go:39-45`](../../examples/commands/custom/hooks.go#L39-L45)

```go
func checkKey(h *commands.HookCtx) error {
	key, _ := h.Variables["key"].(string)
	if len(key) < minKeyLength {
		return commands.Exit(commandspec.ExitUsage, commandspec.CodeUsage, fmt.Sprintf("the key must be at least %d characters", minKeyLength))
	}
	return nil
}
```
<!-- /ds:block hash=5467ae -->

<!-- ds:block id=custom-out-set-key-short-yep5whuz title="output" -->
**output** · [`examples/commands/custom/tryit/set-key-short.txt:1-3`](../../examples/commands/custom/tryit/set-key-short.txt#L1-L3)

```text
$ echo short | widgets widget set-key w1 --key-stdin; echo "exit $?"
{"code":"usage","message":"the key must be at least 16 characters","exit":2}
exit 2
```
<!-- /ds:block hash=70b066 -->

### Step 8 — Rewrite the answer after it arrives

An after hook gets the answer's `Data` and may replace it. `spelling` rewrites the colour `grey` to `gray` wherever it sits:

<!-- ds:block id=custom-spelling-bct2jfc5 -->
**spelling** · [`examples/commands/custom/hooks.go:50-59`](../../examples/commands/custom/hooks.go#L50-L59)

```go
func spelling(h *commands.HookCtx) error {
	var data any
	if err := json.Unmarshal(h.Data, &data); err != nil {
		return err
	}
	respell(data)
	b, err := json.Marshal(data)
	h.Data = b
	return err
}
```
<!-- /ds:block hash=c0fd8b -->

<!-- ds:block id=custom-out-list-w9dr8je4 title="output" -->
**output** · [`examples/commands/custom/tryit/list.txt:1-2`](../../examples/commands/custom/tryit/list.txt#L1-L2)

```text
$ widgets widget list
[{"color":"red","id":"w1","name":"Sprocket","paintedBy":null},{"color":"gray","id":"w2","name":"Gear","paintedBy":null}]
```
<!-- /ds:block hash=e54450 -->

Decoding into `any` and encoding again sorts the keys, as the output shows (`color` first).

What a hook sees (`*commands.HookCtx`):

| Field | Meaning |
|---|---|
| `Phase` | `commands.PhaseBefore` or `commands.PhaseAfter`. |
| `Command` | The command's name (`widget list`), or `lookup` / `resolve <key>`. |
| `Document` | The GraphQL document. |
| `Variables` | A copy with secret ones as `[redacted]` (real with `NeedsSecrets`); a before hook's changes to the others are sent. |
| `Data` | After: the answer's `data`; replace it to change what is printed. |
| `Errors` | After: the answer's GraphQL errors (`Message`, `Path`, `Extensions`). |

A hook sees no headers or token: they are the sender's. A before hook runs for every page and every lookup, and not in a dry run.

## Format: a Go renderer

A format the built-in kinds cannot express is a Go function: declared with kind `commandspec.FormatGo` in `m.Output.Formats` and registered with `app.Format(name, renderer)`, a `func(w io.Writer, data any) error`. It gets the answer after `--jq`, with real secret values. The step by step is in [Output and secrets](output.md#step-5--add-formats-every-command-can-use).

## Ctx reference

### Step 9 — Prompt, confirm and print from a handler

`widget rotate-key` reads the new key from stdin or a no-echo prompt (never from argv), asks before it changes anything, sets the key through the generated `widget set-key` with `c.Call`, and prints when and by which command:

<!-- ds:block id=custom-rotatekey-389qb98a -->
**rotateKey** · [`examples/commands/custom/handlers.go:125-146`](../../examples/commands/custom/handlers.go#L125-L146)

```go
func rotateKey(c *commands.Ctx) error {
	if len(c.Args) != 1 {
		return usage("widget rotate-key takes one widget id")
	}
	if c.IsTerminal() {
		if _, err := fmt.Fprintln(c.Stderr, "The old key stops working at once."); err != nil {
			return err
		}
	}
	key, err := c.ReadSecret("New key:", names.FlagKeyStdin)
	if err != nil {
		return err
	}
	if err := c.Confirm(fmt.Sprintf("Rotate the key of widget %s?", c.Args[0])); err != nil {
		return err
	}
	res, err := c.Call(names.CommandSetKey, map[string]any{"id": c.Args[0], "key": key})
	if err != nil || res == nil {
		return err
	}
	return c.Print(rotation{Widget: c.Args[0], RotatedAt: c.Now().UTC().Format(time.RFC3339), Command: c.Name()})
}
```
<!-- /ds:block hash=02544b -->

<!-- ds:block id=custom-out-rotate-key-fh8yfd97 title="output" -->
**output** · [`examples/commands/custom/tryit/rotate-key.txt:1-2`](../../examples/commands/custom/tryit/rotate-key.txt#L1-L2)

```text
$ echo the-new-key-1234567 | widgets widget rotate-key w1 --key-stdin --yes
{"widget":"w1","rotatedAt":"2026-01-02T03:04:05Z","command":"widget rotate-key"}
```
<!-- /ds:block hash=55a02c -->

<!-- ds:block id=custom-out-rotate-key-no-yes-qm8uzarv title="output" -->
**output** · [`examples/commands/custom/tryit/rotate-key-no-yes.txt:1-3`](../../examples/commands/custom/tryit/rotate-key-no-yes.txt#L1-L3)

```text
$ echo the-new-key-1234567 | widgets widget rotate-key w1 --key-stdin; echo "exit $?"
{"code":"confirmation_required","message":"widget rotate-key changes data; pass --yes to run it without a terminal.","exit":10}
exit 10
```
<!-- /ds:block hash=4fd4b1 -->

What a handler (`func(c *commands.Ctx) error`) gets:

| Member | Meaning |
|---|---|
| `c.Args` | Positional arguments (before `--`). |
| `c.Passthrough` | Everything after `--`, for a command declared with `Passthrough: true`. |
| `c.Flags.String(name)`, `.Bool(name)`, `.Int(name)`, `.Strings(name)`, `.Duration(name)`, `.Changed(name)` | Read the command's flags; an unknown name gives the zero value. `.Duration` reads a `duration` flag (`90m`, `7d`, `2w`). |
| `c.Stdin`, `c.Stdout`, `c.Stderr` | The app's streams. |
| `c.Context` | The run's `context.Context`; cancelled on Ctrl-C. |
| `c.Name()` | The running command's name. |
| `c.Value(name)`, `c.RequireValue(name)` | A [value](values.md#values) with its source, or the exit-2 error naming every source tried. |
| `c.Call(command, vars) (*Result, error)` | Run a generated command by name, with the same `Send`, values, lookups, hooks and error mapping. `vars` are keyed by argument name and may leave out filled arguments. No confirmation. Under `--dry-run` it prints the request and returns `nil, nil`. A query for one object that answers `null` returns the exit-5 `not_found` error, as the generated command does. Called for the command the handler replaces, `--all` and `--limit` page it as they page the generated command, and the items come back as one list. |
| `c.Query(doc, vars, &out) error` | Send any document through `Send` and the hooks; decodes `data` into `out` (when not nil). Under `--dry-run` it prints the request, sends nothing and leaves `out` untouched. |
| `c.Print(v) error` | Write `v` (a `*Result`, `json.RawMessage` or any Go value) through the selected format, with `--jq` and masking: a `*Result` at its command's secret fields, any other value by field name (every field named like a `List.Secrets` field, aliases of the `c.Query` documents followed), unless `--show-secrets` is given or the command's `Secrets` is `SecretsShow`; in mask mode always. A `*Result` of a partial answer prints its data and returns the exit-11 error. |
| `c.DryRun() bool` | Whether `--dry-run` was given. |
| `c.IsTerminal() bool` | Whether stdin is a terminal. |
| `c.ReadSecret(prompt, stdinFlag) (string, error)` | A secret from stdin when the bool flag `stdinFlag` is set, else a no-echo prompt on a terminal, else exit 2. |
| `c.Confirm(msg) error` | `[y/N]` on a terminal; `--yes` skips it; with neither, the exit-10 error, which names `--yes` as the app renamed it in `Options.Flags`. |
| `c.MaskSecrets() bool`, `c.Mask() string` | Whether the app's [mask mode](agents.md#secrets) is on, and the text a masked value prints as. |
| `c.Now()` | The app's clock (`Options.Now` in tests). |

`*commands.Result`, from `c.Call`, has `Raw` (the unwrapped answer as JSON, real values) and `Decode(&v) error`.

## Errors and exit codes from Go

| Call | Meaning |
|---|---|
| `commands.Exit(code, errCode, message)` | End with that exit code and the error line `{"code": errCode, "message": message, "exit": code}`. Use a [base code](agents.md#exit-codes) (`commandspec.ExitUsage`, `ExitNotFound`, with `commandspec.CodeUsage`, `CodeNotFound`) or an app code (64 to 113, named in `Errors.Exits`). |
| `commands.PassExit(err)` | Turn a child's `*exec.ExitError` into the same exit code, printing nothing (128+n for signal n). `nil` stays `nil`; other errors pass through. |
| `commands.SilentExit(code)` | End with `code` and print no error line. |

Any other error from a handler is exit 1 (`api_error`); a name your Go code got wrong (`c.Call` of an unknown command or argument, an unknown value) is exit 1 (`internal`). Return errors from `c.Call` and `c.Query` as they are: they keep their exit.

<!-- ds:block id=custom-out-exec-missing-9wrmqp9y title="output" -->
**output** · [`examples/commands/custom/tryit/exec-missing.txt:1-3`](../../examples/commands/custom/tryit/exec-missing.txt#L1-L3)

```text
$ widgets exec; echo "exit $?"
{"code":"usage","message":"exec needs a program after --","exit":2}
exit 2
```
<!-- /ds:block hash=bf7ab6 -->

## Mount options

`commands.Mount(root, list, commands.Options{...}) (*commands.App, error)` mounts the list under the app's root; `commands.MustMount` panics instead (the list is generated code, so a failure is a build error a test catches).

| Option | Meaning |
|---|---|
| `Send` | Required. `func(ctx context.Context, cmd *cobra.Command, req commands.Request) (*commands.Response, error)`. `cmd` is the running command (nil for a lookup made outside one). |
| `Value` | Fills a [value](values.md#values) from the app's settings or a `commands.Query` lookup. |
| `Flags` | `map[string]commands.FlagName{Name, Short, Off, Everywhere}`, keyed by the default name (`commandspec.FlagOutput`, `FlagJSON`, `FlagJQ`, `FlagSelect`, `FlagDryRun`, `FlagAll`, `FlagLimit`, `FlagYes`, `FlagShowSecrets`, `FlagNoHeaders`): rename, shorten or turn off [translation flags](generator.md#translation-flags) (a `Name` without dashes, a one-letter or one-digit `Short`, no two flags with one name or short form: `Mount` refuses anything else); `Everywhere` on `FlagYes` puts `-y, --yes` on every command, the app's own and `describe` too, a no-op where nothing asks; a command's flag of that name or short form wins. `Run` repeats it for commands added after `Mount`. `describe` names exceptions. Pass the same variable to `commandgen.Config.Flags` so the generated `llms.txt` agrees ([the pattern](generator.md#share-the-flag-settings-with-mount)). |
| `ClashPrefix` | Put before a translation flag's name on a command whose API argument takes it (default `cli-`). Lowercase letters, digits and hyphens, starting with a letter. Give `commandgen.Config.ClashPrefix` the same value. |
| `MaskSecrets` | `func() bool`: the app's [mask mode](agents.md#secrets) for this run. `describe --llms` of a run with it on says secret fields stay masked even with `--show-secrets`. |
| `Version` | Shown by `describe`. |
| `Stdin`, `Stdout`, `Stderr` | Replace the streams (tests). Default: the process's. |
| `Terminal` | `&commands.Terminal{In, Out, Err}`: which streams are terminals (tests). |
| `Now` | Replace the clock (tests). |

`app.Root()` is the root command.

### Step 10 — Rename translation flags and keep the API's names

The example adds `-n` to `--dry-run`, turns `--json` off, puts `-y, --yes` on every command so scripts can always pass it ([`Everywhere`](generator.md#translation-flags); `widget export` asks nothing, so `-y` does nothing there), and sets `ClashPrefix` to `x-` (see `newApp` above). Both settings live in [`names/names.go`](../../examples/commands/custom/names/names.go) as `names.Flags` and `names.ClashPrefix`, which `gen/main.go` passes to `commandgen.Config` too, so the published `cmdlist/llms.txt` says what `widgets describe --llms` says ([the pattern](generator.md#share-the-flag-settings-with-mount)). The API's `exportWidget(output: String!)` keeps `--output`, so the runner's output flag is `--x-output` there, with no short form:

<!-- ds:block id=custom-out-export-help-csbu7dnk title="output" -->
**output** · [`examples/commands/custom/tryit/export-help.txt:1-14`](../../examples/commands/custom/tryit/export-help.txt#L1-L14)

```text
$ widgets widget export --help
A widget's data in a file format (csv or json).

Usage:
  widgets widget export ID [flags]

Flags:
  -n, --dry-run            print the request and send nothing
  -h, --help               help for export
      --jq string          jq expression over the answer
      --output string      (required)
  -w, --workspace string   workspace id (default: the API key's workspace)
      --x-output string    output format: json, table, yaml
  -y, --yes                answer yes to confirmations
```
<!-- /ds:block hash=4d6e39 -->

<!-- ds:block id=custom-out-export-hag4uxsw title="output" -->
**output** · [`examples/commands/custom/tryit/export.txt:1-4`](../../examples/commands/custom/tryit/export.txt#L1-L4)

```text
$ widgets widget export w1 --output csv --x-output yaml
|
  id,name,color
  w1,Sprocket,red
```
<!-- /ds:block hash=75400e -->

A list flag that takes the name of one of the app's own flags fails at `Mount`, naming the command and both flags. With a persistent `--workspace` on the root:

<!-- ds:block id=custom-out-clash-value-ca7jh2vh title="output" -->
**output** · [`examples/commands/custom/tryit/clash-value.txt:1`](../../examples/commands/custom/tryit/clash-value.txt#L1-L1)

```text
gqlkit-commands: widget list: --workspace clashes with a flag of the app; rename one, the command's in a generator hook (Arg.Flag, Value.Flag or Custom.Flags)
```
<!-- /ds:block hash=3fb1b6 -->

With a persistent `--jq`:

<!-- ds:block id=custom-out-clash-translation-wzf62nee title="output" -->
**output** · [`examples/commands/custom/tryit/clash-translation.txt:1`](../../examples/commands/custom/tryit/clash-translation.txt#L1-L1)

```text
gqlkit-commands: widget list: translation flag --jq clashes with a flag of the app; rename or turn it off with Options.Flags["jq"]; api graphql: translation flag --jq clashes with a flag of the app; rename or turn it off with Options.Flags["jq"]
```
<!-- /ds:block hash=12a48b -->

## The start-up check and the freshness test

Two things can drift: the Go registrations against the list, and the committed generated code against the schema and `gen/main.go`.

`app.Run` first compares every custom command, wrapper, hook and `go` format the list declares with what Go registered, and panics when they differ. `app.Check()` returns the same comparison as an error (`declared but not registered: [add whereami]`), and also parses every jq path and template of the list; [`main_test.go`](../../examples/commands/custom/main_test.go) calls it in `TestRegistrations`.

For the generated code, [`gen/main_test.go`](../../examples/commands/custom/gen/main_test.go) runs `commandgen.Build` with the same config and options: the files must match the committed ones, and the compiled `List()` must equal the model the hooks built (`commandspec.Equal`, which compares Go functions such as a column's `Func` by identity).

### Step 11 — Test the app in-process

The tests run the app without building a binary: `Options.Stdin`, `Stdout`, `Stderr`, `Terminal` and `Now` replace the process's streams, terminal detection and clock, and `getenv` is a map:

<!-- ds:block id=custom-session-run-4s8qpt7y -->
**session.run** · [`examples/commands/custom/main_test.go:68-85`](../../examples/commands/custom/main_test.go#L68-L85)

```go
func (s *session) run(c call) result {
	var out bytes.Buffer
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
	code := app.Run(c.args)
	return result{code: code, output: out.String()}
}
```
<!-- /ds:block hash=0e580b -->

With `Terminal{In: true}` and `stdin` set to `"the-new-key-1234567\ny\n"`, `rotate-key` prompts for the key and the confirmation on stderr and reads both lines (`TestPromptsOnATerminal`); with a fixed `Now`, `rotatedAt` is the same on every run.

## Try it

```
$ cd examples/commands/custom && go test ./...
ok  	examples/commands/custom	0.468s
?   	examples/commands/custom/cmd/fakeapi	[no test files]
?   	examples/commands/custom/cmdlist	[no test files]
?   	examples/commands/custom/fakeapi	[no test files]
ok  	examples/commands/custom/gen	0.205s
?   	examples/commands/custom/names	[no test files]
```

`go test -update` rewrites the `tryit/` files after a change, and `ds refresh` copies them into these pages.

## Pitfalls

- **`c.Call` of a missing object is an error.** A query for one object that answers `null` returns the exit-5 `not_found` error (`widget show found nothing`), never a `Result` of `null`; `showWidget` turns it into its own message with `errors.As`.
- **A dry run fills nothing.** Under `--dry-run` `c.Query` prints the request and leaves `out` untouched, and `c.Call` returns a nil `Result`. Check `c.DryRun()` before reading either, as `whereami` and `widget exists` do.
- **A hook without `NeedsSecrets` sees `[redacted]`.** `checkKey` without it would measure the 10 characters of `[redacted]` and refuse every key.
- **Hooks do not run in a dry run.** A check written as a before hook does not check a `--dry-run`.
- **An after hook that decodes into a map sorts the keys.** Decode into a struct, or accept the new order.
- **The clash name has no short form.** On `widget export`, `-o` is gone too, not only `--output`.
- **An added command takes only the words its `Positional` names.** More are refused with exit 2; set `MoreArgs` for a list of words, or `Passthrough` for everything after `--`. Fewer are the handler's to check (`len(c.Args)`).
- **`*Ctx` is a `context.Context`, but its `Value(name)` resolves a list value.** Pass `c.Context` to code that reads context values.

## Related

- [Values and lookups](values.md): values, list lookups and their order.
- [Which extension point?](../choosing/commands-extension-point.md): add, replace, wrap, hook, `Value` or `Format`.
- [Generator reference](generator.md): custom commands, hooks and translation flags on the generator side.
- [Output and secrets](output.md): formats, masking and `go` renderers.
- [Agents and scripts](agents.md#exit-codes): the exit codes.

<!-- ds:def id=custom-out-exists-7jcqdnee file=examples/commands/custom/tryit/exists.txt pick=file -->
<!-- ds:def id=custom-out-exec-g3yac2cx file=examples/commands/custom/tryit/exec.txt pick=file -->
<!-- ds:def id=custom-out-exec-dry-run-6j67c57r file=examples/commands/custom/tryit/exec-dry-run.txt pick=file -->
<!-- ds:def id=custom-out-show-kr6w22xy file=examples/commands/custom/tryit/show.txt pick=file -->
<!-- ds:def id=custom-out-show-missing-n9gdqb5k file=examples/commands/custom/tryit/show-missing.txt pick=file -->
<!-- ds:def id=custom-out-delete-76mtqh52 file=examples/commands/custom/tryit/delete.txt pick=file -->
<!-- ds:def id=custom-out-set-key-audit-uvvfuj2j file=examples/commands/custom/tryit/set-key-audit.txt pick=file -->
<!-- ds:def id=custom-out-set-key-short-yep5whuz file=examples/commands/custom/tryit/set-key-short.txt pick=file -->
<!-- ds:def id=custom-out-list-w9dr8je4 file=examples/commands/custom/tryit/list.txt pick=file -->
<!-- ds:def id=custom-out-rotate-key-fh8yfd97 file=examples/commands/custom/tryit/rotate-key.txt pick=file -->
<!-- ds:def id=custom-out-rotate-key-no-yes-qm8uzarv file=examples/commands/custom/tryit/rotate-key-no-yes.txt pick=file -->
<!-- ds:def id=custom-out-exec-missing-9wrmqp9y file=examples/commands/custom/tryit/exec-missing.txt pick=file -->
<!-- ds:def id=custom-out-export-help-csbu7dnk file=examples/commands/custom/tryit/export-help.txt pick=file -->
<!-- ds:def id=custom-out-export-hag4uxsw file=examples/commands/custom/tryit/export.txt pick=file -->
<!-- ds:def id=custom-out-clash-value-ca7jh2vh file=examples/commands/custom/tryit/clash-value.txt pick=file -->
<!-- ds:def id=custom-out-clash-translation-wzf62nee file=examples/commands/custom/tryit/clash-translation.txt pick=file -->
