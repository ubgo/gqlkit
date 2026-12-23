package commands

import (
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// mountEverywhere puts each translation flag the app set Everywhere on
// every command under root the runner did not generate: the root, groups,
// describe, api and the app's own commands. Generated commands got it from
// translationFlags, where NoFlags and the clash rule apply. A command that
// already has a flag of that name or short form (its own, or one it
// inherits) is left as it is. It is safe to call again: Mount calls it, and
// Run calls it once more so commands added between Mount and Run, and
// cobra's help and completion commands, get it too.
func (inv *invocation) mountEverywhere(root *cobra.Command) {
	for _, key := range commandspec.EverywhereFlags {
		if !commandspec.Everywhere(inv.app.opts.Flags, key) {
			continue
		}
		name, short, _ := inv.flag(key)
		walkCommands(root, func(cc *cobra.Command) {
			if inv.generated[cc] || cc.DisableFlagParsing {
				return
			}
			if _, done := inv.mounted[cc][key]; done || flagTaken(cc, name, short) {
				return
			}
			inv.defineEverywhere(cc.Flags(), key, name, short)
			if inv.mounted[cc] == nil {
				inv.mounted[cc] = map[string]string{}
			}
			inv.mounted[cc][key] = name
		})
	}
}

// defineEverywhere defines one Everywhere flag with the help text
// translationFlags gives it on a generated command.
func (inv *invocation) defineEverywhere(fs *pflag.FlagSet, key, name, short string) {
	switch key {
	case commandspec.FlagYes:
		fs.BoolVarP(&inv.g.yes, name, short, false, yesHelp)
	}
}

// yesHelp is the help text of the runner's --yes on every command.
const yesHelp = "answer yes to confirmations"

// flagTaken reports whether cc already has a flag named name or with the
// short form short: its own, its persistent ones or one it inherits.
func flagTaken(cc *cobra.Command, name, short string) bool {
	for _, fs := range []*pflag.FlagSet{cc.Flags(), cc.PersistentFlags(), cc.InheritedFlags()} {
		if fs.Lookup(name) != nil || short != "" && fs.ShorthandLookup(short) != nil {
			return true
		}
	}
	return false
}

// walkCommands calls fn on c and every command under it.
func walkCommands(c *cobra.Command, fn func(*cobra.Command)) {
	fn(c)
	for _, sub := range c.Commands() {
		walkCommands(sub, fn)
	}
}

// flagGaps are, by translation flag key, the visible commands that take
// the flag otherwise than describe's flags list shows it, read from the
// mounted tree (what help prints). The commands a flag claims are every
// command for a flag set Everywhere, else the list's commands and api
// graphql its scope covers (commandspec.FlagInScope), with the bare group
// that runs a list command: a NoFlags drop is a gap too. Each flag's gaps
// are sorted by command, as commandspec.ListFlagGaps sorts them for the
// generated llms.txt.
func (inv *invocation) flagGaps() map[string][]commandspec.FlagGap {
	root := inv.app.root
	gaps := map[string][]commandspec.FlagGap{}
	scoped := slices.Clone(inv.list.Commands)
	if commandspec.IsTrue(inv.list.Agents.RawAPI) {
		scoped = append(scoped, commandspec.APIGraphQL())
	}
	for _, key := range commandspec.GlobalFlagValues {
		name, short, on := inv.flag(key)
		if !on {
			continue
		}
		want := commandspec.ShowFlag(name, short)
		check := func(cc *cobra.Command) {
			got := ""
			if n, ok := inv.mounted[cc][key]; ok {
				if f := cc.Flags().Lookup(n); f != nil {
					got = commandspec.ShowFlag(n, f.Shorthand)
				}
			}
			if got != want {
				gaps[key] = append(gaps[key], commandspec.FlagGap{Command: cc.CommandPath(), Flag: got})
			}
		}
		if commandspec.Everywhere(inv.app.opts.Flags, key) {
			walkCommands(root, func(cc *cobra.Command) {
				if !hiddenPath(cc) {
					check(cc)
				}
			})
			continue
		}
		for _, c := range scoped {
			if c.Hidden || !commandspec.FlagInScope(inv.list, c, key, inv.app.opts.Flags) {
				continue
			}
			cc, rest, err := root.Find(strings.Fields(c.Name))
			if err != nil || len(rest) > 0 || cc == root {
				continue
			}
			check(cc)
			if group := cc.Parent(); inv.groupList[group] != nil && inv.groupList[group].Name == c.Name {
				check(group)
			}
		}
	}
	for k := range gaps {
		commandspec.SortFlagGaps(gaps[k])
	}
	return gaps
}

// hiddenPath reports whether c or a command above it is hidden.
func hiddenPath(c *cobra.Command) bool {
	for ; c != nil; c = c.Parent() {
		if c.Hidden {
			return true
		}
	}
	return false
}
