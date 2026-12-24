// Package orchard is blind test 7's second app: all four paging styles, lookups
// with fallbacks, wrapped and added commands, a Go format and secrets of every
// kind. A worker's registration takes no secret here: the repository's secret
// check refuses the schema's name for it.
package orchard

import (
	"errors"
	"slices"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Lists are the orchard, and a part of it whose flags have other names and
// whose mask is the app's own.
func Lists() []harness.List {
	cfg := hooks.Config(1, map[string]string{"DateTime": commandspec.ArgTime, "Date": commandspec.ArgDate, "JSON": commandspec.ArgJSON, "Decimal": commandspec.ArgFloat})
	renamed := cfg
	renamed.Flags = map[string]commandspec.FlagSetting{
		commandspec.FlagOutput: {Name: "format", Short: "F"}, commandspec.FlagYes: {Name: "force"}, commandspec.FlagJSON: {Name: "js"}, commandspec.FlagLimit: {Name: "max"},
	}
	only := func(names ...string) commandgen.Option {
		return commandgen.Filter(func(op *commandgen.Operation) bool { return slices.Contains(names, op.Name) })
	}
	return []harness.List{
		{Config: cfg, Opts: []commandgen.Option{
			commandgen.Filter(func(op *commandgen.Operation) bool {
				return !slices.Contains([]string{"orchardBySlug", "currentOrchard", "me"}, op.Name)
			}),
			commandgen.Hook(base), commandgen.Hook(paging), commandgen.Hook(shapes), commandgen.Hook(outputs), commandgen.Hook(added),
		}},
		{Dir: "cmdlist_renamed", Config: renamed, Opts: []commandgen.Option{only("trees", "grid", "accessKeys"), commandgen.Hook(func(m *commandgen.Model) error {
			m.App.Name, m.Secrets.Fields, m.Secrets.Mask = "orchard", []string{"AccessKey.token", "VaultKey.token"}, "XX"
			return nil
		})}},
	}
}

func base(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "orchard", Summary: "Trees, sensors and harvests"}
	m.RootFlags = []string{"target"}
	m.Errors = commandspec.Errors{
		Exact: map[string]int{"tree.gone": 5}, Segment: map[string]int{"FORBIDDEN": 4}, Prefix: map[string]int{"frost.": 77}, Exits: map[string]string{"77": "frozen"},
	}
	errs := []error{
		m.Document("CurrentOrchard", "query { currentOrchard { id } }"), m.Document("Me", "query { me { id } }"),
		m.Document("OrchardBySlug", "query($orchard: String!) { orchardBySlug(slug: $orchard) { id } }"),
		m.FillAll("orchardId", "OrchardID"), m.Fill(m.Field("moveHarvest"), "toOrchardId", "TargetID"),
	}
	for _, c := range m.Commands {
		for _, name := range []string{"orchardId", "input.orchardId"} {
			if a := c.Arg(name); a != nil && a.Fill != nil {
				a.Flag, a.Doc = "orchard-id", "orchard id"
			}
		}
	}
	m.Field("moveHarvest").Arg("toOrchardId").Flag = "to-orchard-id"
	return errors.Join(errs...)
}

func paging(m *commandgen.Model) error {
	m.Paging.PageSize, m.Paging.MaxItems = 3, 8
	errs := []error{
		m.Page(m.Field("trees"), commandspec.PagingSpec{Style: commandspec.PagingRelay, Limit: "first", Cursor: "after", Items: "edges.node", Max: 50000}),
		m.Page(m.Field("sensors"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset"}),
		m.Page(m.Field("harvests"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "limit", Cursor: "after", Next: "nextCursor", Items: "harvests"}),
		m.Page(m.Field("readings"), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Limit: "perPage", HasNext: "hasMore", Items: "readings"}),
	}
	errs = append(errs, hooks.Renames(m, map[string]string{
		"treeCard": "tree card", "exportSettings": "setting export", "countTrees": "tree count", "tags": "tag list", "grid": "grid", "search": "search", "stats": "stats",
		"plantTree": "tree plant", "removeTree": "tree remove", "pruneTrees": "tree prune", "rotateSensor": "sensor rotate", "registerWorker": "worker register",
		"moveHarvest": "harvest move", "readings": "reading list",
	})...)
	return errors.Join(errs...)
}

func shapes(m *commandgen.Model) error {
	m.Field("setSetting").Arg("value").Secret = true
	rotate := m.Field("rotateSensor")
	rotate.Arg("key").Secret, rotate.Confirm = true, &commandspec.Confirm{Message: "Rotate the key of {id}?"}
	m.Field("removeTree").Confirm = &commandspec.Confirm{Message: "Remove tree {id}?"}
	m.Field("pruneTrees").Confirm = &commandspec.Confirm{Message: "Prune {species} trees older than {olderThanDays}?", If: "Young"}
	m.Field("deleteHarvest").Confirm = &commandspec.Confirm{Message: "Delete harvest {id}?"}
	for _, field := range []string{"deleteHarvest", "vaultKeys", "treeCard"} {
		m.Field(field).Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
	}
	m.Field("treeCard").Custom.OwnRequest = true
	errs := []error{m.Positional(m.Field("setSetting"), "key"), m.Positional(m.Field("search"), "text")}
	for _, field := range []string{"tree", "treeCard", "removeTree", "rotateSensor", "deleteHarvest", "vaultKey", "moveHarvest", "contract"} {
		errs = append(errs, m.Positional(m.Field(field), "id"))
	}
	return errors.Join(errs...)
}

func outputs(m *commandgen.Model) error {
	m.Secrets.Public = []string{"Reading.value", "Reading.at", "Setting.key", "Tree.price"}
	m.Secrets.Fields = []string{
		"Tree.pin", "Sensor.key", "Sensor.code", "Setting.value", "AccessKey.token", "VaultKey.token", "VaultKey.parts", "VaultKey.serial",
		"Contract.price", "Contract.big", "Contract.terms", "Contract.codes", "Contract.signed", "Contract.at", "ContractLine.cost",
	}
	m.Secrets.When = map[string]string{"Setting.value": "secret"}
	define := hooks.KeyValues(map[string]string{
		"dotenv": commandspec.KVDotenv, "shell": commandspec.KVShell, "plain": commandspec.KVPlain, "kvjson": commandspec.KVJSON, "kvyaml": commandspec.KVYAML,
	})
	m.Field("settings").Output = &commandspec.CommandOutput{Define: define, Columns: commandspec.Columns("key", "value", "secret")}
	export := m.Field("exportSettings")
	export.Output = &commandspec.CommandOutput{
		Define: define, Default: "dotenv", FormatFlag: "format", FormatShort: "f", Formats: []string{"dotenv", "shell", "plain", "kvjson", "kvyaml", "json", "table", "yaml"},
	}
	export.Secrets, export.Sensitive = commandspec.SecretsShow, true
	create := m.Field("createAccessKey")
	create.Secrets, create.Sensitive = commandspec.SecretsShow, true
	m.Field("tree").Output = &commandspec.CommandOutput{Columns: append(commandspec.Columns("id", "name", "pin", "SENSOR=.sensor.key"),
		commandspec.ColumnFromFunc("LOCK", "Lock"), commandspec.ColumnFromFunc("TAGS", "Tags"))}
	return errors.Join(rows(m, "trees", "DumpTrees"), rows(m, "sensors", "DumpSensors"), rows(m, "harvests", "DumpHarvests"), rows(m, "readings", "DumpReadings"),
		hooks.Define(m, "dump", commandspec.Format{Kind: commandspec.FormatGo, Code: "DumpTree"}, "plantTree"))
}

// rows gives a list its row formats, one of them the app's own.
func rows(m *commandgen.Model, field, code string) error {
	return errors.Join(
		hooks.Define(m, "ids", *hooks.IDs(), field), hooks.Define(m, "tmpl", hooks.Template("{{range .}}<{{.id}}>\n{{end}}"), field),
		hooks.Define(m, "count", hooks.Template("{{len .}} rows\n"), field), hooks.Define(m, "dump", commandspec.Format{Kind: commandspec.FormatGo, Code: code}, field),
	)
}

// added are the commands of the app's own.
func added(m *commandgen.Model) error {
	orchard := func(more map[string]*commandspec.CustomFlag) map[string]*commandspec.CustomFlag {
		if more == nil {
			more = map[string]*commandspec.CustomFlag{}
		}
		more["orchard-id"] = &commandspec.CustomFlag{Type: commandspec.CustomFlagString, Doc: "orchard id"}
		return more
	}
	for name, spec := range map[string]commandspec.CustomSpec{
		"whereami": {Flags: orchard(nil)},
		"report": {Asks: true, DryRun: true, Flags: orchard(map[string]*commandspec.CustomFlag{
			"mode": {Type: commandspec.CustomFlagString, Doc: "what", Choices: []string{"FAST", "SLOW"}}, "n": {Type: commandspec.CustomFlagInt, Doc: "how many"},
		})},
		"probe": {DryRun: true, Positional: []string{"CASE", "[HOW]"}, Flags: map[string]*commandspec.CustomFlag{"key-stdin": {Type: commandspec.CustomFlagBool, Doc: "read a key from stdin"}}},
		"exec":  {Passthrough: true, Flags: orchard(nil)},
	} {
		hooks.Add(m, name, "Run "+name, spec).Output = &commandspec.CommandOutput{}
	}
	return nil
}
