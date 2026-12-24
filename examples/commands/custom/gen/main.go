// Command gen writes the widgets commands (package cmdlist) from
// ../schema.graphqls. Run it from examples/commands/custom with `go run ./gen`
// (task examples:commands:custom:generate) after changing this file or the
// schema.
//
// It shows where an app's own Go goes in: values the app gives (Fill), a
// question with a word from the app, a table column, a wrapper, commands
// written in Go, and documents of the app's own.
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// helperFields are root fields the app's Go asks for, not commands.
var helperFields = []string{"currentAccessKey", "me", "workspace", "projectBySlug"}

func main() {
	sum, err := commandgen.Generate(config("."), options()...)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
	fmt.Print(sum.Text())
}

// config is the generator config; root is the examples/commands/custom folder.
// ds:def id=custom-config-flags1 span=+16
func config(root string) commandgen.Config {
	return commandgen.Config{
		Schema:  []string{filepath.Join(root, "schema.graphqls")},
		Output:  filepath.Join(root, "cmdlist"),
		Package: "cmdlist",
		Naming:  commandgen.Naming{Command: commandgen.GroupVerb()},
		Flags: map[string]commandspec.FlagSetting{
			commandspec.FlagDryRun: {Short: "n"}, // -n as well as --dry-run
			commandspec.FlagJSON:   {Off: true},  // -o json is enough
			// A script passes -y to every command: it answers where one asks
			// and does nothing elsewhere.
			commandspec.FlagYes: {Short: "y", Everywhere: true},
		},
	}
}

// options are the filter and the hooks, in the order they run.
func options() []commandgen.Option {
	return []commandgen.Option{
		commandgen.Filter(func(op *commandgen.Operation) bool { return !slices.Contains(helperFields, op.Name) }),
		commandgen.Hook(names),
		commandgen.Hook(fills),
		commandgen.Hook(secrets),
		commandgen.Hook(aroundDelete),
		commandgen.Hook(ownCommands),
	}
}

// names names the program and the commands, and takes ids as words.
func names(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "widgets", Summary: "Widgets of a workspace"}
	return errors.Join(
		m.Rename("paintWidget", "widget paint"),
		m.Rename("renameWidget", "widget rename"),
		m.Rename("setWidgetKey", "widget set-key"),
		m.Rename("widgetKey", "widget key"),
		m.Positional(m.Field("widget"), "id"),
		m.Positional(m.Field("widgetKey"), "id"),
		m.Positional(m.Field("deleteWidget"), "id"),
		m.Positional(m.Field("setWidgetKey"), "id"),
		m.Positional(m.Field("exportWidget"), "id"),
		m.Positional(m.Field("paintWidget"), "id", "color"),
		m.Positional(m.Field("renameWidget"), "id", "name"),
	)
}

// fills says which arguments the app gives, and declares what its Go asks the
// API to find them.
// ds:def id=custom-fills-2eh3k3t4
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

// secrets marks the signing key, as an argument and in the answer. widget key
// is there to print it.
// ds:def id=custom-secrets-ndnsgb3a
func secrets(m *commandgen.Model) error {
	m.Secrets.Fields = []string{"WidgetKey.key"}
	m.Field("widgetKey").Secrets = commandspec.SecretsShow
	return m.Edit("setWidgetKey", func(c *commandspec.Command) error {
		c.Arg("key").Secret = true
		return nil
	})
}

// aroundDelete asks before a widget is deleted, naming the workspace, and runs
// the app's Go around the request. widget list gets a column made in Go.
// ds:def id=custom-around-84v74mxr
func aroundDelete(m *commandgen.Model) error {
	remove, list := m.Field("deleteWidget"), m.Field("widgets")
	remove.Confirm = &commandspec.Confirm{
		Message: "Delete widget {id} of {workspace}?",
		With:    map[string]string{"workspace": "WorkspaceTitle"},
	}
	remove.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap, Code: "AroundDelete"}
	list.Output = &commandspec.CommandOutput{
		Columns: append(commandspec.Columns("id", "name", "color"), commandspec.ColumnFromFunc("WEB", "WidgetURL")),
	}
	// A refused change is told from the answer's userErrors (main.go), which
	// --select could leave out.
	m.Field("renameWidget").NoFlags = []string{commandspec.FlagSelect}
	return nil
}

// ownCommands declares the commands written in Go.
// ds:def id=custom-own-qatb5sd9
func ownCommands(m *commandgen.Model) error {
	m.Add(&commandspec.Command{
		Name: "whereami", Summary: "Show the workspace and project in use",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd},
		Output: &commandspec.CommandOutput{Columns: commandspec.Columns("workspace", "workspaceName", "project")},
	})
	m.Add(&commandspec.Command{
		Name: "widget exists", Summary: "Exit 0 when the widget exists, 5 when it does not; print nothing",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"ID"}},
	})
	m.Add(&commandspec.Command{
		Name: "widget rotate-key", Summary: "Set a new signing key on a widget, asking first",
		Custom: &commandspec.CustomSpec{
			Mode: commandspec.ModeAdd, Positional: []string{"ID"}, Asks: true, DryRun: true,
			Flags: map[string]*commandspec.CustomFlag{
				"key-stdin": {Type: commandspec.CustomFlagBool, Doc: "read the new key from stdin"},
			},
		},
		Output: &commandspec.CommandOutput{},
	})
	m.Add(&commandspec.Command{
		Name: "widget env", Summary: "Print a widget's key as a line for the shell",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"ID"}},
	})
	m.Add(&commandspec.Command{
		Name: "exec", Summary: "Run a program with a widget's key in WIDGET_KEY",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"ID"}, Passthrough: true},
	})
	return nil
}
