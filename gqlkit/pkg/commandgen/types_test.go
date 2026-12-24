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
		`type Color string`, `ColorRed Color = "RED"`, `Case_low Case = "low"`, `Case_LOW Case = "LOW"`,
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

// TestOwnConditions: where two types have a secret field of one name and other
// conditions, the settings say which type has which.
func TestOwnConditions(t *testing.T) {
	t.Parallel()
	const sdl = `type Var { value: String! secret: Boolean! } type Reveal { value: String! } type Box { vars: [Var!]! }
type Query { box: Box } type Mutation { reveal: Reveal }`
	m, err := front(t, sdl, Config{}, Hook(func(m *Model) error {
		m.App.Name, m.Secrets.Fields = "acme", []string{"Var.value", "Reveal.value"}
		m.Secrets.When = map[string]string{"Var.value": "secret"}
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.g.settled.mountFile().source()
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(strings.Fields(string(b)), " ")
	if want := `Secrets: map[string]string{ "Var.value": "secret", "value": "", }, Leads: map[string]map[string]string{ "Box": {"vars": "Var"}, "query": {"box": "Box"}, },`; !strings.Contains(text, want) {
		t.Errorf("mount_gen.go lacks %s\n%s", want, b)
	}
}

// TestArgsHoldFilledFlag: an argument a function fills and that has a flag of
// its own is in the Args of a wrapper or a condition, since it can be typed.
func TestArgsHoldFilledFlag(t *testing.T) {
	t.Parallel()
	m, err := front(t, frontSDL, scalars(), Hook(func(m *Model) error {
		c := m.Field("deleteWidget")
		c.Confirm = &commandspec.Confirm{If: "Risky"}
		return steps(m.FillAll("workspaceId", "WorkspaceID"), m.Edit("deleteWidget", func(c *commandspec.Command) error {
			c.Arg("workspaceId").Flag = "workspace"
			return nil
		}))
	}))
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.g.settled.typesFile().source()
	if err != nil {
		t.Fatal(err)
	}
	if want := "type WidgetDeleteArgs struct { ID commands.ID WorkspaceID commands.ID Note *string }"; !strings.Contains(strings.Join(strings.Fields(string(b)), " "), want) {
		t.Errorf("types_gen.go lacks %s:\n%s", want, b)
	}
}

// TestPublicNames: a field named as a secret one of another type, and the way
// to it, are written for documents the generator does not see.
func TestPublicNames(t *testing.T) {
	t.Parallel()
	const sdl = `type Sess { token: String } type Badge { token: String sess: Sess } interface Any { token: String } type Kept implements Any { token: String }
type Deep { badge: Badge, id: ID } type Plain { id: ID } type Query { deep: Deep plain: Plain sess: Sess any: Any }`
	m, err := front(t, sdl, Config{}, Hook(func(m *Model) error {
		m.App.Name, m.Secrets.Fields = "acme", []string{"Sess.token", "Kept.token"}
		m.Secrets.Public = []string{"Badge.token"}
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.g.settled.mountFile().source()
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(strings.Fields(string(b)), " ")
	if want := `Public: []string{"Badge.token"}, Leads: map[string]map[string]string{ "Deep": {"badge": "Badge"}, "query": {"deep": "Deep"}, },`; !strings.Contains(text, want) {
		t.Errorf("mount_gen.go lacks %s\n%s", want, b)
	}
}
