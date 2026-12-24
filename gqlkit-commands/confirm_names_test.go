package commands

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Blind test 8 (J66, J67): "{id}" in a confirmation showed the field id of
// an input object where the command has an argument id, so the question
// named another target than the request; and a null field printed "<nil>".
// Every placeholder × what is given (nothing, null, a value, by flag or
// JSON) shows the one argument it names, or fails generation.
func TestAConfirmationNamesOneArgument(t *testing.T) {
	t.Parallel()
	const sdl = `enum Role { ADMIN GUEST } input Ticket { id: ID note: String role: Role = ADMIN deep: Deep } input Deep { id: ID ref: Int = 4 }
type Query { a: Int } type Mutation { drop(id: ID!, role: Role, ticket: Ticket, other: Ticket): Int }`
	two := 2
	build := func(name string, edit func(m *commandgen.Model, c *commandspec.Command)) ([]byte, error) {
		res, err := buildWith(t, sdl, commandgen.Config{InputObjects: commandgen.InputObjects{Flatten: &two}}, hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			c := m.Field("drop")
			c.Confirm = &commandspec.Confirm{Message: "Drop [{" + name + "}]?"}
			if edit != nil {
				edit(m, c)
			}
			return nil
		}))
		if err != nil {
			return nil, err
		}
		return listJSON(t, res.Model.List), nil
	}
	given := map[string][]string{
		"id only":     {},
		"field flags": {"--ticket-id", "T1", "--other-id", "O1", "--ticket-role", "ADMIN", "--ticket-note", "hi", "--ticket-deep-id", "D1"},
		"role":        {"--role", "GUEST", "--ticket-id", "T1"},
		"nulls":       {"--ticket-json", `{"id":null,"note":null,"role":null,"deep":null}`},
		"JSON":        {"--ticket-json", `{"id":"T2","note":"no","deep":{"id":"D2","ref":null}}`, "--role", "ADMIN"},
	}
	wants := map[string]map[string]string{
		"id":             {"id only": "u1", "field flags": "u1", "role": "u1", "nulls": "u1", "JSON": "u1"},
		"role":           {"id only": "(none)", "field flags": "(none)", "role": "GUEST", "nulls": "(none)", "JSON": "ADMIN"},
		"ticket.id":      {"id only": "(none)", "field flags": "T1", "role": "T1", "nulls": "(none)", "JSON": "T2"},
		"other.id":       {"id only": "(none)", "field flags": "O1", "role": "(none)", "nulls": "(none)", "JSON": "(none)"},
		"ticket.note":    {"id only": "(none)", "field flags": "hi", "role": "(none)", "nulls": "(none)", "JSON": "no"},
		"ticket.role":    {"field flags": "ADMIN", "role": "ADMIN", "nulls": "(none)", "JSON": "ADMIN"},
		"ticket.deep.id": {"id only": "(none)", "field flags": "D1", "role": "(none)", "nulls": "(none)", "JSON": "D2"},
	}
	one := func(_ *commandgen.Model, c *commandspec.Command) { // only ticket has the fields
		c.Args = slices.DeleteFunc(c.Args, func(a *commandspec.Arg) bool { return a.Var == "other" })
	}
	for objects, edit := range map[string]func(m *commandgen.Model, c *commandspec.Command){"two objects": nil, "one object": one} {
		for name, by := range wants {
			if edit != nil && strings.HasPrefix(name, "other.") {
				continue
			}
			list, err := build(name, edit)
			if err != nil {
				t.Fatal(err)
			}
			for how, want := range by {
				e := newEnv(t, list)
				args := append([]string{"drop", "--id", "u1", "--dry-run"}, given[how]...)
				if i := slices.Index(args, "--other-id"); i > 0 && edit != nil {
					args = slices.Delete(args, i, i+2)
				}
				r := e.run("", args...)
				var out struct{ Confirm string }
				if err := json.Unmarshal([]byte(r.stdout), &out); err != nil || out.Confirm != "Drop ["+want+"]?" {
					t.Errorf("%s, {%s}, %s: %q, want %q: %s", objects, name, how, out.Confirm, want, r.stderr)
				}
			}
		}
	}
	// A bare name two things have, none of them an argument, says neither.
	for name, c := range map[string]struct {
		edit func(m *commandgen.Model, c *commandspec.Command)
		want string // what the error says; "" generates
	}{
		"note":    {nil, "{note} may be ticket.note or other.note"},
		"deep.id": {nil, "{deep.id} may be ticket.deep.id or other.deep.id"},
		"nope":    {nil, "{nope} names no argument"},
	} {
		if _, err := build(name, c.edit); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("{%s}: %v, want %q", name, err, c.want)
		}
	}
	if _, err := build("note", one); err != nil {
		t.Errorf("a field's own name, which no other has: %v", err)
	}
	value := func(m *commandgen.Model, c *commandspec.Command) {
		one(m, c)
		m.Values["note"] = &commandspec.Value{}
		c.Values = append(c.Values, "note")
		c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap} // the code may read it
	}
	if _, err := build("note", value); err == nil || !strings.Contains(err.Error(), "{note} may be ticket.note or the value note") {
		t.Errorf("a field and a value of one name: %v", err)
	}
	if _, err := build("note", func(m *commandgen.Model, c *commandspec.Command) {
		one(m, c)
		if err := m.Fill(c, "ticket.note", "note"); err != nil {
			t.Error(err)
		}
	}); err != nil {
		t.Errorf("a field that the value of its name fills: %v", err)
	}
}
