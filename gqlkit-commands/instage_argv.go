package commands

import (
	"cmp"
	"errors"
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
		words := inv.commandFirst(root, args[1:last])
		inv.doubt = nil // nobody reads why a shell got no words
		return slices.Concat(args[:1], words, args[last:])
	}
	r := &lineReader{inv: inv, read: map[wordAt]wordTaken{}}
	out, c := r.wordsFirst(root, args)
	inv.doubt = r.doubt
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
	r := &lineReader{inv: inv, read: map[wordAt]wordTaken{}}
	for i := 0; i < len(args); i++ {
		word := args[i]
		if word == "--" {
			return append(out, args[i:]...)
		}
		if len(word) > 1 && word[0] == '-' && r.takesWord(c, args[i:]).takes && i+1 < len(args) {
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

// lineReader finds the command a line names before cobra reads the line.
type lineReader struct {
	inv *invocation
	// read are the flags read so far: one that may take the next word is
	// read twice from there on, and so is each such flag behind it.
	read map[wordAt]wordTaken
	// doubt is the first flag wordsFirst did not know how to read.
	doubt *flagDoubt
}

// wordAt is a place in a line: the command so far and the words left.
type wordAt struct {
	c    *cobra.Command
	left int
}

// wordTaken is whether the flag there takes the next word.
type wordTaken struct {
	takes bool
	doubt *flagDoubt
}

// flagDoubt is a flag before the command's name that is a switch on one
// command and takes a value on another, where the line does not say which:
// each reading of it names a command that has the flag so (on and valued),
// or none does (both nil).
type flagDoubt struct {
	flag       specText // with its dashes
	on, valued *cobra.Command
}

// refuseBothWays is the usage error of a line two commands could be meant by, nil
// for another.
func (d *flagDoubt) refuseBothWays() error {
	if d == nil || d.on == nil {
		return nil
	}
	return usage("%s is a switch of `%s` and takes a value on `%s`, and the line reads both ways; write %s=true (or %s=VALUE), or put it after the command", d.flag, specText(d.on.CommandPath()), specText(d.valued.CommandPath()), d.flag, d.flag)
}

// explainWord adds the flag to the error of an unknown command, whose word
// may be the flag's value, and of the flag itself, which may have taken the
// command's name.
func (d *flagDoubt) explainWord(err error) error {
	var e *Error
	if d == nil || !errors.As(err, &e) {
		return err
	}
	switch parts := e.said.parts; {
	case strings.HasPrefix(e.said.format, "unknown command") && len(parts) == 3:
		return usage("unknown command%s for %s; run `%s --help` to list them; %s is a switch on some commands and takes a value on others: write %s=true (or %s=VALUE), or put it after the command", parts[0], parts[1], parts[2], d.flag, d.flag, d.flag)
	case strings.HasPrefix(e.said.format, "unknown ") && strings.HasSuffix(e.Message, ": "+string(d.flag)):
		return usage("no command found; %s is a switch on some commands and takes a value on others: write %s=true (or %s=VALUE), or put it after the command", d.flag, d.flag, d.flag)
	}
	return err
}

// wordsFirst is commandFirst from command c on, and the command found.
func (r *lineReader) wordsFirst(c *cobra.Command, args []string) ([]string, *cobra.Command) {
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
		taken := r.takesWord(c, args[i:])
		if taken.takes {
			end = min(i+2, len(args))
		}
		r.doubt = cmp.Or(r.doubt, taken.doubt)
		if !r.inv.ours[c] && cobraReads(c, args[i], end-i == 2) {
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
func (r *lineReader) takesWord(c *cobra.Command, args []string) wordTaken {
	at := wordAt{c, len(args)}
	taken, known := r.read[at]
	if !known {
		taken = r.wordTaken(c, args)
		r.read[at] = taken
	}
	return taken
}

func (r *lineReader) wordTaken(c *cobra.Command, args []string) wordTaken {
	word := args[0]
	if name, long := strings.CutPrefix(word, "--"); long {
		if strings.Contains(name, "=") {
			return wordTaken{}
		}
		return r.flagTakesWord(c, name, "", args[1:])
	}
	var taken wordTaken
	for i := 1; i < len(word); i++ {
		if i+1 < len(word) && word[i+1] == '=' {
			return wordTaken{}
		}
		if taken = r.flagTakesWord(c, "", word[i:i+1], args[1:]); taken.takes && i < len(word)-1 {
			return wordTaken{} // the rest is its value
		}
	}
	return taken
}

// flagTakesWord reads a flag that is a switch on one command and takes a
// value on another both ways, and takes the reading that names a command:
// first one that has the flag so, then any.
func (r *lineReader) flagTakesWord(c *cobra.Command, name, short string, rest []string) wordTaken {
	valued, on := false, false
	var flag specText
	walkCommands(c, func(cc *cobra.Command) {
		if f := lookupFlag(cc, name, short); f != nil {
			valued, on = valued || f.NoOptDefVal == "", on || f.NoOptDefVal != ""
			if flag = "--" + specText(f.Name); short != "" {
				flag = "-" + specText(f.Shorthand)
			}
		}
	})
	if valued != on {
		return wordTaken{takes: valued}
	}
	const none, names, has = 0, 1, 2
	reads := func(args []string, takes bool) (*cobra.Command, int) {
		_, named := (&lineReader{inv: r.inv, read: r.read}).wordsFirst(c, args)
		f := lookupFlag(named, name, short)
		switch {
		case named == c:
			return nil, none
		case f != nil && takes == (f.NoOptDefVal == ""):
			return named, has
		}
		return named, names
	}
	asSwitch, s := reads(rest, false)
	var asValued *cobra.Command
	v := none
	if len(rest) > 0 {
		asValued, v = reads(rest[1:], true)
	}
	switch {
	case s != v:
		return wordTaken{takes: v > s}
	case !on: // no command has it: its name is what is wrong
	case s == has:
		return wordTaken{doubt: &flagDoubt{flag, asSwitch, asValued}}
	case s == none && lookupFlag(c, name, short) == nil:
		return wordTaken{takes: true, doubt: &flagDoubt{flag: flag}} // as cobra reads it
	}
	if len(rest) == 0 || childNamed(c, rest[0]) == nil {
		return wordTaken{takes: true} // no command's word: as cobra reads it
	}
	f := lookupFlag(asSwitch, name, short)
	return wordTaken{takes: f != nil && f.NoOptDefVal == ""}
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
