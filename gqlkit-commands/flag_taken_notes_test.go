package commands

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestEveryFlagTakenFromTheRunnerIsNoted (blind test 9, K29): each way a
// command gets a flag of its own (an argument, a secret, a field of an input
// object, a value of one command and of several, the format flag, a custom
// command's flag) × each name and short form of the runner's, as named by
// default and by the app × a command that needs the runner's flag and one that
// does not. The summary has one note for each, naming what took it and where,
// and describe's exceptions, which come from the mounted app, all have theirs.
//
// Before, a value with the flag json or the short form o took it silently, as
// did every short form: the notes looked at the names of arguments alone.
func TestEveryFlagTakenFromTheRunnerIsNoted(t *testing.T) {
	t.Parallel()
	const sdl = `input In { f: String g: String } type W { id: ID! s: String }
type Query { all(limit: Int, offset: Int, a: String, b: String, in: In): [W!]! one(a: String, in: In): W }
type Mutation { put(a: String, b: String): W }`
	renamed := map[string]commandspec.FlagSetting{commandspec.FlagOutput: {Name: "as", Short: "f"}, commandspec.FlagJQ: {Short: "q"}, commandspec.FlagYes: {Everywhere: true}}
	// take gives command c a flag of its own called name, or short, and says
	// who the note names.
	ways := map[string]func(m *commandgen.Model, name, short string) (owner string, commands []string){
		"argument": func(m *commandgen.Model, name, short string) (string, []string) {
			a := m.Field("put").Arg("a")
			a.Flag, a.Short = name, short
			return "argument a", []string{"put"}
		},
		"secret": func(m *commandgen.Model, name, short string) (string, []string) {
			a := m.Field("put").Arg("a")
			a.Flag, a.Short, a.Secret = name, short, true
			return "argument a", []string{"put"}
		},
		"field": func(m *commandgen.Model, name, short string) (string, []string) {
			a := m.Field("one").Arg("in.f")
			a.Flag, a.Short = name, short
			return "argument in.f", []string{"one"}
		},
		"value": func(m *commandgen.Model, name, short string) (string, []string) {
			m.Values = map[string]*commandspec.Value{"v": {Flag: &name, Short: short}}
			_ = m.Fill(m.Field("one"), "a", "v")
			return "value v", []string{"one"}
		},
		"value of several": func(m *commandgen.Model, name, short string) (string, []string) {
			m.Values = map[string]*commandspec.Value{"v": {Flag: &name, Short: short}}
			_ = m.FillAll("a", "v")
			return "value v", []string{"all", "one", "put"}
		},
		"format flag": func(m *commandgen.Model, name, short string) (string, []string) {
			m.Field("all").Output = &commandspec.CommandOutput{FormatFlag: name, FormatShort: short}
			return "Output.FormatFlag", []string{"all"}
		},
		"custom flag": func(m *commandgen.Model, name, short string) (string, []string) {
			m.Commands = append(m.Commands, &commandspec.Command{Name: "tool", Kind: commandspec.KindCustom, Summary: "A tool",
				Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{name: {Type: commandspec.CustomFlagString, Short: short}}}})
			return "Custom.Flags." + name, []string{"tool"}
		},
	}
	for setting, flags := range map[string]map[string]commandspec.FlagSetting{"default": nil, "renamed": renamed} {
		for way, take := range ways {
			t.Run(setting+" "+way, func(t *testing.T) {
				t.Parallel()
				for _, key := range commandspec.GlobalFlagValues {
					name, short, _ := commandspec.FlagFor(flags, key)
					for _, taken := range [][2]string{{name, ""}, {"mine", short}} {
						if taken == [2]string{"mine", ""} {
							continue
						}
						var owner string
						var on []string
						res, err := buildWith(t, sdl, commandgen.Config{Flags: flags}, hook(func(m *commandgen.Model) error {
							m.App.Name = "acme"
							owner, on = take(m, taken[0], taken[1])
							return m.Page(m.Field("all"), commandspec.PagingSpec{Style: commandspec.PagingOffset})
						}))
						if err != nil {
							t.Fatalf("--%s -%s: %v", taken[0], taken[1], err)
						}
						what := "--" + name + " is "
						if taken[1] != "" {
							what = "-" + short + " is "
						}
						var notes []string
						for _, n := range res.Summary.Notes {
							if strings.Contains(n, what) {
								notes = append(notes, n)
							}
						}
						e := newEnv(t, listJSON(t, res.Model.List))
						e.flags = flags
						if way == "custom flag" {
							e.setup = handleTool
						}
						lost := exceptions(t, e, key)
						if taken[1] == "" { // the name is the command's whether the runner needs one there or not
							lost = on
						}
						if len(lost) == 0 {
							if len(notes) != 0 {
								t.Errorf("%s: nothing is taken, and the notes say %q", what, notes)
							}
							continue
						}
						if len(notes) != 1 || !strings.Contains(notes[0], owner) {
							t.Errorf("%staken by %s on %v: the notes say %q of %q", what, owner, lost, notes, res.Summary.Notes)
							continue
						}
						for _, c := range lost {
							if !strings.Contains(notes[0], c) {
								t.Errorf("%staken on %s: the note does not name it: %s", what, c, notes[0])
							}
						}
					}
				}
			})
		}
	}
}

// handleTool registers the custom command tool.
func handleTool(a *App) { a.Handle("tool", func(*Ctx) error { return nil }) }

// exceptions are the commands of the list that describe says take the
// runner's flag of key otherwise.
func exceptions(t *testing.T, e *env, key string) []string {
	t.Helper()
	var d struct {
		Flags []struct {
			Flag   string
			Except []commandspec.FlagGap
		}
	}
	if err := json.Unmarshal([]byte(e.run("", "describe", "--json").stdout), &d); err != nil {
		t.Fatal(err)
	}
	name, short, _ := commandspec.FlagFor(e.flags, key)
	var out []string
	for _, f := range d.Flags {
		if f.Flag != commandspec.ShowFlag(name, short) {
			continue
		}
		for _, x := range f.Except {
			if c := strings.TrimPrefix(x.Command, "acme "); c != "describe" && c != "api graphql" && !strings.HasPrefix(c, "help") && !strings.HasPrefix(c, "completion") {
				out = append(out, c)
			}
		}
	}
	return out
}

// TestLlmsNamesWhoseFlagItIs (blind test 9, K29): the line of llms.txt on a
// flag the runner gave up says whose it is. It called a value's flag and a
// custom command's "the API's argument".
func TestLlmsNamesWhoseFlagItIs(t *testing.T) {
	t.Parallel()
	e := newEnv(t, genListWith(t, `type Query { arg(json: String): Int val(a: String): Int }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Values = map[string]*commandspec.Value{"v": {Flag: commandspec.Ptr("json")}}
		m.Commands = append(m.Commands, &commandspec.Command{Name: "tool", Kind: commandspec.KindCustom, Summary: "A tool",
			Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{"json": {Type: commandspec.CustomFlagBool}}}})
		return m.Fill(m.Field("val"), "a", "v")
	})))
	e.setup = handleTool
	page := e.run("", "describe", "--llms").stdout
	for command, whose := range map[string]string{"arg": "the API's argument", "val": "value v's flag", "tool": "the command's own flag"} {
		if want := fmt.Sprintf("`--json` is %s; the runner's is `--cli-json` here.", whose); !strings.Contains(llmsSection(page, "acme", command), want) {
			t.Errorf("%s: want %q in\n%s", command, want, llmsSection(page, "acme", command))
		}
	}
}
