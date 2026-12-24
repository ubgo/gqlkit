package commands

import (
	"fmt"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestCompletionOfAOneLetterFlag (blind test 8, J57): a flag whose long
// name is one letter completes to what the same flag of a longer name
// does: every flag that takes a value (an enum, a list of them, a number
// with and without choices, a date, text, a file, the command's format
// flag, the runner's -o, an added command's flags, the app's own flag) ×
// `--x ”` and `--x=` × a value half typed × the letter free, or the short
// form of another flag. cobra reads one letter as a short flag, so it
// found none, or the other flag. The older tests completed long names only.
func TestCompletionOfAOneLetterFlag(t *testing.T) {
	t.Parallel()
	flags := []struct{ name, command string }{
		{"level", "items"}, {"levels", "items"}, {"size", "items"}, {"count", "items"}, {"day", "items"},
		{"text", "items"}, {"data", "items"}, {"format", "items"}, {"output", "items"},
		{"style", "card"}, {"note", "card"}, {"within", "card"}, {"own", "own"},
	}
	// app mounts the commands with the flag under test called name.
	app := func(t *testing.T, flag, name string, taken bool) *env {
		called := func(of string) string {
			if of == flag {
				return name
			}
			return of
		}
		short := func(of string) string {
			if taken && of == "other" {
				return "x"
			}
			return ""
		}
		list := genListWith(t, `scalar Date scalar JSON enum Level { LOW HIGH } enum Other { WRONG }
type Query { items(level: Level, levels: [Level!], size: Int, count: Int, day: Date, text: String, data: JSON, other: Other): [String!] }`,
			commandgen.Config{
				Scalars: map[string]string{"Date": commandspec.ArgDate, "JSON": commandspec.ArgJSON},
				Flags:   map[string]commandspec.FlagSetting{commandspec.FlagOutput: {Name: called("output")}},
			}, commandgen.Hook(func(m *commandgen.Model) error {
				m.App.Name = "acme"
				c := m.Field("items")
				for _, a := range c.Args {
					a.Flag, a.Short = called(a.Name), short(a.Name)
				}
				c.Arg("size").Choices = []string{"1", "2"}
				c.Output = &commandspec.CommandOutput{FormatFlag: called("format")}
				m.Add(&commandspec.Command{Name: "card", Kind: commandspec.KindCustom, Summary: "Print a card", Custom: &commandspec.CustomSpec{
					Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{
						called("style"):  {Type: commandspec.CustomFlagString, Doc: "Style", Choices: []string{"short", "long"}},
						called("note"):   {Type: commandspec.CustomFlagString, Doc: "Note"},
						called("within"): {Type: commandspec.CustomFlagDuration, Doc: "Age"},
						called("other"):  {Type: commandspec.CustomFlagString, Doc: "Other", Short: short("other"), Choices: []string{"WRONG"}},
					},
				}})
				return nil
			}))
		e := newEnv(t, list)
		e.flags = map[string]FlagName{commandspec.FlagOutput: {Name: called("output")}}
		e.setup = func(a *App) {
			a.Handle("card", func(*Ctx) error { return nil })
			own := &cobra.Command{Use: "own", RunE: func(*cobra.Command, []string) error { return nil }}
			own.Flags().String(called("own"), "", "The app's own flag")
			own.Flags().StringP(called("other"), short("other"), "", "Another")
			for flag, value := range map[string]string{called("own"): "MINE", called("other"): "WRONG"} {
				if err := own.RegisterFlagCompletionFunc(flag, cobra.FixedCompletions([]string{value}, cobra.ShellCompDirectiveNoFileComp)); err != nil {
					t.Error(err)
				}
			}
			a.Root().AddCommand(own)
		}
		return e
	}
	for _, f := range flags {
		for _, taken := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s taken=%v", f.name, taken), func(t *testing.T) {
				t.Parallel()
				long, letter := app(t, f.name, "longname", taken), app(t, f.name, "x", taken)
				for _, typed := range []string{"", "L"} {
					for _, sep := range []string{"=", " "} {
						complete := func(e *env, name string) result {
							words := []string{"__complete", f.command}
							if taken {
								words = append(words, "--other", "WRONG")
							}
							if sep == "=" {
								return e.run("", append(words, "--"+name+"="+typed)...)
							}
							return e.run("", append(words, "--"+name, typed)...)
						}
						want, got := complete(long, "longname"), complete(letter, "x")
						if got.stdout != want.stdout {
							t.Errorf("--x%s%s completes to %q, a longer name to %q", sep, typed, got.stdout, want.stdout)
						}
					}
				}
				if taken {
					if r := letter.run("", "__complete", f.command, "-x", ""); r.stdout != "WRONG\n:4\n" {
						t.Errorf("-x completes to %q, want the values of the flag it is the short form of", r.stdout)
					}
				}
			})
		}
	}
}
