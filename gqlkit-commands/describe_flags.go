package commands

import (
	"strings"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// describeInput is a command's positional arguments (nil when it has none)
// and its own flags (the runner's are under runnerFlags), as mounted on cc:
// the command, or a bare group that runs it (which takes its flags but no
// words). One builder for both, so a group describes its flags with the
// same objects as the command.
func (inv *invocation) describeInput(c *commandspec.Command, cc *cobra.Command) (positional, flags []any) {
	flags = []any{}
	words := !inv.ours[cc]
	if words {
		for _, a := range positionals(c) {
			positional = append(positional, a.Name)
		}
	}
	for _, a := range c.Args {
		if f := inv.describeArg(a, inv.flagMounts[cc]); f != nil {
			if a.Positional > 0 && words {
				// The flag is the second way in: the word at that position.
				f.Set("positional", a.Positional)
			}
			flags = append(flags, f)
		}
	}
	if ff, ok := commandspec.CommandFormatFlag(inv.list, c); ok {
		f := newObject()
		f.Set("flag", ff.Name)
		if ff.Short != "" {
			f.Set("short", ff.Short)
		}
		f.Set("kind", commandspec.ArgString)
		f.Set("choices", ff.Formats)
		f.Set("doc", ff.Doc())
		flags = append(flags, f)
	}
	if c.Custom != nil {
		for _, p := range c.Custom.Positional {
			positional = append(positional, p)
		}
		if c.Custom.MoreArgs && words {
			positional = append(positional, "...")
		}
		for _, n := range sortedKeys(c.Custom.Flags) {
			d := c.Custom.Flags[n]
			f := newObject()
			f.Set("flag", n)
			if d.Short != "" {
				f.Set("short", d.Short)
			}
			f.Set("kind", d.Type)
			if d.Required {
				f.Set("required", true)
			}
			if len(d.Choices) > 0 {
				f.Set("choices", d.Choices)
			}
			if d.Doc != "" {
				f.Set("doc", d.Doc)
			}
			flags = append(flags, f)
		}
	}
	return positional, flags
}

// describeItems says what the innermost values of a list of lists are.
func describeItems(f *output.Object, a *commandspec.Arg) {
	if a.Items == nil {
		return
	}
	o := newObject()
	o.Set("type", strings.TrimSuffix(a.Items.Type, "!"))
	o.Set("kind", a.Items.Kind)
	if len(a.Items.Choices) > 0 {
		o.Set("choices", a.Items.Choices)
	}
	f.Set("items", o)
}

// describeArg is the flag of an argument; nil when no flag gives it. m is
// the translation flags of the command it is mounted on.
func (inv *invocation) describeArg(a *commandspec.Arg, m commandspec.FlagMount) *output.Object {
	if a.Flag == "" && a.Global == "" {
		return nil
	}
	f := newObject()
	switch {
	case a.Global != "":
		// The runner's flag fills it (the page size of a paged command),
		// under the name it has on the command.
		g, on := m.Get(a.Global)
		if !on {
			return nil
		}
		f.Set("flag", g.Name)
	case a.Secret:
		f.Set("flag", a.Flag+"-stdin")
	default:
		f.Set("flag", a.Flag)
	}
	if a.Short != "" {
		f.Set("short", a.Short)
	}
	f.Set("arg", a.Name)
	f.Set("type", strings.TrimSuffix(a.Type, "!"))
	inv.describeKind(f, a)
	inv.describeNeeds(f, a)
	if len(a.Choices) > 0 && !a.Switch() {
		f.Set("choices", a.Choices)
	}
	describeItems(f, a)
	describeSends(f, a)
	if v, ok := a.FlagDefault(); ok {
		f.Set("default", v)
	} else if v := a.LeftOut(); v != nil {
		// What leaving the flag out means, which no text of it gives.
		f.Set("argDefault", v)
	}
	if a.Secret {
		f.Set("secret", true)
	}
	if a.File && !a.Switch() {
		f.Set("file", true)
	}
	if k := a.FlagKind(); k == commandspec.ArgTime || k == commandspec.ArgDate {
		f.Set("forms", commandspec.TimeForms(inv.list, a.Kind))
	}
	if a.HiddenFlag {
		f.Set("hidden", true)
	}
	if a.Source != nil {
		f.Set("source", a.Source)
	}
	switch {
	case a.Global == commandspec.FlagLimit:
		// The runner's --limit fills the page size: one flag, the page
		// size and the stop, with the API argument's own text.
		f.Set("doc", commandspec.PageSizeHelp(a))
	case a.Doc != "":
		f.Set("doc", a.Doc)
	}
	return f
}

// describeNeeds sets the required fields only this flag's JSON gives:
// needs, those of every call, and needsWhen, those of an optional object
// with the object they go with; and requiredWhen, the optional object that
// makes a field's own flag required.
func (inv *invocation) describeNeeds(f *output.Object, a *commandspec.Arg) {
	var always []string
	var when []commandspec.Need
	for _, n := range commandspec.NeedsOf(inv.list, a) {
		if n.When == "" {
			always = append(always, n.Field)
		} else {
			when = append(when, n)
		}
	}
	if always != nil {
		f.Set("needs", always)
	}
	if when != nil {
		f.Set("needsWhen", when)
	}
	if w := commandspec.RequiredWhen(inv.list, a); w != "" {
		f.Set("requiredWhen", w)
	}
}

// describeSends sets what a switch sends when that is not its own value
// (sends), and how it is given as false where that is a choice
// (falseForm).
func describeSends(f *output.Object, a *commandspec.Arg) {
	if yes, no, ok := a.Sends(); ok {
		o := newObject()
		o.Set("true", yes)
		o.Set("false", no)
		f.Set("sends", o)
	}
	if form := a.FalseForm(); form != "" {
		f.Set("falseForm", form)
	}
}

// describeKind sets a flag's kind and whether it is required. A secret's
// --<flag>-stdin is a switch: the value (valueKind) comes on stdin, and a
// terminal asks for it when the switch is left out.
func (inv *invocation) describeKind(f *output.Object, a *commandspec.Arg) {
	if a.Secret {
		f.Set("kind", commandspec.ArgBool)
		f.Set("valueKind", a.Kind)
		if commandspec.AlwaysNeeded(inv.list, a) {
			f.Set("requiredWithoutTerminal", true)
		}
		return
	}
	f.Set("kind", a.FlagKind())
	if a.List && !a.Switch() {
		f.Set("list", true)
	}
	if commandspec.AlwaysNeeded(inv.list, a) {
		f.Set("required", true)
	}
}
