// Package code is blind test 9's app of what the app's own Go gets: answers in
// part, numbers with their digits, and every way a handler ends.
package code

import (
	"errors"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Lists are the app, and its wipe where --yes is called --force.
func Lists() []harness.List {
	cfg := hooks.Config(1, map[string]string{"BigInt": commandspec.ArgInt, "DateTime": commandspec.ArgTime, "JSON": commandspec.ArgJSON})
	force := cfg
	force.Flags = map[string]commandspec.FlagSetting{commandspec.FlagYes: {Name: "force"}}
	return []harness.List{
		{Config: cfg, Opts: []commandgen.Option{commandgen.Hook(hook), commandgen.Hook(added)}},
		{Dir: "cmdlist_force", Config: force, Opts: []commandgen.Option{
			commandgen.Filter(func(op *commandgen.Operation) bool { return op.Name == "wipe" }),
			commandgen.Hook(func(m *commandgen.Model) error {
				m.App.Name = "code"
				m.Field("wipe").Confirm = &commandspec.Confirm{Message: "Wipe {org}?"}
				return nil
			}),
		}},
	}
}

func hook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "code", Summary: "What the app's own code gets"}
	m.Secrets.Fields = []string{"User.token"}
	m.Groups = map[string][]string{"part": {"p"}}
	errs := append(hooks.Renames(m, map[string]string{
		"me": "me", "widget": "widget show", "gadget": "gadget show", "gadgets": "gadget list", "one": "one", "rows": "row list", "parts": "part list", "users": "user list", "drop": "drop", "del": "del",
		"wipe": "wipe", "createProduct": "product create", "deleteProduct": "product delete", "file": "file",
	}), m.FillAll("org", "OrgID"), m.Fill(m.Field("file"), "d.org", "OrgID"),
		m.Document("Myself", "{ me { id } }"), m.Document("RowIDs", "{ rows { id } }"),
		m.Page(m.Field("parts"), commandspec.PagingSpec{Style: commandspec.PagingRelay, Limit: "first", Cursor: "after", Items: "nodes"}),
		m.Page(m.Field("users"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset"}),
		hooks.Define(m, "free", commandspec.Format{Kind: commandspec.FormatGo, Code: "FreeRows"}, "rows"),
		hooks.Define(m, "kv", hooks.Pairs(commandspec.KVJSON, "id", "name"), "users"),
	)
	for _, c := range m.Commands {
		if a := c.Arg("org"); a != nil {
			a.Flag = "org"
		}
	}
	m.Field("wipe").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
	m.Field("wipe").Confirm = &commandspec.Confirm{Message: "Wipe {org}?"}
	m.Field("createProduct").Output = &commandspec.CommandOutput{Columns: commandspec.Columns(".product.id")}
	return errors.Join(errs...)
}

// added are the commands of the app's own Go.
func added(m *commandgen.Model) error {
	org := map[string]*commandspec.CustomFlag{"org": {Type: commandspec.CustomFlagString, Doc: "organization"}}
	for name, spec := range map[string]commandspec.CustomSpec{
		"stats": {Flags: org}, "sweep": {Flags: org, DryRun: true}, "discard": {}, "again": {}, "file-as": {Positional: []string{"VALUE"}, Flags: org}, "fail": {Positional: []string{"ERROR"}},
	} {
		hooks.Add(m, name, "Run "+name, spec)
		if name != "file-as" && name != "fail" {
			m.Command(name).Output = &commandspec.CommandOutput{}
		}
	}
	return nil
}
