// Package shape holds everything that shapes the shop's generated
// commands: the generator config, the filters, the hooks and the template
// gen/main.go hands to commandgen, and the confirmation check the
// generated code calls at run time. It lives outside gen/ for that last
// reason: the generated code can only refer to a function of a package it
// can import.
package shape

import (
	"path/filepath"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// Where the generator reads and writes, relative to the example's folder.
const (
	// SchemaFile is the shop API's schema.
	SchemaFile = "schema/shop.graphqls"
	// OutputDir is the folder of the generated command list.
	OutputDir = "cmdlist"
	// Package is the generated code's Go package.
	Package = "cmdlist"
)

// Config is the shop's generator config; root is the example's folder.
// ds:def id=shaping-config-3jqv66x8
func Config(root string) commandgen.Config {
	return commandgen.Config{
		Schema:  []string{filepath.Join(root, SchemaFile)},
		Output:  filepath.Join(root, OutputDir),
		Package: Package,
		Naming: commandgen.Naming{
			// "widget create", "widget list": the noun is the group.
			Command: commandgen.GroupVerb(),
			// --price_cents: the flag style of the shell scripts that
			// already call the shop's older tool.
			Flag: snakeCase,
		},
		InputObjects: commandgen.InputObjects{
			// Two levels: --width and --height of input.size get flags
			// too, not only the whole --input_json.
			Flatten: commandspec.Ptr(2),
			// --input_json, in the same style as the field flags.
			WholeFlag: "<arg>_json",
		},
	}
}

// snakeCase is Naming.Flag: priceCents is price_cents. The generator calls
// it on each dash-separated part of a name.
func snakeCase(name string) string {
	return strings.ReplaceAll(commandspec.Kebab(name), "-", "_")
}

// Options are the shop's filters, hooks and template, in the order they
// run.
// ds:def id=shaping-options-y7es6nwr
func Options() []commandgen.Option {
	return []commandgen.Option{
		commandgen.FilterArgs(dropProxyArgs),
		commandgen.FilterFields(dropStaffFields),
		commandgen.Hook(App),
		commandgen.Hook(Names),
		commandgen.Hook(Positions),
		commandgen.Hook(Safety),
		commandgen.Hook(Trim),
		commandgen.Hook(Documents),
		commandgen.Templates(CommandsMarkdown),
		commandgen.RequireHelp(),
	}
}

// dropProxyArgs drops traceId: the shop's proxy sets it, nobody types it.
// ds:def id=shaping-dropproxyargs-dunbngwb
func dropProxyArgs(_ *commandgen.Operation, arg *ast.ArgumentDefinition) bool {
	return arg.Name != "traceId"
}

// dropStaffFields keeps staff-only fields out of the default selection and
// table columns; --select can still ask for them.
// ds:def id=shaping-dropstafffields-zu3qbrdd
func dropStaffFields(typ *ast.Definition, field *ast.FieldDefinition) bool {
	return typ.Name != "Widget" || field.Name != "internalCostCents"
}

// App names the app and says what each group is for, in help, describe
// and llms.txt.
func App(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "shop", Summary: "Widgets of the shop API"}
	m.GroupSummaries = map[string]string{"widget": "List, read and change widgets", "report": "Reports on the shop"}
	return nil
}
