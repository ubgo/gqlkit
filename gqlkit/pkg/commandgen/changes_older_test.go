package commandgen

import (
	"cmp"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// olderHook is the app of testdata/older: a word that is required and one
// that is not, a list of words, two words in another order, a value with a
// flag, a secret, defaults of a hook, pages and a question.
func olderHook(m *Model) error {
	m.App.Name = "acme"
	m.Values = map[string]*commandspec.Value{"region": {Flag: commandspec.Ptr("region"), Short: "r"}}
	m.Secrets.Fields = []string{"Item.secret"}
	m.Field("createItem").Arg("key").Secret = true
	m.Field("count").Arg("since").Default = "7d"
	m.Field("swap").Confirm = &commandspec.Confirm{When: ".b > 3"}
	return steps(
		positional(m, "item", "id"), positional(m, "count", "id"), positional(m, "addTags", "id", "tags..."), positional(m, "swap", "b", "a"),
		m.Fill(m.Field("count"), "region", "region"),
		page(m, "items", commandspec.PagingSpec{Style: commandspec.PagingOffset}),
		page(m, "conn", commandspec.PagingSpec{Style: commandspec.PagingRelay}),
	)
}

// olderConfig is what the app of testdata/older generates with.
func olderConfig(schema, out string) Config {
	return Config{Schema: []string{schema}, Output: out, Package: "cmdlist", Naming: Naming{Command: GroupVerb()}, Scalars: map[string]string{"DateTime": commandspec.ArgTime, "Meta": commandspec.ArgJSON}}
}

// olderChanges regenerates the app of testdata/older over the list v0.14.4
// wrote for it (its own text, made with that release), with the schema
// edited by replacing old by cur.
func olderChanges(t *testing.T, old, cur string) []string {
	t.Helper()
	sdl, err := os.ReadFile(filepath.Join("testdata", "older", "schema.graphql"))
	if err != nil {
		t.Fatal(err)
	}
	list, err := os.ReadFile(filepath.Join("testdata", "older", "commands_v0.14.4.go.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(sdl), old) {
		t.Fatalf("the schema has no %q", old)
	}
	dir := t.TempDir()
	schema, out := filepath.Join(dir, "s.graphql"), filepath.Join(dir, "cmdlist")
	if err := cmp.Or(os.WriteFile(schema, []byte(strings.ReplaceAll(string(sdl), old, cur)), 0o600), os.Mkdir(out, 0o700), os.WriteFile(filepath.Join(out, "commands_gen.go"), list, 0o600)); err != nil {
		t.Fatal(err)
	}
	sum, err := Generate(olderConfig(schema, out), Hook(olderHook))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range sum.Changes {
		line := c.Kind + " | " + c.Text
		if !c.Breaks {
			line = keeps + line
		}
		got = append(got, line)
	}
	slices.Sort(got)
	return got
}

// Blind test 8 (J1): the first regeneration over a list v0.14.4 wrote named
// changes that never happened ("tags in the answer is a list, was one
// value", "--id added, required" beside the word ID) under "scripts that
// call these may break". Over that release's own text only what changed is
// told, and a real change of what it does hold still is.
func TestChangesOverAListOfV0144(t *testing.T) {
	t.Parallel()
	second := []string{
		keeps + "flag-added | count get: --id added",
		keeps + "flag-added | item get: --id added",
		keeps + "flag-added | swap: --a added",
		keeps + "flag-added | swap: --b added",
		keeps + "flag-added | tag add: --id added",
		keeps + "flag-added | tag add: --tags added",
	}
	for _, tc := range []struct {
		name, old, cur string
		want           []string
	}{
		{name: "nothing changed"},
		{"a word of another type", "swap(a: Int!", "swap(a: String!", []string{"type | swap: A takes String, was Int"}},
		{"a word of a narrower type", "item(id: ID!", "item(id: Int!", []string{"type | item get: ID takes Int, was ID"}},
		{"a word now required", "count(id: ID,", "count(id: ID!,", []string{"required | count get: ID is now required"}},
		{"a new required argument", "item(id: ID!,", "item(id: ID!, area: Int!,", []string{"flag-added | item get: --area added, required"}},
		{"a new required field with a flag", "input Contact {", "input Contact { role: String!", []string{"flag-added | item create: --role added, required"}},
		{"an answer field gone", "count: Int! meta", "total: Int! meta", []string{
			"answer | conn list: the answer no longer holds edges.node.count", "answer | item create: the answer no longer holds count", "answer | item get: the answer no longer holds count",
			"answer | item list: the answer no longer holds count", "answer | tag add: the answer no longer holds count",
		}},
		{"an answer that is a list now", "tags: [String!]!): Item!", "tags: [String!]!): [Item!]!", []string{"answer | tag add: answers [Item], was Item"}},
	} {
		got := olderChanges(t, tc.old, tc.cur)
		want := slices.Concat(second, tc.want)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s: changes\n  %s\nwant\n  %s", tc.name, strings.Join(got, "\n  "), strings.Join(want, "\n  "))
		}
	}
}

// filledSince are the fields of a list the generator fills by itself that
// v0.14.4 did not have, partSince the ones that came inside one of them,
// and authorSince the ones only a hook sets, which no list of that release
// can lack: its generator refused them.
var (
	filledSince = []string{"List.Inputs", "List.Types", "List.Outputs", "List.AppFlags", "Command.Answer", "Arg.Needs", "Arg.Items", "PagingSpec.Keep", "Arg.FlagYields", "Secrets.Types"}
	partSince   = []string{"InputType.", "InputField.", "AnswerTypes.", "FlagSettings.", "FlagSetting.", "SecretField."}
	authorSince = []string{"List.GroupSummaries", "CustomSpec.MoreArgs", "CustomSpec.Select", "CustomFlag.Required", "CustomFlag.Choices", "Confirm.Match"}
)

// A field added to the list needs a line in one of the three
// (testdata/older/fields.txt is every field of v0.14.4), and a list that
// lacks any one, any two or all of the filled ones, with and without the
// flag beside a word, changes nothing but by that flag. The guard before
// this one took one fact away at a time and kept the others, so it missed
// what is false only where two are gone, as in every real older list: an
// answer's lists are in Outputs and in Answer.
func TestChangesSayNothingOfAFactAListLacks(t *testing.T) {
	t.Parallel()
	text, err := os.ReadFile(filepath.Join("testdata", "older", "fields.txt"))
	if err != nil {
		t.Fatal(err)
	}
	then := strings.Fields(string(text))
	now := listFields(reflect.TypeFor[commandspec.List](), map[reflect.Type]bool{})
	for _, f := range now {
		part := slices.ContainsFunc(partSince, func(p string) bool { return strings.HasPrefix(f, p) })
		if !part && !slices.Contains(then, f) && !slices.Contains(filledSince, f) && !slices.Contains(authorSince, f) {
			t.Errorf("%s is new since v0.14.4: put it in filledSince (the generator fills it) or authorSince (a hook sets it)", f)
		}
	}
	m, err := Build(olderConfig(filepath.Join("testdata", "older", "schema.graphql"), ""), Hook(olderHook))
	if err != nil {
		t.Fatal(err)
	}
	cur := m.Model.List
	for i, a := range filledSince {
		if !slices.Contains(now, a) {
			t.Errorf("filledSince names %s, which no list has", a)
		}
		for _, b := range filledSince[i:] {
			unsaid(t, cur, a, b)
		}
	}
	unsaid(t, cur, filledSince...)
}

// unsaid compares cur with itself without some fields.
func unsaid(t *testing.T, cur *commandspec.List, fields ...string) {
	t.Helper()
	for _, flags := range []bool{true, false} {
		old := commandspec.Clone(cur)
		without(reflect.ValueOf(old), fields)
		words := 0
		for _, c := range old.Commands {
			for _, a := range c.Args {
				if a.Positional > 0 && !flags {
					a.Flag = ""
					words++
				}
			}
		}
		got := listChanges(old, cur, commandspec.MountInput{})
		if slices.ContainsFunc(got, func(c SummaryChange) bool { return c.Breaks || flags }) || len(got) != words {
			t.Errorf("without %v, flags beside words %v: %d words and\n%s", fields, flags, words, changeLines(got))
		}
	}
}

// listFields are the fields of a type and of all it holds, Type.Field.
func listFields(typ reflect.Type, seen map[reflect.Type]bool) []string {
	switch typ.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Map:
		return listFields(typ.Elem(), seen)
	case reflect.Struct:
	default:
		return nil
	}
	if seen[typ] {
		return nil
	}
	seen[typ] = true
	var out []string
	for i := range typ.NumField() {
		f := typ.Field(i)
		out = append(append(out, typ.Name()+"."+f.Name), listFields(f.Type, seen)...)
	}
	return out
}

// without empties the fields (Type.Field) of a value and of all it holds.
func without(v reflect.Value, fields []string) {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			without(v.Elem(), fields)
		}
	case reflect.Slice:
		for i := range v.Len() {
			without(v.Index(i), fields)
		}
	case reflect.Map:
		for _, k := range v.MapKeys() {
			if v.Type().Elem().Kind() == reflect.Pointer {
				without(v.MapIndex(k), fields)
			}
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if slices.Contains(fields, v.Type().Name()+"."+v.Type().Field(i).Name) {
				v.Field(i).SetZero()
			} else {
				without(v.Field(i), fields)
			}
		}
	}
}

// Every way to give what another way gave already: a flag beside a word, a
// value's flag beside the app's settings, a field's flag beside the
// object's JSON and the object's flag beside its fields' keep a script that
// used the first. One that gives something new, or whose first way went
// with it, breaks it.
func TestChangesOfASecondWay(t *testing.T) {
	t.Parallel()
	const sdl = `
input Boat { name: String! size: Int crew: Crew! }
input Crew { chief: String! }
type Query { boats(harbor: String!, id: ID!): Int! }
type Mutation { addBoat(boat: Boat!): Int! }`
	type app struct {
		flatten int
		hook    func(m *Model) error
	}
	build := func(a app) *commandspec.List {
		t.Helper()
		schema := filepath.Join(t.TempDir(), "s.graphql")
		if err := os.WriteFile(schema, []byte(sdl), 0o600); err != nil {
			t.Fatal(err)
		}
		m, err := Build(Config{Schema: []string{schema}, Package: "cmdlist", InputObjects: InputObjects{Flatten: &a.flatten}}, Hook(named), Hook(a.hook))
		if err != nil {
			t.Fatal(err)
		}
		return m.Model.List
	}
	filled := func(flag string) func(m *Model) error {
		return func(m *Model) error {
			m.Values = map[string]*commandspec.Value{"harbor": {Flag: &flag}}
			return m.Fill(m.Field("boats"), "harbor", "harbor")
		}
	}
	word := func(flag bool) func(m *Model) error {
		return func(m *Model) error {
			c := m.Field("boats")
			err := m.Positional(c, "id")
			if !flag {
				c.Arg("id").Flag = ""
			}
			return err
		}
	}
	whole := func(flag string) func(m *Model) error {
		return func(m *Model) error {
			c := m.Field("addBoat")
			c.Arg("boat.name").Default = "Ann" // else a field is needed, not the object
			c.Arg("boat.crew.chief").Default = "Bo"
			c.Whole("boat").Flag = flag
			return nil
		}
	}
	none := func(*Model) error { return nil }
	for _, tc := range []struct {
		name     string
		was, now app
		want     []string // the lines that break; none is that no line does
		adds     string   // what is added
	}{
		{"a word", app{1, word(false)}, app{1, word(true)}, nil, "--id"},
		{"a value", app{1, filled("")}, app{1, filled("harbor")}, nil, "--harbor"},
		{"fields", app{0, none}, app{2, none}, nil, "--name"},
		{"a field deeper down", app{1, none}, app{2, none}, nil, "--chief"},
		{"the object", app{2, whole("")}, app{2, whole("boat-json")}, nil, "--boat-json"},
		{"a word that went", app{1, word(false)}, app{1, none}, []string{"boats: --id added, required", "boats: takes none by position, was `ID`"}, ""},
	} {
		for _, inputs := range []bool{true, false} {
			old, cur := build(tc.was), build(tc.now)
			if !inputs {
				old.Inputs = nil
			}
			var breaks []string
			added := false
			for _, c := range listChanges(old, cur, commandspec.MountInput{}) {
				if c.Breaks {
					breaks = append(breaks, c.Text)
				}
				added = added || !c.Breaks && strings.HasSuffix(c.Text, tc.adds+" added")
			}
			slices.Sort(breaks)
			if !slices.Equal(breaks, tc.want) || !added && tc.adds != "" {
				t.Errorf("%s (Inputs known %v): breaks %q, %s added %v", tc.name, inputs, breaks, tc.adds, added)
			}
		}
	}
}
