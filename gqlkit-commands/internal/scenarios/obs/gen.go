// Package obs is blind test 8's observatory: every paging style, a site the key
// knows, a dome by its name, settings as a file and secrets of three kinds.
package obs

import (
	"errors"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// Lists are the observatory, and two of its commands where --yes is on every
// one.
func Lists() []harness.List {
	cfg := hooks.Config(1, map[string]string{"DateTime": commandspec.ArgTime, "Date": commandspec.ArgTime, "JSON": commandspec.ArgJSON})
	cfg.Flags = map[string]commandspec.FlagSetting{commandspec.FlagDryRun: {Short: "n"}}
	every := cfg
	every.Flags = map[string]commandspec.FlagSetting{commandspec.FlagDryRun: {Short: "n"}, commandspec.FlagYes: {Everywhere: true}}
	return []harness.List{
		{Config: cfg, Opts: []commandgen.Option{
			commandgen.FilterFields(func(t *ast.Definition, f *ast.FieldDefinition) bool {
				return t.Name != "Telescope" || f.Name != "serial"
			}),
			commandgen.Hook(settings), commandgen.Hook(names), commandgen.Hook(values), commandgen.Hook(arguments), commandgen.Hook(paging), commandgen.Hook(outputs), commandgen.Hook(added),
		}},
		{Dir: "cmdlist_every", Config: every, Opts: []commandgen.Option{
			commandgen.Filter(func(op *commandgen.Operation) bool { return op.Name == "telescopes" || op.Name == "me" }),
			commandgen.Hook(func(m *commandgen.Model) error { m.App.Name = "obs"; return nil }),
		}},
	}
}

func settings(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "obs", Summary: "Telescopes, nights and proposals"}
	m.Errors = commandspec.Errors{
		Segment: map[string]int{"NOT_FOUND": commandspec.ExitNotFound, "CONFLICT": commandspec.ExitConflict}, Prefix: map[string]int{"auth.": commandspec.ExitUnauthenticated},
		Exact: map[string]int{"dome.closed": 70}, Exits: map[string]string{"70": "dome_closed"},
	}
	m.Groups = map[string][]string{"telescope": {"scope", "t"}, "target": {"tg"}}
	m.Flags.Lists.Comma = commandspec.CommaAll
	m.Paging.PageSize, m.Paging.MaxItems = 10, 40
	m.Secrets.Fields = []string{"Setting.value", "Credential.token", "Credential.codes", "Telescope.accessKey"}
	m.Secrets.When = map[string]string{"Setting.value": "secret"}
	m.Output.Table.MaxColumns = 6
	return nil
}

func names(m *commandgen.Model) error {
	m.Field("telescopes").Aliases = []string{"ls"}
	m.Field("domeByName").Hidden = true
	return errors.Join(hooks.Renames(m, map[string]string{
		"me": "whoami", "sky": "weather", "usageReport": "report usage", "approveProposal": "proposal approve", "submitProposal": "proposal submit",
		"openNight": "night open", "closeNight": "night close", "moveTelescope": "telescope move", "importCatalog": "catalog import",
		"revokeCredentials": "credential revoke", "currentSite": "site show", "domeByName": "dome find", "tagFrame": "frame tag",
	})...)
}

// values fills every siteId, which the API's key knows, and a dome from its
// name in the app's --dome.
func values(m *commandgen.Model) error {
	m.RootFlags = []string{"dome"}
	if err := errors.Join(
		m.FillAll("siteId", "SiteID"), m.Fill(m.Field("moveTelescope"), "domeId", "DomeID"), m.Document("CurrentSite", "query { currentSite { id } }"),
		m.Document("DomeByName", "query($site: ID!, $dome: String!) { domeByName(siteId: $site, name: $dome) { id } }"),
	); err != nil {
		return err
	}
	for _, c := range m.Commands {
		if a := c.Arg("siteId"); a != nil {
			a.Flag, a.Short, a.Doc = "site", "s", "site id"
		}
	}
	m.Field("moveTelescope").Arg("domeId").Flag = "dome-id"
	return nil
}

func arguments(m *commandgen.Model) error {
	var errs []error
	for field, words := range map[string][]string{
		"telescope": {"id"}, "night": {"id"}, "target": {"id"}, "deleteTarget": {"id"}, "updateTarget": {"id"}, "openNight": {"id"}, "closeNight": {"id"},
		"setSetting": {"key"}, "deleteSettings": {"keys..."}, "approveProposal": {"id"}, "revokeCredentials": {"ids..."}, "createCredential": {"label"},
		"tagFrame": {"id"}, "moveTelescope": {"id"},
	} {
		errs = append(errs, m.Positional(m.Field(field), words...))
	}
	m.Field("setSetting").Arg("value").Secret = true
	m.Field("login").Arg("input.pin").Secret = true
	m.Field("deleteTarget").Confirm = &commandspec.Confirm{Message: "Delete target {id} for good?", If: "Forced"}
	m.Field("deleteSettings").Confirm = &commandspec.Confirm{Message: "Delete {keys}?"}
	m.Field("revokeCredentials").Confirm = &commandspec.Confirm{Message: "Revoke {ids}?", If: "Several"}
	m.Field("approveProposal").Arg("dryRun").Invert = &commandspec.Invert{Flag: "commit"}
	c := m.Field("importCatalog")
	c.Arg("content").File, c.Arg("mode").Bool = true, &commandspec.BoolMap{Flag: "replace", True: "replace", False: "merge"}
	return errors.Join(errs...)
}

func paging(m *commandgen.Model) error {
	return errors.Join(
		m.Page(m.Field("targets"), commandspec.PagingSpec{Style: commandspec.PagingRelay, Limit: "first", Cursor: "after", Items: "edges.node", Max: 25}),
		m.Page(m.Field("frames"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "limit", Cursor: "after", Next: "nextCursor", Items: "items"}),
		m.Page(m.Field("logs"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset"}),
		m.Page(m.Field("proposals"), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Limit: "perPage", TotalPages: "totalPages", Items: "rows"}),
	)
}

func outputs(m *commandgen.Model) error {
	m.Field("telescopes").Output = &commandspec.CommandOutput{Columns: append(commandspec.Columns("id", "name", "OWNER=.owner.name", "installedOn"), commandspec.ColumnFromFunc("DOME", "Dome"))}
	m.Field("usageReport").Output = &commandspec.CommandOutput{From: ".rows", Columns: commandspec.Columns("band", "nights", "hours")}
	m.Field("settings").Output = &commandspec.CommandOutput{
		Default: "env", FormatFlag: "format", FormatShort: "f",
		Define: hooks.KeyValues(map[string]string{"env": "", "json": commandspec.KVJSON}),
	}
	m.Field("createCredential").Secrets, m.Field("createCredential").Sensitive = commandspec.SecretsShow, true
	return errors.Join(
		hooks.Define(m, "ids", *hooks.IDs(), "telescopes", "targets", "frames", "proposals"),
		hooks.Define(m, "card", commandspec.Format{Kind: commandspec.FormatGo, Code: "Card"}, "telescopes"),
		hooks.Define(m, "line", hooks.Template("{{range .}}{{.id}}={{.name}}\n{{end}}"), "telescopes"),
		m.Select(m.Field("people"), "id name email"),
	)
}

func added(m *commandgen.Model) error {
	for name, spec := range map[string]commandspec.CustomSpec{
		"stats": {DryRun: true, Flags: map[string]*commandspec.CustomFlag{
			"deep": {Type: commandspec.CustomFlagBool, Doc: "count targets too"}, "min": {Type: commandspec.CustomFlagInt, Doc: "least", Short: "m"}, "only": {Type: commandspec.CustomFlagList, Doc: "names"},
		}},
		"credential rotate": {Asks: true, Positional: []string{"ID"}, Flags: map[string]*commandspec.CustomFlag{"key-stdin": {Type: commandspec.CustomFlagBool, Doc: "key from stdin"}}},
		"raw":               {},
	} {
		hooks.Add(m, name, "Run "+name, spec).Output = &commandspec.CommandOutput{}
	}
	m.Field("closeNight").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
	return nil
}
