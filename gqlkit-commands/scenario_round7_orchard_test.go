package commands

import (
	"errors"
	"fmt"
	"slices"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The orchard's hidden values: a tree's pin, a sensor's key, a stored
// setting, an access key, the vault's token, parts and serial, a contract's
// price, clause and codes, and what a person or the app itself gives.
const (
	round7TreePin   = "cedar-lantern"
	round7SensorKey = "quiet-harbor"
	round7Setting   = "brass kettle$1"
	round7KeyToken  = "copper-field"
	round7Vault     = "amber-canyon"
	round7Part      = "north-meadow"
	round7Serial    = "918273645"
	round7Price     = "1234567"
	round7Clause    = "hollow-reed"
	round7Code      = "stone-ferry"
	round7Typed7    = "silver-birch"
	round7Marked    = "plain-marked-value"
)

// round7OrchardScenarios are orchard, tester B's app: all four paging
// styles, lookups with fallbacks, hooks on every command, wrapped, replaced
// and added commands, a Go format and secrets of every kind. The step's
// environment steers the app's Go code. Its second scenario holds what a
// handler prints of a secret. A worker's registration takes no secret here:
// the repository's secret check refuses the schema's name for it.
func round7OrchardScenarios() []*scenario {
	app := func(name string, steps []step) *scenario {
		return &scenario{
			name: "round7-orchard" + name, dir: "round7-orchard", app: "orchard",
			cfg: commandgen.Config{
				Scalars: map[string]string{"DateTime": commandspec.ArgTime, "Date": commandspec.ArgDate, "JSON": commandspec.ArgJSON, "Decimal": commandspec.ArgFloat},
				Naming:  commandgen.Naming{Command: commandgen.GroupVerb()},
			},
			opts: []commandgen.Option{
				commandgen.Filter(func(op *commandgen.Operation) bool {
					return !slices.Contains([]string{"orchardBySlug", "currentOrchard", "me"}, op.Name)
				}),
				commandgen.Hook(round7OrchardBase), commandgen.Hook(round7OrchardShapes), commandgen.Hook(round7OrchardOutputs), commandgen.Hook(round7OrchardAdded),
			},
			edit: round7OrchardEdit, setup: round7OrchardSetup, options: round7OrchardOptions, resolve: round7OrchardResolve,
			inSecrets: map[string]string{"typed": round7Typed7, "marked": round7Marked},
			outSecrets: map[string]string{
				"pin": round7TreePin, "key": round7SensorKey, "setting": round7Setting, "token": round7KeyToken, "vault": round7Vault, "part": round7Part,
				"serial": round7Serial, "price": round7Price, "clause": round7Clause, "code": round7Code,
			},
			token: "tok-sentinel-r7o",
			steps: steps,
		}
	}
	return []*scenario{
		app("", slices.Concat(round7OrchardFindings(), round7OrchardChanges(), round7OrchardRuns())),
		app("-secrets", round7OrchardSecrets()),
	}
}

func round7OrchardBase(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "orchard", Summary: "Trees, sensors and harvests"}
	m.Values = map[string]*commandspec.Value{
		"orchardId": {Flag: commandspec.Ptr("orchard-id"), Doc: "orchard id", Fallback: &commandspec.Fallback{Query: "query { currentOrchard { id } }", Pick: ".currentOrchard.id"}},
		"orchard":   {Flag: commandspec.Ptr("to"), Default: commandspec.Ptr("north"), Doc: "target orchard slug"},
		"me":        {Flag: commandspec.Ptr(""), Doc: "the signed-in worker"},
	}
	m.Arguments = map[string]*commandspec.ListBinding{"toOrchardId": {Resolve: &commandspec.Resolve{
		Uses: []string{"orchard"}, Query: "query($orchard: String!) { orchardBySlug(slug: $orchard) { id } }", Pick: ".orchardBySlug.id", NotFound: "no orchard {orchard}", Cache: commandspec.CacheRun,
	}}}
	m.Errors.Exact, m.Errors.Segment, m.Errors.Prefix = map[string]int{"tree.gone": 5}, map[string]int{"FORBIDDEN": 4}, map[string]int{"frost.": 77}
	m.Errors.Exits = map[string]string{"77": "frozen"}
	m.Paging.PageSize, m.Paging.MaxItems = 3, 8
	move := m.Field("moveHarvest")
	to := move.Arg("toOrchardId")
	to.Source, to.HiddenFlag = &commandspec.ArgSource{Resolve: "toOrchardId"}, true
	move.Values = append(move.Values, "orchard")
	errs := []error{
		m.FillAll("orchardId", "orchardId"),
		m.Page(m.Field("trees"), commandspec.PagingSpec{Style: commandspec.PagingRelay, Max: 50000}),
		m.Page(m.Field("sensors"), commandspec.PagingSpec{Style: commandspec.PagingOffset}),
		m.Page(m.Field("harvests"), commandspec.PagingSpec{Style: commandspec.PagingCursor}),
		m.Page(m.Field("readings"), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Limit: "perPage", HasNext: ".hasMore", Items: ".readings"}),
	}
	for field, name := range map[string]string{
		"treeCard": "tree card", "exportSettings": "setting export", "countTrees": "tree count", "tags": "tag list", "grid": "grid", "search": "search", "stats": "stats",
		"plantTree": "tree plant", "removeTree": "tree remove", "pruneTrees": "tree prune", "rotateSensor": "sensor rotate", "registerWorker": "worker register",
		"moveHarvest": "harvest move", "readings": "reading list",
	} {
		errs = append(errs, m.Rename(field, name))
	}
	return errors.Join(errs...)
}

func round7OrchardShapes(m *commandgen.Model) error {
	m.Field("setSetting").Arg("value").Secret = true
	rotate := m.Field("rotateSensor")
	rotate.Arg("key").Secret, rotate.Confirm = true, &commandspec.Confirm{Message: "Rotate the key of {id} to {key}?"}
	m.Field("removeTree").Confirm = &commandspec.Confirm{Message: "Remove tree {id}?", Match: "id"}
	m.Field("pruneTrees").Confirm = &commandspec.Confirm{Message: "Prune {species} trees older than {olderThanDays}?", When: ".olderThanDays < 10"}
	m.Field("deleteHarvest").Confirm = &commandspec.Confirm{Message: "Delete harvest {id}?"}
	m.Field("treeCard").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeReplace}
	for _, field := range []string{"deleteHarvest", "readings", "vaultKeys"} {
		m.Field(field).Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
	}
	errs := []error{m.Positional(m.Field("setSetting"), "key"), m.Positional(m.Field("search"), "text")}
	for _, field := range []string{"tree", "treeCard", "removeTree", "rotateSensor", "deleteHarvest", "vaultKey", "moveHarvest", "contract"} {
		errs = append(errs, m.Positional(m.Field(field), "id"))
	}
	return errors.Join(errs...)
}

func round7OrchardOutputs(m *commandgen.Model) error {
	m.Secrets.Fields = []string{
		"Tree.pin", "Sensor.key", "Sensor.code", "Setting.value", "AccessKey.token", "Query.vaultKey", "Query.vaultKeys",
		"Contract.price", "Contract.big", "Contract.terms", "Contract.codes", "Contract.signed", "Contract.at", "Contract.buyer", "ContractLine.cost",
	}
	m.Secrets.When = map[string]string{"Setting.value": "secret"}
	m.Output.Formats = map[string]*commandspec.Format{
		"ids":   {Kind: commandspec.FormatLines, Path: ".id"},
		"tmpl":  {Kind: commandspec.FormatTemplate, Text: "{{range .}}<{{.id}}>\n{{end}}"},
		"dump":  {Kind: commandspec.FormatGo},
		"count": {Kind: commandspec.FormatTemplate, Text: "{{len .}} rows\n"},
	}
	define := map[string]*commandspec.Format{}
	for name, style := range map[string]string{
		"dotenv": commandspec.KVDotenv, "shell": commandspec.KVShell, "plain": commandspec.KVPlain, "kvjson": commandspec.KVJSON, "kvyaml": commandspec.KVYAML,
	} {
		define[name] = &commandspec.Format{Kind: commandspec.FormatKeyValue, Key: "key", Value: "value", Style: style}
	}
	m.Field("settings").Output = &commandspec.CommandOutput{Define: define, Columns: commandspec.Columns("key", "value", "secret")}
	export := m.Field("exportSettings")
	export.Output = &commandspec.CommandOutput{
		Define: define, Default: "dotenv", FormatFlag: "format", FormatShort: "f", Formats: []string{"dotenv", "shell", "plain", "kvjson", "kvyaml", "json", "table", "yaml"},
	}
	export.Secrets, export.Sensitive = commandspec.SecretsShow, true
	create := m.Field("createAccessKey")
	create.Secrets, create.Sensitive = commandspec.SecretsShow, true
	m.Field("tree").Output = &commandspec.CommandOutput{Columns: commandspec.Columns("id", "name", "pin", "SENSOR=.sensor.key")}
	m.Hooks.Before = []commandspec.HookRef{{Hook: "audit", Commands: []string{"*"}}}
	m.Hooks.After = []commandspec.HookRef{{Hook: "after", Commands: []string{"*"}}}
	return nil
}

func round7OrchardAdded(m *commandgen.Model) error {
	added := func(name string, values []string, c commandspec.CustomSpec) *commandspec.Command {
		c.Mode = commandspec.ModeAdd
		cmd := &commandspec.Command{Name: name, Kind: commandspec.KindCustom, Summary: "Run " + name, Values: values, Custom: &c}
		m.Add(cmd)
		return cmd
	}
	both := []string{"orchardId", "me"}
	added("whereami", both, commandspec.CustomSpec{})
	added("report", both[:1], commandspec.CustomSpec{Flags: map[string]*commandspec.CustomFlag{
		"mode": {Type: commandspec.CustomFlagString, Doc: "what", Choices: []string{"FAST", "SLOW"}}, "n": {Type: commandspec.CustomFlagInt, Doc: "how many"},
	}}).Confirm = &commandspec.Confirm{Message: "Make the report?"}
	added("probe", both, commandspec.CustomSpec{Positional: []string{"case"}, MoreArgs: true, Flags: map[string]*commandspec.CustomFlag{
		"key-stdin": {Type: commandspec.CustomFlagBool, Doc: "read a key from stdin"},
	}})
	added("exec", both[:1], commandspec.CustomSpec{Passthrough: true})
	return nil
}

// round7OrchardEdit adds the columns that are Go functions: one that reaches
// two secrets, and one that joins a list.
func round7OrchardEdit(l *commandspec.List) {
	out := l.Command("tree get").Output
	out.Columns = append(out.Columns,
		commandspec.ColumnFromFunc("LOCK", func(row map[string]any) string {
			sensor, _ := row["sensor"].(map[string]any)
			return fmt.Sprintf("%v/%v", row["pin"], sensor["key"])
		}),
		commandspec.ColumnFromFunc("TAGS", func(row map[string]any) string { return fmt.Sprint(row["tags"]) }))
}
