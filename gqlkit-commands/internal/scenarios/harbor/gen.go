// Package harbor is blind test 6's harbor desk, and its bench of one setting per
// finding.
package harbor

import (
	"errors"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Lists are the whole desk, and the bench, where one setting stands for each
// finding.
func Lists() []harness.List {
	cfg := hooks.Config(1, map[string]string{"DateTime": commandspec.ArgTime, "Date": commandspec.ArgDate, "JSON": commandspec.ArgJSON, "BigInt": commandspec.ArgInt})
	desk := cfg
	desk.Flags = map[string]commandspec.FlagSetting{
		commandspec.FlagYes: {Everywhere: true}, commandspec.FlagDryRun: {Short: "n"}, commandspec.FlagJQ: {Name: "query"},
	}
	return []harness.List{
		{Config: desk, Opts: []commandgen.Option{commandgen.Filter(func(op *commandgen.Operation) bool { return op.Name != "node" }), commandgen.Hook(hook)}},
		{Dir: "cmdlist_bench", Config: cfg, Opts: []commandgen.Option{commandgen.Hook(benchHook)}},
	}
}

func hook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "harbor", Summary: "Harbor desk"}
	m.Groups = map[string][]string{"vessel": {"v", "ship"}}
	m.GroupSummaries = map[string]string{"vessel": "Schiffe: list, read, change"}
	m.Secrets.Fields = []string{"Setting.value", "BoardingPass.phrase", "Asset.bridgeCode", "Person.pin"}
	m.Secrets.When = map[string]string{"Setting.value": "secret"}
	m.Errors = commandspec.Errors{
		Exact: map[string]int{"vessel.gone": 5, "KEY_EXPIRED": 70}, Segment: map[string]int{"CONFLICT": 6}, Prefix: map[string]int{"auth.": 3, "auth.role.": 4},
		Exits: map[string]string{"70": "key_expired", "71": "tide_low"},
	}
	m.RootFlags = []string{"slug"}
	hooks.Add(m, "vessel board", "People and vessels", commandspec.CustomSpec{Positional: []string{"VESSEL-ID", "MORE..."}, Flags: map[string]*commandspec.CustomFlag{
		"every": {Type: commandspec.CustomFlagDuration, Doc: "how often"}, "tier": {Type: commandspec.CustomFlagString, Doc: "tier", Choices: []string{"gold", "silver"}, Short: "t"},
		"names": {Type: commandspec.CustomFlagList, Doc: "names"}, "count": {Type: commandspec.CustomFlagInt, Doc: "count", Required: true},
		"harbor": {Type: commandspec.CustomFlagString, Doc: "harbor id", Short: "H"},
	}}).Output = &commandspec.CommandOutput{}
	return errors.Join(
		harborID(m), pages(m), commands(m), settings(m),
		m.Document("HarborBySlug", "query($slug: String!) { harborBySlug(slug: $slug) { id } }"),
		// The app has --slug on every command.
		hooks.Edit(m, "harborBySlug", func(c *commandspec.Command) { c.Arg("slug").Flag = "name" }),
		hooks.Define(m, "ids", *hooks.IDs(), "vessels"),
		hooks.Define(m, "card", hooks.Template("{{range .}}<{{.id}}>\n{{end}}"), "vessels"),
		hooks.Define(m, "ids", hooks.Template("{{.id}}\n"), "vessel"),
		hooks.Define(m, "shout", commandspec.Format{Kind: commandspec.FormatGo, Code: "Shout"}, "vessel"),
	)
}

// harborID has every harborId from the person or from the signed-in account.
func harborID(m *commandgen.Model) error {
	if err := m.FillAll("harborId", "HarborID"); err != nil {
		return err
	}
	for _, c := range m.Commands {
		if a := c.Arg("harborId"); a != nil {
			a.Flag, a.Short, a.Doc = "harbor", "H", "harbor id"
		}
	}
	return m.Document("Me", "{ me { id } }")
}

// pages switches on the four paging styles.
func pages(m *commandgen.Model) error {
	return errors.Join(
		m.Page(m.Field("vessels"), commandspec.PagingSpec{Style: commandspec.PagingRelay, Limit: "first", Cursor: "after", Items: "edges.node", Max: 2}),
		m.Page(m.Field("berths"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset"}),
		m.Page(m.Field("crew"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "limit", Cursor: "cursor", Next: "nextCursor", Items: "items"}),
		m.Page(m.Field("manifests"), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "pageNo", Limit: "pageSize", TotalPages: "totalPages", Items: "rows"}),
	)
}

// commands are the desk's own names, words and questions.
func commands(m *commandgen.Model) error {
	edit := func(field string, words []string, f func(c *commandspec.Command)) error {
		return m.Edit(field, func(c *commandspec.Command) error { f(c); return m.Positional(c, words...) })
	}
	return errors.Join(
		// A second name of one word: H13's had two, which cannot run.
		edit("vessel", []string{"id"}, func(c *commandspec.Command) { c.Aliases = []string{"show"} }),
		edit("deleteVessel", []string{"id"}, func(c *commandspec.Command) {
			c.Confirm = &commandspec.Confirm{Message: "Delete {id}?", If: "Forced"}
			c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
		}),
		edit("scrapVessels", []string{"ids..."}, func(c *commandspec.Command) {
			c.Name = "vessel scrap"
			c.Confirm = &commandspec.Confirm{Message: "Scrap {ids} because {reason}?"}
			c.Output = &commandspec.CommandOutput{Columns: append(commandspec.Columns("id", "NAME=.label"), commandspec.ColumnFromFunc("TAGS", "TagStars"))}
		}),
		edit("moveVessel", []string{"vesselId"}, func(c *commandspec.Command) {
			a := c.Arg("berthId")
			a.Fill, a.Flag = &commandspec.Fill{Code: "BerthID"}, "berth-id"
		}),
		edit("voyage", nil, func(c *commandspec.Command) { c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap} }),
	)
}

// settings are the commands that take a secret or print pairs.
func settings(m *commandgen.Model) error {
	return errors.Join(
		m.Edit("setSetting", func(c *commandspec.Command) error {
			c.Arg("value").Secret = true
			c.Arg("mode").Bool = &commandspec.BoolMap{Flag: "replace", True: "replace", False: "merge"}
			c.Arg("apply").Invert = &commandspec.Invert{Flag: "preview"}
			return m.Positional(c, "key")
		}),
		m.Edit("importManifest", func(c *commandspec.Command) error {
			c.Arg("csv").File = true
			return m.Positional(c, "csv")
		}),
		hooks.Edit(m, "login", func(c *commandspec.Command) {
			c.Arg("input.knock").Secret = true
			c.Secrets, c.Sensitive = commandspec.SecretsShow, true
		}),
		hooks.Edit(m, "setPin", func(c *commandspec.Command) { c.Arg("pin").Secret = true }),
		hooks.Edit(m, "settings", func(c *commandspec.Command) {
			c.Output = &commandspec.CommandOutput{Default: "env", FormatFlag: "format", FormatShort: "f", Define: hooks.KeyValues(map[string]string{"env": "", "sh": commandspec.KVShell})}
		}),
	)
}

// benchHook gives the bench one setting per finding: a condition (H1), defaults
// (H2), choices (H3), columns (H4), whole-answer secrets (H5), a list cut at
// commas (H9), a question of an added command (H12) and an argument with no
// flag (H28).
func benchHook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "harbor", Summary: "Harbor desk"}
	m.Flags.Lists.Comma = commandspec.CommaAll
	m.Paging.MaxItems = 2
	m.Secrets.Fields = []string{"Person.pin", "BoardingPass.phrase", "Setting.value", "Vessel.bridgeCode", "Query.oldSearch"}
	m.Secrets.When = map[string]string{"Setting.value": "secret"}
	m.Errors.Exits = map[string]string{"70": "tide", "77": "blocked"}
	hooks.Add(m, "nuke", "Nuke", commandspec.CustomSpec{Asks: true})
	hooks.Add(m, "x", "One handler, by its word", commandspec.CustomSpec{Positional: []string{"WORDS..."}, DryRun: true, Flags: map[string]*commandspec.CustomFlag{
		"pw-stdin": {Type: commandspec.CustomFlagBool, Doc: "read it from stdin"},
	}}).Output = &commandspec.CommandOutput{}
	return errors.Join(
		harborID(m), pages(m), m.Fill(m.Field("asset"), "id", "AssetID"),
		hooks.Edit(m, "deleteVessel", func(c *commandspec.Command) { c.Confirm = &commandspec.Confirm{Message: "Delete {id}?", If: "Forced"} }),
		hooks.Edit(m, "scrapVessels", func(c *commandspec.Command) {
			c.Confirm = &commandspec.Confirm{Message: "Scrap them?", If: "LongReason"}
		}),
		hooks.Edit(m, "moveVessel", func(c *commandspec.Command) {
			a := c.Arg("at")
			a.Fill, a.Flag = &commandspec.Fill{Code: "WeekAgo"}, "at"
		}),
		hooks.Edit(m, "vessels", func(c *commandspec.Command) {
			c.Arg("state").Default = "moored"
			c.Output = &commandspec.CommandOutput{Columns: commandspec.Columns("id", "label")}
		}),
		hooks.Edit(m, "func", func(c *commandspec.Command) { c.Arg("map").Choices = []string{"north", "south"} }),
		hooks.Edit(m, "setPin", func(c *commandspec.Command) { c.Arg("pin").Secret = true }),
		hooks.Edit(m, "vessel", func(c *commandspec.Command) { c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap} }),
		hooks.Define(m, "g", commandspec.Format{Kind: commandspec.FormatGo, Code: "G"}, "vessels"),
	)
}
