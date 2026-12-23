package commands

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// thingSDL: a create whose input has required fields that are objects and
// lists of objects (no flag of their own), and an update whose required
// input has no required field.
const thingSDL = `
input PartInput { sku: String! qty: Int! }
input OwnerInput { name: String! }
input NewThing { name: String! parts: [PartInput!]! owner: OwnerInput! note: String }
input ThingPatch { name: String note: String }
type Thing { id: ID! name: String! }
type Query { thing(id: ID!): Thing }
type Mutation { createThing(input: NewThing!): Thing! updateThing(id: ID!, input: ThingPatch!): Thing! }
`

// thingEnv is the thing app with the whole-object flags flattened to
// levels levels (0: one JSON flag per input).
func thingEnv(t *testing.T, levels int) *env {
	t.Helper()
	cfg := commandgen.Config{Naming: commandgen.Naming{Command: commandgen.GroupVerb()}, InputObjects: commandgen.InputObjects{Flatten: &levels}}
	e := newEnv(t, genListWith(t, thingSDL, cfg, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		return nil
	})))
	e.fake.on("createThing", `{"id":"1","name":"a"}`)
	e.fake.on("updateThing", `{"id":"1","name":"b"}`)
	return e
}

// TestRequiredObjectFieldsChecked (G2): a required input field that is an
// object or a list of objects has no flag of its own; a call that leaves
// it out is refused with exit 2 before anything is sent, naming the field
// and the flag that gives it. A required input object no flag gave is
// refused the same way. v0.1.2 sent the call and the server's answer
// ended as exit 9.
func TestRequiredObjectFieldsChecked(t *testing.T) {
	t.Parallel()
	full := `{"parts":[{"sku":"x","qty":1}],"owner":{"name":"alice"}}`
	for _, tc := range []struct {
		name  string
		args  []string
		want  []string // in the error; nil: the call runs
		level int
	}{
		{"no parts, no owner", []string{"thing", "create", "--name", "a"}, []string{"needs input.owner, input.parts: give them in --input-json"}, 1},
		{"no owner", []string{"thing", "create", "--name", "a", "--input-json", `{"parts":[{"sku":"x","qty":1}]}`}, []string{"input.owner", "--input-json"}, 1},
		{"owner null", []string{"thing", "create", "--name", "a", "--input-json", `{"parts":[],"owner":null}`}, []string{"input.owner"}, 1},
		{"owner without its name", []string{"thing", "create", "--name", "a", "--input-json", `{"parts":[],"owner":{}}`}, []string{"input.owner.name"}, 1},
		{"everything", []string{"thing", "create", "--name", "a", "--input-json", full}, nil, 1},
		{"update with no input", []string{"thing", "update", "--id", "1"}, []string{"input", "--input-json"}, 1},
		{"update with a field flag", []string{"thing", "update", "--id", "1", "--name", "b"}, nil, 1},
		{"update with the whole flag", []string{"thing", "update", "--id", "1", "--input-json", `{}`}, nil, 1},
		{"one JSON flag: no parts", []string{"thing", "create", "--input", `{"name":"a","owner":{"name":"b"}}`}, []string{"input.parts", "--input"}, 0},
		{"one JSON flag: no name", []string{"thing", "create", "--input", `{"parts":[],"owner":{"name":"b"}}`}, []string{"input.name", "--input"}, 0},
		{"one JSON flag: everything", []string{"thing", "create", "--input", `{"name":"a","parts":[],"owner":{"name":"b"}}`}, nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := thingEnv(t, tc.level)
			r := e.run("", tc.args...)
			if tc.want == nil {
				if r.code != 0 {
					t.Fatalf("exit %d %s", r.code, r.stderr)
				}
				return
			}
			if r.code != commandspec.ExitUsage || e.sent != 0 {
				t.Fatalf("exit %d, sent %d: %s", r.code, e.sent, r.stderr)
			}
			for _, w := range tc.want {
				if !strings.Contains(r.errLine(t).Message, w) {
					t.Errorf("error %q does not name %s", r.errLine(t).Message, w)
				}
			}
		})
	}
}

// TestRequiredObjectFieldsDescribed (G2): help, describe --json and
// llms.txt say which fields only the whole-object flag gives, and that a
// required input object with no required field flag must be given.
func TestRequiredObjectFieldsDescribed(t *testing.T) {
	t.Parallel()
	e := thingEnv(t, 1)
	help := e.run("", "thing", "create", "--help").stdout
	if !strings.Contains(help, "must hold owner, owner.name, parts") {
		t.Errorf("help of create does not name the fields --input-json must hold:\n%s", help)
	}
	if help = e.run("", "thing", "update", "--help").stdout; !strings.Contains(help, "required: this flag or its field flags") {
		t.Errorf("help of update does not say the input is required:\n%s", help)
	}
	js := e.run("", "describe", "--json").stdout
	if !strings.Contains(js, `"needs":["owner","owner.name","parts"]`) {
		t.Errorf("describe --json lacks the needed fields:\n%s", js)
	}
	page := e.run("", "describe", "--llms").stdout
	if s := llmsSection(page, "acme", "thing create"); !strings.Contains(s, "must hold owner, owner.name, parts") {
		t.Errorf("llms.txt section of create does not name them:\n%s", s)
	}
	if s := llmsSection(page, "acme", "thing update"); !strings.Contains(s, "required: this flag or its field flags") {
		t.Errorf("llms.txt section of update does not say the input is required:\n%s", s)
	}
}
