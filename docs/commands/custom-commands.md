# Custom commands, hooks and formats

The generated commands cover one GraphQL operation each. When a command needs more (several calls, a file on disk, a child process, a friendlier output), write it in Go and register it on the app. It gets the same login, values, retries, hooks, error mapping, output formats and exit codes as the generated ones.

Every piece written in Go is also declared in the config, so it shows up in `--help`, `describe --json` and `llms.txt`, and so the app can check at start-up that the two sides agree.

The code on this page comes from [`example-commands/main.go`](../../example-commands/main.go) where it says so; the other snippets compile against the module as shown.

## Contents

- [The four kinds](#the-four-kinds)
- [Add a command](#add-a-command)
- [Replace a generated command](#replace-a-generated-command)
- [Wrap a generated command](#wrap-a-generated-command)
- [Hooks](#hooks)
- [Format: a Go renderer](#format-a-go-renderer)
- [Ctx reference](#ctx-reference)
- [Errors and exit codes from Go](#errors-and-exit-codes-from-go)
- [App options](#app-options)
- [The start-up check and the staleness test](#the-start-up-check-and-the-staleness-test)

## The four kinds

| Kind | Config | Go | Use it for |
|---|---|---|---|
| Add | `custom.<name>` with `"mode": "add"` | `app.Add(name, Handler)` | A new command: `todo stats`, `init`, `run -- cmd`. |
| Replace | `custom.<name>` with `"mode": "replace", "replaces": "<field>"` | `app.Replace(name, Handler)` | Take over a generated command (new name, extra steps), keeping its flags and document. |
| Wrap | `custom.<label>` with `"mode": "wrap", "wraps": "<command>"` | `app.Wrap(command, Wrapper)` | Run code before and after a generated command, which still runs. |
| Hook | `hooks.before` / `hooks.after` | `app.Hook(name, Hook)` | Change every request or answer of a set of commands (headers, variables, data). |

Plus `app.Format(name, Renderer)` for an output format written in Go.

## Add a command

The example's `todo stats` counts open and done todos. The config declares it:

```jsonc
"custom": {
  "todo stats": {
    "mode": "add",
    "summary": "Count open and done todos",
    "doc": "Reads every todo (all pages) and prints how many are open and done, per user.",
    "examples": ["acme todo stats", "acme todo stats --by-user -o yaml"],
    "args": { "flags": { "by-user": { "type": "bool", "doc": "count per user" } } }
  }
}
```

The runner mounts the declared flags (`type` is `string`, `bool`, `int` or `strings`); the handler reads them with `c.Flags`. The handler pages through the generated `todo list` with `c.Call` and prints through `c.Print`, so `-o`, `--jq` and masking work as for any command:

```go
// todoStats counts open and done todos, in total or per user. It pages
// through `todo list` with the same auth, retries and hooks as the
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
app.Add("todo stats", todoStats)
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
{"url":"http://localhost:8081/query","operation":"todos","document":"query($filter: TodoFilter, $pagination: PaginationInput) { todos(filter: $filter, pagination: $pagination) { id text done priority tags user { id name email role } createdAt metadata } }","variables":{"pagination":{"limit":50,"offset":0}},"headers":{"Authorization":"[redacted]"}}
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

Pass `c.Context` where a `context.Context` is needed: `*Ctx` is not one itself, because its `Value(name)` method resolves a configured value.

## Replace a generated command

`replace` takes the place of a generated command. The custom name becomes the command's name, the generated name stops working, and the command keeps the generated flags, positional arguments and document:

```jsonc
"custom": {
  "todo show": { "mode": "replace", "replaces": "todo", "summary": "Show a todo, with its user's name in upper case" }
}
```

```go
app.Replace("todo show", func(c *commands.Ctx) error {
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

`wrap` runs Go code around a generated command, which still parses its own flags and runs as before. The config key is only a label; `wraps` names the command, and Go registers under that command's name:

```jsonc
"custom": {
  "bulk warning": { "mode": "wrap", "wraps": "todo complete-all" }
}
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

A hook runs before each request or after each answer of the commands the config names. It is registered by name in Go and switched on by glob in the config. The example tags every request with a header:

```jsonc
"hooks": {
  "before": [{ "hook": "client-tag", "commands": ["*"] }]
}
```

```go
// clientTag tags every request with the client name and version, so the
// server can tell CLI traffic apart.
func clientTag(h *commands.HookCtx) error {
	h.Headers.Set("X-Acme-Client", "acme-cli/"+version)
	return nil
}
```

```go
app.Hook("client-tag", clientTag)
```

mockapi's `requestHeader` field shows what arrived:

```
$ acme request-header X-Acme-Client
"acme-cli/dev"
```

`commands` globs: `["*"]` is every command, `["todo *"]` a group, `"!glob"` excludes (`["*", "!user *"]`); a list of only exclusions means every other command.

What a hook sees (`*commands.HookCtx`):

| Field or method | Meaning |
|---|---|
| `Phase` | `commands.Before` or `commands.After`. |
| `Command` | The command's name (`todo list`). |
| `Document` | The GraphQL document. |
| `Variables` | A copy of the variables with secret ones as `[redacted]`. Changes to non-secret variables are sent. |
| `Headers` | The request headers without the auth header. Changes are sent. |
| `Data` | After: the answer's `data` as JSON. Replace it to change what is printed. |
| `Errors` | After: the answer's GraphQL errors (`Message`, `Path`, `Extensions`). |
| `Profile()` | The current profile's name, `Host()` and `Field(name)`; never the token. |

A before hook runs for every page and every retry. A hook that returns an error stops the command with exit 1, or with the exit of a `commands.Exit` error. An after hook that rewrites the data:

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

A format the config kinds cannot express is a Go function. Declare it with kind `go`; the format's name is the renderer's name unless `name` says otherwise:

```jsonc
"output": { "formats": { "sentence": { "kind": "go" } } }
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
| `c.Passthrough` | Everything after `--`, for a command declared with `"passthrough": true`. |
| `c.Flags.String(name)`, `.Bool(name)`, `.Int(name)`, `.Strings(name)`, `.Changed(name)` | Read the command's flags; an unknown name gives the zero value. |
| `c.Stdin`, `c.Stdout`, `c.Stderr` | The app's streams. Data to `c.Stdout`, notes to `c.Stderr`. |
| `c.Context` | The run's `context.Context`; cancelled on Ctrl-C. |
| `c.Name()` | The running command's name. |
| `c.Value(name) (value, source string)` | A [value](config-reference.md#projectfile-values-arguments) and where it came from (`flag`, `env`, `projectFile`, `profile`, `default`, `fallback`); `"", ""` when unset. |
| `c.RequireValue(name) (string, error)` | A value, or the exit-2 error that names every source tried. |
| `c.Call(command, vars) (*Result, error)` | Run a generated command by name, with the same auth, values, resolvers, retries, hooks and error mapping. `vars` are keyed by argument name and may leave out bound and resolved arguments. No confirmation is asked. Under `--dry-run` it prints the request and returns `nil, nil`. |
| `c.Query(doc, vars, &out) error` | Send any GraphQL document with the app's auth and errors; decodes `data` into `out` (when not nil). |
| `c.Print(v) error` | Write `v` (a `*Result`, `json.RawMessage` or any Go value) through the selected output format, with `--jq` and masking. |
| `c.DryRun() bool` | Whether `--dry-run` was given. |
| `c.IsTerminal() bool` | Whether stdin is a terminal. |
| `c.NoInput() bool` | Whether prompts are off (`--no-input`, `<PREFIX>_NO_INPUT=1`, or no terminal). |
| `c.ReadSecret(prompt, stdinFlag) (string, error)` | A secret from stdin when the bool flag `stdinFlag` is set, else a no-echo prompt on a terminal, else exit 2 naming the flag. Never from argv. |
| `c.Confirm(msg) error` | `[y/N]` on a terminal; `--yes` skips it; without a terminal and `--yes`, the exit-10 error. |
| `c.SignedIn() bool` | Whether a token is available from any source. |
| `c.Profile()` | The current profile: `Name`, `Host()`, `Field(name)`. Never the token. |
| `c.SaveProfileField(k, v) error` | Write one field of the current profile. |
| `c.Now()` | The app's clock (replaceable in tests with `commands.WithClock`). |

`*commands.Result`, from `c.Call`:

| Member | Meaning |
|---|---|
| `Raw` | The unwrapped answer as JSON, real values (no masking). |
| `Decode(&v) error` | Unmarshal `Raw` into `v`. |

## Errors and exit codes from Go

| Call | Meaning |
|---|---|
| `commands.Exit(code, errCode, message)` | Return from a handler or hook to end with that exit code and the error line `{"code": errCode, "message": message, "exit": code}`. Use a [base code](config-reference.md#exit-codes) or one of the app's codes (64 to 113, named in `errors.exits`). |
| `commands.PassExit(err)` | Turn a child process's `*exec.ExitError` into the same exit code, printing nothing (the child already spoke). A child killed by signal n gives 128+n, as in a shell (SIGTERM gives 143). `nil` stays `nil`; other errors pass through. |
| `commands.SilentExit(code)` | End with `code` and print no error line, for a command whose own output (or a program it ran) already explained the failure. |

Any other error from a handler ends with exit 1 and code `api_error`. Errors from `c.Call` and `c.Query` keep their own code and exit: return them as they are.

## App options

`commands.New(list, opts...)` takes:

| Option | Meaning |
|---|---|
| `WithVersion(v)` | Version shown by `version` and sent in the User-Agent. Set it from `-ldflags "-X main.version=..."`. |
| `WithStdio(in, out, err)` | Replace the streams (tests). |
| `WithHTTPClient(c)` | Replace the HTTP client (tests, proxies). |
| `WithKeyring(k)` | Replace the OS keychain with any value that has `Get(service, user)`, `Set(service, user, secret)` and `Delete(service, user)` (tests). |
| `WithEnv(map)` | Replace the process environment (tests). |
| `WithConfigDir(dir)` | Folder for profiles and credentials (tests). |
| `WithDir(dir)` | Folder the project file search starts in (tests). |
| `WithTerminal(in, out, err)` | Say which streams are terminals instead of asking the OS (tests). |
| `WithClock(now, sleep)` | Replace the clock and the wait between retries (tests). |
| `WithBrowser(open)` | Replace how device login opens the verification page. |

`app.Run(args) int` runs the app and returns the exit code; `main` passes it to `os.Exit`. `app.List()` returns the parsed command list.

## The start-up check and the staleness test

Two things can drift: the Go registrations against the config, and the committed command list against the schema and config.

`app.Run` first compares every custom command, wrapper, hook and `go` format the list declares with what Go registered, both ways, and panics with both lists when they differ. `app.Check()` runs the same comparison and returns the error, so a test catches the mistake before a user does. From [`example-commands/e2e_test.go`](../../example-commands/e2e_test.go):

```go
// TestRegistrations runs the start-up check: every custom command and hook
// the config declares is registered in Go, and nothing else is.
func TestRegistrations(t *testing.T) {
	if err := newApp().Check(); err != nil {
		t.Fatal(err)
	}
}
```

The message names what is missing on each side:

```
gqlkit-commands: the command list and the Go registrations differ; declared but not registered: [add todo stats]; registered but not declared: []
```

For the list itself, `gqlkit generate-commands --check` exits 1 when `commands.gen.json` or `llms.txt` would change. It compares bytes, including the `generator` version line, so a newer gqlkit makes every list "stale" until it is regenerated. The example's test calls the generator as a library with the committed list's own `generator` string, so it fails only when the schema or config changed:

```go
// TestCommandListFresh fails when commands.gen.json or llms.txt is stale:
// regenerate with `task example-commands:generate`.
func TestCommandListFresh(t *testing.T) {
	var head struct {
		Generator string `json:"generator"`
	}
	if err := json.Unmarshal(list, &head); err != nil {
		t.Fatal(err)
	}
	out, err := commandgen.FromFiles(commandspec.DefaultConfigFile, nil, head.Generator)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range out.Files {
		have, err := os.ReadFile(name)
		if err != nil || !bytes.Equal(have, want) {
			t.Fatalf("%s is stale: run `task example-commands:generate`", name)
		}
	}
}
```

`commandgen` and `commandspec` are packages of the `github.com/ubgo/gqlkit/gqlkit` module; the app only needs them in its tests.
