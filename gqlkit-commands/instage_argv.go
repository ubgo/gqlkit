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

// admitValueFlags refuses a value's flag given empty (--workspace "$WS" with
// WS not set): the person named a value, so the next source (the app, a
// default, a lookup) must not stand in for it. It runs before anything is
// asked or sent. A list's flag may hold an empty item beside others.
func (inv *invocation) admitValueFlags(c *commandspec.Command) error {
	for _, name := range c.Values {
		v := inv.list.Values[name]
		if v == nil || commandspec.OrDefault(v.Flag, "") == "" || !inv.flags.Changed(*v.Flag) {
			continue
		}
		words := inv.flags.Strings(*v.Flag)
		if words == nil {
			words = []string{inv.flags.String(*v.Flag)}
		}
		if !slices.ContainsFunc(words, func(w string) bool { return strings.TrimSpace(w) != "" }) {
			return emptyFlag("--" + specText(*v.Flag))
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

// commandFirst is args with every flag moved behind the command's words
// that cobra would misread on its way to them. cobra looks for the command
// with the flags of the root (then of the group) alone and takes the word
// after a flag they do not have for its value, so `app --json widget list`
// asked for a command "list". A flag the app's own command has there stays
// where it is (with cobra's TraverseChildren it is read there), and so does
// the last word of a completion request, which is being typed.
func (inv *invocation) commandFirst(root *cobra.Command, args []string) []string {
	if completionRequest(args) && len(args) > 1 {
		last := len(args) - 1
		return slices.Concat(args[:1], inv.commandFirst(root, args[1:last]), args[last:])
	}
	out, c := inv.wordsFirst(root, args)
	if (inv.ours[c] || inv.generated[c] || inv.builtinCmds[c] || inv.specOf[c] != nil) && !c.DisableFlagParsing {
		return inv.longEmpty(c, out)
	}
	return out
}

// longEmpty is args with each short flag of c given empty (-u=) in its long
// form (--user=): pflag takes the sign for the value there, so -u="$NAME"
// with NAME not set would send "=". The switches before it in one word (-pu=)
// keep a word of their own.
func (inv *invocation) longEmpty(c *cobra.Command, args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		word := args[i]
		if word == "--" {
			return append(out, args[i:]...)
		}
		if len(word) > 1 && word[0] == '-' && inv.takesWord(c, args[i:]) && i+1 < len(args) {
			out = append(out, word, args[i+1])
			i++
			continue
		}
		if f, before := shortEmpty(c, word); f != nil {
			if before != "-" {
				out = append(out, before)
			}
			word = "--" + f.Name + "="
		}
		out = append(out, word)
	}
	return out
}

// shortEmpty is the flag of c a word like -u= or -pu= gives empty, and what
// is before it in the word; nil for any other word.
func shortEmpty(c *cobra.Command, word string) (f *pflag.Flag, before string) {
	letters, empty := strings.CutSuffix(word, "=")
	if !empty || len(letters) < 2 || letters[0] != '-' || letters[1] == '-' {
		return nil, ""
	}
	last := len(letters) - 1
	for i := 1; i <= last; i++ {
		f = lookupFlag(c, "", letters[i:i+1])
		if f == nil || i < last && f.NoOptDefVal == "" {
			return nil, "" // unknown, or the rest is its value
		}
	}
	return f, letters[:last]
}

// wordsFirst is commandFirst from command c on, and the command found.
func (inv *invocation) wordsFirst(c *cobra.Command, args []string) ([]string, *cobra.Command) {
	var out, moved []string // up to the last command word, and behind it
	var stay, move []string // since that word
	next := 0               // the index after it
	for i := 0; i < len(args) && args[i] != "--"; i++ {
		if word := args[i]; len(word) < 2 || word[0] != '-' {
			sub := childNamed(c, word)
			if sub == nil {
				break
			}
			out, moved = slices.Concat(out, stay, args[i:i+1]), append(moved, move...)
			stay, move, c, next = nil, nil, sub, i+1
			continue
		}
		end := i + 1
		if inv.takesWord(c, args[i:]) {
			end = min(i+2, len(args))
		}
		if !inv.ours[c] && cobraReads(c, args[i], end-i == 2) {
			stay = append(stay, args[i:end]...)
		} else {
			move = append(move, args[i:end]...)
		}
		i = end - 1
	}
	return slices.Concat(out, moved, args[next:]), c
}

// cobraReads reports whether cobra, looking for a command at c, has the
// flag of a word and takes the next one for its value just when takes says.
func cobraReads(c *cobra.Command, word string, takes bool) bool {
	c.InitDefaultHelpFlag()
	c.InitDefaultVersionFlag()
	name, _, value := strings.Cut(strings.TrimLeft(word, "-"), "=")
	if name == "" {
		return false
	}
	long := strings.HasPrefix(word, "--")
	f := (*pflag.Flag)(nil)
	if long {
		f = lookupFlag(c, name, "")
	} else {
		f = lookupFlag(c, "", name[:1])
	}
	cluster := !long && len(word) > 2
	return f != nil && takes == (f.NoOptDefVal == "" && !value && !cluster)
}

// takesWord reports whether the flag args start with takes the next word
// for its value: as every command from c down reads the flag, and where
// they differ, or none has it, as the command the words name does.
func (inv *invocation) takesWord(c *cobra.Command, args []string) bool {
	word := args[0]
	if name, long := strings.CutPrefix(word, "--"); long {
		return !strings.Contains(name, "=") && inv.flagTakesWord(c, name, "", args[1:])
	}
	for i := 1; i < len(word); i++ {
		if i+1 < len(word) && word[i+1] == '=' {
			return false
		}
		if inv.flagTakesWord(c, "", word[i:i+1], args[1:]) {
			return i == len(word)-1 // else the rest is its value
		}
	}
	return false
}

func (inv *invocation) flagTakesWord(c *cobra.Command, name, short string, rest []string) bool {
	valued, on := false, false
	walkCommands(c, func(cc *cobra.Command) {
		if f := lookupFlag(cc, name, short); f != nil {
			valued, on = valued || f.NoOptDefVal == "", on || f.NoOptDefVal != ""
		}
	})
	if valued != on {
		return valued
	}
	if len(rest) == 0 || childNamed(c, rest[0]) == nil {
		return true // no command's word: as cobra reads it
	}
	_, named := inv.wordsFirst(c, rest)
	f := lookupFlag(named, name, short)
	return f != nil && f.NoOptDefVal == ""
}

// refuseTwoStdinReaders fails when a run would read stdin twice: a secret's
// --<flag>-stdin, or a "-" given to a JSON, input-object or file argument
// (as a flag, a positional word or one item of a list), each counts once.
func (inv *invocation) refuseTwoStdinReaders(fs Flags, c *commandspec.Command, positional []*commandspec.Arg, args []string, preset map[string]any) error {
	var readers []specText
	for _, a := range c.Args {
		if _, ok := preset[a.Name]; ok {
			continue
		}
		var words []string
		switch {
		case a.Secret:
			if a.Flag != "" && fs.Bool(a.Flag+"-stdin") {
				words = []string{stdinPath}
			}
		case a.File || takesJSON(a):
			if i := slices.Index(positional, a); i >= 0 && i < len(args) {
				words = args[i : i+1]
				if a.Variadic {
					words = args[i:]
				}
			}
			switch {
			case a.Flag == "" || !fs.Changed(a.Flag):
			case a.List:
				words = append(slices.Clone(words), fs.Strings(a.Flag)...)
			default:
				words = append(slices.Clone(words), fs.String(a.Flag))
			}
			words = commandspec.ListItems(inv.list, a, words)
		}
		for _, w := range words {
			if w == stdinPath {
				readers = append(readers, specText(argLabel(a)))
			}
		}
	}
	switch {
	case len(readers) < 2:
		return nil
	case readers[0] == readers[1]:
		return usage("%s reads stdin (-) more than once; give it one time", readers[0])
	}
	return usage("%s and %s both read stdin; pass one of them another way", readers[0], readers[1])
}
