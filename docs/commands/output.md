# Output and secrets

What a command prints, for whom, and what it must not print. The program on this page is `acme-env`, a project's variables and API tokens, in [`examples/commands/output/`](../../examples/commands/output/README.md).

## Contents

- [Before you start](#before-you-start)
- [Step 1 — Know the built-in formats](#step-1--know-the-built-in-formats)
- [Step 2 — Choose the fields](#step-2--choose-the-fields)
- [Step 3 — Choose columns and add formats](#step-3--choose-columns-and-add-formats)
- [Step 4 — Print key-value lines](#step-4--print-key-value-lines)
- [Step 5 — Mark secret answer fields](#step-5--mark-secret-answer-fields)
- [Step 6 — Mask every secret for an agent](#step-6--mask-every-secret-for-an-agent)
- [Step 7 — Keep secrets out of your logs](#step-7--keep-secrets-out-of-your-logs)
- [Pitfalls](#pitfalls)
- [Related](#related)

## Before you start

`go run ./fakeapi/serve` in the example's folder serves its fake API; `go build -o acme-env .` builds the app. The outputs below are those of a pipe.

## Step 1 — Know the built-in formats

| Where | What a command prints without `-o` |
|---|---|
| In a pipe | JSON on one line |
| On a terminal, a list | A table |
| On a terminal, anything else | Indented JSON |
| Where the hook's `Formats` leave `json` out, and it sets no `Default` | The table of a list, else the first of them |

`-o json`, `-o yaml` and `-o table` choose one; `--json` is `-o json` on one line. An answer that is a text prints as a JSON string, so a script always reads JSON.

```console
$ acme-env variable get LOG_LEVEL --project widgets
{"key":"LOG_LEVEL","value":"info","secret":false,"environments":[{"id":"e1","name":"production"},{"id":"e2","name":"staging"}]}
$ acme-env variable get LOG_LEVEL --project widgets -o yaml
key: LOG_LEVEL
value: info
secret: false
environments:
- id: e1
  name: production
- id: e2
  name: staging
$ acme-env token list -o table
ID  NAME    CREATED
t1  deploy  3d ago
t2  ci      40d ago
$ acme-env token list -o table --no-headers
t1  deploy  3d ago
t2  ci      40d ago
```

Times are ages in a table and as the server sent them everywhere else. A table nobody gave columns has the plain fields of a row, eight at most (`m.Output.Table.MaxColumns`).

## Step 2 — Choose the fields

A command asks the server for the fields it prints. `m.Select` sets them:

<!-- ds:block id=tokens-82rkm42g -->
**tokens** · [`examples/commands/output/gen/main.go:123-132`](../../examples/commands/output/gen/main.go#L123-L132)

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

`--select` replaces them for one run, and `--jq` reshapes the answer:

```console
$ acme-env token list --select 'name token'
[{"name":"deploy","token":"••••••"},{"name":"ci","token":"••••••"}]
$ acme-env variable list --project widgets --jq 'map(.key)'
["API_URL","DB_PASSWORD","LOG_LEVEL","SIGNING_KEY","feature.beta"]
$ acme-env variable list --project widgets --select 'key environments { name }' --jq '.[0]'
{"environments":[{"name":"production"},{"name":"staging"}],"key":"API_URL"}
```

An expression reads the answer alone: `$ENV`, `env`, `input` and `debug` are exit 2. Let the shell put a value in: `--jq '.[] | select(.id == "'"$ID"'")'`.

Both go with `json`, `yaml` and `table`. A table then shows the plain fields of the rows it gets, not the command's columns.

## Step 3 — Choose columns and add formats

<!-- ds:block id=formats-je8ht9np -->
**variables** · [`examples/commands/output/gen/main.go:75-86`](../../examples/commands/output/gen/main.go#L75-L86)

```go
func variables(m *commandgen.Model) error {
	return m.Edit("variables", func(c *commandspec.Command) error {
		c.Output = &commandspec.CommandOutput{
			Columns: append(commandspec.Columns("key", "value", "secret"), commandspec.ColumnFromFunc("ENVIRONMENTS", "VariableEnvironments")),
			Define: map[string]*commandspec.Format{
				"keys":     {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{.key}}\n{{end}}"},
				"markdown": {Kind: commandspec.FormatGo, Code: "VariableMarkdown"},
			},
		}
		return nil
	})
}
```
<!-- /ds:block hash=c23c90 -->

- `commandspec.Columns` takes field names (`key`), paths (`owner.name`), jq (`.tags | join(",")`) or a title and one of them (`USER=user.name`). Two paths that end alike are titled whole: `name` and `owner.name` are `NAME` and `OWNER NAME`.
- A template (`FormatTemplate`) is a Go `text/template` over the rows. A null prints as empty text, with a note on stderr, and is false in `{{if}}`.
- `ColumnFromFunc` and `FormatGo` name functions of `Code`. They get the rows with their types:

<!-- ds:block id=environments-762ckzv6 -->
**environments** · [`examples/commands/output/main.go:87-93`](../../examples/commands/output/main.go#L87-L93)

```go
func environments(row cmdlist.VariableListRow) string {
	names := make([]string, len(row.Environments))
	for i, e := range row.Environments {
		names[i] = e.Name
	}
	return strings.Join(names, ",")
}
```
<!-- /ds:block hash=e06030 -->

<!-- ds:block id=markdown-px5bxrqp -->
**markdown** · [`examples/commands/output/main.go:99-109`](../../examples/commands/output/main.go#L99-L109)

```go
func markdown(w io.Writer, rows []cmdlist.VariableListRow) error {
	if _, err := io.WriteString(w, "| Key | Secret | Environments |\n|---|---|---|\n"); err != nil {
		return err
	}
	for _, r := range rows {
		if _, err := fmt.Fprintf(w, "| `%s` | %t | %s |\n", r.Key, r.Secret, environments(r)); err != nil {
			return err
		}
	}
	return nil
}
```
<!-- /ds:block hash=5dff35 -->

A column, a path or a template that reads a field the command does not ask for fails the generation.

```console
$ acme-env variable list --project widgets -o table
KEY           VALUE                    SECRET  ENVIRONMENTS
API_URL       https://api.example.com  false   production,staging
DB_PASSWORD   ••••••                   true    production
LOG_LEVEL     info                     false   production,staging
SIGNING_KEY   ••••••                   true    production
feature.beta  on                       false   staging
$ acme-env variable list --project widgets -o keys
API_URL
DB_PASSWORD
LOG_LEVEL
SIGNING_KEY
feature.beta
$ acme-env variable list --project widgets -o markdown
| Key | Secret | Environments |
|---|---|---|
| `API_URL` | false | production,staging |
| `DB_PASSWORD` | true | production |
| `LOG_LEVEL` | false | production,staging |
| `SIGNING_KEY` | true | production |
| `feature.beta` | false | staging |
$ acme-env variable list --project widgets -o markdown --select key
{"code":"usage","message":"--select changes the fields, and the format markdown reads its own; leave the format out to get JSON","exit":2}
```

Rows that stand deeper in the answer are named with `Output.From`: a path (`rows`) or jq that makes them.

## Step 4 — Print key-value lines

<!-- ds:block id=export-m3xugqcs -->
**export** · [`examples/commands/output/gen/main.go:94-116`](../../examples/commands/output/gen/main.go#L94-L116)

```go
func export(m *commandgen.Model) error {
	pair := func(style string) *commandspec.Format {
		return &commandspec.Format{Kind: commandspec.FormatKeyValue, Key: "key", Value: "value", Style: style}
	}
	return m.Edit("exportVariables", func(c *commandspec.Command) error {
		c.Output = &commandspec.CommandOutput{
			Default:     "dotenv",
			FormatFlag:  "format",
			FormatShort: "f",
			Formats:     []string{"dotenv", "shell", "plain", "json", "yaml"},
			Define: map[string]*commandspec.Format{
				"dotenv": pair(commandspec.KVDotenv),
				"shell":  pair(commandspec.KVShell),
				"plain":  pair(commandspec.KVPlain),
				"json":   pair(commandspec.KVJSON),
				"yaml":   pair(commandspec.KVYAML),
			},
		}
		c.Secrets = commandspec.SecretsShow
		c.Sensitive = true
		return nil
	})
}
```
<!-- /ds:block hash=2c575d -->

`Default` is the format without a flag, `FormatFlag` a second name for `-o`. `Key` and `Value` are field paths in a row. The styles are `KVDotenv` (which `docker compose` reads too), `KVShell`, `KVPlain`, `KVJSON` and `KVYAML`.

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
$ acme-env variable export --project widgets --environment staging -f shell; echo "exit $?"
{"code":"output_failed","message":"the answer came, but printing it failed: a row's key (key) is not a name the shell style can write; use the json style","exit":12}
exit 12
```

A key the style cannot write is exit 12: the request was answered, and printing it failed. Nothing is printed then, and after a change the message says that it had run.

## Step 5 — Mark secret answer fields

<!-- ds:block id=secrets-zwvx2cyk -->
**secrets** · [`examples/commands/output/gen/main.go:66-70`](../../examples/commands/output/gen/main.go#L66-L70)

```go
func secrets(m *commandgen.Model) error {
	m.Secrets.Fields = []string{"Variable.value", "Token.token"}
	m.Secrets.When = map[string]string{"Variable.value": "secret"}
	return nil
}
```
<!-- /ds:block hash=c1a931 -->

A field in `Secrets.Fields` prints as `••••••` in every format, whatever its alias. `When` names a Boolean field beside it: the value is a secret only where that is not false.

```console
$ acme-env variable list --project widgets --jq 'map({key, value})'
[{"key":"API_URL","value":"https://api.example.com"},{"key":"DB_PASSWORD","value":"••••••"},{"key":"LOG_LEVEL","value":"info"},{"key":"SIGNING_KEY","value":"••••••"},{"key":"feature.beta","value":"on"}]
$ acme-env variable get DB_PASSWORD --project widgets --show-secrets --jq .value
"pg-2f9c1e"
$ acme-env token list --select 'alias: token'
[{"alias":"••••••"},{"alias":"••••••"}]
```

`--show-secrets` prints them for one run. A command that is there to hand a secret over sets `c.Secrets = commandspec.SecretsShow`, as `variable export` does; its table is masked all the same, since that is for people to look at.

In Go a secret field is a `commands.Secret`, which prints `[redacted]` however it is printed or logged ([more](runner.md#secrets-in-go)).

Another type may have a field of the same name. The generator does not guess whether that one is secret: it fails until a hook says so for each, in `Secrets.Fields` or in `Secrets.Public`, and prints the two lines to paste. `"*.value"` in `Public` is every `value` that `Fields` does not name. With that said, `--select` and `api graphql` tell the types apart.

Where a document does not tell the type, as below an interface, the name decides. A value whose `When` field was not asked for is treated as secret.

## Step 6 — Mask every secret for an agent

`Options.MaskSecrets` is a function of yours. While it returns true every secret is masked, over `--show-secrets` and over the commands that show them:

<!-- ds:block id=newapp-y2vzvm6q -->
**newApp** · [`examples/commands/output/main.go:44-52`](../../examples/commands/output/main.go#L44-L52)

```go
func newApp(getenv func(string) string, opts commands.Options) *commands.App {
	root := &cobra.Command{Use: "acme-env", Short: "Variables and API tokens of a project"}
	root.PersistentFlags().String("host", "", "API URL (also "+envHost+"; default "+defaultHost+")")
	opts.Send = sender(getenv, root)
	// The agent mode: on while ACME_ENV_AGENT=1. It masks over
	// --show-secrets and over commands that print secrets on purpose.
	opts.MaskSecrets = func() bool { return getenv(envAgent) == on }
	return cmdlist.MustMount(root, cmdlist.Code{VariableEnvironments: environments, VariableMarkdown: markdown}, opts)
}
```
<!-- /ds:block hash=3ee974 -->

```console
$ ACME_ENV_AGENT=1 acme-env variable export --project widgets --environment production
API_URL=https://api.example.com
DB_PASSWORD='••••••'
LOG_LEVEL=info
SIGNING_KEY='••••••'
```

## Step 7 — Keep secrets out of your logs

Your Sender sees real values. `Request.Sensitive` is true for every request whose answer may hold a secret, whether the command prints it, masks it or cuts it away: one that asks for a secret field, by `--select` and `api graphql` too, and one of a command with `c.Sensitive = true`:

<!-- ds:block id=loganswer-v9htv5g9 -->
**logAnswer** · [`examples/commands/output/main.go:76-82`](../../examples/commands/output/main.go#L76-L82)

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
$ ACME_ENV_LOG=1 acme-env token create --name ci --jq .name
log: token create: answer not logged (sensitive)
"ci"
```

`Request.Variables` hold secret arguments. Log the command and the document, not them.

## Pitfalls

- **A format of your own beside `--select` or `--jq`** is exit 2: it reads fields the row may no longer have.
- **A Go format that prints a `Secret` as it is** prints `[redacted]`, also for a value that is not secret in that row. Use `row.Value.Reveal()` there: the rows are masked before your function gets them, so where the run hides the value that text is the mask.
- **Half of an emoji in an answer** (a broken surrogate pair) prints as U+FFFD, since no output format can carry it.

## Related

- [Which output for whom?](../choosing/commands-output.md)
- [How to handle secrets](../choosing/commands-secrets.md): arguments, tokens, errors, logs.
- [The library's flags](flags.md)
