# Output and secrets

How a generated command line prints its answers: the built-in formats and their defaults, table columns (one computed in Go), the fields a command prints, formats of your own (one value per line, a template, key-value lines for `.env` files, a renderer written in Go), and secret answer fields: masked by default, shown on purpose by an export, masked everywhere in an agent's mode, and kept out of your logs.

You want this page once your app's commands run (see [Getting started](getting-started.md)) and you want their output to fit the person or program reading it: a readable table on a terminal, stable JSON in a pipe, a `.env` file for `docker compose`, and no secret on a screen or in an agent's transcript unless someone asked for it.

Every snippet is a whole function from [`examples/commands/output`](../../examples/commands/output), a small app called `acme-env` that manages a project's variables (some secret) and API tokens against an in-memory fake API. Every "Try it" transcript below is run by that example's test, which compares the page with the real output.

## Contents

- [Before you start](#before-you-start)
- [Step 1 — Know the built-in formats and their defaults](#step-1--know-the-built-in-formats-and-their-defaults)
- [Step 2 — Change how JSON and YAML look](#step-2--change-how-json-and-yaml-look)
- [Step 3 — Choose table columns](#step-3--choose-table-columns)
- [Step 4 — Choose the fields a command prints](#step-4--choose-the-fields-a-command-prints)
- [Step 5 — Add formats every command can use](#step-5--add-formats-every-command-can-use)
- [Step 6 — Give one command formats of its own](#step-6--give-one-command-formats-of-its-own)
- [Step 7 — Mark secret answer fields](#step-7--mark-secret-answer-fields)
- [Step 8 — Mask every secret in an agent's mode](#step-8--mask-every-secret-in-an-agents-mode)
- [Step 9 — Keep secret answers out of your logs](#step-9--keep-secret-answers-out-of-your-logs)
- [Pitfalls](#pitfalls)
- [Related](#related)

## Before you start

You need Go 1.25 and a clone of the repository. Start the fake API in one terminal and build the app in another:

```sh
cd examples/commands/output
go run ./fakeapi/serve          # fake API on http://localhost:8094, acme-env's default host
```

```sh
cd examples/commands/output
go build -o acme-env . && export PATH="$PWD:$PATH"
```

The schema is [`fakeapi/schema.graphqls`](../../examples/commands/output/fakeapi/schema.graphqls): `variables`, `variable`, `exportVariables` and `tokens` queries, a `createToken` mutation. Every hook below lives in [`gen/main.go`](../../examples/commands/output/gen/main.go); after changing one, run `go run ./gen` to write the command list again (package `cmdlist`). The Go side is [`main.go`](../../examples/commands/output/main.go).

## Step 1 — Know the built-in formats and their defaults

A command has `-o json`, `-o table` (a table only where the answer has rows) and, with `List.Output.YAML` on, `-o yaml`, and `--json` for compact JSON; a command's `CommandOutput.Formats` narrows the list and `NoFlags` can drop `-o` or `--json`. With no `-o`, a command prints a table for a list and JSON for anything else on a terminal, and compact JSON in a pipe, so a script never parses a table. Rows with no plain field (every field an object or a list) leave a table nothing to show: with no `-o` the terminal prints them as JSON, and `-o table` is refused with exit 2, naming `-o json` and `--select`; the generator's summary hints at such a command until a hook gives it columns. The defaults are `List.Output.Default.TTY` and `.Pipe` if a hook wants others; one command's `CommandOutput.Default` wins over both.

```console
$ acme-env variable get API_URL --project widgets --json
{"key":"API_URL","value":"https://api.example.com","secret":false,"environments":[{"id":"e1","name":"production"},{"id":"e2","name":"staging"}]}
$ acme-env variable get API_URL --project widgets -o yaml
key: API_URL
value: https://api.example.com
secret: false
environments:
- id: e1
  name: production
- id: e2
  name: staging
```

`--jq` filters the answer before the format writes it, with no `jq` program needed:

```console
$ acme-env variable list --project widgets --jq '.[] | select(.secret) | .key' --json
"DB_PASSWORD"
"SIGNING_KEY"
```

An unknown format or a `--jq` that does not parse is exit 2 before anything is sent, so a mutation never runs only to fail at the printing. A `--jq` result that the table's columns cannot read (`-o table --jq '.[].id'`) is exit 2 too, without the value: the API answered, the command line asked for a shape the table cannot show.

## Step 2 — Change how JSON and YAML look

Three list-wide settings change JSON and YAML for every command. `Output.Pretty` indents JSON only on a terminal (`PrettyTTY`, the default), always (`PrettyAlways`) or never (`PrettyNever`). `Output.Unwrap` (on by default) prints the root field's value; off, the answer keeps the field's name around it. `Output.YAML` (on by default) offers `-o yaml`. `commandspec.Ptr` gives the pointer the optional settings take.

<!-- ds:block id=jsonlook-v7v4j4ud -->
**jsonLook** · [`examples/commands/output/gen/main.go:177-182`](../../examples/commands/output/gen/main.go#L177-L182)

```go
func jsonLook(m *commandgen.Model) error {
	m.Output.Pretty = commandspec.PrettyAlways
	m.Output.Unwrap = commandspec.Ptr(false)
	m.Output.YAML = commandspec.Ptr(false)
	return nil
}
```
<!-- /ds:block hash=20b2d0 -->

`acme-env` does not use this hook; the example's test adds it to show the difference. With it, `variable get` in a pipe prints:

<!-- tryit: json-look -->

```console
$ acme-env variable get API_URL --project widgets -o json
{
  "variable": {
    "key": "API_URL",
    "value": "https://api.example.com",
    "secret": false,
    "environments": [
      {
        "id": "e1",
        "name": "production"
      },
      {
        "id": "e2",
        "name": "staging"
      }
    ]
  }
}
$ acme-env variable get API_URL --project widgets -o yaml
{"code":"usage","message":"unknown output format \"yaml\"; use one of json, keys, markdown, report, table","exit":2}
```

Masks, `--all` and table columns still work on the field's value with `Unwrap` off; only JSON and YAML put the name back.

## Step 3 — Choose table columns

The generator gives a list command default columns: its item's scalar fields, or after `Model.Select` the selection's top-level scalar fields (an alias names its column), at most `Output.Table.MaxColumns` of them (8 by default). A hook sets its own with `CommandOutput.Columns`: `commandspec.Columns` takes field names (`updatedAt` is titled `UPDATED`), jq paths (`.user.name`) or `TITLE=.path`. A cell no path can express is a Go function, `commandspec.ColumnFromFunc(title, f)`, with `f` a `func(row map[string]any) string`:

<!-- ds:block id=variabletable-7rmspu3p -->
**variableTable** · [`examples/commands/output/gen/main.go:101-107`](../../examples/commands/output/gen/main.go#L101-L107)

```go
func variableTable(m *commandgen.Model) error {
	return m.Edit("variables", func(c *commandspec.Command) error {
		cols := commandspec.Columns("key", "value", "secret")
		c.Output.Columns = append(cols, commandspec.ColumnFromFunc("ENVIRONMENTS", columns.Environments))
		return nil
	})
}
```
<!-- /ds:block hash=1ec2c8 -->

The generator writes a reference to the function into the command list, so it must be an exported top-level function of a package the list can import, here [`columns`](../../examples/commands/output/columns/columns.go):

<!-- ds:block id=environments-762ckzv6 -->
**Environments** · [`examples/commands/output/columns/columns.go:13-24`](../../examples/commands/output/columns/columns.go#L13-L24)

```go
func Environments(row map[string]any) string {
	envs, _ := row["environments"].([]any)
	names := make([]string, 0, len(envs))
	for _, e := range envs {
		if env, ok := e.(map[string]any); ok {
			if name, ok := env["name"].(string); ok {
				names = append(names, name)
			}
		}
	}
	return strings.Join(names, ",")
}
```
<!-- /ds:block hash=00ced0 -->

The generated file imports the package by itself (the template's `.Imports`, from `Model.Imports`); only a [replaced `header` template](generator.md#templates) must list `.Imports` again.

```console
$ acme-env variable list --project widgets -o table
KEY           VALUE                    SECRET  ENVIRONMENTS
API_URL       https://api.example.com  false   production,staging
DB_PASSWORD   ••••••                   true    production
LOG_LEVEL     info                     false   production,staging
SIGNING_KEY   ••••••                   true    production
feature.beta  on                       false   staging
```

`acme-env` sets `m.Output.Table.MaxColumns = 3` in its `formats` hook ([Step 5](#step-5--add-formats-every-command-can-use)), so a table the runner makes up from an answer has three columns at most; columns a hook set are never cut. A single object is one row; `--no-headers` drops the title row for `cut` or `awk`. A plain value (a scalar answer, a list of strings) prints alone, one per line, with no title row, so such a command has no `--no-headers`. Times print as ages (`Output.Table.Time`: `TimeRelative`, the default, `TimeLocal` or `TimeRFC3339`):

```console
$ acme-env variable get DB_PASSWORD --project widgets -o table
KEY          VALUE   SECRET
DB_PASSWORD  ••••••  true
$ acme-env token list -o table
ID  NAME    CREATED
t1  deploy  3d ago
t2  ci      40d ago
$ acme-env token list -o table --no-headers
t1  deploy  3d ago
t2  ci      40d ago
```

When the rows are not the answer itself (a connection's `edges[].node`, a report's `rows`), `CommandOutput.From` is the jq path to them, as [`examples/commands/acme`](../../examples/commands/acme/gen/main.go) does for `todo page`.

## Step 4 — Choose the fields a command prints

A command asks for its item type's scalar fields and, two levels deep, the scalar fields of the objects it holds, and prints them. `Model.Select(c, "...")` sets that selection, and the table's default columns with it; `--select` replaces it for one run, and a table then shows the fields it asked for (`""` restores the default). `acme-env` keeps the token itself out of `token list`, so it is not even fetched unless someone asks; the table's default columns follow the selection, so `token list` has no `TOKEN` column:

<!-- ds:block id=tokens-82rkm42g -->
**tokens** · [`examples/commands/output/gen/main.go:144-153`](../../examples/commands/output/gen/main.go#L144-L153)

```go
func tokens(m *commandgen.Model) error {
	return errors.Join(
		m.Edit("tokens", func(c *commandspec.Command) error { return m.Select(c, "id name createdAt") }),
		m.Edit("createToken", func(c *commandspec.Command) error {
			c.Secrets = commandspec.SecretsShow
			c.Sensitive = true
			return nil
		}),
	)
}
```
<!-- /ds:block hash=bcec52 -->

```console
$ acme-env token list --jq '.[0] | keys' --json
["createdAt","id","name"]
$ acme-env token list --select 'id name token' --json
[{"id":"t1","name":"deploy","token":"••••••"},{"id":"t2","name":"ci","token":"••••••"}]
$ acme-env token list --select 'id t: token' --json
[{"id":"t1","t":"••••••"},{"id":"t2","t":"••••••"}]
```

A field `--select` asks for is masked like any other secret field, under an alias too ([Step 7](#step-7--mark-secret-answer-fields)).

## Step 5 — Add formats every command can use

`List.Output.Formats` names formats every command gets beside the built-ins (it may not reuse `json`, `yaml` or `table`). A format is a `*commandspec.Format` of one kind:

| `Kind` | Settings | Writes |
|---|---|---|
| `FormatLines` | `Path`, jq over each item | One value per line, for `xargs`. |
| `FormatTemplate` | `Text`, a Go `text/template` | Anything; the answer is `.`. |
| `FormatGo` | `Name` (default: the format's name) | Whatever a function registered with `app.Format` writes. |
| `FormatKeyValue` | `Key`, `Value`, `From`, `Style` | Key-value lines; see [Step 6](#step-6--give-one-command-formats-of-its-own). |
| `FormatTable` | `Columns`, `From` | A table of its own columns. |

<!-- ds:block id=formats-je8ht9np -->
**formats** · [`examples/commands/output/gen/main.go:88-96`](../../examples/commands/output/gen/main.go#L88-L96)

```go
func formats(m *commandgen.Model) error {
	m.Output.Formats = map[string]*commandspec.Format{
		names.FormatKeys:     {Kind: commandspec.FormatLines, Path: ".key"},
		names.FormatReport:   {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{.key}} is seen by {{len .environments}} environment(s)\n{{end}}"},
		names.FormatMarkdown: {Kind: commandspec.FormatGo},
	}
	m.Output.Table.MaxColumns = 3
	return nil
}
```
<!-- /ds:block hash=4eaeb9 -->

The Go format is a `commands.Renderer`, `func(w io.Writer, data any) error`. `data` is the answer after `--jq`; its objects are the runner's own ordered type, so marshal it and decode into a type of yours:

<!-- ds:block id=markdown-px5bxrqp -->
**markdown** · [`examples/commands/output/main.go:106-126`](../../examples/commands/output/main.go#L106-L126)

```go
func markdown(w io.Writer, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	var rows []row
	if err := json.Unmarshal(b, &rows); err != nil {
		return fmt.Errorf("markdown: a list of variables is needed: %w", err)
	}
	var out strings.Builder
	out.WriteString("| Key | Secret | Environments |\n|---|---|---|\n")
	for _, r := range rows {
		envs := make([]string, len(r.Environments))
		for i, e := range r.Environments {
			envs[i] = e.Name
		}
		fmt.Fprintf(&out, "| `%s` | %t | %s |\n", r.Key, r.Secret, strings.Join(envs, ", "))
	}
	_, err = io.WriteString(w, out.String())
	return err
}
```
<!-- /ds:block hash=e0ae9a -->

`newApp` registers it with `app.Format(names.FormatMarkdown, markdown)` ([Step 8](#step-8--mask-every-secret-in-an-agents-mode) shows `newApp`). `App.Check`, which the example's test calls, fails when a declared Go format has no renderer.

```console
$ acme-env variable list --project widgets -o keys
API_URL
DB_PASSWORD
LOG_LEVEL
SIGNING_KEY
feature.beta
$ acme-env variable list --project widgets -o report
API_URL is seen by 2 environment(s)
DB_PASSWORD is seen by 1 environment(s)
LOG_LEVEL is seen by 2 environment(s)
SIGNING_KEY is seen by 1 environment(s)
feature.beta is seen by 1 environment(s)
$ acme-env variable list --project widgets -o markdown
| Key | Secret | Environments |
|---|---|---|
| `API_URL` | false | production, staging |
| `DB_PASSWORD` | true | production |
| `LOG_LEVEL` | false | production, staging |
| `SIGNING_KEY` | true | production |
| `feature.beta` | false | staging |
$ acme-env variable list --project widgets --jq '[.[] | select(.secret)]' -o keys
DB_PASSWORD
SIGNING_KEY
```

## Step 6 — Give one command formats of its own

`CommandOutput` shapes one command's output: `Define` holds formats only it has (and may redefine a built-in name for it), `Formats` lists the names it allows, `Default` is its format when none is named (on a terminal and in a pipe), and `FormatFlag` with `FormatShort` add a flag of your naming that sets the format beside `-o`. `variable export` prints key-value lines (`FormatKeyValue`): `Key` and `Value` are field names or jq paths over each item, `From` a jq path to the items when they are not the answer itself, and `Style` one of five:

| Style | Writes | For |
|---|---|---|
| `KVDotenv` (default) | `KEY=value`, quoted only when needed | `.env` files, `docker compose` `env_file` |
| `KVShell` | `export KEY='value'` | `eval "$(acme-env ...)"` |
| `KVPlain` | `KEY=value`, never quoted | tools that read raw lines |
| `KVJSON` | one JSON object | programs |
| `KVYAML` | `KEY: "value"` | YAML config |

<!-- ds:block id=export-m3xugqcs -->
**export** · [`examples/commands/output/gen/main.go:115-137`](../../examples/commands/output/gen/main.go#L115-L137)

```go
func export(m *commandgen.Model) error {
	pair := func(style string) *commandspec.Format {
		return &commandspec.Format{Kind: commandspec.FormatKeyValue, Key: "key", Value: "value", Style: style}
	}
	return m.Edit("exportVariables", func(c *commandspec.Command) error {
		c.Output = &commandspec.CommandOutput{
			Default:     names.FormatDotenv,
			FormatFlag:  "format",
			FormatShort: "f",
			Formats:     names.ExportFormats,
			Define: map[string]*commandspec.Format{
				names.FormatDotenv: pair(commandspec.KVDotenv),
				names.FormatShell:  pair(commandspec.KVShell),
				names.FormatPlain:  pair(commandspec.KVPlain),
				names.FormatJSON:   pair(commandspec.KVJSON),
				names.FormatYAML:   pair(commandspec.KVYAML),
			},
		}
		c.Secrets = commandspec.SecretsShow
		c.Sensitive = true
		return nil
	})
}
```
<!-- /ds:block hash=222826 -->

```console
$ acme-env variable export --project widgets --environment production
API_URL=https://api.example.com
DB_PASSWORD=pg-2f9c1e
LOG_LEVEL=info
SIGNING_KEY='hmac $alt 7'
$ acme-env variable export --project widgets --environment production -f shell
export API_URL='https://api.example.com'
export DB_PASSWORD='pg-2f9c1e'
export LOG_LEVEL='info'
export SIGNING_KEY='hmac $alt 7'
$ acme-env variable export --project widgets --environment production -f plain
API_URL=https://api.example.com
DB_PASSWORD=pg-2f9c1e
LOG_LEVEL=info
SIGNING_KEY=hmac $alt 7
$ acme-env variable export --project widgets --environment production --format json
{"API_URL":"https://api.example.com","DB_PASSWORD":"pg-2f9c1e","LOG_LEVEL":"info","SIGNING_KEY":"hmac $alt 7"}
$ acme-env variable export --project widgets --environment production -o yaml
API_URL: "https://api.example.com"
DB_PASSWORD: "pg-2f9c1e"
LOG_LEVEL: "info"
SIGNING_KEY: "hmac $alt 7"
```

The dotenv style single-quotes `hmac $alt 7`, so `docker compose` does not expand `$alt`. A key a style cannot write is refused before anything is printed: under `eval`, a key such as `feature.beta` would not be a variable name, and a crafted one could be a command. A format the command does not allow is refused too:

```console
$ acme-env variable export --project widgets --environment staging -f shell
{"code":"usage","message":"\"feature.beta\" is not a name the shell style can write; use the json style","exit":2}
$ acme-env variable export --project widgets --environment staging -o table
{"code":"usage","message":"variable export: format \"table\" is not one of dotenv, shell, plain, json, yaml","exit":2}
```

## Step 7 — Mark secret answer fields

`List.Secrets.Fields` names the answer fields that are secret, as `Type.field`; the generator checks each against the schema, so a misspelt one fails `go run ./gen` instead of masking nothing. `Secrets.When` makes one conditional: the field is masked only where the Boolean field named beside it is true (or missing). `Secrets.Mask` is the text a masked value prints as (`••••••` by default).

<!-- ds:block id=secrets-zwvx2cyk -->
**secrets** · [`examples/commands/output/gen/main.go:77-81`](../../examples/commands/output/gen/main.go#L77-L81)

```go
func secrets(m *commandgen.Model) error {
	m.Secrets.Fields = []string{"Variable.value", "Token.token"}
	m.Secrets.When = map[string]string{"Variable.value": "secret"}
	return nil
}
```
<!-- /ds:block hash=c1a931 -->

Secret fields are masked in every format, the ones you define (`lines`, `template`, `keyvalue`, `go`) too, unless `--show-secrets` is given. A command made to print its secrets says so with `Command.Secrets = commandspec.SecretsShow` (`variable export` and `token create` above): then every format shows them, and only its table masks. `api graphql` and a custom command's `c.Print` of a value that is not a `*Result` (a raw `c.Query` answer) mask every field named like a secret field, under an alias of the document too; a custom command made to print secrets sets `Secrets: SecretsShow` as well.

```console
$ acme-env variable list --project widgets --jq '.[] | {key, value}' --json
{"key":"API_URL","value":"https://api.example.com"}
{"key":"DB_PASSWORD","value":"••••••"}
{"key":"LOG_LEVEL","value":"info"}
{"key":"SIGNING_KEY","value":"••••••"}
{"key":"feature.beta","value":"on"}
$ acme-env variable get DB_PASSWORD --project widgets --show-secrets --jq .value
"pg-2f9c1e"
$ acme-env token create --name ci --jq .token
"tok_demo_not_real_3"
$ acme-env token create --name ci -o table
ID  NAME  TOKEN
t3  ci    ••••••
```

Masking happens before `--jq`, so a filter cannot read a masked value back.

## Step 8 — Mask every secret in an agent's mode

A coding agent that runs your command line keeps everything it prints in its transcript. `Options.MaskSecrets` is a `func() bool` the runner asks on every run; while it returns true, every secret field prints as the mask in every format, over `--show-secrets` and over `SecretsShow`. The app decides when it is on; `acme-env` reads `ACME_ENV_AGENT`:

<!-- ds:block id=newapp-y2vzvm6q -->
**newApp** · [`examples/commands/output/main.go:46-57`](../../examples/commands/output/main.go#L46-L57)

```go
func newApp(getenv func(string) string, opts commands.Options) *commands.App {
	root := &cobra.Command{Use: names.AppName, Short: "Variables and API tokens of a project"}
	root.PersistentFlags().String("host", "", "API URL (also "+envHost+"; default "+defaultHost+")")
	opts.Send = sender(getenv, root)
	// The agent mode: on while ACME_ENV_AGENT=1. It masks over
	// --show-secrets and over commands that print secrets on purpose.
	opts.MaskSecrets = func() bool { return getenv(envAgent) == on }
	app := commands.MustMount(root, cmdlist.List(), opts)
	app.Format(names.FormatMarkdown, markdown)
	app.Handle(names.CommandVariableValue, variableValue)
	return app
}
```
<!-- /ds:block hash=c9d2f9 -->

A custom command gets real values from `Ctx.Call`, so it applies the mode itself: `Ctx.MaskSecrets()` says whether it is on and `Ctx.Mask()` is the mask text.

<!-- ds:block id=variablevalue-96c7vvj4 -->
**variableValue** · [`examples/commands/output/main.go:138-155`](../../examples/commands/output/main.go#L138-L155)

```go
func variableValue(c *commands.Ctx) error {
	if len(c.Args) != 1 {
		return commands.Exit(commandspec.ExitUsage, commandspec.CodeUsage, "variable value takes one KEY")
	}
	res, err := c.Call(names.CommandVariableGet, map[string]any{"project": c.Flags.String("project"), "key": c.Args[0]})
	if err != nil || res == nil { // res is nil on --dry-run
		return err
	}
	var v variable
	if err := res.Decode(&v); err != nil {
		return err
	}
	if v.Secret && c.MaskSecrets() {
		v.Value = c.Mask()
	}
	_, err = fmt.Fprintln(c.Stdout, v.Value)
	return err
}
```
<!-- /ds:block hash=56dca3 -->

```console
$ ACME_ENV_AGENT=1 acme-env variable export --project widgets --environment production
API_URL=https://api.example.com
DB_PASSWORD='••••••'
LOG_LEVEL=info
SIGNING_KEY='••••••'
$ ACME_ENV_AGENT=1 acme-env variable get DB_PASSWORD --project widgets --show-secrets --jq .value
"••••••"
$ ACME_ENV_AGENT=1 acme-env variable value DB_PASSWORD --project widgets
••••••
$ acme-env variable value DB_PASSWORD --project widgets
pg-2f9c1e
```

An agent that needs a program to use the values should run that program through a command of the app (a `run -- <command>` that puts the values in the child's environment) rather than print them. The other guarantees for agents and scripts, such as secret arguments that never appear in argv, are in [Agents and scripts](agents.md#secrets).

## Step 9 — Keep secret answers out of your logs

The runner never logs; your `Send` may. `Command.Sensitive` marks a command whose answer holds secrets on purpose, and the runner passes it on as `Request.Sensitive`. `acme-env` marks `variable export` and `token create` in the hooks above, and its debug log (`ACME_ENV_LOG=1`) skips their answers:

<!-- ds:block id=loganswer-v9htv5g9 -->
**logAnswer** · [`examples/commands/output/main.go:85-91`](../../examples/commands/output/main.go#L85-L91)

```go
func logAnswer(w io.Writer, req commands.Request, res *commands.Response) {
	line := fmt.Sprintf("log: %s: %s\n", req.Command, res.Data)
	if req.Sensitive {
		line = fmt.Sprintf("log: %s: answer not logged (sensitive)\n", req.Command)
	}
	_, _ = io.WriteString(w, line)
}
```
<!-- /ds:block hash=7f843c -->

```console
$ ACME_ENV_LOG=1 acme-env variable get LOG_LEVEL --project widgets --jq .value
log: variable get: {"variable":{"key":"LOG_LEVEL","value":"info","secret":false,"environments":[{"id":"e1","name":"production"},{"id":"e2","name":"staging"}]}}
"info"
$ ACME_ENV_LOG=1 acme-env variable export --project widgets --environment staging --format json
log: variable export: answer not logged (sensitive)
{"API_URL":"https://api.example.com","LOG_LEVEL":"info","feature.beta":"on"}
```

`Send` sees the raw answer, before any mask: a log of every answer, like this one, would hold `DB_PASSWORD` from `variable list`. Log answers only while debugging, or not at all.

## Pitfalls

- **A format of your own gets masked values.** `lines`, `template`, `keyvalue` and `go` formats print the mask like `json` does, unless `--show-secrets` is given or the command is `SecretsShow`. A command that hands values over in one of them (an `.env` export) sets `SecretsShow`; then its template or renderer shows every secret it prints.
- **`Secrets.Fields` names output fields as `Type.field`.** An input field, a missing field or a `When` that is not a Boolean field of the same type fails generation. A field read through an interface counts for the interface and every type behind it; the root field (`Mutation.createToken`) makes the whole answer secret.
- **A condition is skipped where it could be faked.** When two types have a secret field of one name, only one has a `When`, and the other also has a field of the condition's name, or an alias in `--select` puts another field under the condition's name, the field is masked on every row.
- **`--select` drops the command's columns.** A table run with `--select` shows the fields it asked for, so a hook's computed column or custom titles do not apply to it; set the fields for good with `Model.Select` instead.
- **`MaxColumns` cuts default columns only.** Columns a hook set are never cut, and a hook that changes `MaxColumns` gets the default columns made again after the hooks.
- **A column function must be exported, top-level and outside `main`.** A closure, a method or a function in `package main` fails generation: the generated code cannot name it.
- **A misspelt format name fails generation.** `Output.Default`, `CommandOutput.Default` and `Formats` are checked, and `Formats` must include the format of a plain run.
- **`Sensitive` is a hint to your sender.** It changes nothing in the runner; your `Send` must read `Request.Sensitive`.

## Related

- [Generator reference: output formats](generator.md#output-formats) and [secrets](generator.md#secrets): every field in one table.
- [The runner in Go](runner.md): `Ctx.Print`, custom commands and [mount options](runner.md#mount-options).
- [Agents and scripts](agents.md#secrets): what an agent can rely on, the exit codes and `--dry-run`.
- [`examples/commands/output`](../../examples/commands/output): the program behind every snippet and transcript.
