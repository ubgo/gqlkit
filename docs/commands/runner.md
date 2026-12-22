# The runner in Go

The generated commands cover one GraphQL operation each. When a command needs more (several calls, a file on disk, a child process, a friendlier output), write it in Go and register it on the app. It gets the same `Send`, values, hooks, error mapping, output formats and exit codes as the generated ones.

This page is the reference for the runner's Go side, the `commands` package: `Mount` and its options, `Send`, custom commands, hooks, Go formats and `Ctx`. The app's own commands (sign-in, version, anything that is not about the command list) are plain cobra commands on the app's root and need none of this.

Every piece written in Go is also declared in a generator hook (in the app's `gen/main.go`), so it is in the command list and shows up in `--help`, `describe --json` and `llms.txt`, and so the app can check at start-up that the two sides agree.

The code on this page comes from [`example-commands/main.go`](../../example-commands/main.go) where it says so; the other snippets compile against the module as shown.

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

The app builds its own root command and mounts the command list under it. This is [`example-commands/main.go`](../../example-commands/main.go):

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

`main` is `os.Exit(newApp(os.Getenv, commands.Options{}).Run(os.Args[1:]))`. `app.Run` runs the root command (the app's own commands too) and returns the exit code; every failure, the app's included, is one JSON line on stderr, and a refused command line never echoes its arguments.

The app sends every request. acme's `Send` builds on `commands.HTTPSender`, reads the app's own `--host` flag from the running command, and adds its headers:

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
| `commands.Request` | `Command` (the running command's name, `""` for a lookup outside one), `Operation` (the root field, `""` for a raw document), `Kind` (`query` or `mutation`), `Document`, `Variables` (real values, secrets included), `Sensitive` (the answer holds secrets: do not log it). |
| `commands.Response` | `Data` (raw JSON), `Errors` (`[]commands.GraphQLError`), `Extensions`, `Status` (the HTTP status when known; `List.Errors.HTTP` maps a failed status with no GraphQL error code), `RequestID` (shown in error lines). |

A GraphQL error belongs in `Response.Errors`, where the list's `Errors` mapping turns it into an exit code. An error returned from `Send` that is a `*commands.Error` keeps its exit and code (return `commands.Exit(3, "unauthenticated", "run acme login first")` when there is no token); any other error is exit 8 (`unavailable`), or 130 after Ctrl-C.

`commands.HTTPSender(url, prepare)` makes one POST of `{query, variables}` with the run's context; `prepare` adds headers to each `*http.Request` and may refuse with an error. `commands.HTTPSenderWith(client, url, prepare)` takes an `*http.Client` (a proxy, a timeout, a test transport). A non-GraphQL error body (`{"error":{"code","message"}}`, `{"error":"..."}`, `{"code","message"}`, `{"message"}`) keeps its code and message for the error mapping. Retries, timeouts, logging and other transports are the app's: write a `Sender` that does them.

## The four kinds

| Kind | Declared in a generator hook | Registered in Go | Use it for |
|---|---|---|---|
| Add | `m.Add(&commandspec.Command{Kind: KindCustom, Custom: &CustomSpec{Mode: ModeAdd}})` | `app.Handle(name, Handler)` | A new command: `todo stats`, `init`, `run -- cmd`. |
| Replace | `c.Custom = &CustomSpec{Mode: ModeReplace}` on the generated command, renamed | `app.Handle(name, Handler)` | Take over a generated command (new name, extra steps), keeping its flags and document. |
| Wrap | `c.Custom = &CustomSpec{Mode: ModeWrap}` on the generated command | `app.Wrap(command, Wrapper)` | Run code before and after a generated command, which still runs. |
| Hook | `m.Hooks.Before` / `m.Hooks.After` | `app.Hook(name, Hook)` | Look at or change every request or answer of a set of commands (variables, data). |

Plus `app.Format(name, Renderer)` for an output format written in Go.

## Add a command

The example's `todo stats` counts open and done todos. A hook in [`example-commands/gen/main.go`](../../example-commands/gen/main.go) declares it:

```go
m.Add(&commandspec.Command{
	Name: "todo stats", Kind: commandspec.KindCustom,
	Summary:  "Count open and done todos",
	Doc:      "Reads every todo (all pages) and prints how many are open and done, per user.",
	Examples: []string{"acme todo stats", "acme todo stats --by-user -o yaml"},
	Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{
		"by-user": {Type: commandspec.CustomFlagBool, Doc: "count per user"},
	}},
})
```

The runner mounts the declared flags (`Type` is `string`, `bool`, `int` or `strings`); the handler reads them with `c.Flags`. The handler pages through the generated `todo list` with `c.Call` and prints through `c.Print`, so `-o`, `--jq` and masking work as for any command:

```go
// todoStats counts open and done todos, in total or per user. It pages
// through `todo list` with the same Send, hooks and errors as the
// generated commands.
func todoStats(c *commands.Ctx) error {
	const pageSize = 50
	var all []todo
	for offset := 0; ; offset += pageSize {
		res, err := c.Call("todo list", map[string]any{"pagination": map[string]any{"limit": pageSize, "offset": offset}})
		if err != nil || res == nil { // res is nil on --dry-run
			return err
		}
		var page []todo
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

Registered in `main.go`:

```go
app.Handle("todo stats", todoStats)
```

```
$ acme todo stats
{"open":2,"done":0}
$ acme todo stats --by-user -o yaml
Alice:
  open: 1
  done: 0
Bob:
  open: 1
  done: 0
```

A table of an object whose values are objects prints one row per key, with a `KEY` column:

```
$ acme todo stats --by-user -o table
KEY    OPEN  DONE
Alice  1     0
Bob    1     0
```

Under `--dry-run`, `c.Call` prints the request it would send and returns a nil `*Result` with a nil error, which is why the loop checks `res == nil`:

```
$ acme todo stats --dry-run
{"operation":"todos","kind":"query","document":"query($filter: TodoFilter, $pagination: PaginationInput) { todos(filter: $filter, pagination: $pagination) { id text done priority tags user { id name email role } createdAt metadata } }","variables":{"pagination":{"limit":50,"offset":0}}}
```

`c.Call` does not ask for confirmation: a custom command that changes data calls `c.Confirm` itself.

A command that runs another program declares `"passthrough": true` and reads everything after `--` from `c.Passthrough`. `commands.PassExit` hands the child's exit code back unchanged (128+n when a signal n killed it):

```go
// runWithCount runs a program with the number of todos in its environment:
// acme run -- ./deploy.sh
func runWithCount(c *commands.Ctx) error {
	var data struct {
		Todos []struct{ ID string } `json:"todos"`
	}
	if err := c.Query(`query { todos { id } }`, nil, &data); err != nil {
		return err
	}
	if len(c.Passthrough) == 0 {
		return commands.Exit(2, "usage", "run needs a program after --")
	}
	cmd := exec.CommandContext(c.Context, c.Passthrough[0], c.Passthrough[1:]...)
	cmd.Env = append(os.Environ(), fmt.Sprintf("TODO_COUNT=%d", len(data.Todos)))
	cmd.Stdin, cmd.Stdout, cmd.Stderr = c.Stdin, c.Stdout, c.Stderr
	return commands.PassExit(cmd.Run())
}
```

Pass `c.Context` where a `context.Context` is needed: `*Ctx` is not one itself, because its `Value(name)` method resolves a value of the list.

## Replace a generated command

`replace` takes the place of a generated command. The custom name becomes the command's name, the generated name stops working, and the command keeps the generated flags, positional arguments and document:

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

With the `upperText` after hook from [Hooks](#hooks) switched on for `todo show`:

```
$ acme todo show 2
{"createdAt":"2025-01-16T14:00:00Z","done":true,"id":"2","metadata":null,"priority":null,"tags":["demo"],"text":"CREATE YOUR FIRST TODO","user":{"email":null,"id":"2","name":"Bob","role":"ADMIN"}}
$ acme todo get 2
{"code":"usage","message":"unknown command \"get\" for \"acme todo\"","exit":2}
```

## Wrap a generated command

`wrap` runs Go code around a generated command, which still parses its own flags and runs as before. The hook marks the command; Go registers under its name:

```go
bulk := m.Command("todo complete-all")
bulk.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
```

```go
// warnOnBulk prints a note, then runs the command. Returning an error
// stops it; the returned Result is what gets printed.
app.Wrap("todo complete-all", func(c *commands.Ctx, next func() (*commands.Result, error)) (*commands.Result, error) {
	fmt.Fprintln(c.Stderr, "marking every todo done")
	return next()
})
```

```
$ acme todo complete-all --yes
marking every todo done
1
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

```go
app.Hook("trace", trace(getenv, app))
```

```
$ echo s3cret | ACME_TRACE=1 acme echo --message-stdin
{"command":"echo","document":"query($message: String!) { echo(message: $message) }","variables":{"message":"[redacted]"}}
"s3cret"
```

The first line went to stderr, the answer to stdout. The secret variable is `[redacted]` in the hook's copy; the server got the real value.

`commands` globs: `["*"]` is every command, `["todo *"]` a group, `"!glob"` excludes (`["*", "!user *"]`); a list of only exclusions means every other command.

What a hook sees (`*commands.HookCtx`):

| Field or method | Meaning |
|---|---|
| `Phase` | `commands.PhaseBefore` or `commands.PhaseAfter`. |
| `Command` | The command's name (`todo list`). |
| `Document` | The GraphQL document. |
| `Variables` | A copy of the variables with secret ones as `[redacted]`. In a before hook, changes to non-secret variables are sent. |
| `Data` | After: the answer's `data` as JSON. Replace it to change what is printed. |
| `Errors` | After: the answer's GraphQL errors (`Message`, `Path`, `Extensions`). |

There are no headers and no token in a hook: they are the sender's. A header every request needs goes in the app's `Send` (as acme's `X-Acme-Client`). A before hook runs for every page and every lookup. A hook that returns an error stops the command with exit 1, or with the exit of a `commands.Exit` error. An after hook that rewrites the data:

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

Decoding into a `map` and encoding again sorts the keys, as the `todo show` output above shows; decode into a struct when the order matters.

A hook that must see real secret values (to sign a request, say) is registered with `app.Hook("sign", signRequest, commands.NeedsSecrets)`.

## Format: a Go renderer

A format the built-in kinds cannot express is a Go function. Declare it with kind `go` in a generator hook; the format's name is the renderer's name unless `Name` says otherwise:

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

```go
app.Format("sentence", renderStats)
```

`data` is the answer after `--jq`: a list is a `[]any`, an object keeps its field order in a runner type, so the simplest way to read it is `json.Marshal` and decode into your own struct, as above. A `go` format always gets real secret values (no masking).

## Ctx reference

What a handler (`func(c *commands.Ctx) error`) gets:

| Member | Meaning |
|---|---|
| `c.Args` | Positional arguments (before `--`). |
| `c.Passthrough` | Everything after `--`, for a command declared with `Passthrough: true`. |
| `c.Flags.String(name)`, `.Bool(name)`, `.Int(name)`, `.Strings(name)`, `.Changed(name)` | Read the command's flags; an unknown name gives the zero value. |
| `c.Stdin`, `c.Stdout`, `c.Stderr` | The app's streams. Data to `c.Stdout`, notes to `c.Stderr`. |
| `c.Context` | The run's `context.Context`; cancelled on Ctrl-C. |
| `c.Name()` | The running command's name. |
| `c.Value(name) (value, source string, err error)` | A [value](generator.md#values-and-lookups) and where it came from (`flag`, `app`, `default`, `fallback`); `"", "", nil` when unset; `err` when the app's `Value` or the lookup failed. |
| `c.RequireValue(name) (string, error)` | A value, or the exit-2 error that names every source tried. |
| `c.Call(command, vars) (*Result, error)` | Run a generated command by name, through the app's `Send`, with the same values, resolvers, hooks and error mapping. `vars` are keyed by argument name and may leave out bound and resolved arguments. No confirmation is asked. Under `--dry-run` it prints the request and returns `nil, nil`. |
| `c.Query(doc, vars, &out) error` | Send any GraphQL document through the app's `Send`, with the same hooks and errors; decodes `data` into `out` (when not nil). |
| `c.Print(v) error` | Write `v` (a `*Result`, `json.RawMessage` or any Go value) through the selected output format, with `--jq` and masking. For a `*Result` of a partial answer (data and errors) it prints the data and returns the exit-11 error, so `return c.Print(res)` exits 11 as a generated command does. |
| `c.DryRun() bool` | Whether `--dry-run` was given. |
| `c.IsTerminal() bool` | Whether stdin is a terminal. |
| `c.NoInput() bool` | Whether prompts are off (stdin is not a terminal). |
| `c.ReadSecret(prompt, stdinFlag) (string, error)` | A secret from stdin when the bool flag `stdinFlag` is set, else a no-echo prompt on a terminal, else exit 2 naming the flag. Never from argv. |
| `c.Confirm(msg) error` | `[y/N]` on a terminal; `--yes` skips it; without a terminal and `--yes`, the exit-10 error. |
| `c.Now()` | The app's clock (replaceable in tests with `Options.Now`). |

Sign-in state, profiles and tokens are not on `Ctx`: they are the app's, and a handler reads them the way the rest of the app does.

`*commands.Result`, from `c.Call`:

| Member | Meaning |
|---|---|
| `Raw` | The unwrapped answer as JSON, real values (no masking). |
| `Decode(&v) error` | Unmarshal `Raw` into `v`. |

## Errors and exit codes from Go

| Call | Meaning |
|---|---|
| `commands.Exit(code, errCode, message)` | Return from a handler or hook to end with that exit code and the error line `{"code": errCode, "message": message, "exit": code}`. Use a [base code](agents.md#exit-codes) or one of the app's codes (64 to 113, named in `Errors.Exits`). |
| `commands.PassExit(err)` | Turn a child process's `*exec.ExitError` into the same exit code, printing nothing (the child already spoke). A child killed by signal n gives 128+n, as in a shell (SIGTERM gives 143). `nil` stays `nil`; other errors pass through. |
| `commands.SilentExit(code)` | End with `code` and print no error line, for a command whose own output (or a program it ran) already explained the failure. |

Any other error from a handler ends with exit 1 and code `api_error`. A name your Go code got wrong (a command or an argument `c.Call` does not find, a value the list does not have) ends with exit 1 and code `internal`. Errors from `c.Call` and `c.Query` keep their own code and exit: return them as they are.

## Mount options

`commands.Mount(root, list, commands.Options{...}) (*commands.App, error)` mounts the list under the app's root command; `commands.MustMount` panics on an error instead (the list is generated code, so a failure is a build error a test catches). The list is `cmdlist.List()`, the function the generator writes. Mount fails, naming the clash, when a generated command or group, or one of its own flags or a translation flag, clashes with one of the app's commands or flags.

| Option | Meaning |
|---|---|
| `Send` | Required. `func(ctx context.Context, cmd *cobra.Command, req commands.Request) (*commands.Response, error)`: sends every request. `cmd` is the running command (nil for a lookup made outside one), so the sender can read the app's flags. See [Mount](#mount-the-app-and-the-runner). |
| `Value` | `func(ctx context.Context, cmd *cobra.Command, name string) (string, bool, error)`: fills a [value](generator.md#values-and-lookups) (a workspace id, a project slug, an id looked up from them) from the app's own flags and settings, or by a lookup made with `commands.Query(ctx, document, vars)`. Asked after the value's flag and before its default and fallback. A returned error stops the command (a `*commands.Error` keeps its exit); `Query`'s `commands.ErrDryRun` is returned as it is, so a dry run lists the lookup. |
| `Flags` | `map[string]commands.FlagName`: rename, shorten or turn off translation flags, keyed by their default names (`commandspec.FlagOutput`, ...). See [translation flags](generator.md#translation-flags). |
| `ClashPrefix` | Put before a translation flag's name on a command whose own flag already takes it (`cli-` by default, so the runner's `--output` there is `--cli-output`). Lowercase letters, digits and hyphens, starting with a letter. Help, `describe --json` and `describe --llms` all use it. |
| `Version` | Shown by `describe`. The app's own `version` command and `--version` are its own. |
| `Stdin`, `Stdout`, `Stderr` | Replace the streams (tests). Default: the process's. |
| `Terminal` | `&commands.Terminal{In, Out, Err}`: say which streams are terminals instead of asking the OS (tests). |
| `Now` | Replace the clock (tests). |

`app.Run(args) int` runs the root command and returns the exit code; `main` passes it to `os.Exit`. `app.Root()` is the root command, `app.List()` the parsed command list.

## The start-up check and the freshness test

Two things can drift: the Go registrations against the list, and the committed generated code against the schema and `gen/main.go`.

`app.Run` first compares every custom command, wrapper, hook and `go` format the list declares with what Go registered, both ways, and panics with both lists when they differ. `app.Check()` runs the same comparison and returns the error, so a test catches the mistake before a user does; it also parses every jq path and template of the list, since a broken one shows only when its command prints, after the request. From [`example-commands/e2e_test.go`](../../example-commands/e2e_test.go):

```go
// TestRegistrations runs the start-up check: every custom command and hook
// the generator's hooks declare is registered in Go, and nothing else is.
func TestRegistrations(t *testing.T) {
	if err := newApp(func(string) string { return "" }, commands.Options{}).Check(); err != nil {
		t.Fatal(err)
	}
}
```

The message names what is missing on each side:

```
gqlkit-commands: the command list and the Go registrations differ; declared but not registered: [add todo stats]; registered but not declared: []
```

For the generated code, a test next to `gen/main.go` runs the generator in memory with the same config and options (`commandgen.Build`) and compares: the files must match the committed ones, and the compiled `List()` must equal the model the hooks built. From [`example-commands/gen/main_test.go`](../../example-commands/gen/main_test.go):

```go
// TestGeneratedCodeIsFresh fails when cmdlist is stale (run `task
// example-commands:generate`), and checks the compiled List() is the very
// model the hooks built: the generated code loses nothing.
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
	if got := cmdlist.List(); !reflect.DeepEqual(got, res.Model.List) {
		t.Error("cmdlist.List() differs from the generated model")
	}
}
```

`commandgen` and `commandspec` are packages of the `github.com/ubgo/gqlkit/gqlkit` module; the app's binary needs only `commandspec` (the generated code builds a `commandspec.List`).
