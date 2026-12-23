package commands

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Blind test 7, I22: of two enum values that differ only in case (legal in
// GraphQL) the first was sent for both: `--level LOW` sent `low`. Every way
// a word reaches a list of choices, in both orders of the enum: the value
// written exactly is the one sent, a word that is one value in another case
// is that value, and one that could be either is refused, never guessed.
func TestAChoiceWrittenExactlyIsThatChoice(t *testing.T) {
	t.Parallel()
	for _, order := range []string{"low LOW Mid", "Mid LOW low"} {
		values := strings.Fields(order)
		sdl := `enum Level { ` + order + ` } input In { level: Level many: [Level!] deep: In }
type Query { a: Int }
type Mutation { set(level: Level, many: [Level!], grid: [[Level!]!], in: In): Boolean fill(level: Level, many: [Level!]): Boolean
sw(level: Level): Boolean preset(level: Level, many: [Level!]): Boolean }`
		for word, want := range map[string]string{"low": "low", "LOW": "LOW", "Mid": "Mid", "mid": "Mid", "MID": "Mid", "Low": "", "loW": ""} {
			gen := func(edit func(m *commandgen.Model) error) (*env, error) {
				res, err := buildWith(t, sdl, commandgen.Config{InputObjects: commandgen.InputObjects{Prefix: true}}, hook(func(m *commandgen.Model) error {
					m.App.Name = "acme"
					m.Values = map[string]*commandspec.Value{"lvl": {Flag: commandspec.Ptr("lvl")}, "lvls": {Flag: commandspec.Ptr("lvls")}}
					m.Add(&commandspec.Command{Name: "own", Kind: commandspec.KindCustom, Summary: "Own flags", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{
						"one": {Type: commandspec.CustomFlagString, Doc: "one", Choices: values}, "some": {Type: commandspec.CustomFlagList, Doc: "some", Choices: values},
					}}})
					m.Add(&commandspec.Command{Name: "calls", Kind: commandspec.KindCustom, Summary: "Calls set", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
					return do(m.Fill(m.Field("fill"), "level", "lvl"), m.Fill(m.Field("fill"), "many", "lvls"), edit(m))
				}))
				if err != nil {
					return nil, err
				}
				e := newEnv(t, listJSON(t, res.Model.List))
				e.setup = func(a *App) {
					a.Handle("own", func(c *Ctx) error {
						return c.Print(map[string]any{"level": c.Flags.String("one"), "many": c.Flags.Strings("some")})
					})
					a.Handle("calls", func(c *Ctx) error {
						_, err := c.Call("set", map[string]any{"level": word, "many": []string{word}, "in": map[string]any{"level": word}})
						return err
					})
				}
				for _, f := range []string{"set", "fill", "sw", "preset"} {
					e.fake.on(f, `true`)
				}
				return e, nil
			}
			none := func(*commandgen.Model) error { return nil }
			e, err := gen(none)
			if err != nil {
				t.Fatal(err)
			}
			// check wants the chosen value count times in what is sent, or
			// printed by the command with flags of its own.
			check := func(what string, e *env, count int, args ...string) {
				t.Helper()
				before := len(e.fake.requests())
				r := e.run("", args...)
				at := fmt.Sprintf("enum { %s }, %s, %q", order, what, word)
				if want == "" {
					if r.code != commandspec.ExitUsage || len(e.fake.requests()) != before {
						t.Errorf("%s: exit %d %s; want exit 2: it could be low or LOW", at, r.code, r.stderr)
					}
					return
				}
				got := r.stdout
				if reqs := e.fake.requests(); len(reqs) > before {
					got = fmt.Sprint(reqs[before].Variables)
				}
				words := strings.FieldsFunc(got, func(c rune) bool { return !strings.ContainsRune("lowLOWMidD", c) })
				n := 0
				for _, w := range words {
					if slices.Contains(values, w) {
						if w != want {
							t.Errorf("%s: sent %s, want %s", at, got, want)
						}
						n++
					}
				}
				if r.code != 0 || n != count {
					t.Errorf("%s: exit %d, %s found %d times, want %d: %s %s", at, r.code, want, n, count, got, r.stderr)
				}
			}
			check("a flag", e, 1, "set", "--level="+word)
			check("a list flag", e, 2, "set", "--many="+word, "--many="+word)
			check("a list flag's commas", e, 2, "set", "--many="+word+","+word)
			check("a field flag", e, 2, "set", "--in-level="+word, "--in-many="+word)
			check("a nested list", e, 1, "set", `--grid=["`+word+`"]`)
			check("JSON", e, 3, "set", fmt.Sprintf(`--in-json={"level":%q,"many":[%q],"deep":{"level":%q}}`, word, word, word))
			check("a value's flag", e, 2, "fill", "--lvl="+word, "--lvls="+word)
			check("Ctx.Call", e, 3, "calls")
			check("api graphql", e, 1, "api", "graphql", "--query", "mutation($l: In) { set(in: $l) }", "--var", `l={"level":"`+word+`"}`)
			check("a custom command's flag", e, 1, "own", "--one="+word)
			check("a custom command's list flag", e, 2, "own", "--some="+word, "--some="+word)
			e.value = func(_ context.Context, _ *cobra.Command, name string) (string, bool, error) { return word, true, nil }
			check("the app's value", e, 2, "fill")

			for what, edit := range map[string]func(m *commandgen.Model) error{
				"a hook's default": func(m *commandgen.Model) error {
					m.Field("preset").Arg("level").Default, m.Field("preset").Arg("many").Default = word, []string{word}
					return nil
				},
				"a hook's default with a comma": func(m *commandgen.Model) error {
					m.Field("preset").Arg("many").Default = word + "," + word
					return nil
				},
				"a value's default": func(m *commandgen.Model) error {
					m.Values["lvl"].Default, m.Values["lvls"].Default = &word, &word
					return do(m.Fill(m.Field("preset"), "level", "lvl"), m.Fill(m.Field("preset"), "many", "lvls"))
				},
			} {
				e, err := gen(edit)
				if want == "" {
					if err == nil {
						t.Errorf("enum { %s }, %s %q passed generation: it could be low or LOW", order, what, word)
					}
					continue
				}
				if err != nil {
					t.Errorf("enum { %s }, %s %q: %v", order, what, word, err)
					continue
				}
				check(what, e, 2, "preset")
			}

			// A switch over two of them refuses the word after it, and says
			// which of its values that is.
			sw, err := gen(func(m *commandgen.Model) error {
				m.Field("sw").Arg("level").Bool = &commandspec.BoolMap{True: "low", False: "LOW"}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if hint := map[string]string{"low": "give --level=true,", "LOW": "give --level=false,", "": "give --level=true or false,"}[want]; hint != "" {
				if r := sw.run("", "sw", "--level", word); r.code != commandspec.ExitUsage || !strings.Contains(r.stderr, hint) {
					t.Errorf("a switch given %q: exit %d %s; want %q", word, r.code, r.stderr, hint)
				}
			}
		}
	}
}
