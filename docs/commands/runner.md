# The runner in Go

The runner's Go side, the `commands` package. A command written in Go gets the same `Send`, values, hooks, error mapping, output formats and exit codes as the generated ones. It is also declared in a generator hook, so it shows in `--help`, `describe` and `llms.txt`, and the app checks at start-up that both sides agree.

## Contents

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

## Mount: the app and the runner

The app builds its own root command and mounts the list under it, from [`example-commands/main.go`](../../example-commands/main.go):

```go
// newApp builds the app. getenv and opts are for tests (streams, terminal).
func newApp(getenv func(string) string, opts commands.Options) *commands.App {
	root := &cobra.Command{Use: "acme", Short: "Todos and users of the mock API", Version: version}
	root.PersistentFlags().String("host", "", "server URL (also ACME_HOST; default "+defaultHost+")")
	root.AddCommand(&cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), "acme", version)
			return err
		},
	})
	opts.Send = sender(getenv)
	opts.Version = version
	app := commands.MustMount(root, cmdlist.List(), opts)
	app.Handle("todo stats", todoStats)
	app.Hook("trace", trace(getenv, app))
	return app
}
```

`main` is `os.Exit(newApp(os.Getenv, commands.Options{}).Run(os.Args[1:]))`. `app.Run` runs the root command and returns the exit code; every failure, the app's own included, is one JSON line on stderr.

acme's `Send` builds on `commands.HTTPSender`, reads the app's `--host` flag from the running command, and adds its headers:

```go
// sender is acme's Send: a POST to <host>/query with the token from
// ACME_TOKEN and a client header. The host comes from --host, ACME_HOST or
// the default; the token is never a flag, so it never shows in argv.
func sender(getenv func(string) string) commands.Sender {
	return func(ctx context.Context, cmd *cobra.Command, req commands.Request) (*commands.Response, error) {
		host := getenv("ACME_HOST")
		if cmd != nil {
			if h, _ := cmd.Flags().GetString("host"); h != "" {
				host = h
			}
		}
		if host == "" {
			host = defaultHost
		}
		send := commands.HTTPSender(strings.TrimRight(host, "/")+"/query", func(r *http.Request) error {
			r.Header.Set("X-Acme-Client", "acme-cli/"+version)
			if tok := getenv("ACME_TOKEN"); tok != "" {
				r.Header.Set("Authorization", "Bearer "+tok)
			}
			return nil
		})
		return send(ctx, cmd, req)
	}
}
```

What a sender gets and returns:

| Type | Fields |
|---|---|
| `commands.Request` | `Command` (the running command's name; `"lookup"` for a value's fallback or a `Query` lookup, `"resolve <key>"` for a list lookup, `"api graphql"` for a raw document), `Operation` (the root field, `""` for a raw document), `Kind` (`query` or `mutation`), `Document`, `Variables` (real values, secrets included), `Sensitive` (the answer holds secrets: do not log it). |
| `commands.Response` | `Data` (raw JSON), `Errors` (`[]commands.GraphQLError`), `Extensions`, `Status` (the HTTP status when known, for `List.Errors.HTTP`), `RequestID` (shown in error lines). |

A GraphQL error belongs in `Response.Errors`, where the list's `Errors` mapping applies. An error returned from `Send` that is a `*commands.Error` keeps its exit and code (`commands.Exit(3, "unauthenticated", "run acme login first")`); any other error is exit 8 (`unavailable`), or 130 after Ctrl-C.

`commands.HTTPSender(url, prepare)` makes one POST of `{query, variables}` with the run's context; `prepare` adds headers to each `*http.Request` and may refuse it: a `*commands.Error` keeps its exit code (exit 3 for a missing token), any other error is exit 8. `commands.HTTPSenderWith(client, url, prepare)` takes an `*http.Client`. A non-GraphQL error body (`{"error":{"code","message"}}`, `{"error":"..."}`, `{"code","message"}`, `{"message"}`) keeps its code and message for the error mapping. Retries, timeouts and logging are a `Sender` of your own.

## The four kinds

| Kind | Declared in a generator hook | Registered in Go | Use it for |
|---|---|---|---|
| Add | `m.Add(&commandspec.Command{Kind: KindCustom, Custom: &CustomSpec{Mode: ModeAdd}})` | `app.Handle(name, Handler)` | A new command. |
| Replace | `c.Custom = &CustomSpec{Mode: ModeReplace}` on the generated command, renamed | `app.Handle(name, Handler)` | Take over a generated command, keeping its flags and document. |
| Wrap | `c.Custom = &CustomSpec{Mode: ModeWrap}` on the generated command | `app.Wrap(command, Wrapper)` | Run code before and after a generated command, which still runs. |
| Hook | `m.Hooks.Before` / `m.Hooks.After` | `app.Hook(name, Hook)` | Look at or change every request or answer of a set of commands. |

Plus `app.Format(name, Renderer)` for an output format written in Go.

## Add a command

The example's `todo stats` is declared in [`gen/main.go`](../../example-commands/gen/main.go) with `m.Add` (shown in the [generator reference](generator.md#custom-commands)); the runner mounts its declared flags. The handler pages through the generated `todo list` with `c.Call` and prints through `c.Print`, so `-o`, `--jq` and masking work as for any command. From [`main.go`](../../example-commands/main.go), where `item` and `counts` are small structs:

```go
func todoStats(c *commands.Ctx) error {
	// Ctx.Call sends one request, as `todo list` without --all, so a handler
	// that needs every row asks page by page. 50 is only the size of a
	// request; a page shorter than that is the last one.
	const pageSize = 50
	var all []item
	for offset := 0; ; offset += pageSize {
		res, err := c.Call("todo list", map[string]any{"pagination": map[string]any{"limit": pageSize, "offset": offset}})
		if err != nil || res == nil { // res is nil on --dry-run
			return err
		}
		var page []item
		if err := res.Decode(&page); err != nil {
			return err
		}
		all = append(all, page...)
		if len(page) < pageSize {
			break
		}
	}
	if !c.Flags.Bool("by-user") {
		var total counts
		for _, t := range all {
			total.add(t.Done)
		}
		return c.Print(total)
	}
	per := map[string]*counts{}
	for _, t := range all {
		if per[t.User.Name] == nil {
			per[t.User.Name] = &counts{}
		}
		per[t.User.Name].add(t.Done)
	}
	return c.Print(per)
}
```

It is registered with `app.Handle("todo stats", todoStats)`; its output is in the [walkthrough](example-walkthrough.md#the-custom-command). Under `--dry-run`, `c.Call` prints the request and returns a nil `*Result` with a nil error, hence the `res == nil` check. `c.Call` does not ask for confirmation: a custom command that changes data calls `c.Confirm` itself.

A command that runs another program declares `Passthrough: true` and reads everything after `--` from `c.Passthrough`; `commands.PassExit` hands the child's exit code back:

```go
func run(c *commands.Ctx) error {
	if len(c.Passthrough) == 0 {
		return commands.Exit(2, "usage", "run needs a program after --")
	}
	cmd := exec.CommandContext(c.Context, c.Passthrough[0], c.Passthrough[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = c.Stdin, c.Stdout, c.Stderr
	return commands.PassExit(cmd.Run())
}
```

Pass `c.Context` where a `context.Context` is needed: `*Ctx` is not one, because its `Value(name)` resolves a list value.

## Replace a generated command

`replace` takes over a generated command under the new name, keeping its flags, positional arguments and document:

```go
show := m.Field("todo")
show.Name, show.Summary = "todo show", "Show a todo, with its user's name in upper case"
show.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeReplace}
```

```go
app.Handle("todo show", func(c *commands.Ctx) error {
	// Calling the replaced name runs the original operation.
	res, err := c.Call("todo show", map[string]any{"id": c.Args[0]})
	if err != nil || res == nil {
		return err
	}
	return c.Print(res)
})
```

`acme todo get 2` is then an unknown command (exit 2).

## Wrap a generated command

`wrap` runs Go code around a generated command, which still parses its flags and runs:

```go
bulk := m.Command("todo complete-all")
bulk.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
```

```go
app.Wrap("todo complete-all", func(c *commands.Ctx, next func() (*commands.Result, error)) (*commands.Result, error) {
	fmt.Fprintln(c.Stderr, "marking every todo done")
	return next()
})
```

## Hooks

A hook runs before each request is handed to the app's `Send`, or after each answer, for the commands the list names. It is registered by name in Go and switched on by glob in a generator hook. The example's `trace` hook prints each request on stderr when `ACME_TRACE=1` is set:

```go
m.Hooks.Before = []commandspec.HookRef{{Hook: "trace", Commands: []string{"*"}}}
```

```go
// trace is a before hook: with ACME_TRACE=1 it prints each request's
// command and document on stderr (variables are a redacted copy, so a
// secret never shows).
func trace(getenv func(string) string, app *commands.App) commands.Hook {
	return func(h *commands.HookCtx) error {
		if getenv("ACME_TRACE") != "1" {
			return nil
		}
		b, err := json.Marshal(map[string]any{"command": h.Command, "document": h.Document, "variables": h.Variables})
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(app.Root().ErrOrStderr(), string(b))
		return err
	}
}
```

It is registered with `app.Hook("trace", trace(getenv, app))`; its output is in the [walkthrough](example-walkthrough.md#the-hook-and-the-token).

`HookRef.Commands` takes globs: `["*"]` is every command, `["todo *"]` a group, `"!glob"` excludes (`["*", "!user *"]`); only exclusions means every other command. A lookup matches `lookup` or `resolve <key>`.

What a hook sees (`*commands.HookCtx`):

| Field or method | Meaning |
|---|---|
| `Phase` | `commands.PhaseBefore` or `commands.PhaseAfter`. |
| `Command` | The command's name (`todo list`). |
| `Document` | The GraphQL document. |
| `Variables` | A copy with secret ones as `[redacted]`; a before hook's changes to the others are sent. |
| `Data` | After: the answer's `data`; replace it to change what is printed. |
| `Errors` | After: the answer's GraphQL errors (`Message`, `Path`, `Extensions`). |

A hook sees no headers or token: they are the sender's. A before hook runs for every page and every lookup, and not in a dry run. A hook that returns an error stops the command with exit 1 (code `hook_failed`), or with the exit of a `commands.Exit` error. An after hook that rewrites the data:

```go
func upperText(h *commands.HookCtx) error {
	var m map[string]any
	if err := json.Unmarshal(h.Data, &m); err != nil {
		return err
	}
	if t, ok := m["todo"].(map[string]any); ok {
		t["text"] = strings.ToUpper(fmt.Sprint(t["text"]))
	}
	b, err := json.Marshal(m)
	h.Data = b
	return err
}
```

Decoding into a `map` and encoding again sorts the keys. A hook that must see real secret values (to sign a request, say) is registered with `app.Hook("sign", signRequest, commands.NeedsSecrets)`.

## Format: a Go renderer

A format the built-in kinds cannot express is a Go function, declared with kind `go` in a generator hook (the renderer's name is the format's unless `Name` says otherwise):

```go
m.Output.Formats = map[string]*commandspec.Format{"sentence": {Kind: commandspec.FormatGo}}
```

```go
// renderStats prints {"open":2,"done":0} as one sentence.
func renderStats(w io.Writer, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	var s struct{ Open, Done int }
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "%d open, %d done\n", s.Open, s.Done)
	return err
}
```

It is registered with `app.Format("sentence", renderStats)`. `data` is the answer after `--jq`; an object is a runner type that keeps field order, so `json.Marshal` it and decode into your own struct, as above. A `go` format gets real secret values.

## Ctx reference

What a handler (`func(c *commands.Ctx) error`) gets:

| Member | Meaning |
|---|---|
| `c.Args` | Positional arguments (before `--`). |
| `c.Passthrough` | Everything after `--`, for a command declared with `Passthrough: true`. |
| `c.Flags.String(name)`, `.Bool(name)`, `.Int(name)`, `.Strings(name)`, `.Changed(name)` | Read the command's flags; an unknown name gives the zero value. |
| `c.Stdin`, `c.Stdout`, `c.Stderr` | The app's streams. |
| `c.Context` | The run's `context.Context`; cancelled on Ctrl-C. |
| `c.Name()` | The running command's name. |
| `c.Value(name) (value, source string, err error)` | A [value](generator.md#values-and-lookups) and where it came from (`commands.ValueFromFlag`, `ValueFromApp`, `ValueFromDefault`, `ValueFromFallback`); `"", "", nil` when unset. `err` only for a real failure: the app's `Value` or the lookup failed, or the list has no such value. |
| `c.RequireValue(name) (string, error)` | A value, or the exit-2 error that names every source tried. |
| `c.Call(command, vars) (*Result, error)` | Run a generated command by name, with the same `Send`, values, lookups, hooks and error mapping. `vars` are keyed by argument name and may leave out filled arguments. No confirmation. Under `--dry-run` it prints the request and returns `nil, nil`. |
| `c.Query(doc, vars, &out) error` | Send any document the same way; decodes `data` into `out` (when not nil). |
| `c.Print(v) error` | Write `v` (a `*Result`, `json.RawMessage` or any Go value) through the selected format, with `--jq` and masking. A `*Result` of a partial answer prints its data and returns the exit-11 error. |
| `c.DryRun() bool` | Whether `--dry-run` was given. |
| `c.IsTerminal() bool` | Whether stdin is a terminal. |
| `c.ReadSecret(prompt, stdinFlag) (string, error)` | A secret from stdin when the bool flag `stdinFlag` is set, else a no-echo prompt on a terminal, else exit 2. |
| `c.Confirm(msg) error` | `[y/N]` on a terminal; `--yes` skips it; with neither, the exit-10 error. |
| `c.MaskSecrets() bool`, `c.Mask() string` | Whether the app's [mask mode](agents.md#secrets) is on, and the text a masked value prints as. |
| `c.Now()` | The app's clock (`Options.Now` in tests). |

`*commands.Result`, from `c.Call`:

| Member | Meaning |
|---|---|
| `Raw` | The unwrapped answer as JSON, real values (no masking). |
| `Decode(&v) error` | Unmarshal `Raw` into `v`. |

## Errors and exit codes from Go

| Call | Meaning |
|---|---|
| `commands.Exit(code, errCode, message)` | End with that exit code and the error line `{"code": errCode, "message": message, "exit": code}`. Use a [base code](agents.md#exit-codes) or an app code (64 to 113, named in `Errors.Exits`). |
| `commands.PassExit(err)` | Turn a child's `*exec.ExitError` into the same exit code, printing nothing (128+n for signal n). `nil` stays `nil`; other errors pass through. |
| `commands.SilentExit(code)` | End with `code` and print no error line. |

Any other error from a handler is exit 1 (`api_error`); a name your Go code got wrong (`c.Call` of an unknown command or argument, an unknown value) is exit 1 (`internal`). Return errors from `c.Call` and `c.Query` as they are: they keep their exit.

## Mount options

`commands.Mount(root, list, commands.Options{...}) (*commands.App, error)` mounts the list under the app's root; `commands.MustMount` panics instead (the list is generated code, so a failure is a build error a test catches). It fails, naming the clash, when a generated command, group or flag clashes with one of the app's.

| Option | Meaning |
|---|---|
| `Send` | Required. `func(ctx context.Context, cmd *cobra.Command, req commands.Request) (*commands.Response, error)`. `cmd` is the running command (nil for a lookup made outside one). |
| `Value` | `func(ctx context.Context, cmd *cobra.Command, name string) (string, bool, error)`: fills a [value](generator.md#values-and-lookups) from the app's settings or a `commands.Query` lookup. |
| `Flags` | `map[string]commands.FlagName`: rename, shorten or turn off [translation flags](generator.md#translation-flags). |
| `ClashPrefix` | Put before a translation flag's name on a command whose API argument takes it (default `cli-`: `--cli-output`). Lowercase letters, digits and hyphens, starting with a letter. |
| `MaskSecrets` | `func() bool`: the app's [mask mode](agents.md#secrets) for this run. |
| `Version` | Shown by `describe`. |
| `Stdin`, `Stdout`, `Stderr` | Replace the streams (tests). Default: the process's. |
| `Terminal` | `&commands.Terminal{In, Out, Err}`: which streams are terminals (tests). |
| `Now` | Replace the clock (tests). |

`app.Root()` is the root command.

## The start-up check and the freshness test

Two things can drift: the Go registrations against the list, and the committed generated code against the schema and `gen/main.go`.

`app.Run` first compares every custom command, wrapper, hook and `go` format the list declares with what Go registered, and panics when they differ. `app.Check()` returns the same comparison as an error, and also parses every jq path and template of the list. From [`example-commands/e2e_test.go`](../../example-commands/e2e_test.go):

```go
func TestRegistrations(t *testing.T) {
	if err := newApp(func(string) string { return "" }, commands.Options{}).Check(); err != nil {
		t.Fatal(err)
	}
}
```

The error names what is missing on each side (`declared but not registered: [add todo stats]`).

For the generated code, a test next to `gen/main.go` runs `commandgen.Build` with the same config and options: the files must match the committed ones, and the compiled `List()` must equal the model the hooks built. `commandspec.Equal` is `reflect.DeepEqual` except that two Go functions (a column's `Func`, a confirm's `If`) are equal when they are the same function. From [`example-commands/gen/main_test.go`](../../example-commands/gen/main_test.go):

```go
func TestGeneratedCodeIsFresh(t *testing.T) {
	res, err := commandgen.Build(config(".."), options()...)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range res.Files {
		have, err := os.ReadFile(filepath.Join("..", "cmdlist", name))
		if err != nil || !bytes.Equal(have, want) {
			t.Errorf("cmdlist/%s is stale: run `task example-commands:generate`", name)
		}
	}
	if got := cmdlist.List(); !commandspec.Equal(got, res.Model.List) {
		t.Error("cmdlist.List() differs from the generated model")
	}
}
```

