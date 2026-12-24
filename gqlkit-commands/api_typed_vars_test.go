package commands

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// typedVarWords are texts for a variable of every type.
var typedVarWords = []string{
	"RED", "red", "dark_blue", "nope", " red", "5", " 5", "05", "007", "+7", "-3", "1.5", ".5", "+2", "1e3", "0.10", "5.0", "2147483648", "12345678901234567890", "9007199254740993", "0.1000000000000000055511",
	"true", "false", "TRUE", "True", "t", "f", "T", "F", "0", "1", "yes", "maybe", "7d", "2030-01-02T03:04:05Z", "2030-01-02", "20300102",
	`{"a":1}`, `{"a":1`, `{"a":1,}`, `{a:1}`, `{"a":1} x`, "{}", `"open`, "x y", "a,b", "red,DARK_BLUE", "1,2",
}

// typedVarTypes are the types of a variable and how a flag of each reads
// its text: the built-in scalars, an enum, a scalar of every kind, a list of
// each, and lists of lists.
var typedVarTypes = map[string]string{
	"Int": "Int", "Float": "Float", "Boolean": "Boolean", "String": "String", "ID": "ID", "Color": "Color", "Big": "Big", "Dec": "Dec", "Yes": "Yes", "When": "When", "Day": "Day", "Zip": "Zip", "Doc": "Doc",
	"Ints": "[Int]", "Floats": "[Float!]", "Booleans": "[Boolean]", "Strings": "[String!]", "IDs": "[ID!]", "Colors": "[Color!]", "Bigs": "[Big]", "Whens": "[When]", "Zips": "[Zip!]",
	"Grid": "[[Int!]!]", "Hues": "[[Color!]!]",
}

// TestAVariableIsReadAsTheFlag (blind test 7, I43; blind test 9, K52, K55):
// every type × every text is sent by api graphql's --var and --var-stdin,
// and as a value a lookup's document takes, as the argument's flag sends
// it, and refused where the flag refuses it. With hooked, hooks gave every
// argument of the type another kind or fewer choices: the type is still
// read as the schema and Config.Scalars say, since a document written by
// hand is no command of the app.
func TestAVariableIsReadAsTheFlag(t *testing.T) {
	t.Parallel()
	matrix(t)
	for field, typ := range typedVarTypes {
		t.Run(typ, func(t *testing.T) {
			t.Parallel()
			lists := map[bool][]byte{false: typedVarsList(t, field, typ, false), true: typedVarsList(t, field, typ, true)}
			sent := func(hooked bool, stdin, variable string, args ...string) (int, string, string) {
				t.Helper()
				r := runJSONList(t, decodeList(t, lists[hooked]), stdin, "", nil, args...)
				b, _ := json.Marshal(r.sent[variable])
				return r.code, string(b), r.stderr
			}
			doc := fmt.Sprintf("query($v: %s) { f%s(v: $v) }", typ, field)
			taken := 0
			for _, word := range typedVarWords {
				code, want, stderr := sent(false, "", "v", commandspec.Kebab("f"+field), "--v="+word)
				if code != 0 && code != commandspec.ExitUsage {
					t.Fatalf("%q: exit %d: %s", word, code, stderr)
				}
				if code == 0 {
					taken++
				}
				for _, hooked := range []bool{false, true} {
					for _, way := range []struct {
						name, stdin, variable string
						args                  []string
					}{
						{"--var", "", "v", []string{"api", "graphql", "--query", doc, "--var", "v=" + word}},
						{"--var-stdin", word, "v", []string{"api", "graphql", "--query", doc, "--var-stdin", "v"}},
						{"a lookup", "", "given", []string{"take", "--given=" + word}},
					} {
						if c, got, stderr := sent(hooked, way.stdin, way.variable, way.args...); c != code || got != want {
							t.Errorf("%q by %s (hooked %v): exit %d, sent %s, by the flag exit %d, %s: %s", word, way.name, hooked, c, got, code, want, stderr)
						}
					}
				}
			}
			if taken == 0 && typ != "[[Color!]!]" { // TestAVariableMayBeJSON
				t.Error("no text is taken")
			}
		})
	}
}

// TestAVariableMayBeJSON (blind test 9, K52, K55): what a variable takes
// beside its flag's texts: null, a JSON list where its type is one, and the
// text in quotes.
func TestAVariableMayBeJSON(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ field, text, want string }{ // want "": exit 2
		{"Int", "null", "null"}, {"Boolean", "null", "null"}, {"Color", "null", "null"}, {"Doc", "null", "null"}, {"Ints", "null", "null"}, {"Strings", "null", "null"}, {"String", "null", `"null"`},
		{"Color", `"red"`, `"RED"`}, {"Boolean", `"1"`, "true"}, {"Doc", `"x"`, `"x"`}, {"String", `"x"`, `"\"x\""`},
		{"Ints", "[1, null]", "[1,null]"}, {"Ints", `["x"]`, ""}, {"Colors", `["red"]`, `["RED"]`}, {"Colors", "[null]", ""}, {"Strings", `["a","b"]`, `["a","b"]`}, {"Strings", "[5]", ""},
		{"Int", "[1]", ""}, {"Boolean", "[true]", ""}, {"Grid", "[[1],[2,3]]", "[[1],[2,3]]"}, {"Grid", "[[1", ""}, {"Hues", `[["red"]]`, `[["RED"]]`}, {"Doc", "[1,2", ""}, {"Doc", "[1,2]", "[1,2]"},
	} {
		list := typedVarsList(t, tc.field, typedVarTypes[tc.field], false)
		doc := fmt.Sprintf("query($v: %s) { f%s(v: $v) }", typedVarTypes[tc.field], tc.field)
		r := runJSONList(t, decodeList(t, list), "", "", nil, "api", "graphql", "--query", doc, "--var", "v="+tc.text)
		got, _ := json.Marshal(r.sent["v"])
		if tc.want == "" && (r.code != commandspec.ExitUsage || r.sent != nil) || tc.want != "" && (r.code != 0 || string(got) != tc.want) {
			t.Errorf("%s %s: exit %d, sent %s, want %s: %s", typedVarTypes[tc.field], tc.text, r.code, got, tc.want, r.stderr)
		}
	}
}

// TestAVariableOfAScalarWithNoKindIsTheServers: a custom scalar
// Config.Scalars gives no kind keeps the JSON it was given.
func TestAVariableOfAScalarWithNoKindIsTheServers(t *testing.T) {
	t.Parallel()
	for _, hooked := range []bool{false, true} {
		list := decodeList(t, typedVarsList(t, "Plain", "Plain", hooked))
		for word, want := range map[string]string{`{"a":1}`: `{"a":1}`, "5": "5", "x": `"x"`} {
			r := runJSONList(t, list, "", "", nil, "api", "graphql", "--query", "query($v: Plain) { fPlain(v: $v) }", "--var", "v="+word)
			if b, _ := json.Marshal(r.sent["v"]); r.code != 0 || string(b) != want {
				t.Errorf("%s (hooked %v): exit %d, sent %s: %s", word, hooked, r.code, b, r.stderr)
			}
		}
	}
}

// typedVarsList has a command whose argument is of a type, and "take", whose
// argument a lookup fills that takes the value "given" as one.
func typedVarsList(t *testing.T, field, typ string, hooked bool) []byte {
	t.Helper()
	sdl := fmt.Sprintf("scalar Big scalar Dec scalar Yes scalar When scalar Day scalar Zip scalar Doc scalar Plain enum Color { RED DARK_BLUE }\ntype Query { f%s(v: %s): Int take(id: ID!): Int }", field, typ)
	return genListWith(t, sdl, commandgen.Config{Scalars: map[string]string{
		"Big": commandspec.ArgInt, "Dec": commandspec.ArgFloat, "Yes": commandspec.ArgBool, "When": commandspec.ArgTime, "Day": commandspec.ArgDate, "Zip": commandspec.ArgString, "Doc": commandspec.ArgJSON,
	}}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Add(&commandspec.Command{Name: "probe call", Kind: commandspec.KindCustom, Summary: "Not used", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		m.Values = map[string]*commandspec.Value{"given": {}}
		resolveAll(m, "id", &commandspec.Resolve{Uses: []string{"given"}, Query: fmt.Sprintf("query($given: %s) { f%s(v: $given) }", typ, field), Pick: ".f" + field})
		switch a := m.Field("f" + field).Arg("v"); {
		case !hooked:
		case a.Kind == commandspec.ArgEnum:
			a.Choices = []string{"DARK_BLUE"}
		case field == "Plain" || typ == "Zip":
			a.Kind = commandspec.ArgInt
		case slices.Contains([]string{"Big", "Dec", "Yes", "When", "Day", "Doc"}, typ):
			a.Kind = commandspec.ArgString
		}
		return nil
	}))
}
