package commands

import (
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// What is judged about the command line as a whole, before a command runs and
// before it sends.

// typedRight refuses flags typed in a way that cannot be meant.
func (c *Ctx) typedRight() error {
	var fault error
	var readers []string
	eachEntry(c.Cmd, func(e *entry) {
		err := e.fault()
		if err == nil && e.early != nil {
			err = e.early()
		}
		if err != nil && fault == nil {
			fault = err
		}
		for _, text := range e.texts {
			if e.stdin != nil && e.stdin(text) {
				readers = append(readers, e.label())
			}
		}
	})
	if len(readers) > 1 && fault == nil {
		fault = usage("%s both read stdin; give one of them another way", strings.Join(readers[:2], " and "))
	}
	if fault == nil {
		fault = c.rootEmpty()
	}
	return fault
}

// rootEmpty refuses a flag of the app's root typed as "", a script's variable
// that was not set: the app's Go would take it for one not typed, and use
// another workspace.
func (c *Ctx) rootEmpty() error {
	for _, name := range c.app.set.RootFlags {
		if f := c.app.root.PersistentFlags().Lookup(name); f.Changed && strings.TrimSpace(f.Value.String()) == "" {
			return usage("--%s is empty", name)
		}
	}
	return nil
}

// switchesFirst is wordAfterSwitch, asked before the words are counted: "one
// word too many" would not say why.
func switchesFirst(cmd *cobra.Command) error {
	if r, ok := cmd.Context().Value(runKey{}).(*run); ok {
		return wordAfterSwitch(cmd, r.args, r.app.set.RootFlags)
	}
	return nil
}

// wordAfterSwitch refuses "--force true": a switch takes its value with = only,
// so the word would be an argument of its own. And it refuses one of root, the
// app's own flags, given twice: pflag keeps the last and forgets the other.
func wordAfterSwitch(cmd *cobra.Command, args, root []string) error {
	given := map[string]string{}
	for i := 0; i < len(args) && args[i] != "--"; i++ {
		f, takesNext := lastFlag(cmd.Flags(), args[i])
		if f != nil && slices.Contains(root, f.Name) {
			_, value, _ := strings.Cut(args[i], "=")
			value = cmpText(value, "true") // of a switch, which may say the same twice
			before, twice := given[f.Name]
			if _, list := f.Value.(pflag.SliceValue); twice && !list && (f.NoOptDefVal == "" || !strings.EqualFold(value, before)) {
				return usage("--%s is given twice", f.Name)
			}
			given[f.Name] = value
		}
		if takesNext {
			i++
			continue
		}
		if f == nil || f.NoOptDefVal == "" || strings.Contains(args[i], "=") || i+1 == len(args) {
			continue
		}
		words := []string{"true", "false"}
		if e, ok := f.Value.(*entry); ok {
			words = append(words, e.words...)
		}
		if slices.ContainsFunc(words, func(w string) bool { return strings.EqualFold(w, args[i+1]) }) {
			return usage("--%s takes no word after it: write --%s=%s, or put the word after -- if it is one of its own", f.Name, f.Name, args[i+1])
		}
	}
	return nil
}

// lastFlag is the flag a word of the command line ends with, "-n" in "-xn", and
// whether the next word is its value.
func lastFlag(flags *pflag.FlagSet, arg string) (f *pflag.Flag, takesNext bool) {
	if name, long := strings.CutPrefix(arg, "--"); long {
		name, _, valued := strings.Cut(name, "=")
		f = flags.Lookup(name)
		return f, f != nil && !valued && f.NoOptDefVal == ""
	}
	letters, short := strings.CutPrefix(arg, "-")
	if !short {
		return nil, false
	}
	for i := range len(letters) {
		f = flags.ShorthandLookup(letters[i : i+1])
		if f == nil {
			return nil, false
		}
		if f.NoOptDefVal == "" {
			return f, i == len(letters)-1 // else the rest is its value
		}
	}
	return f, false
}

// allRead refuses to go on while a flag of the command the person typed is
// unread: the generated code forgot it.
func (c *Ctx) allRead() error {
	var unread *entry
	eachEntry(c.Cmd, func(e *entry) {
		if !e.read && unread == nil {
			unread = e
		}
	})
	if unread != nil {
		return internal("%s was given, and the command does not read it; please report this", unread.label())
	}
	return nil
}

// ready is allRead, and the same for the app's root flags: one that this
// command does not use would mislead.
func (c *Ctx) ready() error {
	if err := c.allRead(); err != nil {
		return err
	}
	c.run.planning.Lock()
	defer c.run.planning.Unlock()
	if len(c.run.awaited) > 0 {
		return nil // a dry run: the app's Go stopped at a lookup, before it read them all
	}
	for _, name := range c.app.set.RootFlags {
		if f := c.app.root.PersistentFlags().Lookup(name); f != nil && f.Changed && !c.run.rootRead[name] {
			return usage("%s does not use --%s", c.app.nameOf(c.Cmd), name)
		}
	}
	return nil
}

// RootFlag is the value of a flag of the app's root, which is read from then on
// (Settings.RootFlags).
func (c *Ctx) RootFlag(name string) string {
	c.run.planning.Lock()
	defer c.run.planning.Unlock()
	c.run.rootRead[name] = true
	if f := c.app.root.PersistentFlags().Lookup(name); f != nil {
		return f.Value.String()
	}
	return ""
}
