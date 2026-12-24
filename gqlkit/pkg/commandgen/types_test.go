package commandgen

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestTypes shows the types of one command of each shape.
func TestTypes(t *testing.T) {
	t.Parallel()
	m, err := front(t, frontSDL, scalars(), Hook(func(m *Model) error {
		m.Secrets.Fields = []string{"Widget.token"}
		m.Field("createWidget").Arg("input.key").Secret = true
		m.Field("deleteWidget").Confirm = &commandspec.Confirm{If: "Risky"}
		m.Field("widgets").Output = &commandspec.CommandOutput{Columns: []commandspec.Column{commandspec.ColumnFromFunc("A", "Cell")}}
		return steps(m.Page(m.Field("widgets"), offsets()), m.FillAll("workspaceId", "WorkspaceID"),
			m.Document("Names", "query($id: ID!) { widget(id: $id, workspaceId: \"w\") { name } names }"))
	}))
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.g.settled.typesFile().source()
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(strings.Fields(string(b)), " ")
	for _, want := range []string{
		`type Color string`, `ColorRed Color = "RED"`, `CaseLow Case = "low"`, `Case_LOW Case = "LOW"`,
		"type WidgetInput struct { Name string `json:\"name\"` WorkspaceID commands.ID `json:\"workspaceId\"` Color commands.Opt[Color] `json:\"color,omitzero\"`",
		"Key commands.Opt[commands.Secret] `json:\"key,omitzero\"`",
		"type WidgetListVars struct { WorkspaceID commands.ID `json:\"workspaceId\"` Color *Color `json:\"color,omitzero\"` Limit *int",
		"Tags []string `json:\"tags,omitzero\"` Since *commands.Time",
		"type WidgetListResult struct { Rows []WidgetListRow `json:\"rows\"` Total int",
		"type WidgetListRow struct { ID commands.ID `json:\"id\"` Name string `json:\"name\"` Color *Color `json:\"color,omitzero\"` Token commands.Secret",
		"Owner *WidgetListRowOwner `json:\"owner,omitzero\"`",
		"type WidgetDeleteArgs struct { ID commands.ID Note *string }",
		"type NamesVars struct { ID commands.ID", "type NamesResult struct { Widget *NamesResultWidget `json:\"widget,omitzero\"` Names []string",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("types_gen.go lacks %s", want)
		}
	}
	if t.Failed() {
		t.Logf("%s", b)
	}
	code := map[string]string{}
	for _, f := range m.g.settled.code {
		code[f.name] = f.goType
	}
	for name, want := range map[string]string{
		"WorkspaceID": "func(*commands.Ctx) (commands.ID, error)", "Risky": "func(WidgetDeleteArgs) bool", "Cell": "func(WidgetListRow) string",
	} {
		if code[name] != want {
			t.Errorf("Code.%s is %q, want %q", name, code[name], want)
		}
	}
}
