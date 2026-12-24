package commands

import (
	"slices"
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
	facts := commandspec.FactsOf(inv.list, c)
	for _, a := range c.Args {
		if f := inv.describeArg(facts, a, inv.flagMounts[cc]); f != nil {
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
			if form := commandspec.CustomListForm(inv.list, c, n); form != "" {
				f.Set("listForm", form)
			}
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
func (inv *invocation) describeArg(c *commandspec.CommandFacts, a *commandspec.Arg, m commandspec.FlagMount) *output.Object {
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
	inv.describeKind(f, c, a)
	inv.describeNeeds(f, c, a)
	if w, needed, _ := commandspec.FlagNeeded(c, a); needed && w != "" {
		f.Set("requiredWhen", w)
	}
	inv.describeTakes(f, a, commandspec.ListForm(inv.list, a), commandspec.JSONForm(inv.list, a))
	inv.describeSends(f, c, a)
	inv.describeDefaults(f, c, a)
	if a.Secret {
		f.Set("secret", true)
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
		f.Set("doc", commandspec.PageSizeHelp(c, a))
	case a.Doc != "":
		f.Set("doc", a.Doc)
	}
	return f
}

// describeDefaults sets what a run without the flag uses: default, or
// argDefault where no text of the flag means it. defaultWhen has those that
// count once an object the field is in is given, and replacedByFields says
// that any field flag drops the whole object's default.
func (inv *invocation) describeDefaults(f *output.Object, c *commandspec.CommandFacts, a *commandspec.Arg) {
	set := func(o *output.Object, d commandspec.Default) {
		switch {
		case d.None:
		case d.NoFlag:
			o.Set("argDefault", d.Value)
		default:
			o.Set("default", d.Value)
		}
	}
	defaults := commandspec.LeftOut(c, a)
	if len(defaults) == 0 {
		return
	}
	set(f, defaults[0])
	var when []any
	for _, d := range defaults[1:] {
		o := newObject()
		o.Set("when", d.When)
		if d.ByJSON {
			o.Set("byJSON", true)
		}
		set(o, d)
		when = append(when, o)
	}
	if when != nil {
		f.Set("defaultWhen", when)
	}
	if commandspec.ReplacedByFields(c, a) {
		f.Set("replacedByFields", true)
	}
}

// describeTakes sets what a flag that is no switch takes, for an argument's
// own flag and for a value's (describeValueTakes) alike: its choices, the
// items of a list of lists, how a list is given, that it names a file, and
// the forms of a time or of a list's JSON.
func (inv *invocation) describeTakes(f *output.Object, a *commandspec.Arg, listForm, jsonForm string) {
	if len(a.Choices) > 0 && !a.Switch() {
		f.Set("choices", a.Choices)
	}
	describeItems(f, a)
	if listForm != "" {
		f.Set("listForm", listForm)
	}
	if a.File && !a.Switch() {
		f.Set("file", true)
	}
	if k := a.FlagKind(); k == commandspec.ArgTime || k == commandspec.ArgDate {
		f.Set("forms", commandspec.TimeForms(inv.list, a.Kind))
	}
	if jsonForm != "" && !a.Secret {
		f.Set("forms", "JSON: "+jsonForm)
	}
}

// describeValueTakes sets what the flag of the value called name takes on c,
// with the keys an argument's own flag has; nothing where it has no flag, or
// fills no argument.
func (inv *invocation) describeValueTakes(d *output.Object, c *commandspec.CommandFacts, name string) {
	t := commandspec.ValueTakes(c, name)
	if t == nil || commandspec.OrDefault(inv.list.Values[name].Flag, "") == "" {
		return
	}
	if t.Type != "" {
		d.Set("type", strings.TrimSuffix(t.Type, "!"))
	}
	d.Set("kind", t.Kind)
	if c.ValueRepeats(name) {
		d.Set("list", true)
	}
	inv.describeNeeds(d, c, c.FilledBy(name)...)
	if commandspec.NothingFits(c, name) {
		d.Set("choices", []string{}) // no text fits all it fills
	}
	inv.describeTakes(d, t, commandspec.ValueListForm(inv.list, c.Command, name), commandspec.ValueJSONForm(inv.list, t))
}

// describeNeeds sets the required fields only this flag's JSON gives:
// needs, those of every call, and needsWhen, those of an optional object
// with the object they go with.
func (inv *invocation) describeNeeds(f *output.Object, c *commandspec.CommandFacts, args ...*commandspec.Arg) {
	var always []string
	var when []commandspec.Need
	for _, a := range args { // several where a value fills them
		for _, n := range commandspec.NeedsOf(c, a) {
			switch {
			case n.When != "":
				when = append(when, n)
			case !slices.Contains(always, n.Field):
				always = append(always, n.Field)
			}
		}
	}
	if always != nil {
		f.Set("needs", always)
	}
	if when != nil {
		f.Set("needsWhen", when)
	}
}

// describeSends sets what a switch sends when that is not its own value
// (sends), and how it is given as false where that is a choice
// (falseForm).
func (inv *invocation) describeSends(f *output.Object, c *commandspec.CommandFacts, a *commandspec.Arg) {
	if yes, no, ok := a.Sends(); ok {
		o := newObject()
		o.Set("true", yes)
		o.Set("false", no)
		f.Set("sends", o)
	}
	if form := commandspec.FalseForm(c, a); form != "" {
		f.Set("falseForm", form)
	}
}

// describeKind sets a flag's kind and whether it is required. A secret's
// --<flag>-stdin is a switch: the value (valueKind) comes on stdin, and a
// terminal asks for it when the switch is left out.
func (inv *invocation) describeKind(f *output.Object, c *commandspec.CommandFacts, a *commandspec.Arg) {
	when, needed, _ := commandspec.FlagNeeded(c, a)
	needed = needed && when == ""
	if a.Secret {
		f.Set("kind", commandspec.ArgBool)
		f.Set("valueKind", a.Kind)
		switch {
		case needed && a.Source != nil:
			f.Set("required", true) // a run asks the app for it, never the terminal
		case needed:
			f.Set("requiredWithoutTerminal", true)
		}
		return
	}
	f.Set("kind", a.FlagKind())
	if a.List && !a.Switch() {
		f.Set("list", true)
	}
	if needed {
		f.Set("required", true)
	}
}
