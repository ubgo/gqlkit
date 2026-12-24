package commandgen

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// sampleDir is the library's sample app, whose package cmdlist the generator
// must write byte for byte.
const sampleDir = "../../../gqlkit-commands/internal/sample"

func sampleConfig() Config {
	return Config{
		Schema:  []string{filepath.Join(sampleDir, "schema.graphql")},
		Output:  filepath.Join(sampleDir, "cmdlist"),
		Scalars: map[string]string{"Time": commandspec.ArgTime, "JSON": commandspec.ArgJSON},
		Naming:  Naming{Command: GroupVerb()},
		// --name for a field, --style-width for one of a nested object.
		InputObjects: InputObjects{Flatten: commandspec.Ptr(2)},
		Flags:        map[string]commandspec.FlagSetting{commandspec.FlagYes: {Short: "y", Everywhere: true}},
	}
}

// sampleHooks are the hooks the sample's doc.go lists.
func sampleHooks() []Option {
	return []Option{Hook(sampleNames), Hook(sampleArguments), Hook(samplePaging), Hook(sampleOutput), Hook(sampleOwn)}
}

func sampleNames(m *Model) error {
	m.App = commandspec.App{Name: "acme", Summary: "Widgets of a workspace"}
	m.RootFlags = []string{"project", "workspace"}
	m.Groups = map[string][]string{"variable": {"variables", "var"}}
	m.GroupSummaries = map[string]string{
		"account": "Accounts", "event": "What happened", "job": "Background jobs", "report": "Reports",
		"variable": "Variables of a project", "widget": "Widgets",
	}
	export, err := m.Copy(m.Field("variables"), "variable export")
	if err != nil {
		return err
	}
	m.Remove(m.Field("workspace"))
	export.Summary, export.Doc = "Variables of a project as key-value lines", ""
	return steps(
		m.Rename("viewer", "whoami"), m.Rename("variables", "variable list"), m.Rename("setVariable", "variable set"),
		m.Rename("importVariables", "variable import"), m.Rename("renderReport", "report render"),
		m.Rename("shareWidget", "widget share"), m.Rename("accountSources", "account list"),

		m.Document("WorkspaceInfo", "query { workspace { id name } }"),
	)
}

func sampleArguments(m *Model) error {
	get, del, share, set := m.Field("widget"), m.Field("deleteWidget"), m.Field("shareWidget"), m.Field("setVariable")
	create, load := m.Field("createWidget"), m.Field("importVariables")
	if err := steps(
		m.Positional(get, "id"), m.Positional(del, "id"), m.Positional(share, "id", "tags..."),
		m.Positional(set, "key"), m.Positional(m.Field("renderReport"), "id"),
		m.FillAll("workspaceId", "WorkspaceID"), m.FillAll("projectId", "ProjectID"), m.FillAll("environmentId", "EnvironmentID"),
		m.FillWhenGiven(m.Field("widgets"), "filter.teamId", "TeamID"),
		m.Fill(m.Field("events"), "filter.workspaceId", "WorkspaceID"),
		m.Fill(create, "input.workspaceId", "WorkspaceID"),
		m.Set(create, "input.source", "cli"),
	); err != nil {
		return err
	}
	for _, c := range m.Commands {
		if a := c.Arg("environmentId"); a != nil {
			a.Flag, a.Short = "environment", "e"
		}
	}
	set.Arg("value").Secret = true
	create.Arg("input.signingKey").Secret = true
	load.Arg("items").SecretFields = []string{"value"}
	share.Arg("days").Default = 7
	share.Arg("visibility").Bool = &commandspec.BoolMap{Flag: "public", True: "PUBLIC", False: "PRIVATE"}
	share.Arg("silent").Invert = &commandspec.Invert{Flag: "notify"}
	share.Arg("note").File, share.Arg("note").Flag = true, "note-file"
	del.Confirm = &commandspec.Confirm{
		Message: "Delete {id} from {workspace}?", If: "IsLive", With: map[string]string{"workspace": "WorkspaceName"},
	}
	load.Confirm = &commandspec.Confirm{Message: "Replace every variable?", If: "ReplacesAll"}
	share.Confirm = &commandspec.Confirm{Message: "Share {id}?"}
	return nil
}

func samplePaging(m *Model) error {
	const widget = "id name color owner { id name } createdAt tags" // not the owner's token
	return steps(
		m.Select(m.Field("widget"), widget), m.Select(m.Field("createWidget"), widget), m.Select(m.Field("shareWidget"), widget),
		m.Page(m.Field("widgets"), commandspec.PagingSpec{Style: commandspec.PagingRelay, Limit: "first", Cursor: "after", Items: "nodes", Max: 250}),
		m.Select(m.Field("widgets"), widget),
		m.Page(m.Field("jobs"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: "rows", Total: "page.total", Max: 200}),
		m.Page(m.Field("events"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "page.limit", Cursor: "page.after", Next: "next", Items: "items"}),
		m.Page(m.Field("reports"), commandspec.PagingSpec{Style: commandspec.PagingPage, Limit: "pageSize", Page: "pageNo", TotalPages: "totalPages", Items: "rows"}),
	)
}

func sampleOutput(m *Model) error {
	m.Secrets.Fields = []string{"User.apiToken", "Variable.value"}
	m.Secrets.When = map[string]string{"Variable.value": "secret"}
	m.Errors.Exact = map[string]int{"WIDGET_LOCKED": 70}
	m.Errors.Prefix = map[string]int{"AUTH_": 3}
	m.Errors.Segment = map[string]int{"NOT_FOUND": 5}
	m.Errors.Exits = map[string]string{"70": "locked"}

	get := m.Field("widget")
	get.Examples = []string{"acme widget get w1", "acme widget get w1 -o card"}
	get.Output = &commandspec.CommandOutput{Define: map[string]*commandspec.Format{
		"card": {Kind: commandspec.FormatTemplate, Text: "{{.name}} ({{.id}})\n"},
	}}
	m.Field("widgets").Output = &commandspec.CommandOutput{
		Define:  map[string]*commandspec.Format{"markdown": {Kind: commandspec.FormatGo, Code: "WidgetMarkdown"}},
		Columns: append(commandspec.Columns("ID=id", "NAME=name", "OWNER=owner.name"), commandspec.ColumnFromFunc("TAGS", "WidgetTags")),
	}
	pairs := func(style string) *commandspec.Format {
		return &commandspec.Format{Kind: commandspec.FormatKeyValue, Style: style, Key: "key", Value: "value"}
	}
	m.Field("accountSources").Output = &commandspec.CommandOutput{
		From:    "[.[] | .source.id as $s | .accounts[] | . + {sourceId: $s}]",
		Columns: commandspec.Columns("sourceId", "id", "name", "createdAt"),
	}
	export := m.Command("variable export")
	export.Secrets, export.Sensitive = commandspec.SecretsShow, true
	export.Output = &commandspec.CommandOutput{
		Default: "dotenv", FormatFlag: "format", FormatShort: "f", Formats: []string{"dotenv", "json", "shell"},
		Define: map[string]*commandspec.Format{
			"dotenv": pairs(commandspec.KVDotenv), "json": pairs(commandspec.KVJSON), "shell": pairs(commandspec.KVShell),
		},
	}
	return nil
}

// sampleOwn adds what the app wrote in Go.
func sampleOwn(m *Model) error {
	m.Field("viewer").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
	m.Add(&commandspec.Command{Name: "init", Summary: "Set up a project folder", Custom: &commandspec.CustomSpec{
		Mode: commandspec.ModeAdd, Positional: []string{"[DIR]"}, DryRun: true, Asks: true,
		Flags: map[string]*commandspec.CustomFlag{
			"force": {Type: commandspec.CustomFlagBool, Doc: "replace the files there are"},
			"name":  {Type: commandspec.CustomFlagString, Short: "n", Doc: "the project's name", Required: true},
		},
	}})
	m.Add(&commandspec.Command{Name: "run", Summary: "Run a program with the project's variables", Custom: &commandspec.CustomSpec{
		Mode: commandspec.ModeAdd, Passthrough: true,
		Flags: map[string]*commandspec.CustomFlag{"keep-env": {Type: commandspec.CustomFlagBool, Doc: "also give the program this shell's variables"}},
	}})
	m.Add(&commandspec.Command{
		Name: "status", Summary: "The project and workspace in use",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd},
		Output: &commandspec.CommandOutput{Columns: commandspec.Columns("PROJECT=project", "WORKSPACE=workspace")},
	})
	return nil
}

// TestSample: the generator writes the sample's package byte for byte.
// GQLKIT_SAMPLE names a folder to write what differs into.
func TestSample(t *testing.T) {
	t.Parallel()
	res, err := Build(sampleConfig(), sampleHooks()...)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(sampleDir, "cmdlist"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if _, written := res.Files[e.Name()]; !written {
			t.Errorf("the sample has %s, which the generator does not write", e.Name())
		}
	}
	for _, name := range sortedKeys(res.Files) {
		want, _ := os.ReadFile(filepath.Join(sampleDir, "cmdlist", name))
		if string(want) == string(res.Files[name]) {
			continue
		}
		t.Errorf("%s differs from the sample", name)
		if dir := os.Getenv("GQLKIT_SAMPLE"); dir != "" {
			if err := os.WriteFile(filepath.Join(dir, name), res.Files[name], 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
}
