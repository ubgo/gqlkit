// Command gen writes the widgets command list (package cmdlist) from
// ../schema.graphqls. Run it from examples/commands/custom with
// `go run ./gen` (task examples:commands:custom:generate) after changing
// this file or the schema.
//
// It shows the generator side of values, list lookups and every Go
// extension point: values with a flag, a default and a fallback query; a
// value the app answers in Go; a list lookup that turns a project slug
// into its id; commands added, replaced and wrapped in Go; hooks before
// and after each request, one of them seeing real secrets.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"examples/commands/custom/names"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// helperFields are root fields the app uses for lookups, not commands.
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
func config(root string) commandgen.Config {
	return commandgen.Config{
		Schema:  []string{filepath.Join(root, "schema.graphqls")},
		Output:  filepath.Join(root, "cmdlist"),
		Package: "cmdlist",
		Naming:  commandgen.Naming{Command: commandgen.GroupVerb()},
		// The app's Mount settings, so llms.txt names the flags as the
		// app mounts them.
		Flags:       names.Flags,
		ClashPrefix: names.ClashPrefix,
	}
}

// options are the filter and the hooks, in the order they run.
func options() []commandgen.Option {
	return []commandgen.Option{
		commandgen.Filter(func(op *commandgen.Operation) bool { return !slices.Contains(helperFields, op.Name) }),
		commandgen.Hook(app),
		commandgen.Hook(values),
		commandgen.Hook(lookups),
		commandgen.Hook(shapes),
		commandgen.Hook(extensions),
		commandgen.Hook(custom),
	}
}

// app names the program for help, describe and llms.txt.
func app(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "widgets", Summary: "Widgets of a workspace"}
	return nil
}

// values fills workspaceId into every command that takes it and paintedBy
// from the signed-in user. The workspace has a flag and a fallback query;
// the project slug has a flag and a default; me has no flag and is
// answered by the app's Options.Value.
// ds:def id=custom-values-2eh3k3t4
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

// lookups turns --project (a slug) into the project id widgets needs. The
// id can still be given with --project-id, which help does not list.
// ds:def id=custom-lookups-84v74mxr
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

// shapes names the three mutations GroupVerb cannot name well, makes ids
// positional and the new key a secret argument.
func shapes(m *commandgen.Model) error {
	if err := m.Rename("paintWidget", "widget paint"); err != nil {
		return err
	}
	if err := m.Rename("renameWidget", names.CommandRename); err != nil {
		return err
	}
	if err := m.Rename("setWidgetKey", names.CommandSetKey); err != nil {
		return err
	}
	for _, field := range []string{"widget", "deleteWidget", "setWidgetKey", "exportWidget"} {
		if err := m.Positional(m.Field(field), "id"); err != nil {
			return err
		}
	}
	if err := m.Positional(m.Field("paintWidget"), "id", "color"); err != nil {
		return err
	}
	if err := m.Positional(m.Field("renameWidget"), "id", "name"); err != nil {
		return err
	}
	return m.Edit("setWidgetKey", func(c *commandspec.Command) error {
		c.Arg("key").Secret = true
		return nil
	})
}

// extensions hands two generated commands to Go and switches the hooks on.
// ds:def id=custom-extensions-ndnsgb3a
func extensions(m *commandgen.Model) error {
	if err := m.Edit("widget", func(c *commandspec.Command) error {
		c.Name, c.Summary = names.CommandShow, "Show a widget with its web address"
		c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeReplace}
		return nil
	}); err != nil {
		return err
	}
	if err := m.Edit("deleteWidget", func(c *commandspec.Command) error {
		c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
		return nil
	}); err != nil {
		return err
	}
	// The hook refused reads userErrors, so widget rename has no --select.
	m.Field("renameWidget").NoFlags = []string{commandspec.FlagSelect}
	m.Hooks.Before = []commandspec.HookRef{
		{Hook: names.HookAudit, Commands: []string{"*"}},
		{Hook: names.HookCheckKey, Commands: []string{names.CommandSetKey}},
	}
	m.Hooks.After = []commandspec.HookRef{
		{Hook: names.HookSpelling, Commands: []string{"widget *"}},
		{Hook: names.HookRefused, Commands: []string{names.CommandRename}},
	}
	return nil
}

// custom declares the commands written in Go.
// ds:def id=custom-custom-qatb5sd9
func custom(m *commandgen.Model) error {
	m.Add(&commandspec.Command{
		Name: names.CommandWhereami, Kind: commandspec.KindCustom,
		Summary: "Show the workspace and project, and where each came from",
		Values:  []string{names.ValueWorkspace, names.ValueProject},
		Custom:  &commandspec.CustomSpec{Mode: commandspec.ModeAdd},
	})
	m.Add(&commandspec.Command{
		Name: names.CommandExists, Kind: commandspec.KindCustom,
		Summary: "Exit 0 when the widget exists, 5 when it does not; print nothing",
		Values:  []string{names.ValueWorkspace},
		Custom:  &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"id"}},
	})
	m.Add(&commandspec.Command{
		Name: names.CommandRotateKey, Kind: commandspec.KindCustom,
		Summary: "Set a new signing key on a widget, asking first",
		Values:  []string{names.ValueWorkspace},
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"id"}, Flags: map[string]*commandspec.CustomFlag{
			names.FlagKeyStdin: {Type: commandspec.CustomFlagBool, Doc: "read the new key from stdin"},
		}},
	})
	m.Add(&commandspec.Command{
		Name: names.CommandExec, Kind: commandspec.KindCustom,
		Summary: "Run a program with WIDGETS_WORKSPACE and WIDGETS_PROJECT set",
		Values:  []string{names.ValueWorkspace, names.ValueProject},
		Custom:  &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Passthrough: true},
	})
	return nil
}
