package commandgen

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const wholeSDL = `
input Leaf { password: String! note: String }
input Flat { name: String! password: String! }
input Deep { name: String! leaf: Leaf }
input Only { leaf: Leaf! }
input Loop { name: String next: Loop }
type Query { ping: Boolean }
type Mutation { flat(in: Flat!): Boolean deep(in: Deep!): Boolean only(in: Only!): Boolean loop(in: Loop!): Boolean maybe(in: Flat): Boolean many(in: [Flat!]!): Boolean }
`

// TestWholeObjectFlagTexts (blind test 5, F18, F66): every Flatten level ×
// the default WholeFlag, one with <arg> and a fixed one × input shapes
// (flat, nested, objects only, one that holds itself, an optional one, a
// list) × the object marked secret or not. The object's flag has the name
// WholeFlag gives, c.Whole finds it, and what is said of it holds: field
// flags are named only where there are some, a note names the flag that
// exists (with -stdin for a secret), and a secret object leaves no hint
// about its fields.
//
// Before, Flatten 0 named the flag --in whatever WholeFlag was, c.Whole
// was nil there, and a secret object's help spoke of field flags that were
// dropped, its note of --in-json, its hint of a field no flag gives.
func TestWholeObjectFlagTexts(t *testing.T) {
	t.Parallel()
	for _, levels := range []int{0, 1, 2, 9} {
		for wf, flag := range map[string]string{"": "in-json", "<arg>-obj": "in-obj", "body": "body"} {
			for _, op := range []string{"flat", "deep", "only", "loop", "maybe", "many"} {
				for _, secret := range []bool{false, true} {
					id := fmt.Sprintf("flatten %d %q %s secret=%v", levels, wf, op, secret)
					found := false
					res, err := genWith(t, wholeSDL, Config{InputObjects: InputObjects{Flatten: &levels, WholeFlag: wf}}, Hook(func(m *Model) error {
						if w := m.Field(op).Whole("in"); w != nil {
							found = true
							w.Secret = secret
						}
						return nil
					}))
					if err != nil {
						t.Fatalf("%s: %v", id, err)
					}
					c := res.Model.Field(op)
					if op == "many" {
						// A list of objects: one JSON object per use of --in.
						if found || c.Arg("in").Flag != "in" {
							t.Errorf("%s: %+v", id, c.Args[0])
						}
						continue
					}
					if !found {
						t.Errorf("%s: c.Whole found nothing", id)
						continue
					}
					w, fields := c.Whole("in"), 0
					for _, a := range c.Args {
						if a.Field != "" && a.Flag != "" {
							fields++
						}
					}
					if (levels == 0 || secret) && fields > 0 {
						t.Errorf("%s: %d field flags", id, fields)
					}
					if w.Flag != flag || strings.Contains(w.Doc, "field flags") != (fields > 0) {
						t.Errorf("%s: --%s %q beside %d field flags", id, w.Flag, w.Doc, fields)
					}
					if notes := strings.Join(commandspec.ArgNotes(commandspec.FactsOf(res.Model.List, c), w), "; "); strings.Contains(notes, "field flags") && fields == 0 {
						t.Errorf("%s: help says %q with no field flags", id, notes)
					}
					shown := "--" + flag
					if secret {
						shown += "-stdin"
					}
					for _, n := range res.Summary.Notes {
						if strings.HasPrefix(n, op+": ") && !strings.Contains(n, "only "+shown+" gives") {
							t.Errorf("%s: note %q does not name %s", id, n, shown)
						}
					}
					if secret && slices.ContainsFunc(res.Summary.Hints, func(h SummaryHint) bool { return h.Command == op && h.Kind == HintSecret }) {
						t.Errorf("%s: a secret object is still hinted: %+v", id, res.Summary.Hints)
					}
				}
			}
		}
	}
}

// TestSecretObjectNeedsEveryField: an optional object marked secret has no
// field flags left, so the fields they gave are named as what its JSON
// must hold.
func TestSecretObjectNeedsEveryField(t *testing.T) {
	t.Parallel()
	res, err := genWith(t, wholeSDL, Config{}, Hook(func(m *Model) error { m.Field("maybe").Whole("in").Secret = true; return nil }))
	if err != nil {
		t.Fatal(err)
	}
	w := res.Model.Field("maybe").Whole("in")
	want := []commandspec.Need{{Field: "name", When: "in"}, {Field: "password", When: "in"}}
	if got := commandspec.NeedsOf(commandspec.FactsOf(res.Model.List, res.Model.Field("maybe")), w); !slices.Equal(got, want) || w.Required {
		t.Errorf("needs %v, required %v; want %v of an optional object", got, w.Required, want)
	}
}
