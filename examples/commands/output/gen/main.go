// Command gen writes acme-env's command list (package cmdlist) from the
// fake API's schema. Run it from examples/commands/output with
// `go run ./gen` after changing this file or the schema.
//
// Every hook here is about output: which fields are secret, the formats
// every command has, one command's own formats, table columns (one
// computed by a Go function), the fields a command prints by default and
// the commands whose answers hold secrets on purpose.
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"examples/commands/output/columns"
	"examples/commands/output/fakeapi"
	"examples/commands/output/names"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

func main() {
	sum, err := commandgen.Generate(config("."), options()...)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
	fmt.Print(sum.Text())
}

// config is acme-env's generator config; root is the example's folder.
func config(root string) commandgen.Config {
	return commandgen.Config{
		Schema:  []string{filepath.Join(root, fakeapi.SchemaFile)},
		Output:  filepath.Join(root, "cmdlist"),
		Package: "cmdlist",
		Scalars: map[string]string{"DateTime": commandspec.ArgTime},
		Naming:  commandgen.Naming{Command: commandgen.GroupVerb()},
	}
}

// options are acme-env's hooks, in the order they run.
func options() []commandgen.Option {
	return []commandgen.Option{
		commandgen.Hook(rename),
		commandgen.Hook(secrets),
		commandgen.Hook(formats),
		commandgen.Hook(variableTable),
		commandgen.Hook(export),
		commandgen.Hook(tokens),
		commandgen.Hook(valueCommand),
	}
}

// rename names every command, so the names in package names are the
// generated ones.
func rename(m *commandgen.Model) error {
	m.App = commandspec.App{Name: names.AppName, Summary: "Variables and API tokens of a project"}
	var errs []error
	for field, name := range map[string]string{
		"variables": names.CommandVariableList, "variable": names.CommandVariableGet,
		"exportVariables": names.CommandVariableExport, "tokens": names.CommandTokenList,
		"createToken": names.CommandTokenCreate,
	} {
		errs = append(errs, m.Rename(field, name))
	}
	errs = append(errs, m.Edit("variable", func(c *commandspec.Command) error { return m.Positional(c, "key") }))
	return errors.Join(errs...)
}

// secrets names the answer fields that are secret. A variable's value is
// secret only where its own secret field is true; a token always is.
// ds:def id=secrets-zwvx2cyk
func secrets(m *commandgen.Model) error {
	m.Secrets.Fields = []string{"Variable.value", "Token.token"}
	m.Secrets.When = map[string]string{"Variable.value": "secret"}
	return nil
}

// formats adds formats every command has: one key per line for xargs, a
// sentence per variable from a template, and a Markdown table written in
// Go (main.go registers it with app.Format), with the fields it reads in
// Columns: an answer without one is refused. It also caps the columns a
// table makes up by itself.
// ds:def id=formats-je8ht9np
func formats(m *commandgen.Model) error {
	m.Output.Formats = map[string]*commandspec.Format{
		names.FormatKeys:     {Kind: commandspec.FormatLines, Path: ".key"},
		names.FormatReport:   {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{.key}} is seen by {{len .environments}} environment(s)\n{{end}}"},
		names.FormatMarkdown: {Kind: commandspec.FormatGo, Columns: commandspec.Columns("key", "secret", ".environments[].name")},
	}
	m.Output.Table.MaxColumns = 3
	return nil
}

// variableTable sets variable list's columns: three fields and one cell
// computed by a Go function from the row.
// ds:def id=variabletable-7rmspu3p
func variableTable(m *commandgen.Model) error {
	return m.Edit("variables", func(c *commandspec.Command) error {
		cols := commandspec.Columns("key", "value", "secret")
		c.Output.Columns = append(cols, commandspec.ColumnFromFunc("ENVIRONMENTS", columns.Environments))
		return nil
	})
}

// export makes variable export print key-value lines: dotenv by default,
// shell, plain, and json and yaml redefined for this command only. Its
// values print for real (it exists to hand them over), it takes
// --format/-f beside -o, and Sensitive asks the app's sender not to log
// the answer.
// ds:def id=export-m3xugqcs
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

// tokens keeps the token itself out of token list's default fields (it is
// fetched only when --select asks for it, and then masked), and lets
// token create print the new token, which is shown only once. The table's
// default columns follow the selection.
// ds:def id=tokens-82rkm42g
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

// valueCommand declares variable value, written in Go in main.go: the bare
// value of one variable, for VAR=$(acme-env variable value KEY).
func valueCommand(m *commandgen.Model) error {
	m.Add(&commandspec.Command{
		Name: names.CommandVariableValue, Kind: commandspec.KindCustom,
		Summary:  "Print one variable's value, bare",
		Doc:      "Prints the value alone, for a shell variable. In the agent mode (ACME_ENV_AGENT=1) a secret value prints as the mask.",
		Examples: []string{"acme-env variable value API_URL --project widgets"},
		Custom: &commandspec.CustomSpec{
			Mode:       commandspec.ModeAdd,
			Positional: []string{"key"},
			Flags:      map[string]*commandspec.CustomFlag{"project": {Type: commandspec.CustomFlagString, Doc: "the project"}},
		},
	})
	return nil
}

// jsonLook is not one of acme-env's hooks: gen's test adds it to show what
// the list-wide JSON settings change. Pretty always indents (even in a
// pipe), Unwrap off keeps the root field's name around the answer, and
// YAML off removes -o yaml.
// ds:def id=jsonlook-v7v4j4ud
func jsonLook(m *commandgen.Model) error {
	m.Output.Pretty = commandspec.PrettyAlways
	m.Output.Unwrap = commandspec.Ptr(false)
	m.Output.YAML = commandspec.Ptr(false)
	return nil
}
