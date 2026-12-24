# Values the app gives

Most APIs want a workspace or project id with every call, and nobody wants to type it. A **fill** gives such an argument from your own Go: a hook names a function, the generator adds it to the struct `Code` with the argument's exact type, and the command calls it right before the request. The code on this page is the `widgets` app in [`examples/commands/custom/`](../../examples/commands/custom/README.md).

## Contents

- [Flag, default, fixed value or fill?](#flag-default-fixed-value-or-fill)
- [Step 1 — Name the function in a hook](#step-1--name-the-function-in-a-hook)
- [Step 2 — Write the function](#step-2--write-the-function)
- [Step 3 — Ask the API for a value](#step-3--ask-the-api-for-a-value)
- [Step 4 — Declare the root flags it reads](#step-4--declare-the-root-flags-it-reads)
- [What a filled argument accepts](#what-a-filled-argument-accepts)
- [Try it](#try-it)
- [What the types do not catch](#what-the-types-do-not-catch)
- [Related](#related)

## Flag, default, fixed value or fill?

| Who knows the value | Use | In the generated code |
|---|---|---|
| The person, each time | Nothing: every argument has a flag. `m.Positional` makes it a word. | a flag |
| You, now, for everybody | `m.Set(c, "input.source", "cli")` | the value itself, no flag |
| You, but the person may choose another | `c.Arg("days").Default = 7` | a flag; without it the default is sent |
| The app, when it runs: a setting, an environment variable, a lookup | `m.Fill` or `m.FillAll` | a call of your function, no flag |
| The app, but the person may choose another | `m.Fill`, and set `c.Arg("environmentId").Flag = "environment"` after it | a flag; without it your function is called |

`Set` and `Default` are read once, when the code is generated. An age (`7d`) is refused there, since it would be the day of the generation for ever.

## Step 1 — Name the function in a hook

<!-- ds:block id=custom-fills-2eh3k3t4 -->
**fills** · [`examples/commands/custom/gen/main.go:85-98`](../../examples/commands/custom/gen/main.go#L85-L98)

```go
func fills(m *commandgen.Model) error {
	// The flags of the app's root that its Go reads (main.go).
	m.RootFlags = []string{"workspace", "project"}
	return errors.Join(
		m.FillAll("workspaceId", "WorkspaceID"),
		m.Fill(m.Field("widgets"), "projectId", "ProjectID"),
		m.Fill(m.Field("paintWidget"), "paintedBy", "Me"),

		m.Document("KeyWorkspace", "query { currentAccessKey { workspaceId } }"),
		m.Document("WorkspaceName", "query($id: ID!) { workspace(id: $id) { name } }"),
		m.Document("ProjectBySlug", "query($workspaceId: ID!, $slug: String!) { projectBySlug(workspaceId: $workspaceId, slug: $slug) { id } }"),
		m.Document("Viewer", "query { me { id } }"),
	)
}
```
<!-- /ds:block hash=553d81 -->

`FillAll` fills an argument on every command that has it, `Fill` on one command; call `FillAll` first and then `Fill` where a command differs. A field of an input object is named by its path: `m.Fill(c, "input.workspaceId", "WorkspaceID")`. One function may serve many arguments, as long as they have one type.

`go run ./gen` then writes the field, with the commands it serves:

```go
type Code struct {
	// ProjectID gives projectId: 1 command.
	ProjectID func(*commands.Ctx) (commands.ID, error)
	// WorkspaceID gives workspaceId: 8 commands.
	WorkspaceID func(*commands.Ctx) (commands.ID, error)
	// ...
}
```

## Step 2 — Write the function

The order in which places are asked is yours, in plain Go:

<!-- ds:block id=custom-workspaceid-v4vahuf8 -->
**app.workspaceID** · [`examples/commands/custom/fills.go:14-23`](../../examples/commands/custom/fills.go#L14-L23)

```go
func (a *app) workspaceID(c *commands.Ctx) (commands.ID, error) {
	if ws := c.RootFlag("workspace"); ws != "" {
		return commands.ID(ws), nil
	}
	if ws := a.getenv(envWorkspace); ws != "" {
		return commands.ID(ws), nil
	}
	key, err := commands.Lookup(c, cmdlist.KeyWorkspaceOp, cmdlist.KeyWorkspaceVars{})
	return key.CurrentAccessKey.WorkspaceID, err
}
```
<!-- /ds:block hash=89935f -->

Give it to `Mount` in `cmdlist.Code{WorkspaceID: a.workspaceID, ...}`. A function of the wrong type does not compile; one that is missing is refused when the app starts, by name.

When there is no value, return `commands.ErrNotSet` (or, for an optional list or JSON, nil): an optional argument is then not sent, a required one is exit 2. Wrap it to say what to do: `fmt.Errorf("pass --workspace: %w", commands.ErrNotSet)`. An empty text means the same. Any other error ends the run before anything is sent, and so does "no value" where a lookup of the function had failed (not found is no failure): an app that drops the error gets no list without its scope.

A value is held to what a typed one is: the values of an enum, a hook's `Choices`, the form of a time. Another is exit 2, and nothing is sent.

## Step 3 — Ask the API for a value

`commands.Lookup` sends a query for a value. The same query with the same variables is sent once per run, however many functions ask. The query is a document you declared with `m.Document`: it is checked against the schema, and its variables and answer have Go types.

<!-- ds:block id=custom-projectid-84v74mxs -->
**app.projectID** · [`examples/commands/custom/fills.go:27-41`](../../examples/commands/custom/fills.go#L27-L41)

```go
func (a *app) projectID(c *commands.Ctx) (commands.ID, error) {
	ws, err := a.workspaceID(c)
	if err != nil {
		return "", err
	}
	slug := c.RootFlag("project")
	found, err := commands.Lookup(c, cmdlist.ProjectBySlugOp, cmdlist.ProjectBySlugVars{WorkspaceID: ws, Slug: slug})
	switch {
	case err != nil:
		return "", err
	case found.ProjectBySlug == nil:
		return "", commands.Exit(commands.ExitNotFound, commands.CodeNotFound, fmt.Sprintf("no project %s in workspace %s", slug, ws))
	}
	return found.ProjectBySlug.ID, nil
}
```
<!-- /ds:block hash=a14a8f -->

Return its error as it is. On `--dry-run` a lookup is listed and not sent, and its error is `commands.ErrDryRun`: the printed request then has `$lookup:projectId` where the value goes.

## Step 4 — Declare the root flags it reads

A flag such as `--project` stands on your root command, so a person can type it on every command, also on one that has no project. Name the flags your functions read in `m.RootFlags` and read them with `c.RootFlag("project")`. One that is typed and not read by the command is then exit 2, instead of a list of the wrong project that looks right. **A root flag you do not declare is not watched**: if the command ignores it, nobody is told. So is one typed empty (`--project "$P"` with `P` not set), before anything runs.

## What a filled argument accepts

- **It has no flag, and the JSON of its object may not have it either**: `--input-json '{"workspaceId":"x"}'` is exit 2 and names both. To let people choose, set `Arg.Flag` beside the fill; then the flag or the JSON wins.
- **A field of an optional object is always sent**, and its object with it, so a scope such as `filter.workspaceId` is never left out without a word. Where the object has other required fields that cannot work, and generation fails until you use `m.FillWhenGiven`, which fills the field only when the person gives another part of the object.
- **It is an argument, or a field right under one.** On a field further down (`input.style.label`) a fill, `Set` or `Default` fails the generation: a `null` typed for `style`, a `style` left out and one the app makes could not be told apart. Give the whole object, `m.Fill(c, "input.style", "Style")`, with an empty `Flag` on its fields, or write a [command of your own](generator.md#commands-written-in-go).
- **Fills come last.** Flags and JSON are read and checked first, so a wrong command line never costs a lookup.

## Try it

The project's slug becomes an id, found once:

```console
$ widgets widget list --project docs
[{"color":"blue","id":"w3","name":"Cog","paintedBy":null}]
$ widgets widget list --project nope; echo "exit $?"
{"code":"not_found","message":"no project nope in workspace ws_acme","exit":5}
exit 5
$ WIDGETS_WORKSPACE=ws_labs widgets whereami
{"workspace":"ws_labs","workspaceName":"Labs","project":"main"}
$ WIDGETS_WORKSPACE=ws_labs widgets whereami -w ws_acme --project docs
{"workspace":"ws_acme","workspaceName":"Acme","project":"docs"}
```

A flag the command does not use is refused:

```console
$ widgets widget get w1 --project docs; echo "exit $?"
{"code":"usage","message":"widget get does not use --project (only lookups were sent)","exit":2}
exit 2
```

A dry run sends nothing, the lookups neither:

```console
$ widgets widget list --dry-run
{"lookups":[{"document":"query { currentAccessKey { workspaceId } }","variables":{}}],"operation":"widgets","kind":"query","document":"query($workspaceId: ID!, $projectId: ID!) { widgets(workspaceId: $workspaceId, projectId: $projectId) { id name color paintedBy } }","variables":{"projectId":"$lookup:projectId","workspaceId":"$lookup:workspaceId"}}
```

`--project` is not in `lookups` there: the project is looked up in a workspace that is itself not known yet.

## What the types do not catch

Every GraphQL `ID` is one Go type, `commands.ID`. A project's id returned where a workspace's belongs compiles and is sent. Test what each function sends.

A schema with a scalar for each (`scalar ProjectID`) is safe: with `"ProjectID": commandspec.ArgString` in `Config.Scalars` it is a Go type `ProjectID`, and the wrong one does not compile.

## Related

- [Shape the commands with hooks](hooks.md): `Set`, `Default` and the other hooks.
- [The app's Go](runner.md): `Code`, wrappers and commands written in Go, which use the same functions.
- [Generator reference](generator.md#what-fails-the-generation): the settings that disagree.
