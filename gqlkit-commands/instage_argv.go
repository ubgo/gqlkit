package commands

import (
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The input stage's reading of the command line itself (see instage.go
// for the contract): what pflag has forgotten once it has parsed it.

// admitSwitchWords refuses the word right after a switch given without
// "=" when it is one of the switch's values: true, false, or one of the
// two strings it sends (Arg.Bool). A switch takes its value with "=" only,
// so `--replace merge` would turn it on and run with "merge" as a
// positional word. Any other word is one, as is every word after "--". It
// reads the words as pflag, which took them without an error, did.
func (inv *invocation) admitSwitchWords(cc *cobra.Command) error {
	cc.InheritedFlags() // puts the app's persistent flags into cc.Flags
	for i := 0; i < len(inv.argv) && inv.argv[i] != "--"; i++ {
		f, takesNext := endFlag(cc.Flags(), inv.argv[i])
		switch {
		case takesNext:
			i++
		case f != nil && f.NoOptDefVal != "" && f.Value.Type() == boolType && i+1 < len(inv.argv):
			if on, is := inv.switchValue(cc, f, inv.argv[i+1]); is {
				return usage("--%s takes no word after it: give --%s=%s, or put the word after -- if it is one of its own", specText(f.Name), specText(f.Name), on)
			}
		}
	}
	return nil
}

// sameSwitch reports whether two texts give a switch the same value.
func sameSwitch(x, y string) bool {
	a, aOK := commandspec.ReadWord(commandspec.ArgBool, x)
	b, bOK := commandspec.ReadWord(commandspec.ArgBool, y)
	return aOK && bOK && a == b
}

// boolType is pflag's type name of a switch.
const boolType = "bool"

// endFlag is the flag an argv word ends in when its value, if it has one,
// is not in the word ("--all", "-pm", "-o"), and whether the next word is
// that value; nil for a plain word, a flag with its value and an unknown
// flag.
func endFlag(fs *pflag.FlagSet, word string) (f *pflag.Flag, takesNext bool) {
	switch name, long := strings.CutPrefix(word, "--"); {
	case long:
		f = fs.Lookup(name) // nil with "=" in it
	case len(word) > 1 && word[0] == '-':
		for i := 1; i < len(word); i++ {
			f = fs.ShorthandLookup(word[i : i+1])
			rest := word[i+1:]
			if f == nil || rest != "" && (rest[0] == '=' || f.NoOptDefVal == "") {
				return nil, false // unknown, or the rest is its value
			}
		}
	}
	return f, f != nil && f.NoOptDefVal == ""
}

// switchValue reads word as a value of switch f of cc, in any case: "true"
// or "false" as the person gives it after "=".
func (inv *invocation) switchValue(cc *cobra.Command, f *pflag.Flag, word string) (on specText, ok bool) {
	c := inv.specOf[cc]
	if c == nil {
		c = inv.groupList[cc]
	}
	yes, no := []string{"true"}, []string{"false"}
	if c != nil {
		for _, a := range c.Args {
			if a.Bool != nil && a.Flag == f.Name {
				yes, no = append(yes, a.Bool.True), append(no, a.Bool.False)
			}
		}
	}
	same := func(v string) bool { return strings.EqualFold(v, word) }
	isYes, isNo := slices.ContainsFunc(yes, same), slices.ContainsFunc(no, same)
	switch {
	case slices.Contains(yes, word) || isYes && !isNo:
		return "true", true
	case slices.Contains(no, word) || isNo && !isYes:
		return "false", true
	}
	return "true or false", isYes // Low, of low and LOW
}
