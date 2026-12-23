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
//
// Blind test 8, J5: the Choices of a text argument were matched by case, so
// the values are an enum's, or the Choices of a String, an ID or a custom
// scalar, with List.Flags.Enums.CaseInsensitive on and off.
func TestAChoiceWrittenExactlyIsThatChoice(t *testing.T) {
	matrix(t)
	t.Parallel()
	for _, typ := range []string{"Level", "String", "ID", "Tint"} {
		for _, fold := range []bool{true, false} {
			for _, order := range []string{"low LOW Mid", "Mid LOW low"} {
				t.Run(fmt.Sprintf("%s fold %v %s", typ, fold, order), func(t *testing.T) {
					t.Parallel()
					choiceCase(t, typ, order, fold)
				})
			}
		}
	}
}

func choiceCase(t *testing.T, typ, order string, fold bool) {
	values, enum := strings.Fields(order), typ == "Level"
	sdl := strings.ReplaceAll(`enum Level { `+order+` } scalar Tint input In { level: TYPE many: [TYPE!] deep: In }
type Query { a(level: Level): Int }
type Mutation { set(level: TYPE, many: [TYPE!], grid: [[TYPE!]!], in: In): Boolean fill(level: TYPE, many: [TYPE!]): Boolean
sw(level: TYPE): Boolean preset(level: TYPE, many: [TYPE!]): Boolean }`, "TYPE", typ)
	for word, want := range map[string]string{"low": "low", "LOW": "LOW", "Mid": "Mid", "mid": "Mid", "MID": "Mid", "Low": "", "loW": ""} {
		if !fold && word != want {
			want = ""
		}
		gen := func(edit func(m *commandgen.Model) error) (*env, error) {
			res, err := buildWith(t, sdl, commandgen.Config{InputObjects: commandgen.InputObjects{Prefix: true}}, hook(func(m *commandgen.Model) error {
				m.App.Name, m.Flags.Enums.CaseInsensitive = "acme", &fold
				if !enum {
					for field, args := range map[string][]string{"set": {"level", "many", "in.level", "in.many"}, "fill": {"level", "many"}, "preset": {"level", "many"}} {
						for _, a := range args {
							m.Field(field).Arg(a).Choices = values
						}
					}
					m.Flags.Lists.Comma = commandspec.CommaAll
				}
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
			at := fmt.Sprintf("%s, %q", what, word)
			if want == "" {
				if r.code != commandspec.ExitUsage || len(e.fake.requests()) != before {
					t.Errorf("%s: exit %d %s; want exit 2: it is none, or could be low or LOW", at, r.code, r.stderr)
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
		if enum { // the type says it, at every depth; Choices are the argument's
			check("a nested list", e, 1, "set", `--grid=["`+word+`"]`)
			check("nested JSON", e, 1, "set", fmt.Sprintf(`--in-json={"deep":{"level":%q}}`, word))
			check("api graphql", e, 1, "api", "graphql", "--query", "mutation($l: In) { set(in: $l) }", "--var", `l={"level":"`+word+`"}`)
		}
		check("JSON", e, 2, "set", fmt.Sprintf(`--in-json={"level":%q,"many":[%q]}`, word, word))
		check("a value's flag", e, 2, "fill", "--lvl="+word, "--lvls="+word)
		check("Ctx.Call", e, 3, "calls")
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
					t.Errorf("%s %q passed generation: it is none, or could be low or LOW", what, word)
				}
				continue
			}
			if err != nil {
				t.Errorf("%s %q: %v", what, word, err)
				continue
			}
			check(what, e, 2, "preset")
		}

		if !enum || !fold {
			continue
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
