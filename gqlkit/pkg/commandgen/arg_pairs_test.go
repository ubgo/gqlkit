package commandgen

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// argSetting is one setting a hook makes on an argument.
type argSetting struct {
	name string
	set  func(m *Model, c *commandspec.Command, a *commandspec.Arg)
}

// pairSettings are the settings of an argument that say how it is given or
// what it sends, each with a value that makes sense alone.
var pairSettings = []argSetting{
	{"Secret", func(_ *Model, _ *commandspec.Command, a *commandspec.Arg) { a.Secret = true }},
	{"File", func(_ *Model, _ *commandspec.Command, a *commandspec.Arg) { a.File = true }},
	{"Bool", func(_ *Model, _ *commandspec.Command, a *commandspec.Arg) {
		a.Bool = &commandspec.BoolMap{True: "A", False: "B"}
	}},
	{"Invert", func(_ *Model, _ *commandspec.Command, a *commandspec.Arg) { a.Invert = &commandspec.Invert{} }},
	{"Choices", func(_ *Model, _ *commandspec.Command, a *commandspec.Arg) {
		a.Choices = []string{"A", "B"}
		if a.Kind == commandspec.ArgInt {
			a.Choices = []string{"1", "2"}
		}
	}},
	{"Default", func(_ *Model, _ *commandspec.Command, a *commandspec.Arg) {
		a.Default = map[string]any{"int": 1.0, "bool": true, "time": "7d", "json": map[string]any{"a": 1.0}, "object": map[string]any{"a": 1.0}}[a.Kind]
		if a.Default == nil {
			a.Default = "A"
		}
		if a.List {
			a.Default = []any{a.Default}
		}
	}},
	{"Positional", func(_ *Model, _ *commandspec.Command, a *commandspec.Arg) { a.Positional = 1 }},
	{"Variadic", func(_ *Model, _ *commandspec.Command, a *commandspec.Arg) { a.Positional, a.Variadic = 1, true }},
	{"Source", func(m *Model, c *commandspec.Command, a *commandspec.Arg) {
		m.Values = map[string]*commandspec.Value{"v": {Flag: commandspec.Ptr("")}}
		c.Values, a.Source = []string{"v"}, &commandspec.ArgSource{Value: "v"}
	}},
	{"Global", func(_ *Model, _ *commandspec.Command, a *commandspec.Arg) {
		a.Flag, a.Global = "", commandspec.FlagLimit
	}},
	{"Short", func(_ *Model, _ *commandspec.Command, a *commandspec.Arg) { a.Short = "z" }},
	{"HiddenFlag", func(_ *Model, _ *commandspec.Command, a *commandspec.Arg) { a.HiddenFlag = true }},
}

// notPaired are the fields of an argument that no pair is about, and why.
var notPaired = map[string]string{
	"Name": "how it is called", "Var": "what it fills", "Field": "what it fills", "Doc": "text", "Flag": "its name", "FlagYields": "computed",
	"Type": "each pair is tried on every type", "Kind": "each pair is tried on every type", "List": "each pair is tried on every type", "Required": "the schema's",
	"Needs": "computed", "Items": "computed", "SendDefault": "computed: every default of a hook is sent",
}

// refusedPairs are the pairs where one setting would be ignored or would
// make nonsense of the other.
var refusedPairs = map[string]bool{
	"Secret File": true, "Secret Bool": true, "Secret Invert": true, "Secret Choices": true, "Secret Positional": true, "Secret Variadic": true,
	"File Bool": true, "File Invert": true, "File Choices": true, "Bool Invert": true, "Source Global": true,
	"Global Short": true, // Global takes the flag away, and a short form needs one
}

// Blind test 8 (J4): Secret and File on one argument was taken, help asked
// for a file path on stdin, and the path was sent as the secret. Every pair
// of an argument's settings, on every type, is refused at generation
// (refusedPairs) or taken with both in force; a pair whose settings do not
// fit the type alone is not tried.
func TestEveryPairOfArgumentSettings(t *testing.T) {
	t.Parallel()
	fields := reflect.TypeFor[commandspec.Arg]()
	for i := range fields.NumField() {
		name := fields.Field(i).Name
		known := notPaired[name] != ""
		for _, s := range pairSettings {
			known = known || s.name == name
		}
		if !known {
			t.Errorf("Arg.%s is in neither pairSettings nor notPaired: say what it does beside the other settings", name)
		}
	}
	schema := filepath.Join(t.TempDir(), "s.graphql")
	const sdl = "enum E { A B } scalar J scalar T input O { a: Int } type Query { q(text: String, int: Int, bool: Boolean, enum: E, time: T, json: J, obj: O, texts: [String!], enums: [E!], ints: [Int!], objs: [O!], times: [T!], jsons: [J!], grids: [[Int!]!]): Int }"
	if err := os.WriteFile(schema, []byte(sdl), 0o600); err != nil {
		t.Fatal(err)
	}
	try := func(arg string, settings ...argSetting) error {
		_, err := Build(Config{Schema: []string{schema}, Package: "list", Scalars: map[string]string{"J": commandspec.ArgJSON, "T": commandspec.ArgTime}}, Hook(func(m *Model) error {
			c := m.Field("q")
			a := c.Arg(arg)
			if a == nil {
				a = c.Whole(arg)
			}
			for _, s := range settings {
				s.set(m, c, a)
			}
			return nil
		}))
		return err
	}
	tried := map[string]bool{}
	for _, arg := range []string{"text", "int", "bool", "enum", "time", "json", "obj", "texts", "enums", "ints", "objs", "times", "jsons", "grids"} {
		fits := map[string]bool{}
		for _, s := range pairSettings {
			err := try(arg, s)
			fits[s.name] = err == nil
			if list := strings.HasSuffix(arg, "s"); err == nil && list && (s.name == "Bool" || s.name == "Invert") {
				t.Errorf("%s alone is taken on %s: a switch sends one value", s.name, arg)
			}
		}
		for i, a := range pairSettings {
			for _, b := range pairSettings[i+1:] {
				pair := a.name + " " + b.name
				if b.name == "Positional" && strings.HasSuffix(arg, "s") {
					pair = a.name + " Variadic" // a list is, at the last position
				}
				if !fits[a.name] || !fits[b.name] {
					continue
				}
				tried[pair] = true
				switch err := try(arg, a, b); {
				case refusedPairs[pair] && err == nil:
					t.Errorf("%s with %s is taken on %s: one of them does nothing", a.name, b.name, arg)
				case refusedPairs[pair] && !strings.Contains(err.Error(), "argument "+arg):
					t.Errorf("%s on %s: %v does not name the argument", pair, arg, err)
				case !refusedPairs[pair] && err != nil:
					t.Errorf("%s with %s is refused on %s: %v", a.name, b.name, arg, err)
				}
			}
		}
	}
	for pair := range refusedPairs {
		if !tried[pair] {
			t.Errorf("%s: no type takes both, so nothing refuses it", pair)
		}
	}
}

// A switch sends one of the choices left, or generation fails.
func TestASwitchSendsAChoice(t *testing.T) {
	t.Parallel()
	for _, arg := range []string{"text: String", "mode: Mode"} {
		for _, sends := range []string{"A", "C"} {
			name, _, _ := strings.Cut(arg, ":")
			schema := filepath.Join(t.TempDir(), "s.graphql")
			if err := os.WriteFile(schema, []byte("enum Mode { A B C } type Query { q("+arg+"): Int }"), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := Build(Config{Schema: []string{schema}, Package: "list"}, Hook(func(m *Model) error {
				a := m.Field("q").Arg(name)
				a.Choices, a.Bool = []string{"A", "B"}, &commandspec.BoolMap{True: sends, False: "B"}
				return nil
			}))
			if refused := err != nil; refused != (sends == "C") {
				t.Errorf("%s with the choices A and B, a switch that sends %s: %v", arg, sends, err)
			}
		}
	}
}
