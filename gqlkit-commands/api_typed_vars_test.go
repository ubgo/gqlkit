package commands

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const typedVarsSDL = `
scalar Big
scalar Dec
scalar Yes
scalar When
scalar Day
scalar Zip
scalar Plain
enum Color { RED DARK_BLUE }
type Query {
  fColor(v: Color): Int fBig(v: Big): Int fDec(v: Dec): Int fYes(v: Yes): Int fWhen(v: When): Int fDay(v: Day): Int fZip(v: Zip): Int fPlain(v: Plain): Int
  take(id: ID!): Int
}
`

// typedVarWords are texts for a custom scalar of each kind and an enum.
var typedVarWords = map[string][]string{
	"Color": {"RED", "red", "dark_blue", "nope", "5", "true", " red"},
	"Big":   {"5", "007", "+7", "-3", "12345678901234567890", "1.5", "x", " 7"},
	"Dec":   {"1.5", ".5", "+2", "1e3", "x", "0.10"},
	"Yes":   {"true", "false", "TRUE", "t", "maybe"},
	"When":  {"7d", "2030-01-02T03:04:05Z", "2030-01-02", "x", "5"},
	"Day":   {"7d", "2030-01-02", "x", "20300102"},
	"Zip":   {"12345", "x", " 7", "true", "null", `{"a":1}`, `"q"`, "[1]"},
}

// TestAVariableIsReadAsTheFlag (blind test 7, I43): a text for an enum or a
// custom scalar with a kind is sent by api graphql's --var and
// --var-stdin, and as a value a lookup's document takes, as the argument's
// flag sends it, and refused where the flag refuses it. With hooked, hooks
// gave every argument of the type another kind or fewer choices: the type
// is still read as the schema and Config.Scalars say, since a document
// written by hand is no command of the app.
func TestAVariableIsReadAsTheFlag(t *testing.T) {
	t.Parallel()
	matrix(t)
	type sent struct {
		code         int
		vars, stderr string
	}
	for typ, words := range typedVarWords {
		lists := map[bool][]byte{false: typedVarsList(t, typ, false), true: typedVarsList(t, typ, true)}
		for _, word := range words {
			run := func(hooked bool, stdin, variable string, args ...string) sent {
				t.Helper()
				r := runJSONList(t, decodeList(t, lists[hooked]), stdin, "", nil, args...)
				b, _ := json.Marshal(r.sent[variable])
				return sent{r.code, string(b), r.stderr}
			}
			field, doc := commandspec.Kebab("f"+typ), fmt.Sprintf("query($v: %s) { f%s(v: $v) }", typ, typ)
			want := run(false, "", "v", field, "--v="+word)
			if want.code != 0 && want.code != commandspec.ExitUsage {
				t.Fatalf("%s %q: %v", typ, word, want)
			}
			for _, hooked := range []bool{false, true} {
				for way, got := range map[string]sent{
					"--var":       run(hooked, "", "v", "api", "graphql", "--query", doc, "--var", "v="+word),
					"--var-stdin": run(hooked, word, "v", "api", "graphql", "--query", doc, "--var-stdin", "v"),
					"a lookup":    run(hooked, "", "given", "take", "--given="+word),
				} {
					if got.code != want.code || got.vars != want.vars {
						t.Errorf("%s %q by %s (hooked %v): %v, by the flag %v", typ, word, way, hooked, got, want)
					}
				}
			}
		}
	}
}

// TestAVariableOfAScalarWithNoKindIsTheServers: a custom scalar
// Config.Scalars gives no kind keeps the JSON it was given.
func TestAVariableOfAScalarWithNoKindIsTheServers(t *testing.T) {
	t.Parallel()
	for _, hooked := range []bool{false, true} {
		list := decodeList(t, typedVarsList(t, "Plain", hooked))
		for word, want := range map[string]string{`{"a":1}`: `{"a":1}`, "5": "5", "x": `"x"`} {
			r := runJSONList(t, list, "", "", nil, "api", "graphql", "--query", "query($v: Plain) { fPlain(v: $v) }", "--var", "v="+word)
			if b, _ := json.Marshal(r.sent["v"]); r.code != 0 || string(b) != want {
				t.Errorf("%s (hooked %v): exit %d, sent %s: %s", word, hooked, r.code, b, r.stderr)
			}
		}
	}
}

// typedVarsList has a command per type, and "take", whose argument a lookup
// fills that takes the value "given" as a typ.
func typedVarsList(t *testing.T, typ string, hooked bool) []byte {
	t.Helper()
	return genListWith(t, typedVarsSDL, commandgen.Config{Scalars: map[string]string{
		"Big": commandspec.ArgInt, "Dec": commandspec.ArgFloat, "Yes": commandspec.ArgBool, "When": commandspec.ArgTime, "Day": commandspec.ArgDate, "Zip": commandspec.ArgString,
	}}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Add(&commandspec.Command{Name: "probe call", Kind: commandspec.KindCustom, Summary: "Not used", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		m.Values = map[string]*commandspec.Value{"given": {}}
		resolveAll(m, "id", &commandspec.Resolve{Uses: []string{"given"}, Query: fmt.Sprintf("query($given: %s) { f%s(v: $given) }", typ, typ), Pick: ".f" + typ})
		if a := m.Field("f" + typ).Arg("v"); hooked && typ == "Color" {
			a.Choices = []string{"DARK_BLUE"}
		} else if hooked && (typ == "Zip" || typ == "Plain") {
			a.Kind = commandspec.ArgInt
		} else if hooked {
			a.Kind = commandspec.ArgString
		}
		return nil
	}))
}
