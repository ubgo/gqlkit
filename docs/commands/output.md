# Output and secrets

How a generated command line prints answers. First: [Getting started](getting-started.md).

Every snippet is from [`examples/commands/output`](../../examples/commands/output), `acme-env`, an app for a project's variables (some secret) and API tokens; a test checks each.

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

You need Go 1.25 and a clone. Start the fake API and, in another terminal, build the app:

```sh
cd examples/commands/output
go run ./fakeapi/serve          # fake API on http://localhost:8094, acme-env's default host
```

```sh
cd examples/commands/output
go build -o acme-env . && export PATH="$PWD:$PATH"
```

The schema is [`fakeapi/schema.graphqls`](../../examples/commands/output/fakeapi/schema.graphqls). Hooks live in [`gen/main.go`](../../examples/commands/output/gen/main.go) (then run `go run ./gen`), the Go side in [`main.go`](../../examples/commands/output/main.go).

## Step 1 — Know the built-in formats and their defaults

A command has `-o json`, `-o table` (a table only where the answer has rows) and, with `List.Output.YAML` on, `-o yaml`, and `--json` for compact JSON; a command's `CommandOutput.Formats` narrows the list and `NoFlags` can drop `-o` or `--json`. With no `-o`, a terminal gets a table for a list and JSON otherwise, a pipe compact JSON. Rows with no plain field, lists of lists and lists of objects beside plain values print as JSON with no `-o` (`--all` too), and `-o table` is refused with exit 2 before sending where the document tells; the generator's summary hints at such a command until a hook gives it columns. `List.Output.Default.TTY` and `.Pipe` change these defaults; a command's `CommandOutput.Default` wins.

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

`--jq` needs no `jq` program. It runs once over the root field's value (`--all`: the whole list) before any format, wherever stdout goes:

```console
$ acme-env variable list --project widgets --jq '.[] | select(.secret) | .key' --json
"DB_PASSWORD"
"SIGNING_KEY"
```

An unknown format, or a `--jq` that fails whatever the answer holds, is exit 2, nothing sent: it does not parse, names an unknown function or `@format`, has an always wrong argument (`test("(")`, `1/0`), or fails over every value of a field's type (`.title | todate`). What hangs on a value (`tonumber`, a null) or an unknown type (a custom scalar, all under `--select` or `api graphql`) is exit 12 once answered. Under `-o table` a plain `--jq` result (`.[0].id`, a list of values) prints as its text, like `jq -r`: unquoted, no ages, line breaks kept (other control characters not on a terminal). Objects with every field its columns read go through these; others (counts, a renamed field) show their plain fields; with none, or none a named format's columns read, exit 12 (`output_failed`). Numbers keep every digit, sent or printed (a template prints `1.10` as `1.1`). Half an emoji prints as `\ud83d` everywhere.

## Step 2 — Change how JSON and YAML look

`Output.Pretty` indents JSON only on a terminal (`PrettyTTY`, the default), always, in a pipe too (`PrettyAlways`; not `--json` or streamed items), or never (`PrettyNever`). `Output.Unwrap` (on by default) prints the root field's value; off keeps the field's name around it. `Output.YAML` (on by default) offers `-o yaml`, a document per `--jq` result. `commandspec.Ptr` makes their pointers.

<!-- ds:block id=jsonlook-v7v4j4ud -->
**jsonLook** · [`examples/commands/output/gen/main.go:178-183`](../../examples/commands/output/gen/main.go#L178-L183)

```go
func jsonLook(m *commandgen.Model) error {
	m.Output.Pretty = commandspec.PrettyAlways
	m.Output.Unwrap = commandspec.Ptr(false)
	m.Output.YAML = commandspec.Ptr(false)
	return nil
}
```
<!-- /ds:block hash=20b2d0 -->

`acme-env` leaves this hook out. With it, `variable get` in a pipe prints:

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
{"code":"usage","message":"unknown output format; use one of json, keys, markdown, report, table","exit":2}
```

With `Unwrap` off, only JSON and YAML have the name; masks, `--all`, `--jq` and columns work on the value.

## Step 3 — Choose table columns

The generator gives a list command default columns: its item's scalar fields, or after `Model.Select` the selection's top-level scalar fields (an alias names its column), at most `Output.Table.MaxColumns` of them (8 by default). A hook sets its own with `CommandOutput.Columns`: `commandspec.Columns` takes field names (`updatedAt` is titled `UPDATED`), any jq (`.user.name`, `"P_" + .key`) or `TITLE=` before either. A cell no path can express is a Go function, `commandspec.ColumnFromFunc(title, f)`, with `f` a `func(row map[string]any) string` (an Int or Float is a `float64`; a longer number of another type, an `int` or `*big.Int`):

<!-- ds:block id=variabletable-7rmspu3p -->
**variableTable** · [`examples/commands/output/gen/main.go:102-108`](../../examples/commands/output/gen/main.go#L102-L108)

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

It must be an exported top-level function of a package the list can import (a closure, a method or one in `package main` fails generation), here [`columns`](../../examples/commands/output/columns/columns.go):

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

The generated file imports the package; only a [replaced `header` template](generator.md#templates) must list `.Imports` again.

```console
$ acme-env variable list --project widgets -o table
KEY           VALUE                    SECRET  ENVIRONMENTS
API_URL       https://api.example.com  false   production,staging
DB_PASSWORD   ••••••                   true    production
LOG_LEVEL     info                     false   production,staging
SIGNING_KEY   ••••••                   true    production
feature.beta  on                       false   staging
```

`acme-env` sets `m.Output.Table.MaxColumns = 3` in its `formats` hook ([Step 5](#step-5--add-formats-every-command-can-use)), so the runner's own tables show the first three plain fields; a hook's columns are never cut; where the request lacks their field a default table gives way to JSON. A single object is one row (a handler's or `--jq` object of objects: a row per key); `--no-headers` drops the title row. A plain value (a scalar, a list of strings) prints one per line, untitled (no `--no-headers`). Columns align by terminal width (CJK, emoji). Times print as ages (`Output.Table.Time`: `TimeRelative`, the default, `TimeLocal` or `TimeRFC3339`):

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

`CommandOutput.From` is the jq path to rows below the answer (`.rows`, `[.edges[].node]`), as in [`acme`](../../examples/commands/acme/gen/main.go)'s `todo page`. A `--select` without a field by which it, or a format, picks rows (`map(select(.live))`, `{{if .live}}`) is exit 2.

## Step 4 — Choose the fields a command prints

A command asks for its item type's scalar fields and, two levels deep, those of the objects it holds, no type twice on the way down (a chain's `next`). `Model.Select(c, "...")` sets that selection (`""` restores it), and the table's default columns with it; `--select` replaces it for one run, and a table then shows its top-level scalar fields; given empty it is exit 2. `acme-env` keeps the token out of `token list`:

<!-- ds:block id=tokens-82rkm42g -->
**tokens** · [`examples/commands/output/gen/main.go:145-154`](../../examples/commands/output/gen/main.go#L145-L154)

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

A secret field is masked here too, aliased or not ([Step 7](#step-7--mark-secret-answer-fields)).

## Step 5 — Add formats every command can use

`List.Output.Formats` names formats every command gets beside the built-ins (not `json`, `yaml` or `table`). A format is a `*commandspec.Format` of one kind:

| `Kind` | Settings | Writes |
|---|---|---|
| `FormatLines` | `Path`, jq over each item | One value per line, for `xargs`; a null prints none, a line break or zero byte in a value is exit 12. |
| `FormatTemplate` | `Text`, a Go `text/template` | Anything; the answer is `.`. Verbs and comparisons take any number: `printf "%.2f"` of 3 is `3.00`. |
| `FormatGo` | `Name` (default: the format's name), `Columns` | What a function registered with `app.Format` writes. `Columns` are the fields it reads: others may be missing (`--select`, `--jq`). |
| `FormatKeyValue` | `Key`, `Value`, `From`, `Style` | Key-value lines; see [Step 6](#step-6--give-one-command-formats-of-its-own). |
| `FormatTable` | `Columns`, `From` | A table of its own columns. |

A paged command gives every format its items, as the table gets them; only JSON and YAML print the page. A format the answer cannot fill (a `Path`, `Key`, `Value`, `From`, column or template that reads what it lacks, `.a // .b` too, a range over one object) is refused with exit 2 before sending; what only the answer tells (a `--jq` result, `c.Print` value), exit 12, as under an [`AddsFields` hook](runner.md#step-8--rewrite-the-answer-after-it-arrives). Settings of another kind fail generation. In a partial answer (exit 11) only JSON and YAML show rows that are null.

<!-- ds:block id=formats-je8ht9np -->
**formats** · [`examples/commands/output/gen/main.go:89-97`](../../examples/commands/output/gen/main.go#L89-L97)

```go
func formats(m *commandgen.Model) error {
	m.Output.Formats = map[string]*commandspec.Format{
		names.FormatKeys:     {Kind: commandspec.FormatLines, Path: ".key"},
		names.FormatReport:   {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{.key}} is seen by {{len .environments}} environment(s)\n{{end}}"},
		names.FormatMarkdown: {Kind: commandspec.FormatGo, Columns: commandspec.Columns("key", "secret", ".environments[].name")},
	}
	m.Output.Table.MaxColumns = 3
	return nil
}
```
<!-- /ds:block hash=e00cdc -->

The Go format is a `commands.Renderer`, `func(w io.Writer, data any) error`; its error is exit 12, its text not shown. `data` is the answer after `--jq`, in the runner's ordered type: marshal it and decode into yours:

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

`newApp` registers it with `app.Format(names.FormatMarkdown, markdown)` ([Step 8](#step-8--mask-every-secret-in-an-agents-mode) shows `newApp`). `App.Check` fails when a declared Go format has no renderer.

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

`CommandOutput` shapes one command's output: `Define` holds formats only it has (may redefine a built-in), `Formats` lists the names it allows, `Default` is its format when none is named, `FormatFlag` with `FormatShort` add your own flag for it beside `-o` (both naming different formats is exit 2); help, `describe`, `llms.txt` and completion show it. `variable export` prints key-value lines (`FormatKeyValue`): `Key` and `Value` are field names (`key`, `owner.name`) or any jq over each item (`"P_" + .key`), `From` a jq path to the items when they are not the answer itself, and `Style` one of five:

| Style | Writes | For |
|---|---|---|
| `KVDotenv` (default) | `KEY=value`, quoted if needed | `.env` files, `docker compose` `env_file` |
| `KVShell` | `export KEY='value'` | `eval "$(acme-env ...)"` |
| `KVPlain` | `KEY=value`, unquoted | tools that read raw lines |
| `KVJSON` | one JSON object | programs |
| `KVYAML` | `KEY: "value"` | YAML config |

<!-- ds:block id=export-m3xugqcs -->
**export** · [`examples/commands/output/gen/main.go:116-138`](../../examples/commands/output/gen/main.go#L116-L138)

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

The dotenv style quotes `hmac $alt 7`, so `docker compose` does not expand it. No pair is lost silently: a null value is `null` in `KVJSON` and `KVYAML`, empty text elsewhere, with a note on stderr; a key twice is exit 12 in those two, two lines elsewhere (readers take the last); a row that is null or has no key is exit 12, but left out of a partial answer. A key a style cannot write is exit 12, nothing printed: under `eval`, `feature.beta` is no variable name, and a crafted key could be a command. A format the command lacks is refused too:

```console
$ acme-env variable export --project widgets --environment staging -f shell
{"code":"output_failed","message":"the request was answered, but printing it failed: a row's key (field key) is not a name the shell style can write; use the json style","exit":12}
$ acme-env variable export --project widgets --environment staging -o table
{"code":"usage","message":"variable export: the format given is not one of dotenv, shell, plain, json, yaml","exit":2}
```

## Step 7 — Mark secret answer fields

`List.Secrets.Fields` names the answer fields that are secret, as `Type.field`; a misspelt one fails generation. `Secrets.When` makes one conditional: masked only where the Boolean field named beside it is true (or missing). `Secrets.Mask` is the text a masked value prints as (`••••••` by default).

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

Secret fields are masked in every format, yours too, unless `--show-secrets` is given and `--select` masks the same ones: a public namesake prints, unless both may stand at one place (an interface, a union). A command made to print them says so with `Command.Secrets = commandspec.SecretsShow` (`variable export` and `token create` above): then every format shows them, and only its table masks. `api graphql` and a custom command's `c.Print` of a value that is not a `*Result` (a raw `c.Query` answer) mask every field named like a secret one, any case or alias, and [the secrets of its answers](../choosing/commands-secrets.md#what-a-handler-prints); one made to print secrets sets `Secrets: SecretsShow`.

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

Masking happens before `--jq`, which cannot read a masked value back. A field of a masked object or row prints the mask; a key-value format whose key may be masked is exit 2, nothing sent.

## Step 8 — Mask every secret in an agent's mode

A coding agent keeps what your command line prints. `Options.MaskSecrets` is a `func() bool` the runner asks on every run; while true, every format masks every secret field, over `--show-secrets` and `SecretsShow`. `acme-env` reads `ACME_ENV_AGENT`:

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

A custom command gets real values from `Ctx.Call`, so it applies the mode itself: `Ctx.MaskSecrets()` says whether it is on, `Ctx.Mask()` is the text.

<!-- ds:block id=variablevalue-96c7vvj4 -->
**variableValue** · [`examples/commands/output/main.go:139-156`](../../examples/commands/output/main.go#L139-L156)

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

An agent whose program needs the values should run it through a command of the app (`run -- <command>`, values in the child's environment), not print them. Secret arguments and the other guarantees are in [Agents and scripts](agents.md#secrets).

## Step 9 — Keep secret answers out of your logs

The runner never logs; your `Send` may. `Command.Sensitive` marks a command whose answer holds secrets on purpose; the runner only passes it on as `Request.Sensitive`, which your `Send` must read. `acme-env` marks `variable export` and `token create` in the hooks above, and its debug log (`ACME_ENV_LOG=1`) skips their answers:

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

`Send` sees the raw answer, before any mask: this log would hold `DB_PASSWORD` from `variable list`.

## Pitfalls

- **`Secrets.Fields` names output fields as `Type.field`.** A wrong name, or a `When` that is no Boolean field of the type, fails generation. A field read through an interface counts for it and every type behind it; the root field (`Mutation.createToken`) makes the whole answer secret: one mask per row.
- **A condition is skipped where it could be faked:** an alias puts another field under its name, types behind one interface or union differ in it, or `api graphql` cannot tell the type. It is then masked on every row.
- **`--select` drops the command's columns.** The table shows its top-level scalar fields (`id user { name }` shows ID); `Model.Select` sets them.
- **A hook that changes `MaxColumns`** gets new default columns after the hooks.
- **A misspelt format name fails generation.** `Output.Default`, `CommandOutput.Default` and `Formats` are checked; `Formats` must hold a plain run's.

## Related

- [Generator reference: output formats](generator.md#output-formats) and [secrets](generator.md#secrets).
- [The runner in Go](runner.md): `Ctx.Print`, custom commands and [mount options](runner.md#mount-options).
- [Agents and scripts](agents.md#secrets).
- [`examples/commands/output`](../../examples/commands/output).
