# The runner in Go

The `commands` package: mount the generated list, then extend it. A Go command gets the generated ones' `Send`, values, hooks, errors, formats and exit codes. A generator hook declares it; start-up compares both.

Snippets: [`examples/commands/custom`](../../examples/commands/custom) (`widgets`); outputs: its test files, [`tryit/`](../../examples/commands/custom/tryit). [Which extension point?](../choosing/commands-extension-point.md) compares them.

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

- A generated list (`cmdlist.List()`): [Getting started](getting-started.md); its hooks: [generator reference](generator.md).
- To run the example: `go run ./cmd/fakeapi` in `examples/commands/custom` (an API on `127.0.0.1:8099`), then `go build -o widgets .` and `./widgets` elsewhere.
- Values (`c.Value`, `Options.Value`, `commands.Query`): [Values and lookups](values.md).

## Mount: the app and the runner

### Step 1 — Mount the list under your root command

The app keeps its cobra root, flags, sign-in and `version`, mounts the list with `commands.MustMount` and registers its Go code by the list's names:

<!-- ds:block id=custom-newapp-kjz3yan4 -->
**newApp** · [`examples/commands/custom/main.go:45-69`](../../examples/commands/custom/main.go#L45-L69)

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
	app.Hook(names.HookRefused, refused)
	return app
}
```
<!-- /ds:block hash=0251d1 -->

`main` is `commands.End(newApp(os.Getenv, commands.Options{}).Run(os.Args[1:]))`. `app.Run` returns the exit code; every failure is one JSON line on stderr. `commands.End` is `os.Exit`, but after Ctrl-C ends by the signal: bash stops a loop only then. Names are constants in [`names/names.go`](../../examples/commands/custom/names/names.go), shared with `gen/main.go`, as are the flag settings ([Step 11](#step-11--rename-translation-flags-and-keep-the-apis-names)).

`Options.Send` sends every request. `commands.HTTPSender(url, prepare)` (`HTTPSenderWith`: with a client) POSTs `{query, variables}`; `prepare` adds headers or refuses it. Redirects [stay on the host](../choosing/commands-sender.md#what-httpsender-does-for-you). A non-GraphQL error body (`{"error":{"code","message"}}`, `{"error":"..."}`, `{"code","message"}`, `{"message"}`) keeps code and message for mapping. Transport errors show the host only; none quotes credentials ([`commands.MarkSecret`](../choosing/commands-secrets.md#what-an-error-line-hides) for your own). Retries, timeouts, logs, app flags (acme's `--host`, [`main.go`](../../examples/commands/acme/main.go)) go in your `Sender`:

| Type | Fields |
|---|---|
| `commands.Request` | `Command` (the command's name; `"lookup"` for a fallback or a `Query` lookup, `"resolve <key>"` for a list lookup, `"api graphql"` for a raw document), `Operation` (the root field, `""` for a raw document), `Kind` (`mutation` or `query`, read from the document), `Document`, `Variables` (real, secrets too), `Sensitive` (its answer holds secrets: never log it). |
| `commands.Response` | `Data` (raw JSON), `Errors` (`[]commands.GraphQLError`; `Fields`: what stood beside `message`, `path`, `extensions`), `Extensions`, `Status` (HTTP, for `List.Errors.HTTP`), `RequestID` (for error lines). |

A GraphQL error belongs in `Response.Errors`, where the list's `Errors` mapping applies. An error returned from `Send` that is a `*commands.Error` keeps its exit and code (`commands.Exit(3, "unauthenticated", "run widgets login first")`); any other error is exit 8 (`unavailable`), or 130 after Ctrl-C.

## The four kinds

| Kind | Declared in a generator hook | Registered in Go | Use it for |
|---|---|---|---|
| Add | `m.Add(&commandspec.Command{Kind: KindCustom, Custom: &CustomSpec{Mode: ModeAdd}})` | `app.Handle(name, Handler)` | A new command. |
| Replace | `c.Custom = &CustomSpec{Mode: ModeReplace}` on the generated command | `app.Handle(name, Handler)` | Take over a generated command. |
| Wrap | `c.Custom = &CustomSpec{Mode: ModeWrap}` on the generated command | `app.Wrap(command, Wrapper)` | Run code around a generated command. |
| Hook | `m.Hooks.Before` / `m.Hooks.After` | `app.Hook(name, Hook)` | See or change requests and answers. |

Plus `app.Format(name, Renderer)` for an output format written in Go.

## Add a command

### Step 2 — Declare the command in a generator hook

`m.Add` puts the command in the list: its name, summary, positional arguments, flags (`CustomFlag{Type, Doc, Short, Required, Choices}`, `Type` one of `string`, `bool`, `int`, `strings`, `duration`; the runner checks `Required`, `Choices` (case as enums) and `int` or `bool` text before the handler runs), the values it reads and, with `Passthrough`, everything after `--`:

<!-- ds:block id=custom-custom-qatb5sd9 -->
**custom** · [`examples/commands/custom/gen/main.go:180-208`](../../examples/commands/custom/gen/main.go#L180-L208)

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

A handler is a `func(c *commands.Ctx) error`. `widget exists` answers with its exit code only (`widgets widget exists w1 && ...`). It sends its own document with `c.Query`; a missing widget is `commands.SilentExit`:

<!-- ds:block id=custom-widgetexists-f7n2ddwx -->
**widgetExists** · [`examples/commands/custom/handlers.go:98-115`](../../examples/commands/custom/handlers.go#L98-L115)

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

`exec` runs a program with both values in its environment and passes on its exit code with `commands.PassExit`.

<!-- ds:block id=custom-execprogram-une5amye -->
**execProgram** · [`examples/commands/custom/handlers.go:156-175`](../../examples/commands/custom/handlers.go#L156-L175)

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

`$fallback:workspaceId` stands for the value a real run finds: a dry run sends no lookup.

## Replace a generated command

### Step 4 — Take over a generated command

`replace` hands a generated command to Go, keeping its name, positional arguments, document and flags, but `--select`, so the handler gets the fields it reads (`CustomSpec.Select` keeps it); its arguments are checked and its confirmation asked first. `c.Call` of the replaced name runs the original operation with the run's arguments (`vars` win). The hook (`extensions` in [`gen/main.go`](../../examples/commands/custom/gen/main.go)) renames `widget` to `widget show` and sets `Custom: &commandspec.CustomSpec{Mode: commandspec.ModeReplace}`; the handler adds a web address:

<!-- ds:block id=custom-showwidget-wubjchvn -->
**showWidget** · [`examples/commands/custom/handlers.go:79-93`](../../examples/commands/custom/handlers.go#L79-L93)

```go
func showWidget(c *commands.Ctx) error {
	res, err := c.Call(names.CommandShow, nil)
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
<!-- /ds:block hash=7578b1 -->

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
{"code":"not_found","message":"no widget (not shown)","exit":5}
exit 5
```
<!-- /ds:block hash=8f1ba8 -->

## Wrap a generated command

### Step 5 — Run code around a generated command

`wrap` runs Go code around the generated command: its arguments are checked and its confirmation asked first; `next` sends the request. The hook sets `Custom: &commandspec.CustomSpec{Mode: commandspec.ModeWrap}` on `deleteWidget`:

<!-- ds:block id=custom-deletewidget-nq7jstpu -->
**deleteWidget** · [`examples/commands/custom/handlers.go:181-194`](../../examples/commands/custom/handlers.go#L181-L194)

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

A wrapper that returns `nil, nil` prints nothing. Set `res.Raw`, or return `&commands.Result{Raw: ...}`, to print that, masked by field name. In a pipe, paged items print one a line.

## Hooks

A hook runs before each request reaches `Send`, or after each answer, for the commands the list names. Go registers it by name, a generator hook switches it on by glob ([`gen/main.go`](../../examples/commands/custom/gen/main.go), `extensions`):

<!-- ds:block id=custom-extensions-ndnsgb3a lines=15-19 title="extensions (the hooks)" -->
**extensions (the hooks)** · [`examples/commands/custom/gen/main.go:165-169`](../../examples/commands/custom/gen/main.go#L165-L169)

```go
	// The hook refused reads userErrors, so widget rename has no --select.
	m.Field("renameWidget").NoFlags = []string{commandspec.FlagSelect}
	m.Hooks.Before = []commandspec.HookRef{
		{Hook: names.HookAudit, Commands: []string{"*"}},
		{Hook: names.HookCheckKey, Commands: []string{names.CommandSetKey}},
```
<!-- /ds:block hash=1c71b4 -->

`HookRef.Commands` takes globs: `["*"]` is every command, `["widget *"]` a group, `"!glob"` excludes; only exclusions means every other command. A glob matching no command fails generation. A lookup matches `lookup` or `resolve <key>`.

### Step 6 — Look at every request before it is sent

`audit` prints each request's command and variables on stderr when `WIDGETS_AUDIT=1`, secrets as `[redacted]`:

<!-- ds:block id=custom-audit-592k85gm -->
**audit** · [`examples/commands/custom/hooks.go:22-34`](../../examples/commands/custom/hooks.go#L22-L34)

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

`checkkey` refuses a signing key under 16 characters, so it is registered with `app.Hook(names.HookCheckKey, checkKey, commands.NeedsSecrets)`. A hook that returns an error stops the command with exit 1 (`hook_failed`), or with the exit of a `commands.Exit` error:

<!-- ds:block id=custom-checkkey-ssurm5kx -->
**checkKey** · [`examples/commands/custom/hooks.go:40-46`](../../examples/commands/custom/hooks.go#L40-L46)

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

An after hook gets the answer's `Data` and may change, add or drop fields. Register one that adds a field a format reads with `commands.AddsFields`, or the format is refused before sending. `spelling` rewrites the colour `grey` to `gray`:

<!-- ds:block id=custom-spelling-bct2jfc5 -->
**spelling** · [`examples/commands/custom/hooks.go:51-62`](../../examples/commands/custom/hooks.go#L51-L62)

```go
func spelling(h *commands.HookCtx) error {
	var data any
	dec := json.NewDecoder(bytes.NewReader(h.Data))
	dec.UseNumber() // a float64 would round an id past 2^53
	if err := dec.Decode(&data); err != nil {
		return err
	}
	respell(data)
	b, err := json.Marshal(data)
	h.Data = b
	return err
}
```
<!-- /ds:block hash=971c12 -->

<!-- ds:block id=custom-out-list-w9dr8je4 title="output" -->
**output** · [`examples/commands/custom/tryit/list.txt:1-2`](../../examples/commands/custom/tryit/list.txt#L1-L2)

```text
$ widgets widget list
[{"color":"red","id":"w1","name":"Sprocket","paintedBy":null},{"color":"gray","id":"w2","name":"Gear","paintedBy":null}]
```
<!-- /ds:block hash=e54450 -->

Into an `any`, `json.Unmarshal` rounds an id past 2^53, hence `UseNumber`; keys are sorted. A struct does neither.

A field added under a secret field's name is masked; a secret moved to another name shows. Text replacing an object with secrets is refused (`hook_failed`).

### Step 9 — Fail on a change refused inside the answer

An API may refuse a change in its answer (`userErrors`, `ok: false`, an error in a union) without a GraphQL error. The runner cannot know: that is exit 0. An after hook ends it with your exit, here for `widget rename`, without `--select` (`NoFlags`) as the hook reads `userErrors`. `commands.Exit` in one means that the change did not run (no `(the change had run)`):

<!-- ds:block id=custom-refused-4tq8vn2c -->
**refused** · [`examples/commands/custom/hooks.go:84-97`](../../examples/commands/custom/hooks.go#L84-L97)

```go
func refused(h *commands.HookCtx) error {
	var answer map[string]struct { // by the root field: renameWidget
		UserErrors []struct{ Message string }
	}
	if err := json.Unmarshal(h.Data, &answer); err != nil {
		return err
	}
	for _, payload := range answer {
		if len(payload.UserErrors) > 0 {
			return commands.Exit(commandspec.ExitConflict, commandspec.CodeConflict, "the API refused the change: "+payload.UserErrors[0].Message)
		}
	}
	return nil
}
```
<!-- /ds:block hash=5aef0d -->

<!-- ds:block id=custom-out-rename-refused-7hk2mz5d title="output" -->
**output** · [`examples/commands/custom/tryit/rename-refused.txt:1-3`](../../examples/commands/custom/tryit/rename-refused.txt#L1-L3)

```text
$ widgets widget rename w2 Cog; echo "exit $?"
{"code":"conflict","message":"the API refused the change: the name is taken","exit":6}
exit 6
```
<!-- /ds:block hash=f5cf3a -->

Its message may quote the answer; a secret, or what a person typed, shows as `(not shown)`.

A hook sees (`*commands.HookCtx`):

| Field | Meaning |
|---|---|
| `Phase` | `commands.PhaseBefore` or `commands.PhaseAfter`. |
| `Command` | `widget list`, `lookup` or `resolve <key>`. |
| `Document` | The document. |
| `Variables` | A copy, secrets as `[redacted]`, `[redacted:2]`... (real with `NeedsSecrets`). What a before hook leaves is sent, removals and a new map included, the secret wherever its mark stands; one it writes over is refused. |
| `Data` | After: the answer's `data`; replace it to change the output. A secret is a string `[redacted:1]`..., real again where the hook leaves it; a longer text with one is masked whole without `--show-secrets`. |
| `Errors` | After: a copy of the GraphQL errors, secrets `[redacted]`. A hook that fails then keeps the API's code; `commands.Exit` does not. |

Hooks see no headers or tokens (the sender's), and run for every page and lookup, not in a dry run.

## Format: a Go renderer

A `func(w io.Writer, data any) error`, kind `commandspec.FormatGo` in `m.Output.Formats`, registered with `app.Format(name, renderer)`; see [Output and secrets](output.md#step-5--add-formats-every-command-can-use).

## Ctx reference

### Step 10 — Prompt, confirm and print from a handler

`widget rotate-key` reads the new key from stdin or a no-echo prompt (never argv), asks, then sets it through the generated `widget set-key` with `c.Call`:

<!-- ds:block id=custom-rotatekey-389qb98a -->
**rotateKey** · [`examples/commands/custom/handlers.go:127-151`](../../examples/commands/custom/handlers.go#L127-L151)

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
	if err != nil || res == nil { // res is nil on --dry-run
		return err
	}
	if err := res.Partial(); err != nil { // an error beside the answer: do not say it was rotated
		return err
	}
	return c.Print(rotation{Widget: c.Args[0], RotatedAt: c.Now().UTC().Format(time.RFC3339), Command: c.Name()})
}
```
<!-- /ds:block hash=78d5dd -->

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

What a handler gets:

| Member | Meaning |
|---|---|
| `c.Args` | Positional arguments (before `--`); a replaced or wrapped command's from words or flags. |
| `c.Passthrough` | Everything after `--`, with `Passthrough: true`. |
| `c.Flags.String(name)`, `.Bool(name)`, `.Int(name)`, `.Strings(name)`, `.Duration(name)`, `.Changed(name)` | Its flags; unknown: zero value. A `duration` flag takes a Go duration (`90m`, `500ms`, `0`), `7d` or `2w`. |
| `c.Stdin`, `c.Stdout`, `c.Stderr` | The app's streams. |
| `c.Context` | The run's `context.Context`; cancelled on Ctrl-C (`c.Print` still prints). |
| `c.Name()` | Its name. |
| `c.Value(name)`, `c.RequireValue(name)` | A [value](values.md#values) with its source, or the exit-2 error naming the sources tried. |
| `c.Call(command, vars) (*Result, error)` | Run a generated command by name. `vars` by argument name, filled ones optional; no confirmation. `--dry-run`: the request, `nil, nil`. A query's `null` object is the exit-5 `not_found` error. Vars, [any Go value](input.md), are checked as flags (`"overdue"` sends `OVERDUE`); a wrong one is exit 2. Data with errors: [below](#answers-that-are-not-whole). Paged: one page. The command a handler replaces starts from the run's arguments and pages under `--all` and `--limit`. |
| `c.CallAll(command, vars) (*Result, error)` | `c.Call` following every page, as `--all` does, up to `Paging.MaxItems` (`paging_capped` when more follow); one list. `--dry-run`: the first page's request, `nil, nil`. Not paged: exit 1 (`internal`). |
| `c.Query(doc, vars, &out) error` | Send a document through `Send` and the hooks; decodes `data` into `out` (when not nil; a number in an `any` is a `json.Number`). Data with errors: an error, no `out`. `--dry-run`: prints the request (secrets `[redacted]`), sends nothing. |
| `c.Print(v) error` | Write `v` (a `*Result`, `json.RawMessage` or any Go value) through the selected format, with `--jq` and masking: a `*Result` at its command's secret fields, any other value by field name, any case (`c.Query` aliases followed), and [the secrets of its answers](../choosing/commands-secrets.md#what-a-handler-prints), unless `--show-secrets` or `SecretsShow`; in mask mode always. A partial `*Result` prints, then returns its error. A format the value cannot fill is exit 12 naming the field; an empty/nil list prints nothing (JSON: `[]`). |
| `c.DryRun() bool` | `--dry-run` was given. |
| `c.IsTerminal() bool` | Stdin is a terminal. |
| `c.ReadSecret(prompt, stdinFlag) (string, error)` | A secret from stdin when the bool flag `stdinFlag` is set, else a no-echo prompt on a terminal (nothing typed, Ctrl-D: exit 2), else exit 2. |
| `c.Confirm(msg) error` | A question beside the list's `Confirm`: `[y/N]` on a terminal; `--yes` skips it; with neither, the exit-10 error naming that flag. Known secrets show `[redacted]`. |
| `c.MaskSecrets() bool`, `c.Mask() string` | Whether [mask mode](agents.md#secrets) is on, and the text a masked value prints. |
| `c.Now()` | The app's clock (`Options.Now` in tests). |

A `Ctx` may be used from several goroutines: lookups (failed too) are shared, prints stay whole. `Send`, hooks and `Value` then run concurrently.

`*commands.Result`, from `c.Call` or `c.CallAll`, has `Raw` (the unwrapped answer as JSON, real values), `Decode(&v) error` (numbers as in `c.Query`) and `Partial() error` (an answer's exit-11 error: errors, cut pages).

### Answers that are not whole

Data with errors, or a cut list, is a `*Result` and no error. How your handler or wrapper ends decides:

| It | The run ends with |
|---|---|
| prints its own value or nothing, returns `nil` | the answer's error line, exit 11, after the output |
| returns `c.Print(res)` or `res.Partial()` | the same |
| asked either, but returns `nil` | exit 0 |
| returns another error | that |

The first answer not dealt with counts. Before saying a change is done, return `res.Partial()`, as `rotateKey` does.

## Errors and exit codes from Go

| Call | Meaning |
|---|---|
| `commands.Exit(code, errCode, message)` | End with that exit and the error line `{"code": errCode, "message": message, "exit": code}`. Use a [base code](agents.md#exit-codes) (`commandspec.ExitUsage`, `ExitNotFound`, with `commandspec.CodeUsage`, `CodeNotFound`) or an app code (64 to 113, named in `Errors.Exits`), never 0. A run's value in `message` shows as `(not shown)`. |
| `commands.PassExit(err)` | Pass a child's `*exec.ExitError` code on silently (128+n for signal n); `nil` and other errors pass through. |
| `commands.SilentExit(code)` | End silently with `code`. Codes outside 0 to 255 are exit 1, in a line. |

Any other error from a handler is exit 1 (`api_error`), a failed write to `c.Stdout` 12; a name your code got wrong (a command, argument or value) is exit 1 (`internal`), as is a panic. A nil pointer as an `error` is none. Return `c.Call` and `c.Query` errors unchanged.

<!-- ds:block id=custom-out-exec-missing-9wrmqp9y title="output" -->
**output** · [`examples/commands/custom/tryit/exec-missing.txt:1-3`](../../examples/commands/custom/tryit/exec-missing.txt#L1-L3)

```text
$ widgets exec; echo "exit $?"
{"code":"usage","message":"exec needs a program after --","exit":2}
exit 2
```
<!-- /ds:block hash=bf7ab6 -->

## Mount options

`commands.Mount(root, list, commands.Options{...}) (*commands.App, error)` mounts the list under the app's root, on its own copy (one list may be mounted many times); `commands.MustMount` panics instead. `app.Root()` is the root command.

| Option | Meaning |
|---|---|
| `Send` | Required. `func(ctx context.Context, cmd *cobra.Command, req commands.Request) (*commands.Response, error)`. `cmd` is the running command (nil for a lookup made outside one). |
| `Value` | Fills a [value](values.md#values) from the app's settings or a `commands.Query` lookup. |
| `Flags` | `map[string]commands.FlagName{Name, Short, Off, Everywhere}`, keyed by the default name (`commandspec.FlagOutput`, `FlagJSON`, `FlagJQ`, `FlagSelect`, `FlagDryRun`, `FlagAll`, `FlagLimit`, `FlagYes`, `FlagConfirm`, `FlagShowSecrets`, `FlagNoHeaders`): rename, shorten or turn off [translation flags](flags.md), where `Everywhere` and what `Mount` refuses are. Pass the same variable to `commandgen.Config.Flags` ([the pattern](flags.md#share-the-flag-settings-with-mount)). |
| `ClashPrefix` | Put before a translation flag's name on a command whose API argument takes it (default `cli-`). Lowercase letters, digits and hyphens, starting with a letter. Set `commandgen.Config.ClashPrefix` too. |
| `MaskSecrets` | `func() bool`: the app's [mask mode](agents.md#secrets) for this run. With it on, `describe --llms` says secret fields stay masked even with `--show-secrets`. |
| `Version` | Shown by `describe`. |
| `Stdin`, `Stdout`, `Stderr` | Replace the streams (tests). Default: the process's. |
| `Terminal` | `&commands.Terminal{In, Out, Err}`: which are terminals (tests). |
| `Now` | The clock (tests). |

### Step 11 — Rename translation flags and keep the API's names

The example adds `-n` to `--dry-run`, turns `--json` off, puts `-y, --yes` on every command ([`Everywhere`](flags.md#rename-shorten-or-turn-them-off)) and sets `ClashPrefix` to `x-`. `names.Flags` and `names.ClashPrefix` go to `commandgen.Config` too, so `cmdlist/llms.txt` says what `widgets describe --llms` says ([the pattern](flags.md#share-the-flag-settings-with-mount)). The API's `exportWidget(output: String!)` keeps `--output`, so the runner's is `--x-output` there and keeps `-o`:

<!-- ds:block id=custom-out-export-help-csbu7dnk title="output" -->
**output** · [`examples/commands/custom/tryit/export-help.txt:1-15`](../../examples/commands/custom/tryit/export-help.txt#L1-L15)

```text
$ widgets widget export --help
A widget's data in a file format (csv or json).

Usage:
  widgets widget export ID [flags]

Flags:
  -n, --dry-run            print the request and send nothing
  -h, --help               help for export
      --id string          (required: the word ID or this flag)
      --jq string          jq expression over the answer
      --output string      (required)
  -w, --workspace string   workspace id (default: the API key's workspace) (looked up when left out)
  -o, --x-output string    output format: json, table, yaml
  -y, --yes                answer yes to confirmations
```
<!-- /ds:block hash=136aee -->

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

A persistent `--jq`:

<!-- ds:block id=custom-out-clash-translation-wzf62nee title="output" -->
**output** · [`examples/commands/custom/tryit/clash-translation.txt:1`](../../examples/commands/custom/tryit/clash-translation.txt#L1-L1)

```text
gqlkit-commands: widget list: translation flag --jq clashes with a flag of the app; rename or turn it off with Options.Flags["jq"]; api graphql: translation flag --jq clashes with a flag of the app; rename or turn it off with Options.Flags["jq"]
```
<!-- /ds:block hash=12a48b -->

## The start-up check and the freshness test

`app.Run` first compares the custom commands, wrappers, hooks and `go` formats declared with those registered; a difference, or a nil function, ends every run with exit 1 (`internal`). `app.Check()` returns the same comparison as an error (`declared but not registered: [add whereami]`), and runs the generator's list checks (jq paths, templates, globs); [`main_test.go`](../../examples/commands/custom/main_test.go) calls it in `TestRegistrations`.

[`gen/main_test.go`](../../examples/commands/custom/gen/main_test.go) runs `commandgen.Build` with the same settings: the files must match the committed ones, and the compiled `List()` the model the hooks built (`commandspec.Equal` compares Go functions (a column's `Func`) by identity).

### Step 11 — Test the app in-process

No binary is built: `Options` replaces the streams, terminal detection and clock, `getenv` is a map:

<!-- ds:block id=custom-session-run-4s8qpt7y -->
**session.run** · [`examples/commands/custom/main_test.go:69-86`](../../examples/commands/custom/main_test.go#L69-L86)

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

With every stream a terminal, `rotate-key` prompts for both on stderr (`TestPromptsOnATerminal`).

## Try it

<!-- tryit: unchecked: timings differ per run -->

```console
$ cd examples/commands/custom && go test . ./gen
ok  	examples/commands/custom	0.468s
ok  	examples/commands/custom/gen	0.205s
```

`go test -update` rewrites `tryit/`; `ds refresh` copies it here.

## Pitfalls

- **`c.Call` of a missing object is an error** (`widget show found nothing`), never `null`.
- **A dry run fills nothing** (`c.Query`, `c.Call`, `c.CallAll`): check `c.DryRun()` first, as `whereami` does.
- **An answer's unselected field is dropped**: a fake `Send` may answer whole rows and keep its `Response`.
- **An added command takes the words its `Positional` names** ([`CustomSpec`](generator.md#custom-commands)); the handler checks for fewer (`len(c.Args)`).
- **`*Ctx` is not a `context.Context`**: pass `c.Context`.

## Related

- [Values and lookups](values.md)
- [Generator reference](generator.md)
- [Output and secrets](output.md)
- [Exit codes](agents.md#exit-codes)

<!-- ds:def id=custom-out-exists-7jcqdnee file=examples/commands/custom/tryit/exists.txt pick=file -->
<!-- ds:def id=custom-out-exec-g3yac2cx file=examples/commands/custom/tryit/exec.txt pick=file -->
<!-- ds:def id=custom-out-exec-dry-run-6j67c57r file=examples/commands/custom/tryit/exec-dry-run.txt pick=file -->
<!-- ds:def id=custom-out-show-kr6w22xy file=examples/commands/custom/tryit/show.txt pick=file -->
<!-- ds:def id=custom-out-show-missing-n9gdqb5k file=examples/commands/custom/tryit/show-missing.txt pick=file -->
<!-- ds:def id=custom-out-rename-refused-7hk2mz5d file=examples/commands/custom/tryit/rename-refused.txt pick=file -->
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
