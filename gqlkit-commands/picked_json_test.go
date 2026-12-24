package commands

import (
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestALookupReadsJSONAsTheFlagDoes (K66 of blind test 9): what a list lookup
// finds for an argument that takes JSON is read as the argument's flag and a
// value's fallback read it: text is JSON, or exit 2 before the change is sent.
// A scalar, an input object and lists of them × texts and data.
func TestALookupReadsJSONAsTheFlagDoes(t *testing.T) {
	t.Parallel()
	list := genListWith(t, `
scalar JSON
input In { n: Int }
type Query { look: JSON }
type Mutation { one(v: JSON): Boolean obj(v: In): Boolean many(v: [JSON!]): Boolean objs(v: [In!]): Boolean
  oneby(v: JSON): Boolean objby(v: In): Boolean }`, commandgen.Config{Scalars: map[string]string{"JSON": "json"}}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Values = map[string]*commandspec.Value{"v": {Fallback: &commandspec.Fallback{Query: "{ look }", Pick: ".look"}}}
		m.Arguments = map[string]*commandspec.ListBinding{"v": {Resolve: &commandspec.Resolve{Query: "{ look }", Pick: ".look"}}}
		for f, s := range map[string]*commandspec.ArgSource{"one": {Resolve: "v"}, "obj": {Resolve: "v"}, "many": {Resolve: "v"}, "objs": {Resolve: "v"}, "oneby": {Value: "v"}, "objby": {Value: "v"}} {
			c := m.Field(f)
			a := c.Args[0]
			for _, x := range c.Args {
				if x.Name == "v" {
					a = x
				}
			}
			if a.Field != "" {
				a = c.Whole("v")
			}
			a.Source, a.Flag = s, "v"
			c.Args = []*commandspec.Arg{a}
			if err := m.Rename(f, f); err != nil {
				return err
			}
		}
		return nil
	}))
	for _, tc := range []struct{ command, answer, flag, want string }{
		{"one", `"5"`, "5", `{"v":5}`},
		{"one", `"{\"a\":1}"`, `{"a":1}`, `{"v":{"a":1}}`},
		{"one", `"\"x\""`, `"x"`, `{"v":"x"}`},
		{"one", `"x y"`, "x y", ""},
		{"one", `"@/etc/hosts"`, "", ""}, // no answer names a file
		{"one", `5`, "5", `{"v":5}`},
		{"one", `{"a":1}`, `{"a":1}`, `{"v":{"a":1}}`},
		{"one", `["1","x"]`, `["1","x"]`, `{"v":["1","x"]}`}, // a value of the scalar
		{"obj", `"{\"n\":1}"`, `{"n":1}`, `{"v":{"n":1}}`},
		{"obj", `{"n":1}`, `{"n":1}`, `{"v":{"n":1}}`},
		{"obj", `"7"`, "7", ""},
		{"many", `["1","{\"a\":2}",3]`, "", `{"v":[1,{"a":2},3]}`},
		{"many", `["x y"]`, "x y", ""},
		{"objs", `["{\"n\":1}",{"n":2}]`, "", `{"v":[{"n":1},{"n":2}]}`},
	} {
		ways := map[string][]string{"lookup": {tc.command}}
		if tc.flag != "" {
			ways["flag"] = []string{tc.command, "--v", tc.flag}
		}
		if (tc.command == "one" || tc.command == "obj") && tc.answer[0] == '"' {
			ways["fallback"] = []string{tc.command + "by"}
		}
		for way, args := range ways {
			e := newEnv(t, list)
			e.fake.on("look", tc.answer)
			e.fake.on(args[0], "true")
			r := e.run("", args...)
			sent := ""
			for _, q := range e.fake.requests() {
				if q.Query != "{ look }" {
					sent = sentJSON(q.Variables)
				}
			}
			if sent != tc.want || (r.code == 0) != (tc.want != "") || r.code != 0 && r.code != commandspec.ExitUsage {
				t.Errorf("%s, answer %s, by %s: exit %d, sent %q, want %q: %s", tc.command, tc.answer, way, r.code, sent, tc.want, r.stderr)
			}
		}
	}
}
