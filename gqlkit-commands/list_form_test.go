package commands

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestHowAListIsGivenIsSaid (class guard; K10 of blind test 9): every list
// flag says on its line of help, describe and llms.txt that it repeats, and
// that it splits at commas where it does, in the same words, and the run does
// just that. Lists of each kind, a value's flag, a custom command's and words
// × each Flags.Lists.Comma.
func TestHowAListIsGivenIsSaid(t *testing.T) {
	t.Parallel()
	args := map[string][2]string{ // two items of each kind
		"ids": {"x1", "x2"}, "tags": {"a", "b"}, "moods": {"glad", "calm"}, "nums": {"1", "2"}, "days": {"2025-01-01", "2025-01-02"},
		"rows": {`{"n":1}`, `{"n":2}`}, "nested": {`["a"]`, `["b"]`},
	}
	for _, comma := range []string{commandspec.CommaEnums, commandspec.CommaAll, commandspec.CommaNone} {
		list := genListWith(t, `
enum Mood { GLAD CALM }
scalar Date
input Row { n: Int m: Int }
type Query { ls(ids: [ID!], tags: [String!], moods: [Mood!], nums: [Int!], days: [Date!], rows: [Row!], nested: [[String!]!]): Boolean
  by(tags: [String!], moods: [Mood!]): Boolean pick(ids: [ID!]!): Boolean }`, commandgen.Config{Scalars: map[string]string{"Date": "date"}}, hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			m.Flags.Lists.Comma = comma
			m.Values = map[string]*commandspec.Value{"tag": {Flag: commandspec.Ptr("tag")}, "mood": {Flag: commandspec.Ptr("mood")}}
			for _, f := range []string{"ls", "by", "pick"} {
				if err := m.Rename(f, f); err != nil {
					return err
				}
			}
			m.Add(&commandspec.Command{Name: "own", Kind: commandspec.KindCustom, Summary: "Own", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{
				"labels": {Type: commandspec.CustomFlagList, Doc: "labels"}, "sizes": {Type: commandspec.CustomFlagList, Doc: "sizes", Choices: []string{"s", "m"}},
			}}})
			if err := m.Fill(m.Field("by"), "tags", "tag"); err != nil {
				return err
			}
			if err := m.Fill(m.Field("by"), "moods", "mood"); err != nil {
				return err
			}
			return m.Positional(m.Field("pick"), "ids...")
		}))
		run := func(words ...string) (result, string) {
			e := newEnv(t, list)
			for _, f := range []string{"ls", "by", "pick"} {
				e.fake.on(f, "true")
			}
			own := ""
			e.setup = func(a *App) {
				a.Handle("own", func(c *Ctx) error {
					own = sentJSON(map[string]any{"labels": c.Flags.Strings("labels"), "sizes": c.Flags.Strings("sizes")})
					return nil
				})
			}
			r := e.run("", words...)
			if reqs := e.fake.requests(); len(reqs) == 1 {
				return r, sentJSON(reqs[0].Variables)
			}
			return r, own
		}
		page, _ := run("describe", "--llms")
		check := func(command, flag string, two [2]string) {
			t.Helper()
			splits := comma == commandspec.CommaAll && flag != "rows" && flag != "nested" || comma == commandspec.CommaEnums && slices.Contains([]string{"moods", "mood", "sizes"}, flag)
			want := "repeat the flag"
			if splits {
				want += ", or separate with commas"
			}
			at := fmt.Sprintf("comma %s, %s --%s", comma, command, flag)
			says := func(where, line string) {
				if !strings.Contains(line, want) || !splits && strings.Contains(line, "commas") {
					t.Errorf("%s: %s says %q, want %q", at, where, line, want)
				}
			}
			help, _ := run(command, "--help")
			says("help", lineWith(help.stdout, "--"+flag+" "))
			_, section, _ := strings.Cut(page.stdout, "\n### `acme "+command)
			section, _, _ = strings.Cut(section, "\n### ")
			llms := lineWith(section, "--"+flag+"`")
			if strings.Contains(llms, "value "+flag) && !strings.Contains(llms, "repeat") {
				// Alike on every command: said once, with the value.
				llms = lineWith(page.stdout, "- `"+flag+"` (")
			}
			says("llms.txt", llms)
			described, _ := run("describe", "--json", command)
			var d struct {
				Command struct {
					Flags, Values []struct{ Flag, ListForm string }
				}
			}
			if err := json.Unmarshal([]byte(described.stdout), &d); err != nil {
				t.Fatal(err)
			}
			form := ""
			for _, f := range append(d.Command.Flags, d.Command.Values...) {
				if f.Flag == flag {
					form = f.ListForm
				}
			}
			if form != want {
				t.Errorf("%s: describe says %q, want %q", at, form, want)
			}
			r, twice := run(command, "--"+flag, two[0], "--"+flag, two[1])
			if r.code != 0 {
				t.Errorf("%s twice: exit %d: %s", at, r.code, r.stderr)
			}
			r, once := run(command, "--"+flag, two[0]+","+two[1])
			if (r.code == 0 && once == twice) != splits {
				t.Errorf("%s: commas: exit %d, %s, repeated: %s", at, r.code, once, twice)
			}
		}
		for _, flag := range sortedKeys(args) {
			check("ls", flag, args[flag])
		}
		check("by", "tag", args["tags"])
		check("by", "mood", args["moods"])
		check("pick", "ids", args["ids"])
		check("own", "labels", args["tags"])
		check("own", "sizes", [2]string{"s", "m"})

		// An answer's ids pasted in as one: never one ID. Text may be so.
		for _, ids := range []string{`["x1","x2"]`, ` [ "x1" ] `, `[1,2]`} {
			for _, line := range [][]string{{"ls", "--ids", ids}, {"pick", ids}, {"pick", "--ids", ids}, {"ls", "--ids", "x0", "--ids", ids}} {
				if r, sent := run(line...); r.code != commandspec.ExitUsage || sent != "" || !strings.Contains(r.stderr, "takes one ID at a time, not a JSON list of them") {
					t.Errorf("comma %s, %v: exit %d, sent %s: %s", comma, line, r.code, sent, r.stderr)
				}
			}
		}
		if r, sent := run("ls", "--ids", "[x1]", "--tags", "[z]"); r.code != 0 || !strings.Contains(sent, `"[x1]"`) || !strings.Contains(sent, `"[z]"`) {
			t.Errorf("comma %s: a text in brackets: exit %d, sent %s: %s", comma, r.code, sent, r.stderr)
		}
	}
}
