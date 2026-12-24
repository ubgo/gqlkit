# Values and lookups

A **value** is a named setting many commands share: a workspace id, a project slug, the signed-in user. A **list lookup** turns values into an argument the API needs, such as a project id from its slug. Use them for an argument most operations take; the user sets it once (a flag, an environment variable, a config file, or nothing if the API can tell).

This guide builds both on [`examples/commands/custom`](../../examples/commands/custom), a `widgets` app for a synthetic API where every operation takes a `workspaceId` and the widget list also takes a `projectId`.

## Contents

- [Before you start](#before-you-start)
- [Values](#values)
- [List lookups](#list-lookups)
- [Precedence](#precedence)
- [Try it](#try-it)
- [Pitfalls](#pitfalls)
- [Related](#related)

## Before you start

- You have a generator program and an app that mounts its list, as in [Getting started](getting-started.md).
- Values are declared in a generator hook (`gen/main.go`) and answered at run time by the runner; the Go side is in [The runner in Go](runner.md).
- To run it: `go run ./cmd/fakeapi` in one terminal (an in-memory API on `127.0.0.1:8099`), then `go build -o widgets .` in `examples/commands/custom` and run `./widgets`. The outputs below are its tested files in [`tryit/`](../../examples/commands/custom/tryit).

## Values

### Step 1 — Fill arguments from values

`m.FillAll(arg, value)` fills an argument of every command that has it from a value, and `m.Fill(c, arg, value)` does it for one command. The argument loses its flag; a value the list lacks is created, with no flag. A list takes the value's items as its own flag did: the value's flag repeats, `Flags.Lists.Comma` splits it (a list of JSON is given whole). Describe values in `m.Values`:

<!-- ds:block id=custom-values-2eh3k3t4 -->
**values** · [`examples/commands/custom/gen/main.go:74-97`](../../examples/commands/custom/gen/main.go#L74-L97)

```go
func values(m *commandgen.Model) error {
	if err := m.FillAll("workspaceId", names.ValueWorkspace); err != nil {
		return err
	}
	if err := m.Fill(m.Field("paintWidget"), "paintedBy", names.ValueMe); err != nil {
		return err
	}
	m.Values[names.ValueWorkspace] = &commandspec.Value{
		Flag:  commandspec.Ptr("workspace"),
		Short: "w",
		Doc:   "workspace id (default: the API key's workspace)",
		Fallback: &commandspec.Fallback{
			Query: "query { currentAccessKey { workspaceId } }",
			Pick:  ".currentAccessKey.workspaceId",
		},
	}
	m.Values[names.ValueProject] = &commandspec.Value{
		Flag:    commandspec.Ptr("project"),
		Default: commandspec.Ptr("main"),
		Doc:     "project slug",
	}
	m.Values[names.ValueMe].Doc = "the signed-in user's id (from the API)"
	return nil
}
```
<!-- /ds:block hash=10a403 -->

| `commandspec.Value` field | Meaning |
|---|---|
| `Flag` | The flag added to every command whose arguments use the value, through a lookup too; one the command has for something else stays (a note says so). `nil` is the kebab case of the name; `commandspec.Ptr("")` is no flag (what `Fill` creates), and is needed where the value fills a [secret](#pitfalls). |
| `Short` | A one-letter alias. |
| `Default` | A fixed value when neither the flag nor the app gave one (no `Fallback` is then sent); what an argument it fills refuses fails generation (`""` for a required ID). |
| `Fallback` | `&commandspec.Fallback{Query, Pick}`: a query sent when nothing else gave a value, for an optional argument too. It runs before the confirmation, so a mutation, a subscription or two operations are refused, here, in a list lookup and in `commands.Query`. `Pick` is jq over the answer and must give one value. Values whose fallbacks share a query send it once per run. |
| `Doc` | The flag's help text. |

A custom command has the flags of the values its `Command.Values` names; `c.Value` reads any. Help, `describe` and `llms.txt` say what a run without the flag uses, or that it is `required`.

### Step 2 — Answer a value from the app

The app answers values from its own settings with `Options.Value`, a `commands.ValueFunc`. It is asked after the flag and before the default and fallback; `ok` false passes on. `commands.Query(ctx, document, vars)` looks a value up through the runner: the app's `Send`, the hooks, the error mapping, and one request per document and variables per run, shared with the list's fallbacks:

<!-- ds:block id=custom-appvalue-v4vahuf8 -->
**appValue** · [`examples/commands/custom/main.go:75-94`](../../examples/commands/custom/main.go#L75-L94)

```go
func appValue(getenv func(string) string) commands.ValueFunc {
	return func(ctx context.Context, _ *cobra.Command, name string) (string, bool, error) {
		switch name {
		case names.ValueWorkspace:
			ws := getenv(envWorkspace)
			return ws, ws != "", nil
		case names.ValueMe:
			data, err := commands.Query(ctx, "query { me { id } }", nil)
			if err != nil {
				return "", false, err // commands.ErrDryRun included: return it as it is
			}
			var answer struct{ Me struct{ ID string } }
			if err := json.Unmarshal(data, &answer); err != nil {
				return "", false, err
			}
			return answer.Me.ID, answer.Me.ID != "", nil
		}
		return "", false, nil
	}
}
```
<!-- /ds:block hash=7eb2df -->

Only the app gives `me`. In a dry run `Query` returns `commands.ErrDryRun`; returned as is, the lookup is listed and the variable carries a stand-in:

<!-- ds:block id=custom-out-paint-dry-run-ybxu3k85 title="output" -->
**output** · [`examples/commands/custom/tryit/paint-dry-run.txt:1-2`](../../examples/commands/custom/tryit/paint-dry-run.txt#L1-L2)

```text
$ widgets widget paint w2 blue -n
{"lookups":[{"document":"query { me { id } }","value":"me"},{"document":"query { currentAccessKey { workspaceId } }","fallback":"workspaceId"}],"operation":"paintWidget","kind":"mutation","document":"mutation($workspaceId: ID!, $id: ID!, $color: String!, $paintedBy: ID!) { paintWidget(workspaceId: $workspaceId, id: $id, color: $color, paintedBy: $paintedBy) { id name color paintedBy } }","variables":{"color":"blue","id":"w2","paintedBy":"$lookup:me","workspaceId":"$fallback:workspaceId"}}
```
<!-- /ds:block hash=33a776 -->

### Step 3 — Read a value and its source in Go

A handler reads a value with `c.Value(name)`, which returns the value, where it came from (`commands.ValueFromFlag`, `ValueFromApp`, `ValueFromDefault` or `ValueFromFallback`, the strings `flag`, `app`, `default`, `fallback`) and an error only for a real failure. Both strings are empty when no source gives it. `c.RequireValue(name)` returns the exit-2 error instead, naming every source tried (`workspaceId is not set; give it with --workspace, or the app's settings, or a lookup`). It prints both:

<!-- ds:block id=custom-whereami-mbdsmfs7 -->
**whereami** · [`examples/commands/custom/handlers.go:35-58`](../../examples/commands/custom/handlers.go#L35-L58)

```go
func whereami(c *commands.Ctx) error {
	var w whereabouts
	for _, v := range []struct {
		name string
		into *origin
	}{{names.ValueWorkspace, &w.Workspace}, {names.ValueProject, &w.Project}} {
		value, source, err := c.Value(v.name)
		if err != nil {
			return err
		}
		*v.into = origin{Value: value, Source: source}
	}
	if !c.DryRun() && w.Workspace.Value != "" {
		var answer struct{ Workspace *struct{ Name string } }
		doc := "query($id: ID!) { workspace(id: $id) { name } }"
		if err := c.Query(doc, map[string]any{"id": w.Workspace.Value}, &answer); err != nil {
			return err
		}
		if answer.Workspace != nil {
			w.WorkspaceName = answer.Workspace.Name
		}
	}
	return c.Print(w)
}
```
<!-- /ds:block hash=015af9 -->

## List lookups

### Step 4 — Turn a slug into an id

The API's `widgets(workspaceId, projectId)` wants an id; people know the project's slug. A list lookup in `m.Arguments` sends a query with the values it `Uses` and picks the id from the answer; the argument's `Source` names it:

<!-- ds:block id=custom-lookups-84v74mxr -->
**lookups** · [`examples/commands/custom/gen/main.go:102-118`](../../examples/commands/custom/gen/main.go#L102-L118)

```go
func lookups(m *commandgen.Model) error {
	m.Arguments = map[string]*commandspec.ListBinding{
		names.LookupProjectID: {Resolve: &commandspec.Resolve{
			Uses:     []string{names.ValueWorkspace, names.ValueProject},
			Query:    "query($workspaceId: ID!, $project: String!) { projectBySlug(workspaceId: $workspaceId, slug: $project) { id } }",
			Pick:     ".projectBySlug.id",
			NotFound: "no project {project} in workspace {workspaceId}",
			Cache:    commandspec.CacheRun,
		}},
	}
	return m.Edit("widgets", func(c *commandspec.Command) error {
		a := c.Arg("projectId")
		a.Source = &commandspec.ArgSource{Resolve: names.LookupProjectID}
		a.HiddenFlag = true
		return nil
	})
}
```
<!-- /ds:block hash=ee0a4c -->

| `commandspec.Resolve` field | Meaning |
|---|---|
| `Uses` | The values the lookup needs; each is resolved first (a missing required one is exit 2). |
| `Query` | The lookup document: one query, checked against the schema when the list is generated. Its variables are filled from `Uses` by name, else from values of the same name. |
| `Pick` | jq over the answer, with the used values as `$vars`. It must give exactly one value that is not `null`. |
| `NotFound` | The exit-5 message when `Pick` gives nothing; `{value}` placeholders are filled from `Uses`; each value shows as `(not shown)` (an error never holds variables). |
| `Cache` | `commandspec.CacheRun` (the default): one lookup per run for each key. `commandspec.CacheNone`: every time it is needed. |

With `HiddenFlag`, the argument keeps its flag (`--project-id`) for anyone who has the id, but help leaves it out. A lookup reaches `Send` and the hooks with `Request.Command` set to `resolve <key>`; a fallback or a `Query` from `Options.Value` is `lookup`.

<!-- ds:block id=custom-out-list-project-5ngfkwf9 title="output" -->
**output** · [`examples/commands/custom/tryit/list-project.txt:1-2`](../../examples/commands/custom/tryit/list-project.txt#L1-L2)

```text
$ widgets widget list --project docs
[{"color":"blue","id":"w3","name":"Cog","paintedBy":null}]
```
<!-- /ds:block hash=3eb463 -->

<!-- ds:block id=custom-out-list-not-found-ay4x5sev title="output" -->
**output** · [`examples/commands/custom/tryit/list-not-found.txt:1-3`](../../examples/commands/custom/tryit/list-not-found.txt#L1-L3)

```text
$ widgets widget list --project nope; echo "exit $?"
{"code":"not_found","message":"no project (not shown) in workspace (not shown)","exit":5}
exit 5
```
<!-- /ds:block hash=3a28f7 -->

<!-- ds:block id=custom-out-list-project-id-fqzgh9h9 title="output" -->
**output** · [`examples/commands/custom/tryit/list-project-id.txt:1-2`](../../examples/commands/custom/tryit/list-project-id.txt#L1-L2)

```text
$ widgets widget list --project-id prj_docs
[{"color":"blue","id":"w3","name":"Cog","paintedBy":null}]
```
<!-- /ds:block hash=1ac08f -->

The last run sends no lookup: the id was given. That holds for every kind of argument.

## Precedence

| Setting | 1 (highest) | 2 | 3 | 4 | 5 |
|---|---|---|---|---|---|
| value | its flag | the app's `Options.Value` | `Default` | `Fallback` query | missing and required: exit 2 |
| argument | what the person gives: its word, its flag (a `HiddenFlag` one included), a secret's `--<flag>-stdin`, a field the object's JSON holds (`null` too), or a `Ctx.Call` variable | a value or a list lookup (`Source`) | a hook's `Default` | the schema's default (not sent) | missing and required: exit 2 |

The output format has its own order, in [Output and secrets](output.md). A generated command runs in this order: check all it is given, prompt for a secret, ask `Options.Value`, run lookups (cached per run), ask for confirmation, run before hooks, `Send`, run after hooks, map errors, mask secrets, apply `--jq`, write the format.

An optional argument is filled as a required one is, and stays unsent, with no lookup, only when nothing gives a value it needs. **A value's flag that is typed is used, or the run is exit 2:** its lookup lacks another value, or the argument is given itself too (`--project docs --project-id prj_docs`; not checked on a command with Go code) and nothing else reads the value.

## Try it

The workspace's sources, from the lowest. Nothing set: the fallback asks the API for the key's workspace, and the project takes its default:

<!-- ds:block id=custom-out-whereami-fallback-9cdu6c58 title="output" -->
**output** · [`examples/commands/custom/tryit/whereami-fallback.txt:1-2`](../../examples/commands/custom/tryit/whereami-fallback.txt#L1-L2)

```text
$ widgets whereami
{"workspace":{"value":"ws_acme","source":"fallback"},"workspaceName":"Acme","project":{"value":"main","source":"default"}}
```
<!-- /ds:block hash=c1f786 -->

The app's setting (`WIDGETS_WORKSPACE`) beats the fallback, and a flag beats the project's default:

<!-- ds:block id=custom-out-whereami-app-xw73jg68 title="output" -->
**output** · [`examples/commands/custom/tryit/whereami-app.txt:1-2`](../../examples/commands/custom/tryit/whereami-app.txt#L1-L2)

```text
$ WIDGETS_WORKSPACE=ws_labs widgets whereami --project docs
{"workspace":{"value":"ws_labs","source":"app"},"workspaceName":"Labs","project":{"value":"docs","source":"flag"}}
```
<!-- /ds:block hash=e76c22 -->

A flag beats it:

<!-- ds:block id=custom-out-whereami-flag-over-app-ggxyn2xb title="output" -->
**output** · [`examples/commands/custom/tryit/whereami-flag-over-app.txt:1-2`](../../examples/commands/custom/tryit/whereami-flag-over-app.txt#L1-L2)

```text
$ WIDGETS_WORKSPACE=ws_labs widgets whereami -w ws_acme
{"workspace":{"value":"ws_acme","source":"flag"},"workspaceName":"Acme","project":{"value":"main","source":"default"}}
```
<!-- /ds:block hash=417244 -->

A dry run lists a lookup, with what it would send:

<!-- ds:block id=custom-out-list-dry-run-ha7n7ybh title="output" -->
**output** · [`examples/commands/custom/tryit/list-dry-run.txt:1-2`](../../examples/commands/custom/tryit/list-dry-run.txt#L1-L2)

```text
$ widgets widget list -w ws_labs --dry-run
{"lookups":[{"document":"query($workspaceId: ID!, $project: String!) { projectBySlug(workspaceId: $workspaceId, slug: $project) { id } }","resolve":"projectId","variables":{"project":"main","workspaceId":"ws_labs"}}],"operation":"widgets","kind":"query","document":"query($workspaceId: ID!, $projectId: ID!) { widgets(workspaceId: $workspaceId, projectId: $projectId) { id name color paintedBy } }","variables":{"projectId":"$resolved:projectId","workspaceId":"ws_labs"}}
```
<!-- /ds:block hash=7f243b -->

A plain `widget list` sends three requests: the workspace fallback, the project lookup and the list ([test](../../examples/commands/custom/main_test.go)).

## Pitfalls

- **Return `commands.ErrDryRun` as it is.** `Options.Value` that swallows it and returns `ok` false makes a dry run show another source (the default or fallback) than the real run.
- **`commands.Query` needs the context `Options.Value` got:** another is exit 1 (`internal`).
- **An empty answer is "not set"; an empty flag is exit 2.** `Options.Value` returning `"", true, nil` (a variable set to nothing) passes to the next source. `--workspace ""` never does.
- **Fallbacks may not need each other.** A circle of non-null variables (`$team: ID!`) fails generation and `Mount`; use `ID` where either value may be given.
- **What no person typed is the value itself.** `@path`, a path or `-` from `Options.Value`, a `Default`, a `Fallback` or a lookup is that text: no answer chooses a user's file or stdin. A `Default` that can only be a path fails generation. To send a file, return its text from `Options.Value`.
- **A failing fallback fails the run,** for an optional argument too. For a command that must run without it (a sign-in), set the argument's `Source` to `nil` after `FillAll`.
- **A value that fills a secret has no flag.** Its flag would take the secret on the command line, so generation and `Mount` refuse one on a value that is a secret argument's `Source`, or that a lookup's document passes to a secret argument. The app's `Options.Value`, a default or a fallback gives it, `--<argument>-stdin` (which `Fill` leaves) for one run.
- **`Fill` takes the argument's flag away.** Without a `Flag` on the value, only the app sets it.
- **Dry runs hand out stand-ins.** In a dry run `c.Value` and `c.RequireValue` return `$fallback:<value>` or `$lookup:<value>` for a value a real run looks up; never send or store them (see `exec -n` in [The runner in Go](runner.md#add-a-command)).
- **`Pick` must give one value.** A fallback's list, object or `null` leaves the value unset. A list lookup exits 5 (with the `NotFound` message) when it finds nothing, `null` or several results; one list or object is the argument's value. What it finds is read as the argument's flag would be (`"42"` is 42 for an `Int`): exit 2 if it cannot be; a type that never fits fails generation.

## Related

- [The runner in Go](runner.md): `Ctx`, hooks, commands written in Go, mount options.
- [Generator reference](generator.md): every field of the list and the `Model`.
- [Which extension point?](../choosing/commands-extension-point.md): a value, a hook or a command of your own.
- [Agents and scripts](agents.md#exit-codes): the exit codes (2 for a missing value, 5 for a lookup that found nothing).

<!-- ds:def id=custom-out-paint-dry-run-ybxu3k85 file=examples/commands/custom/tryit/paint-dry-run.txt pick=file -->
<!-- ds:def id=custom-out-list-project-5ngfkwf9 file=examples/commands/custom/tryit/list-project.txt pick=file -->
<!-- ds:def id=custom-out-list-not-found-ay4x5sev file=examples/commands/custom/tryit/list-not-found.txt pick=file -->
<!-- ds:def id=custom-out-list-project-id-fqzgh9h9 file=examples/commands/custom/tryit/list-project-id.txt pick=file -->
<!-- ds:def id=custom-out-whereami-fallback-9cdu6c58 file=examples/commands/custom/tryit/whereami-fallback.txt pick=file -->
<!-- ds:def id=custom-out-whereami-app-xw73jg68 file=examples/commands/custom/tryit/whereami-app.txt pick=file -->
<!-- ds:def id=custom-out-whereami-flag-over-app-ggxyn2xb file=examples/commands/custom/tryit/whereami-flag-over-app.txt pick=file -->
<!-- ds:def id=custom-out-list-dry-run-ha7n7ybh file=examples/commands/custom/tryit/list-dry-run.txt pick=file -->
