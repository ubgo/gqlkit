// Command gen writes acme-env's commands (package cmdlist) from the
// fake API's schema. Run it from examples/commands/output with
// `go run ./gen` after changing this file or the schema.
//
// Every hook here is about output: which fields are secret, the columns and
// formats of a command (one of each made by the app's Go), the fields it asks
// for, and the commands whose answers hold secrets on purpose.
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"examples/commands/output/fakeapi"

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
		commandgen.Hook(variables),
		commandgen.Hook(export),
		commandgen.Hook(tokens),
	}
}

// rename names the app and its commands.
func rename(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "acme-env", Summary: "Variables and API tokens of a project"}
	m.Output.Table.MaxColumns = 3 // of a table nobody gave columns
	return errors.Join(
		m.Rename("exportVariables", "variable export"),
		m.Positional(m.Field("variable"), "key"),
	)
}

// secrets names the answer fields that are secret. A variable's value is
// secret only where its own secret field is true; a token always is.
// ds:def id=secrets-zwvx2cyk
func secrets(m *commandgen.Model) error {
	m.Secrets.Fields = []string{"Variable.value", "Token.token"}
	m.Secrets.When = map[string]string{"Variable.value": "secret"}
	return nil
}

// variables sets the table columns of variable list, one of them made in Go,
// and gives it two formats more: a template and a function (main.go).
// ds:def id=formats-je8ht9np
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
