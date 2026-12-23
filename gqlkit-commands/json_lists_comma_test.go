package commands

import (
	"encoding/json"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestCommasInJSONItemsAreNotSplit (blind test 5, F57): with
// List.Flags.Lists.Comma "all" a list flag splits at commas, but an item
// that is JSON (an input object, a JSON scalar, an inner list) is one
// item, commas and all: `--items '{"w":1,"h":2}'` was cut in two and
// refused as bad JSON. Plain items still split.
func TestCommasInJSONItemsAreNotSplit(t *testing.T) {
	t.Parallel()
	const sdl = `
scalar JSON
input Size { w: Int h: Int }
input In { grid: [[Int!]!] tags: [String!] }
type Out { id: ID! }
type Query { ping: String }
type Mutation { sizes(v: [Size!]!): Out! docs(v: [JSON!]!): Out! grid(v: [[Int!]!]): Out! tags(v: [String!]): Out! field(input: In!): Out! }
`
	for _, comma := range []string{commandspec.CommaAll, commandspec.CommaEnums, commandspec.CommaNone} {
		list := decodeList(t, genListWith(t, sdl, commandgen.Config{Scalars: map[string]string{"JSON": commandspec.ArgJSON}}, commandgen.Hook(func(m *commandgen.Model) error {
			m.Flags.Lists.Comma = comma
			for _, f := range []string{"sizes", "docs", "grid", "tags"} {
				if err := pos(m, f, "v..."); err != nil {
					return err
				}
			}
			m.Add(&commandspec.Command{Name: "probe call", Kind: commandspec.KindCustom, Summary: "Call", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
			return nil
		})))
		tags := `["a,b"]`
		if comma == commandspec.CommaAll {
			tags = `["a","b"]`
		}
		for _, tc := range []struct{ command, item, want string }{
			{"sizes", `{"w":1,"h":2}`, `[{"h":2,"w":1}]`},
			{"docs", `{"a":[1,2],"b":3}`, `[{"a":[1,2],"b":3}]`},
			{"grid", `[1,2]`, `[[1,2]]`},
			{"tags", `a,b`, tags},
		} {
			for _, args := range [][]string{{tc.command, "--v", tc.item}, {tc.command, tc.item}} {
				r := runJSONList(t, list, "", "", nil, args...)
				got, _ := json.Marshal(r.sent["v"])
				if r.code != 0 || string(got) != tc.want {
					t.Errorf("%s %q: exit %d, sent %s, want %s: %s", comma, args, r.code, got, tc.want, r.stderr)
				}
			}
		}
		r := runJSONList(t, list, "", "", nil, "field", "--grid", "[1,2]")
		if got, _ := json.Marshal(r.sent["input"]); r.code != 0 || string(got) != `{"grid":[[1,2]]}` {
			t.Errorf("%s field --grid: exit %d, sent %s: %s", comma, r.code, got, r.stderr)
		}
	}
}
