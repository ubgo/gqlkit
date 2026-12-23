# Values and lookups

A **value** is a named setting many commands share: a workspace id, a project slug, the signed-in user. A **list lookup** turns values into an argument the API needs, such as a project id from its slug. Use them when most operations of an API take the same argument: the user sets it once (a flag, an environment variable, a config file, or nothing at all when the API can tell), and no command asks for it again.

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
- To run the example: `go run ./cmd/fakeapi` in one terminal (an in-memory API on `127.0.0.1:8099`), then `go build -o widgets .` in `examples/commands/custom` and run `./widgets`. The outputs below are the example's test files in [`tryit/`](../../examples/commands/custom/tryit), which `go test` compares on every run.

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
| `Flag` | The flag added to every command that uses the value. `nil` is the kebab case of the name; `commandspec.Ptr("")` is no flag (what `Fill` creates), and is needed where the value fills a [secret](#pitfalls). |
| `Short` | A one-letter alias. |
| `Default` | A fixed value when neither the flag nor the app gave one; what an argument it fills refuses fails generation (`""` for a required ID). |
| `Fallback` | `&commandspec.Fallback{Query, Pick}`: a query sent when nothing else gave a value. `Pick` is jq over the answer and must give one value. Values whose fallbacks share a query send it once per run. |
| `Doc` | The flag's help text. |

A custom command lists the values it reads in `Command.Values`, for their flags. Help, `describe` and `llms.txt` say what a run without the flag uses, or that it is `required`.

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

`me` has no flag, default or fallback, so the app is its only source. In a dry run `Query` sends nothing and returns `commands.ErrDryRun`; returned as it is, the lookup is listed and the variable carries a stand-in:

<!-- ds:block id=custom-out-paint-dry-run-ybxu3k85 title="output" -->
**output** · [`examples/commands/custom/tryit/paint-dry-run.txt:1-2`](../../examples/commands/custom/tryit/paint-dry-run.txt#L1-L2)

```text
$ widgets widget paint w2 blue -n
{"lookups":[{"document":"query { me { id } }","value":"me"},{"document":"query { currentAccessKey { workspaceId } }","fallback":"workspaceId"}],"operation":"paintWidget","kind":"mutation","document":"mutation($workspaceId: ID!, $id: ID!, $color: String!, $paintedBy: ID!) { paintWidget(workspaceId: $workspaceId, id: $id, color: $color, paintedBy: $paintedBy) { id name color paintedBy } }","variables":{"color":"blue","id":"w2","paintedBy":"$lookup:me","workspaceId":"$fallback:workspaceId"}}
```
<!-- /ds:block hash=33a776 -->

### Step 3 — Read a value and its source in Go

A handler reads a value with `c.Value(name)`, which returns the value, where it came from (`commands.ValueFromFlag`, `ValueFromApp`, `ValueFromDefault` or `ValueFromFallback`, the strings `flag`, `app`, `default`, `fallback`) and an error only for a real failure. Both strings are empty when no source gives it. `c.RequireValue(name)` returns the exit-2 error instead, naming every source tried (`workspaceId is not set; give it with --workspace, or the app's settings, or a lookup`). The example's `whereami` prints both values with their sources:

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
**lookups** · [`examples/commands/custom/gen/main.go:102-119`](../../examples/commands/custom/gen/main.go#L102-L119)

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
		c.Values = append(c.Values, names.ValueProject)
		return nil
	})
}
```
<!-- /ds:block hash=9155c2 -->

| `commandspec.Resolve` field | Meaning |
|---|---|
| `Uses` | The values the lookup needs; each is resolved first (a missing required one is exit 2). |
| `Query` | The lookup document, checked against the schema when the list is generated. Its variables are filled from `Uses` by name, else from values of the same name. |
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

The last run sends no lookup: the id was given. That holds for every kind of argument: a secret, a file, JSON, a list, an input object and each of its fields.

## Precedence

| Setting | 1 (highest) | 2 | 3 | 4 | 5 |
|---|---|---|---|---|---|
| value | its flag | the app's `Options.Value` | `Default` | `Fallback` query | missing and required: exit 2 |
| argument | what the person gives: its word, its flag (a `HiddenFlag` one included), a secret's `--<flag>-stdin`, a field the object's JSON holds (`null` too), or a `Ctx.Call` variable | a value or a list lookup (`Source`) | a hook's `Default` | the schema's default (not sent) | missing and required: exit 2 |

The output format has its own order, in [Output and secrets](output.md). A generated command runs in this order: check all it is given, prompt for a secret, ask `Options.Value`, run lookups (cached per run), ask for confirmation, run before hooks, `Send`, run after hooks, map errors, mask secrets, apply `--jq`, write the format.

## Try it

Each source of the workspace, from the lowest to the highest. Nothing set: the fallback asks the API which workspace the key belongs to, and the project takes its default:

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

The flag beats the app:

<!-- ds:block id=custom-out-whereami-flag-over-app-ggxyn2xb title="output" -->
**output** · [`examples/commands/custom/tryit/whereami-flag-over-app.txt:1-2`](../../examples/commands/custom/tryit/whereami-flag-over-app.txt#L1-L2)

```text
$ WIDGETS_WORKSPACE=ws_labs widgets whereami -w ws_acme
{"workspace":{"value":"ws_acme","source":"flag"},"workspaceName":"Acme","project":{"value":"main","source":"default"}}
```
<!-- /ds:block hash=417244 -->

A dry run of a command with a lookup lists it, with the values it would send, and sends nothing:

<!-- ds:block id=custom-out-list-dry-run-ha7n7ybh title="output" -->
**output** · [`examples/commands/custom/tryit/list-dry-run.txt:1-2`](../../examples/commands/custom/tryit/list-dry-run.txt#L1-L2)

```text
$ widgets widget list -w ws_labs --dry-run
{"lookups":[{"document":"query($workspaceId: ID!, $project: String!) { projectBySlug(workspaceId: $workspaceId, slug: $project) { id } }","resolve":"projectId","variables":{"project":"main","workspaceId":"ws_labs"}}],"operation":"widgets","kind":"query","document":"query($workspaceId: ID!, $projectId: ID!) { widgets(workspaceId: $workspaceId, projectId: $projectId) { id name color paintedBy } }","variables":{"projectId":"$resolved:projectId","workspaceId":"ws_labs"}}
```
<!-- /ds:block hash=7f243b -->

The [test](../../examples/commands/custom/main_test.go) also checks that a plain `widget list` sends three requests: the workspace fallback, the project lookup and the list.

## Pitfalls

- **Return `commands.ErrDryRun` as it is.** `Options.Value` that swallows it and returns `ok` false makes a dry run show another source (the default or fallback) than the real run.
- **`commands.Query` needs the context the runner gave `Options.Value`.** With another: exit 1 (`internal`).
- **An empty answer is "not set"; an empty flag is exit 2.** `Options.Value` returning `"", true, nil` (an environment variable set to nothing) passes to the next source. `--workspace ""` never does.
- **Fallbacks may not need each other.** A circle of non-null variables (`$team: ID!`) fails generation and `Mount`; use `ID` where either value may be given.
- **`Default` wins over `Fallback`:** with both, the query is never sent.
- **A value that fills a secret has no flag.** Its flag would take the secret on the command line, so generation and `Mount` refuse one on a value that is a secret argument's `Source`, or that a lookup's document passes to a secret argument. The app's `Options.Value`, a default or a fallback gives it, `--<argument>-stdin` for one run.
- **`Fill` takes the argument's flag away.** The value has none unless you give it one (`Flag`), so a value only the app answers cannot be set per command.
- **Dry runs hand out stand-ins.** In a dry run `c.Value` and `c.RequireValue` return `$fallback:<value>` or `$lookup:<value>` for a value a real run looks up; never send or store them (see `exec -n` in [The runner in Go](runner.md#add-a-command)).
- **`Pick` must give one value.** A fallback's list, object or `null` leaves the value unset. A list lookup exits 5 (with the `NotFound` message) when it finds nothing, `null` or several results; one list or object is sent as the argument's value.
- **A custom command sees only its declared values' flags.** `c.Value` works for any value of the list, but `--workspace` exists on a custom command only when `Command.Values` names the value.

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
