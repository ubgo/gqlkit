package commands

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// completion is what `__complete ARGS` printed: the offered words and the
// directive.
type completion struct {
	words     []string
	directive cobra.ShellCompDirective
}

// complete runs the shell's completion request on a fresh mount.
func complete(t *testing.T, list []byte, flags map[string]FlagName, prefix string, args ...string) completion {
	t.Helper()
	_, out := mountedApp(t, list, flags, prefix, append([]string{cobra.ShellCompRequestCmd}, args...)...)
	var c completion
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		switch {
		case strings.HasPrefix(line, ":"):
			n, err := strconv.Atoi(line[1:])
			if err != nil {
				t.Fatalf("directive %q", line)
			}
			c.directive = cobra.ShellCompDirective(n)
		case strings.HasPrefix(line, "Completion ended"):
		default:
			w, _, _ := strings.Cut(line, "\t")
			c.words = append(c.words, w)
		}
	}
	return c
}

// noFiles reports whether the shell is told not to offer file names.
func (c completion) noFiles() bool { return c.directive&cobra.ShellCompDirectiveNoFileComp != 0 }

// fileArg reports whether a flag of a list command takes a file: a File
// argument, a JSON or input-object argument (a path, @path or -), api
// graphql's --file, or a custom command's string or list flag without
// choices (the runner cannot tell it is no path).
func fileArg(c *commandspec.Command, flag string) bool {
	if c == nil {
		return false
	}
	if c.Name == commandspec.BuiltinAPIGraphQL {
		return flag == commandspec.APIFlagFile
	}
	for _, a := range c.Args {
		if a.Flag == flag {
			return a.File || a.Kind == commandspec.ArgJSON || a.Kind == commandspec.ArgObject
		}
	}
	if c.Custom != nil {
		if d := c.Custom.Flags[flag]; d != nil {
			return (d.Type == commandspec.CustomFlagString || d.Type == commandspec.CustomFlagList) && len(d.Choices) == 0
		}
	}
	return false
}

// fileWord reports whether the word after n words of a list command may be
// a file: an argument that takes one, or a word of an added command, which
// only the app knows.
func fileWord(c *commandspec.Command, n int) bool {
	if c == nil {
		return false
	}
	if c.Custom != nil && c.Custom.Mode == commandspec.ModeAdd {
		return c.Name != commandspec.BuiltinAPIGraphQL && (len(c.Custom.Positional) > 0 || c.Custom.MoreArgs || c.Custom.Passthrough)
	}
	for _, a := range c.Args {
		if a.Positional == n+1 || a.Variadic && a.Positional > 0 && a.Positional <= n {
			return a.File || a.Kind == commandspec.ArgJSON || a.Kind == commandspec.ArgObject
		}
	}
	return false
}

// Every flag the runner mounted, on every command of the tree, completes
// without file names unless it takes a file: arguments of every kind
// (date and time ones included), custom flags, values, every translation
// flag (--confirm included) and describe's. File arguments keep file
// completion. A word offers files only where a file is taken (blind test 7,
// I81: after a command that takes no word it offered the folder's files).
// describe completes the command paths, and after a group its commands.
// Blind test 2 (C15): date, time and --confirm flags offered file names,
// and `describe ”` offered nothing.
func TestCompletionCoversEveryFlag(t *testing.T) {
	t.Parallel()
	for _, tc := range mountedSettings {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, list := mountedBuild(t, tc.flags, tc.prefix)
			a, _ := mountedApp(t, list, tc.flags, tc.prefix, "describe", "--json")
			spec := map[string]*commandspec.Command{"api graphql": commandspec.APIGraphQL()}
			for _, c := range a.list.Commands {
				spec[c.Name] = c
			}
			app := map[string]bool{}
			a.Root().PersistentFlags().VisitAll(func(f *pflag.Flag) { app[f.Name] = true })
			checked, files, words := 0, 0, 0
			walkCommands(a.Root(), func(cc *cobra.Command) {
				if cc == a.Root() || hiddenPath(cc) || cc.Name() == "help" || cc.Name() == "completion" || cc.Parent().Name() == "completion" {
					return
				}
				path := strings.Fields(strings.TrimPrefix(cc.CommandPath(), "acme"))
				own := !a.inv.generated[cc] && !a.inv.ours[cc] && !a.inv.builtinCmds[cc] && !a.inv.builtinCmds[cc.Parent()]
				c := spec[strings.Join(path, " ")]
				if a.inv.ours[cc] {
					c = a.inv.groupList[cc]
				}
				cc.LocalFlags().VisitAll(func(f *pflag.Flag) {
					if f.Hidden || f.Name == commandspec.FlagHelp || f.Value.Type() == "bool" || app[f.Name] {
						return
					}
					if own {
						if _, runner := a.inv.mounted[cc]; !runner {
							return
						}
					}
					got := complete(t, list, tc.flags, tc.prefix, append(slices.Clone(path), "--"+f.Name, "")...)
					checked++
					if fileArg(c, f.Name) {
						files++
						if got.noFiles() {
							t.Errorf("%v --%s takes a file, completion offers none (directive %d)", path, f.Name, got.directive)
						}
						return
					}
					if !got.noFiles() {
						t.Errorf("%v --%s: completion offers file names (directive %d)", path, f.Name, got.directive)
					}
				})
				if own {
					return
				}
				// A word: files only where one is taken, so none after a
				// group, a built-in or a command that takes no word.
				for n, typed := range [][]string{nil, {"w1"}} {
					words++
					want := fileWord(c, n) && !a.inv.ours[cc]
					if got := complete(t, list, tc.flags, tc.prefix, append(append(slices.Clone(path), typed...), "")...); got.noFiles() == want {
						t.Errorf("%v %v WORD: file names offered %v, want %v (directive %d)", path, typed, !want, want, got.directive)
					}
				}
			})
			if checked < 50 || files < 3 || words < 40 {
				t.Fatalf("only %d flags checked, %d file arguments", checked, files)
			}
			// describe completes every visible command path, word by word.
			var visit func(cc *cobra.Command, path []string)
			visit = func(cc *cobra.Command, path []string) {
				want := visibleSubs(cc)
				got := complete(t, list, tc.flags, tc.prefix, append(append([]string{commandspec.BuiltinDescribe}, path...), "")...)
				if !got.noFiles() || !sameSet(got.words, want) {
					t.Errorf("describe %v: completion %v (directive %d), want %v", path, got.words, got.directive, want)
				}
				for _, sub := range cc.Commands() {
					if !sub.Hidden && sub.HasSubCommands() {
						visit(sub, append(slices.Clone(path), sub.Name()))
					}
				}
			}
			visit(a.Root(), nil)
			if got := complete(t, list, tc.flags, tc.prefix, commandspec.BuiltinDescribe, "wid"); !slices.Equal(got.words, []string{"widget"}) {
				t.Errorf("describe wid: %v", got.words)
			}
		})
	}
}

// sameSet reports whether two lists hold the same words.
func sameSet(a, b []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}
