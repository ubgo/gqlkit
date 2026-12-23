package commands

import (
	"slices"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// mountEverywhere puts each translation flag the app set Everywhere on
// every command under root that has no translation flags yet: the root,
// groups, describe, api and the app's own commands. The list's commands,
// the bare groups that run them and api graphql got theirs from
// translationFlags, where NoFlags and the clash rule apply. Which flags a
// command gets is commandspec.MountFlags for a command outside the list:
// none whose name or short form the command already has (its own, or one
// it inherits). It is safe to call again: Mount calls it, and Run calls
// it once more so commands added between Mount and Run, and cobra's help
// and completion commands, get it too.
func (inv *invocation) mountEverywhere(root *cobra.Command) {
	walkCommands(root, func(cc *cobra.Command) {
		if _, done := inv.flagMounts[cc]; done || inv.generated[cc] || cc.DisableFlagParsing {
			return
		}
		m := commandspec.MountFlags(commandspec.MountInput{List: inv.list, Flags: inv.app.opts.Flags, Taken: func(name, short string) bool { return flagTaken(cc, name, short) }})
		if !slices.ContainsFunc(m.Flags, func(f commandspec.MountedFlag) bool { return f.Claimed }) {
			return
		}
		for _, f := range m.Mounted() {
			inv.defineEverywhere(cc.Flags(), f.Key, f.Name, f.Short)
		}
		inv.recordFlags(cc, m)
	})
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
// the flag otherwise than describe's flags list shows it although its
// scope covers them (commandspec.MountedFlag.Gap): read from what
// translationFlags and mountEverywhere recorded, which is
// commandspec.MountFlags, so the list's commands have exactly the gaps
// commandspec.ListFlagGaps gives the generated llms.txt, and the commands
// only the app knows add theirs. Each flag's gaps are sorted by command.
func (inv *invocation) flagGaps() map[string][]commandspec.FlagGap {
	gaps := map[string][]commandspec.FlagGap{}
	walkCommands(inv.app.root, func(cc *cobra.Command) {
		m, ok := inv.flagMounts[cc]
		if !ok || hiddenPath(cc) {
			return
		}
		for _, f := range m.Flags {
			if got, gap := f.Gap(); gap {
				gaps[f.Key] = append(gaps[f.Key], commandspec.FlagGap{Command: cc.CommandPath(), Flag: got})
			}
		}
	})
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
