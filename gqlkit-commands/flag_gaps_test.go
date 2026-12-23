package commands

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// runnerFlagUsage are the help texts of the runner's translation flags
// (runnerUsage, and --confirm's), to find them on a command by what help
// prints.
func runnerFlagUsage(key string) string {
	if key == commandspec.FlagConfirm {
		return ", typed back to confirm"
	}
	return runnerUsage[key]
}

// cobraRunnerFlag is the translation flag key as cobra has it on cc
// ("-y, --yes"), "" when cc has none: read from its flags' help.
func cobraRunnerFlag(cc *cobra.Command, key string) string {
	if key != commandspec.FlagConfirm {
		return actualFlag(cc, key)
	}
	got := ""
	cc.Flags().VisitAll(func(f *pflag.Flag) {
		if strings.Contains(f.Usage, runnerFlagUsage(key)) {
			got = commandspec.ShowFlag(f.Name, f.Shorthand)
		}
	})
	return got
}

// Every translation flag's scope, and the commands listed apart under it,
// checked against cobra on every command the pages speak of: the list's
// visible commands, api graphql and describe (with Everywhere, the whole
// tree). A command the flag's scope covers takes it as shown or is listed
// apart with how it takes it; NoFlags drops of every flag are listed
// ("not on"). describe --json, describe --llms and the generated llms.txt
// say the same. v0.1.2 listed a NoFlags drop only under a flag set
// Everywhere: `NoFlags: [jq]` was named nowhere.
func TestFlagExceptionsMatchTheMountedTree(t *testing.T) {
	t.Parallel()
	for _, tc := range mountedSettings {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			built, list := mountedBuild(t, tc.flags, tc.prefix)
			a, raw := mountedApp(t, list, tc.flags, tc.prefix, "describe", "--json")
			_, page := mountedApp(t, list, tc.flags, tc.prefix, "describe", "--llms")
			keyOf := map[string]string{}
			for _, key := range commandspec.GlobalFlagValues {
				if name, _, on := commandspec.FlagFor(tc.flags, key); on {
					keyOf[name] = key
				}
			}
			fromJSON := describeClaims(t, raw, keyOf)
			if fromLlms := llmsClaims(t, page, keyOf); !reflect.DeepEqual(fromJSON, fromLlms) {
				t.Errorf("describe --json and --llms disagree:\njson %v\nllms %v", fromJSON, fromLlms)
			}
			// The generated page knows the list's commands and the
			// built-ins, not the app's own.
			known := map[string]bool{"acme " + commandspec.BuiltinAPIGraphQL: true, "acme " + commandspec.BuiltinDescribe: true}
			for _, c := range a.list.Commands {
				known["acme "+c.Name] = true
			}
			for _, g := range a.list.GroupPaths() {
				known["acme "+g] = true
			}
			fromBuilt := llmsClaims(t, built, keyOf)
			for key, g := range fromJSON.gaps {
				want := map[string]string{}
				for cmd, f := range g {
					if known[cmd] {
						want[cmd] = f
					}
				}
				if !reflect.DeepEqual(want, fromBuilt.gaps[key]) {
					t.Errorf("%s: generated llms.txt lists apart %v, describe %v", key, fromBuilt.gaps[key], want)
				}
			}
			scope := map[string]*commandspec.Command{"acme " + commandspec.BuiltinAPIGraphQL: commandspec.APIGraphQL()}
			for _, c := range a.list.Commands {
				scope["acme "+c.Name] = c
			}
			checked := 0
			walkCommands(a.Root(), func(cc *cobra.Command) {
				path := cc.CommandPath()
				c := scope[path]
				if l := scope[path+" list"]; c == nil && l != nil && l.Kind != commandspec.KindCustom {
					// A bare group runs its list command, with its flags.
					c = l
				}
				if hiddenPath(cc) || c == nil && !a.inv.builtinCmds[cc] && !slices.ContainsFunc(commandspec.GlobalFlagValues, func(k string) bool { return commandspec.Everywhere(tc.flags, k) }) {
					return
				}
				for key, shown := range fromJSON.shown {
					inScope := commandspec.Everywhere(tc.flags, key)
					if c != nil && !inScope {
						inScope = specFlag(a.list, c, key, tc.flags, tc.prefix).Claimed
					}
					claimed := ""
					if inScope {
						claimed = shown
					}
					if g, ok := fromJSON.gaps[key][path]; ok {
						claimed = g
					}
					if got := cobraRunnerFlag(cc, key); got != claimed {
						t.Errorf("%s: %s claimed as %q, cobra has %q", path, key, claimed, got)
					}
					checked++
				}
			})
			if checked < 100 {
				t.Fatalf("only %d claims checked", checked)
			}
		})
	}
}

// specFlag is how commandspec.MountFlags, the one function the runner
// mounts by, gives the translation flag key to the list command c.
func specFlag(l *commandspec.List, c *commandspec.Command, key string, set map[string]FlagName, prefix string) commandspec.MountedFlag {
	for _, f := range commandspec.MountFlags(commandspec.MountInput{List: l, Command: c, Flags: set, ClashPrefix: prefix}).Flags {
		if f.Key == key {
			return f
		}
	}
	return commandspec.MountedFlag{}
}
