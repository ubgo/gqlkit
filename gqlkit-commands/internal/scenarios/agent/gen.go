// Package agent is blind test 4's app for agents: commands written in Go, a
// secret one of them reads, secrets in and out, --yes everywhere, the mask
// mode.
package agent

import (
	"errors"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Lists are the app's generated packages.
func Lists() []harness.List {
	return []harness.List{{
		Config: commandgen.Config{
			Naming: commandgen.Naming{Command: commandgen.GroupVerb()},
			Flags:  map[string]commandspec.FlagSetting{commandspec.FlagYes: {Everywhere: true}},
		},
		Opts: []commandgen.Option{commandgen.Hook(hook)},
	}}
}

func hook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "gadgetry", Summary: "Widgets for agents"}
	m.Secrets.Fields = []string{"Widget.apiKey"}
	m.Paging.MaxItems = 50
	m.Add(&commandspec.Command{
		Name: "widget clone", Kind: commandspec.KindCustom, Summary: "Clone a widget",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"ID"}, DryRun: true},
		Output: &commandspec.CommandOutput{},
	})
	m.Add(&commandspec.Command{
		Name: "widget rotate-key", Kind: commandspec.KindCustom, Summary: "Rotate a widget's key with a secret reason",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"ID"}, DryRun: true, Flags: map[string]*commandspec.CustomFlag{
			"reason-stdin": {Type: commandspec.CustomFlagBool, Doc: "read the reason from stdin"},
		}},
		Output: &commandspec.CommandOutput{},
	})
	m.Add(&commandspec.Command{
		Name: "widget report", Kind: commandspec.KindCustom, Summary: "A report by kind",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{
			"kind": {Type: commandspec.CustomFlagString, Doc: "the kind", Required: true, Choices: []string{"BOLT", "NUT", "GEAR"}},
		}, DryRun: true},
		Output: &commandspec.CommandOutput{},
	})
	return errors.Join(
		m.Edit("widgets", func(c *commandspec.Command) error {
			c.Aliases = []string{"ls"}
			return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingRelay, Limit: "first", Cursor: "after", Items: "edges.node"})
		}),
		m.Edit("widget", func(c *commandspec.Command) error { return m.Positional(c, "id") }),
		m.Edit("deleteWidget", func(c *commandspec.Command) error {
			c.Confirm = &commandspec.Confirm{}
			return m.Positional(c, "id")
		}),
		m.Edit("rotateKey", func(c *commandspec.Command) error {
			c.Arg("reason").Secret = true
			return m.Rename("rotateKey", "widget rotate-key-raw")
		}),
		m.Rename("widgetsByColor", "widget by-color"),
		m.Rename("check", "check"),
	)
}
