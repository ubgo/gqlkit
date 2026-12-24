package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// The observatory's hidden values: a telescope's key, a setting, what a
// credential holds, and the words a person types.
const (
	round8Scope   = "larch-meadow"
	round8Setting = "copper-lantern"
	round8Robot   = "willow-harbour"
	round8Code    = "pebble-orchid"
	round8Fresh   = "thistle-barn"
	round8Typed   = "saffron-kettle"
)

// round8ObsScenarios are obs: tester A's app for the upgrade, as its last
// release's generator settings run on this one.
func round8ObsScenarios() []*scenario {
	return []*scenario{{
		name: "round8-obs", app: "obs",
		cfg: commandgen.Config{
			Scalars: map[string]string{"DateTime": commandspec.ArgTime, "Date": commandspec.ArgTime, "JSON": commandspec.ArgJSON},
			Naming:  commandgen.Naming{Command: commandgen.GroupVerb()},
		},
		opts: []commandgen.Option{
			commandgen.FilterFields(func(t *ast.Definition, f *ast.FieldDefinition) bool {
				return t.Name != "Telescope" || f.Name != "serial"
			}),
			commandgen.Hook(round8ObsSettings), commandgen.Hook(round8ObsNames), commandgen.Hook(round8ObsValues), commandgen.Hook(round8ObsArguments),
			commandgen.Hook(round8ObsPaging), commandgen.Hook(round8ObsOutput), commandgen.Hook(round8ObsCustom),
		},
		flags: map[string]FlagName{commandspec.FlagDryRun: {Short: "n"}},
		root: func(root *cobra.Command) {
			root.PersistentFlags().String("host", "", "API address")
		},
		edit: func(l *commandspec.List) {
			l.Command("target delete").Confirm.If = func(vars map[string]any) bool { force, _ := vars["force"].(bool); return force }
			c := l.Command("telescope list")
			c.Output.Columns = append(c.Output.Columns, commandspec.ColumnFromFunc("DOME", func(row map[string]any) string {
				d, _ := row["dome"].(map[string]any)
				return fmt.Sprintf("%v (%v m)", d["name"], d["heightM"])
			}))
		},
		options:    round8ObsOptions,
		setup:      round8ObsSetup,
		resolve:    round8ObsResolve,
		inSecrets:  map[string]string{"typed": round8Typed},
		outSecrets: map[string]string{"scope": round8Scope, "setting": round8Setting, "robot": round8Robot, "code": round8Code, "fresh": round8Fresh},
		token:      "tok-sentinel-r8o",
		steps:      round8ObsSteps(),
	}}
}

func round8ObsSettings(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "obs", Summary: "Telescopes, nights and proposals"}
	m.Errors.Segment = map[string]int{"NOT_FOUND": commandspec.ExitNotFound, "CONFLICT": commandspec.ExitConflict}
	m.Errors.Prefix = map[string]int{"auth.": commandspec.ExitUnauthenticated}
	m.Errors.Exact = map[string]int{"dome.closed": 70}
	m.Errors.Exits = map[string]string{"70": "dome_closed"}
	m.Errors.Messages = map[string]string{"dome.closed": "the dome is closed: {message}"}
	m.Groups = map[string][]string{"telescope": {"scope", "t"}, "target": {"tg"}}
	m.Flags.Lists.Comma = "all"
	m.Paging.PageSize, m.Paging.MaxItems = 10, 40
	m.Secrets.Fields = []string{"Setting.value", "Credential.token", "Credential.codes", "Telescope.accessKey"}
	m.Secrets.When = map[string]string{"Setting.value": "secret"}
	m.Output.Table.MaxColumns = 6
	m.Hooks.Before = []commandspec.HookRef{{Hook: "audit", Commands: []string{"*"}}}
	m.Hooks.After = []commandspec.HookRef{{Hook: "shout", Commands: []string{"telescope *"}}}
	return nil
}

func round8ObsNames(m *commandgen.Model) error {
	m.Field("telescopes").Aliases = []string{"ls"}
	m.Field("domeByName").Hidden = true
	return errors.Join(round7Renames(m, map[string]string{
		"me": "whoami", "sky": "weather", "usageReport": "report usage", "approveProposal": "proposal approve", "submitProposal": "proposal submit",
		"openNight": "night open", "closeNight": "night close", "moveTelescope": "telescope move", "importCatalog": "catalog import",
		"revokeCredentials": "credential revoke", "currentSite": "site show", "domeByName": "dome find", "tagFrame": "frame tag",
	})...)
}

// round8ObsValues fills every siteId, which the API's key knows, and a dome
// from its name.
func round8ObsValues(m *commandgen.Model) error {
	err := m.FillAll("siteId", "site")
	m.Values["site"] = &commandspec.Value{Short: "s", Doc: "site id", Fallback: &commandspec.Fallback{Query: "query { currentSite { id } }", Pick: ".currentSite.id"}}
	m.Values["dome"] = &commandspec.Value{Doc: "dome name"}
	m.Arguments = map[string]*commandspec.ListBinding{"domeId": {Resolve: &commandspec.Resolve{
		Uses: []string{"site", "dome"}, Query: "query($site: ID!, $dome: String!) { domeByName(siteId: $site, name: $dome) { id } }",
		Pick: ".domeByName.id", NotFound: "no dome {dome} on {site}",
	}}}
	c := m.Field("moveTelescope")
	c.Arg("domeId").Source, c.Arg("domeId").HiddenFlag = &commandspec.ArgSource{Resolve: "domeId"}, true
	return err
}

func round8ObsArguments(m *commandgen.Model) error {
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
	m.Field("deleteTarget").Confirm = &commandspec.Confirm{Message: "Delete target {id} for good?"}
	m.Field("deleteSettings").Confirm = &commandspec.Confirm{Message: "Delete {keys}?"}
	m.Field("revokeCredentials").Confirm = &commandspec.Confirm{When: "(.ids | length) > 1"}
	m.Field("approveProposal").Arg("dryRun").Invert = &commandspec.Invert{Flag: "commit"}
	c := m.Field("importCatalog")
	c.Arg("content").File, c.Arg("mode").Bool = true, &commandspec.BoolMap{Flag: "replace", True: "replace", False: "merge"}
	m.Field("logs").Arg("offset").Default = float64(2)
	return errors.Join(errs...)
}

func round8ObsPaging(m *commandgen.Model) error {
	return errors.Join(
		m.Page(m.Field("targets"), commandspec.PagingSpec{Style: commandspec.PagingRelay, Max: 25}),
		m.Page(m.Field("frames"), commandspec.PagingSpec{Style: commandspec.PagingCursor}),
		m.Page(m.Field("logs"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: "."}),
		m.Page(m.Field("proposals"), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Limit: "perPage", TotalPages: ".totalPages", Items: ".rows"}),
	)
}

func round8ObsOutput(m *commandgen.Model) error {
	m.Output.Formats = map[string]*commandspec.Format{
		"ids":  {Kind: commandspec.FormatLines, Path: ".id"},
		"card": {Kind: commandspec.FormatGo},
		"line": {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{.id}}={{.name}}\n{{end}}"},
	}
	m.Field("telescopes").Output.Columns = commandspec.Columns("id", "name", "OWNER=.owner.name", "installedOn")
	m.Field("usageReport").Output = &commandspec.CommandOutput{From: ".rows", Columns: commandspec.Columns("band", "nights", "hours")}
	m.Field("settings").Output = &commandspec.CommandOutput{
		Default: "env", FormatFlag: "format", FormatShort: "f",
		Define: keyValueFormats(map[string]string{"env": "", "json": commandspec.KVJSON}),
	}
	m.Field("createCredential").Secrets, m.Field("createCredential").Sensitive = commandspec.SecretsShow, true
	return m.Select(m.Field("people"), "id name email")
}

func round8ObsCustom(m *commandgen.Model) error {
	m.Add(&commandspec.Command{
		Name: "stats", Kind: commandspec.KindCustom, Summary: "Count things", Values: []string{"site"},
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{
			"deep": {Type: commandspec.CustomFlagBool, Doc: "count targets too"}, "min": {Type: commandspec.CustomFlagInt, Doc: "least", Short: "m"},
			"only": {Type: commandspec.CustomFlagList, Doc: "names"},
		}},
	})
	m.Add(&commandspec.Command{
		Name: "credential rotate", Kind: commandspec.KindCustom, Summary: "Rotate a credential",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"id"}, Flags: map[string]*commandspec.CustomFlag{
			"key-stdin": {Type: commandspec.CustomFlagBool, Doc: "key from stdin"},
		}},
	})
	m.Add(&commandspec.Command{Name: "raw", Kind: commandspec.KindCustom, Summary: "Print credentials raw", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
	m.Field("night").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeReplace}
	m.Field("closeNight").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
	return nil
}

// round8ObsOptions answers the site from the app's settings when the step
// sets SITE, empty too.
func round8ObsOptions(o *Options, r *scenRun) {
	o.Value = func(_ context.Context, _ *cobra.Command, name string) (string, bool, error) {
		v, ok := r.env["SITE"]
		return v, ok && name == "site", nil
	}
	if r.getenv("EVERY") == "1" {
		o.Flags = map[string]FlagName{commandspec.FlagDryRun: {Short: "n"}, commandspec.FlagYes: {Everywhere: true}}
	}
}

func round8ObsSetup(a *App, r *scenRun) {
	a.Format("card", func(w io.Writer, data any) error {
		b, _ := json.Marshal(data)
		var rows []struct{ ID, Name string }
		if err := json.Unmarshal(b, &rows); err != nil {
			return err
		}
		for _, x := range rows {
			_, _ = fmt.Fprintf(w, "[%s] %s\n", x.ID, x.Name)
		}
		return nil
	})
	a.Hook("audit", func(h *HookCtx) error {
		if r.getenv("AUDIT") == "1" {
			b, _ := json.Marshal(h.Variables)
			_, _ = fmt.Fprintf(r.stderr, "audit %s %s\n", h.Command, b)
		}
		return nil
	})
	a.Hook("shout", func(h *HookCtx) error {
		if r.getenv("SHOUT") == "1" {
			h.Data = []byte(strings.ReplaceAll(string(h.Data), "Big Eye", "BIG EYE"))
			_, _ = fmt.Fprintf(r.stderr, "after %s\n", h.Data)
		}
		return nil
	})
	a.Handle("stats", round8Stats)
	a.Handle("credential rotate", func(c *Ctx) error {
		key, err := c.ReadSecret("Key:", "key-stdin")
		if err != nil {
			return err
		}
		if err := c.Confirm("Rotate?"); err != nil {
			return err
		}
		return c.Print(map[string]any{"id": c.Args[0], "len": len(key)})
	})
	a.Handle("raw", func(c *Ctx) error {
		var out json.RawMessage
		if err := c.Query("query { credentials { id token codes } }", nil, &out); err != nil || c.DryRun() {
			return err
		}
		return c.Print(out)
	})
	a.Handle("night get", func(c *Ctx) error {
		id := "n1"
		if len(c.Args) > 0 {
			id = c.Args[0]
		}
		res, err := c.Call("night get", map[string]any{"id": id})
		if err != nil || res == nil {
			return err
		}
		return c.Print(res)
	})
	a.Wrap("night close", func(c *Ctx, next func() (*Result, error)) (*Result, error) {
		_, _ = fmt.Fprintln(c.Stderr, "closing")
		return next()
	})
}

func round8Stats(c *Ctx) error {
	site, source, err := c.Value("site")
	if err != nil {
		return err
	}
	res, err := c.Call("target list", nil)
	if err != nil || res == nil {
		return err
	}
	var page struct{ Edges []any }
	if err := res.Decode(&page); err != nil {
		return err
	}
	return c.Print(map[string]any{"site": site, "source": source, "targets": len(page.Edges), "min": c.Flags.Int("min"), "only": c.Flags.Strings("only"), "args": c.Args})
}
