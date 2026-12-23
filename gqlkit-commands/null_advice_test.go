package commands

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestANullIsRefusedWithoutAdviceToGiveIt (class guard, blind test 8, J55):
// the refusal of a null said "give it in --place-json", the flag the null was
// in. Every place a null can be × every way it comes in: the error names the
// place, and a flag only where that flag gave it. (A null in a required field
// is a missing value: that one is told where to give it.)
func TestANullIsRefusedWithoutAdviceToGiveIt(t *testing.T) {
	t.Parallel()
	list := genListWith(t, `input In { n: Int! = 3 zips: [String!] deep: In all: [In!] } type Query { a: Int } type Mutation { need(place: In!): Boolean needAll(places: [In!]!): Boolean }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Add(runCommand(nil))
		return nil
	}))
	for _, c := range []struct{ field, value, at string }{
		{"need", `null`, "place"},
		{"need", `{"n":null}`, "place.n"},
		{"need", `{"zips":[null]}`, "place.zips[0]"},
		{"need", `{"all":[null]}`, "place.all[0]"},
		{"need", `{"deep":{"n":null}}`, "place.deep.n"},
		{"needAll", `null`, "places[0]"},
		{"needAll", `[null]`, "places[0]"},
		{"needAll", `[{"n":null}]`, "places[0].n"},
	} {
		name, arg, flag := "need", "place", "--place-json"
		if c.field == "needAll" {
			name, arg, flag = "need-all", "places", "--places"
		}
		var data any
		_ = json.Unmarshal([]byte(c.value), &data)
		// The flag of a list takes an item a time.
		item := strings.TrimSuffix(strings.TrimPrefix(c.value, "["), "]")
		if name == "need" {
			item = c.value
		}
		for _, w := range []struct {
			stdin, from string
			args        []string
		}{
			{"", flag, []string{name, flag, item}},
			{item, flag, []string{name, flag, "-"}},
			{"", "", []string{"run"}},
		} {
			e := newEnv(t, list)
			e.setup = func(a *App) {
				a.Handle("run", func(x *Ctx) error { _, err := x.Call(name, map[string]any{arg: data}); return err })
			}
			r := e.run(w.stdin, w.args...)
			if r.code != commandspec.ExitUsage || len(e.fake.requests()) > 0 || strings.Contains(r.stderr, "give it") {
				t.Errorf("%v: exit %d: %s", w.args, r.code, r.stderr)
			}
			if !strings.Contains(r.stderr, c.at+" is null") && !(c.value == "null" && strings.Contains(r.stderr, arg+" is null")) {
				t.Errorf("%v: want %s named: %s", w.args, c.at, r.stderr)
			}
			if _, from, ok := strings.Cut(r.stderr, "came from "); ok && (w.from == "" || !strings.HasPrefix(from, w.from)) {
				t.Errorf("%v: want it to come from %q: %s", w.args, w.from, r.stderr)
			}
		}
	}
}
