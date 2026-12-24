package commandgen

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const factsSDL = `
type Query { item(id: ID!, i: In): Item items(limit: Int, offset: Int): Page! }
type Mutation { del(id: ID!): Boolean! put(id: ID!, name: String): Item }
type Page { rows: [Item!]! } type Item { id: ID! name: String } input In { a: String }
`

// The settings of a command, an argument and an operation. Every other field is
// a fact, and TestAHookChangesNoFact wants it refused: a new field of one of
// these structs has to stand in one of the two lists.
var (
	commandSettingNames = []string{"Name", "Aliases", "Custom", "Summary", "Doc", "Examples", "Hidden", "Sensitive", "Args", "Confirm", "Output", "Secrets", "NoFlags"}
	argSettingNames     = []string{"Default", "Choices", "Flag", "Short", "Positional", "Variadic", "Secret", "SecretFields", "File", "Bool", "Invert", "Doc", "Fill", "Set"}
)

// P22: what the generator reads from the schema is no setting. A hook that
// changes it would make a command that says one thing and does another.
func TestAHookChangesNoFact(t *testing.T) {
	t.Parallel()
	other := func(v reflect.Value) {
		switch v.Kind() {
		case reflect.String:
			v.SetString("zz")
		case reflect.Bool:
			v.SetBool(!v.Bool())
		case reflect.Pointer:
			v.Set(reflect.New(v.Type().Elem()))
		default:
			t.Fatalf("no other value for a %s", v.Kind())
		}
	}
	try := func(of any, name string, settings []string, thing func(m *Model) any) {
		typ := reflect.TypeOf(of)
		for i := range typ.NumField() {
			field := typ.Field(i)
			if !field.IsExported() || strings.Contains(" "+strings.Join(settings, " ")+" ", " "+field.Name+" ") {
				continue
			}
			_, err := front(t, factsSDL, Config{}, Hook(func(m *Model) error {
				other(reflect.ValueOf(thing(m)).Elem().Field(i))
				return nil
			}))
			if err == nil || !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(field.Name)) || !strings.Contains(err.Error(), "hook") {
				t.Errorf("%s.%s changed: %v", name, field.Name, err)
			}
		}
	}
	try(commandspec.Command{}, "a query", commandSettingNames, func(m *Model) any { return m.Field("item") })
	try(commandspec.Command{}, "a change", commandSettingNames, func(m *Model) any { return m.Field("del") })
	try(commandspec.Arg{}, "an argument", argSettingNames, func(m *Model) any { return m.Field("put").Arg("name") })
	try(commandspec.Arg{}, "a field", argSettingNames, func(m *Model) any { return m.Field("item").Arg("i.a") })
	try(commandspec.Arg{}, "an object", argSettingNames, func(m *Model) any { return m.Field("item").Whole("i") })
	try(Operation{}, "an operation", nil, func(m *Model) any { return m.Operation(m.Field("item")) })
	try(Model{}, "the model", []string{"Package"}, func(m *Model) any { return m })

	added := func(change func(c *commandspec.Command)) func(*Model) error {
		return func(m *Model) error {
			c := &commandspec.Command{Name: "own", Summary: "Own", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}}
			change(c)
			m.Add(c)
			return nil
		}
	}
	for want, hook := range map[string]func(*Model) error{
		"command item: Kind is the schema's, query; a hook cannot change it":   func(m *Model) error { m.Field("item").Kind = commandspec.KindMutation; return nil },
		"command put: argument name: Var is the schema's, name; a hook cannot": func(m *Model) error { m.Field("put").Arg("name").Var = "id"; return nil },
		"command item: a hook changed Selection; use m.Select":                 func(m *Model) error { m.Field("item").Selection = "name"; return nil },
		"command item: a hook changed Document; use m.Select":                  func(m *Model) error { m.Field("item").Document = "x"; return m.Select(m.Field("item"), "id") },
		"command items: a hook changed Paging; use m.Page":                     func(m *Model) error { p := offsets(); m.Field("items").Paging = &p; return nil },
		"command del: argument name is of another command": func(m *Model) error {
			c := m.Field("del")
			c.Args = append(c.Args, m.Field("put").Arg("name"))
			return nil
		},
		"command del: argument id stands in Args twice":                                 func(m *Model) error { c := m.Field("del"); c.Args = append(c.Args, c.Args...); return nil },
		"a hook changed the schema":                                                     func(m *Model) error { m.Schema.Types["Item"].Fields = m.Schema.Types["Item"].Fields[:1]; return nil },
		"command own: Field is written by the generator, for a command it makes itself": added(func(c *commandspec.Command) { c.Field = "del" }),
		"command own: Kind is written by the generator":                                 added(func(c *commandspec.Command) { c.Kind = commandspec.KindQuery }),
	} {
		if _, err := front(t, factsSDL, Config{}, Hook(hook)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v does not say %q", err, want)
		}
	}
	// What the model's own methods write is no change of a hook's.
	if _, err := front(t, factsSDL, Config{}, Hook(added(func(c *commandspec.Command) { c.Kind = commandspec.KindCustom })), Hook(func(m *Model) error {
		return steps(m.Page(m.Field("items"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: "rows"}), m.Select(m.Field("items"), "id"))
	})); err != nil {
		t.Error(err)
	}
	// A filter gets the same operation.
	if _, err := front(t, factsSDL, Config{}, Filter(func(op *Operation) bool { op.Kind = "x"; return true })); err == nil || !strings.Contains(err.Error(), "Kind") {
		t.Errorf("a filter that changes an operation: %v", err)
	}
}

// Paging taken away again leaves the whole answer.
func TestNoPaging(t *testing.T) {
	t.Parallel()
	m, err := front(t, factsSDL, Config{}, Hook(func(m *Model) error {
		items := m.Field("items")
		return steps(m.Page(items, commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: "rows"}), m.Page(items, commandspec.PagingSpec{}))
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c := m.Field("items"); c.List || c.Selection != "rows { id name }" {
		t.Errorf("List %t, Selection %q", c.List, c.Selection)
	}
}

// P24: a refusal of the model fails the generation, whether the hook gives it
// back or not.
func TestARefusalIsNotLost(t *testing.T) {
	t.Parallel()
	item := func(m *Model) *commandspec.Command { return m.Field("item") }
	refused := map[string]func(m *Model) error{
		"Fill":          func(m *Model) error { return m.Fill(item(m), "nope", "Nope") },
		"FillWhenGiven": func(m *Model) error { return m.FillWhenGiven(item(m), "nope", "Nope") },
		"FillAll":       func(m *Model) error { return m.FillAll("nope", "Nope") },
		"Set":           func(m *Model) error { return m.Set(item(m), "nope", 1) },
		"Positional":    func(m *Model) error { return m.Positional(item(m), "nope") },
		"Edit":          func(m *Model) error { return m.Edit("nope", func(*commandspec.Command) error { return nil }) },
		"Rename":        func(m *Model) error { return m.Rename("nope", "x") },
		"Page":          func(m *Model) error { return m.Page(item(m), commandspec.PagingSpec{Style: "nope"}) },
		"Select":        func(m *Model) error { return m.Select(nil, "nope") },
		"Copy":          func(m *Model) error { _, err := m.Copy(nil, "nope"); return err },
		"Document":      func(m *Model) error { return m.Document("Nope", "query { nope }") },
	}
	typ := reflect.TypeOf(&Model{})
	for i := range typ.NumMethod() {
		f := typ.Method(i)
		last := f.Type.NumOut() - 1
		if last >= 0 && f.Type.Out(last) == reflect.TypeFor[error]() && refused[f.Name] == nil {
			t.Errorf("Model.%s can refuse, and nothing here tries it", f.Name)
		}
	}
	for name, call := range refused {
		var said error
		_, err := front(t, factsSDL, Config{}, Hook(func(m *Model) error { said = call(m); return nil }))
		if said == nil || err == nil || !strings.Contains(err.Error(), said.Error()) {
			t.Errorf("%s refused with %v, dropped, gives %v", name, said, err)
		}
		_, err = front(t, factsSDL, Config{}, Hook(call))
		if err == nil || strings.Count(err.Error(), said.Error()) != 1 {
			t.Errorf("%s, given back, is told once: %v", name, err)
		}
		_, err = front(t, factsSDL, Config{}, Hook(func(m *Model) error { _ = call(m); return fmt.Errorf("another") }))
		if err == nil || !strings.Contains(err.Error(), said.Error()) || !strings.Contains(err.Error(), "another") {
			t.Errorf("%s, dropped beside another fault: %v", name, err)
		}
	}
}

// P23: a name that is a query and a mutation picks neither.
func TestANameThatIsAQueryAndAMutation(t *testing.T) {
	t.Parallel()
	const sdl = `type Query { wipe(id: ID!): String other: Int } type Mutation { wipe(id: ID!): Boolean! }`
	ask := func(c *commandspec.Command) error { c.Confirm = &commandspec.Confirm{}; return nil }
	for name, hook := range map[string]func(*Model) error{
		"Field":  func(m *Model) error { return ask(m.Field("wipe")) },
		"Edit":   func(m *Model) error { return m.Edit("wipe", ask) },
		"Rename": func(m *Model) error { return m.Rename("wipe", "box wipe") },
	} {
		_, err := front(t, sdl, Config{}, Hook(hook))
		if want := name + `: the schema has a query and a mutation wipe; use m.Query("wipe") or m.Mutation("wipe")`; err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v does not say %q", err, want)
		}
	}
	if _, err := front(t, sdl, Config{}, Hook(func(m *Model) error { m.Query("wipe").Name = "box show"; return ask(m.Mutation("wipe")) })); err != nil {
		t.Error(err)
	}
	// One of them is no command, or has two.
	if _, err := front(t, sdl, Config{}, Filter(func(op *Operation) bool { return op.Kind == commandspec.KindMutation }), Hook(func(m *Model) error {
		_, err := m.Copy(m.Field("wipe"), "wipe again")
		return steps(err, m.Rename("wipe", "box wipe"))
	})); err != nil {
		t.Error(err)
	}
}
