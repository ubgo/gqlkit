package commands

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// limitHelp is the help of the runner's --limit; where it fills a paged
// command's page-size argument, commandspec.PageSizeHelp says more.
const limitHelp = "give the first N items, following the pages"

// pflagString is pflag's type name of a string flag.
const pflagString = "string"

// Flags reads a command's flags by name; an unknown name, or no command
// (Ctx.Call), gives the zero value.
type Flags struct {
	cc *cobra.Command
	// custom is the custom command's declared flags, whose lists are split
	// at commas as List.Flags.Lists.Comma says (comma is that setting).
	custom map[string]*commandspec.CustomFlag
	comma  string
	// command is the list's entry the flags are of, nil for none.
	command *commandspec.Command
}

func (f Flags) lookup(name string) *pflag.Flag {
	if f.cc == nil {
		return nil
	}
	return f.cc.Flags().Lookup(name)
}

// String is the text of a string flag, or of a number argument's flag (its
// text is parsed with the other values).
func (f Flags) String(name string) string {
	fl := f.lookup(name)
	if fl == nil {
		return ""
	}
	if _, ok := flagValueOf(fl).(*typedText); ok || fl.Value.Type() == pflagString {
		return fl.Value.String()
	}
	return ""
}

// Changed reports whether a flag was given.
func (f Flags) Changed(name string) bool {
	fl := f.lookup(name)
	return fl != nil && fl.Changed
}

// translationFlags mounts the translation flags of a list command (or the
// bare group that runs it, or api graphql) exactly as
// commandspec.MountFlags gives them: which flags, their names (a clash
// name next to an API argument of the plain name) and short forms. That
// one function decides; describe and llms.txt read the same result, so
// what is mounted and what is described cannot disagree. Here the runner
// adds only what the list cannot know: a flag that clashes with one of
// the app's persistent flags fails, as does a flag MountFlags refuses
// (its name and clash name both taken). A flag MountFlags gives that
// cobra already has would mean the list's flags and the command's
// differ; Mount fails then too, rather than describe something else.
func (inv *invocation) translationFlags(root, cc *cobra.Command, c *commandspec.Command) error {
	g := &inv.g
	fs := cc.Flags()
	m := commandspec.MountFlags(commandspec.MountInput{List: inv.list, Command: c, Flags: inv.app.opts.Flags, ClashPrefix: inv.app.clashPrefix})
	errs := ownFlagClashes(root, fs, c.Name)
	defines := map[string]func(name, short string){
		commandspec.FlagOutput: func(n, s string) {
			formats := commandspec.FormatNames(inv.list, c)
			fs.StringVarP(&g.output, n, s, "", "output format: "+strings.Join(formats, ", "))
			inv.completeValues(cc, n, formats)
		},
		commandspec.FlagJSON: func(n, s string) {
			o, on := m.Get(commandspec.FlagOutput)
			fs.BoolVarP(&g.json, n, s, false, commandspec.JSONFlagHelp(o.Name, o.Short, on))
		},
		commandspec.FlagJQ: func(n, s string) { fs.StringVarP(&g.jq, n, s, "", "jq expression over the answer") },
		commandspec.FlagSelect: func(n, s string) {
			fs.StringVarP(&g.selectSet, n, s, "", "GraphQL selection that replaces the default")
		},
		commandspec.FlagAll: func(n, s string) { fs.BoolVarP(&g.all, n, s, false, "follow every page") },
		commandspec.FlagLimit: func(n, s string) {
			help := limitHelp
			if a := c.PageSizeArg(); a != nil {
				help = commandspec.PageSizeHelp(inv.list, c, a)
			}
			fs.VarP((*itemCount)(&g.limit), n, s, help)
		},
		commandspec.FlagYes: func(n, s string) { fs.BoolVarP(&g.yes, n, s, false, yesHelp) },
		commandspec.FlagConfirm: func(n, s string) {
			fs.StringVarP(&g.confirm, n, s, "", confirmHelp(c, m))
		},
		commandspec.FlagDryRun:      func(n, s string) { fs.BoolVarP(&g.dryRun, n, s, false, "print the request and send nothing") },
		commandspec.FlagShowSecrets: func(n, s string) { fs.BoolVarP(&g.showSecrets, n, s, false, "print secret fields unmasked") },
		commandspec.FlagNoHeaders:   func(n, s string) { fs.BoolVarP(&g.noHeaders, n, s, false, "tables without a header row") },
	}
	for _, f := range m.Flags {
		if !f.Mounted && !f.Refused {
			continue
		}
		if t := appFlag(root, f.AppName, f.AppShort); t != "" {
			errs = append(errs, fmt.Sprintf("%s: translation flag %s clashes with a flag of the app; rename or turn it off with Options.Flags[%q]", c.Name, t, f.Key))
			continue
		}
		if f.Refused || f.OwnName && appFlag(root, f.Name, "") != "" {
			errs = append(errs, fmt.Sprintf("%s: translation flag --%s and its clash name --%s are both taken; rename it with Options.Flags[%q]", c.Name, f.AppName, f.Name, f.Key))
			continue
		}
		if fs.Lookup(f.Name) != nil || f.Short != "" && fs.ShorthandLookup(f.Short) != nil {
			errs = append(errs, fmt.Sprintf("%s: translation flag %s is taken by a flag the list does not give the command; the runner and the list disagree", c.Name, commandspec.ShowFlag(f.Name, f.Short)))
			continue
		}
		defines[f.Key](f.Name, f.Short)
	}
	inv.recordFlags(cc, m)
	plainUsage(cc)
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

// confirmHelp is the help text of --confirm on a command that asks for a
// value typed back.
func confirmHelp(c *commandspec.Command, m commandspec.FlagMount) string {
	help := "the value of " + commandspec.MatchLabel(c.MatchArg()) + ", typed back to confirm"
	if yes, ok := m.Get(commandspec.FlagYes); ok {
		help += " (--" + yes.Name + " does not skip it)"
	}
	return help
}

// recordFlags keeps the translation flags MountFlags gave cc, as they
// were mounted: messages name a flag as the person types it, and describe
// and its flag gaps read them.
func (inv *invocation) recordFlags(cc *cobra.Command, m commandspec.FlagMount) {
	inv.flagMounts[cc] = m
	names := map[string]string{}
	for _, f := range m.Mounted() {
		names[f.Key] = f.Name
	}
	inv.mounted[cc] = names
}

// appFlag is how one of the app's persistent flags is spelled when name or
// short is one of them ("--host", "-o"); "" when neither is.
func appFlag(root *cobra.Command, name, short string) string {
	if root.PersistentFlags().Lookup(name) != nil {
		return "--" + name
	}
	if short != "" && root.PersistentFlags().ShorthandLookup(short) != nil {
		return "-" + short
	}
	return ""
}

// ownFlagClashes are the command's own flags that take a name or short
// form of the app's persistent flags. Such a flag would hide the app's on
// that command: Send would read the command's --host as the app's.
func ownFlagClashes(root *cobra.Command, fs *pflag.FlagSet, command string) []string {
	var errs []string
	fs.VisitAll(func(f *pflag.Flag) {
		if t := appFlag(root, f.Name, f.Shorthand); t != "" {
			errs = append(errs, fmt.Sprintf("%s: %s clashes with a flag of the app; rename one, the command's in a generator hook (Arg.Flag, Value.Flag or Custom.Flags)", command, t))
		}
	})
	return errs
}

// valueFlags mounts the flags of the values a command uses.
func (inv *invocation) valueFlags(fs *pflag.FlagSet, c *commandspec.Command) {
	for _, name := range c.Values {
		v := inv.list.Values[name]
		if v == nil || commandspec.OrDefault(v.Flag, "") == "" || fs.Lookup(*v.Flag) != nil {
			continue
		}
		doc := v.Doc
		if doc == "" {
			doc = name
		}
		doc = withNotes(doc, commandspec.ValueNotes(inv.list, c, name))
		if c.ValueRepeats(name) {
			fs.StringArrayP(*v.Flag, v.Short, nil, doc)
			continue
		}
		if t := commandspec.ValueTakes(inv.list, c, name); t != nil && isNumber(t) {
			fs.VarP(&typedText{kind: t.Kind}, *v.Flag, v.Short, doc)
			continue
		}
		fs.StringP(*v.Flag, v.Short, "", doc)
	}
}

// customFlags mounts the flags a custom command declares, their notes
// (required, choices, forms) after the doc as an argument's are.
func (inv *invocation) customFlags(fs *pflag.FlagSet, c *commandspec.Command) {
	for _, name := range sortedKeys(c.Custom.Flags) {
		if fs.Lookup(name) != nil {
			continue
		}
		d := c.Custom.Flags[name]
		doc := withNotes(d.Doc, commandspec.CustomFlagNotes(inv.list, c, name))
		switch d.Type {
		case commandspec.CustomFlagBool:
			// A switch whose text the input stage reads (admitCustom).
			fs.VarP(&typedText{kind: commandspec.ArgBool}, name, d.Short, doc)
			fs.Lookup(name).NoOptDefVal = "true"
		case commandspec.CustomFlagInt:
			// The text is read by the input stage (admitCustom); the type
			// names the flag's kind in help.
			fs.VarP(&typedText{kind: commandspec.ArgInt}, name, d.Short, doc)
		case commandspec.CustomFlagList:
			fs.StringArrayP(name, d.Short, nil, doc)
		default:
			fs.StringP(name, d.Short, "", doc)
		}
	}
}

// argFlags mounts the flags of a generated command's arguments. Under a
// bare group (group), which takes no words, a positional argument's help
// names only its flag.
func (inv *invocation) argFlags(fs *pflag.FlagSet, c *commandspec.Command, group bool) {
	for _, a := range c.Args {
		if a.Flag == "" || fs.Lookup(a.Flag) != nil {
			continue
		}
		h := a
		if group && a.Positional > 0 {
			flagOnly := *a
			flagOnly.Positional, flagOnly.Variadic = 0, false
			h = &flagOnly
		}
		doc := inv.argHelp(c, h)
		switch {
		case a.Secret:
			fs.BoolP(a.Flag+"-stdin", a.Short, false, inv.secretHelp(c, h))
			fs.String(a.Flag, "", "")
			_ = fs.MarkHidden(a.Flag)
		case a.Switch():
			// A switch (--archived alone is true) whose text the input
			// stage reads, as every other kind's.
			fs.VarP(&typedText{kind: commandspec.ArgBool}, a.Flag, a.Short, doc)
			fs.Lookup(a.Flag).NoOptDefVal = "true"
		case a.List:
			fs.StringArrayP(a.Flag, a.Short, nil, doc)
		case isNumber(a):
			// The text is parsed later with the other values; the type
			// only names the flag's kind in help ("--limit int").
			fs.VarP(&typedText{kind: a.Kind}, a.Flag, a.Short, doc)
		default:
			fs.StringP(a.Flag, a.Short, "", doc)
		}
		if a.HiddenFlag {
			_ = fs.MarkHidden(a.Flag)
			if a.Secret {
				_ = fs.MarkHidden(a.Flag + "-stdin")
			}
		}
	}
}

// isNumber reports whether an argument's flag takes a number, which its type
// in help says.
func isNumber(a *commandspec.Arg) bool {
	return a.Kind == commandspec.ArgInt || a.Kind == commandspec.ArgFloat
}

// argHelp is an argument's description with its notes after it.
func (inv *invocation) argHelp(c *commandspec.Command, a *commandspec.Arg) string {
	return withNotes(a.Doc, commandspec.CommandArgNotes(inv.list, c, a))
}

// withNotes is a flag's description with its notes after it, in brackets.
func withNotes(doc string, notes []string) string {
	if len(notes) == 0 {
		return doc
	}
	return strings.TrimSpace(doc + " (" + strings.Join(notes, "; ") + ")")
}

// plainUsage keeps pflag from reading a word in backquotes as the name of
// a flag's value: a schema's description quotes a term with them, so help
// said "--old archived" of a switch. Help shows such a word in plain
// quotes. Only the runner's flags are cc's here; the app's keep pflag's rule.
func plainUsage(cc *cobra.Command) {
	cc.Flags().VisitAll(func(f *pflag.Flag) { f.Usage = strings.ReplaceAll(f.Usage, "`", "'") })
}

// secretHelp is the help of a secret's --<flag>-stdin switch: its
// description, then that it takes no value, when it is required and that
// it is secret.
func (inv *invocation) secretHelp(c *commandspec.Command, a *commandspec.Arg) string {
	notes := strings.Join(append(commandspec.CommandArgNotes(inv.list, c, a), "secret"), "; ")
	if a.Doc == "" {
		return "read " + a.Name + " from stdin (" + notes + ")"
	}
	return a.Doc + " (" + notes + ")"
}

// typedText is a string flag whose help names another kind (int, float,
// bool): the input stage parses the text with the rest of the values, so a
// wrong value is a usage error that names the flag, but help still says
// "int", and a bool one is still a switch.
type typedText struct {
	text string
	kind string
}

func (t *typedText) String() string { return t.text }

func (t *typedText) Set(v string) error { t.text = v; return nil }

func (t *typedText) Type() string { return t.kind }

// guardSwitchWords makes a command of the runner's refuse a word that is
// a value of the switch before it (admitSwitchWords), before cobra counts
// its words.
func (inv *invocation) guardSwitchWords(cc *cobra.Command) {
	next := cc.Args
	cc.Args = func(cc *cobra.Command, args []string) error {
		if err := inv.admitSwitchWords(cc); err != nil {
			return err
		}
		if next == nil {
			return nil
		}
		return next(cc, args)
	}
}

// takeOnce makes every flag of the runner's own commands that takes one
// value (not a list) refuse a second one: pflag keeps the last silently,
// so `--status DRAFT --status DELIVERED` or a typed-back `--confirm w2
// --confirm w1` would run on whichever came last. A switch refuses a
// second value that differs (`--b --b=false`); the same one again says
// nothing new. The
// app's own flags are left alone. Run starts each run with none given.
func (inv *invocation) takeOnce(root *cobra.Command) {
	walkCommands(root, func(cc *cobra.Command) {
		if inv.specOf[cc] == nil && inv.groupList[cc] == nil && !inv.builtinCmds[cc] && !inv.builtinCmds[cc.Parent()] {
			return
		}
		inv.guardSwitchWords(cc)
		cc.LocalFlags().VisitAll(func(f *pflag.Flag) {
			if _, done := f.Value.(*onceValue); done {
				return
			}
			if _, list := f.Value.(pflag.SliceValue); list {
				return
			}
			o := &onceValue{Value: f.Value}
			f.Value = o
			inv.onces = append(inv.onces, o)
		})
	})
}

// onceValue is a flag's value that takes one value per run (takeOnce).
type onceValue struct {
	pflag.Value
	given bool
	text  string // the value given
	// parsedAgain marks a completion request: cobra reads the words more
	// than once then, so a second value says nothing.
	parsedAgain bool
}

func (o *onceValue) Set(s string) error {
	switch {
	case !o.given || o.parsedAgain:
	case o.Type() == boolType && sameSwitch(o.text, s):
		return nil
	default:
		return givenTwice{}
	}
	o.given, o.text = true, s
	return o.Value.Set(s)
}

// givenTwice is a single-value flag's refusal of a second value.
type givenTwice struct{}

func (givenTwice) Error() string { return "it is given twice" }

// flagValueOf is a flag's own value, under the once check (takeOnce).
func flagValueOf(f *pflag.Flag) pflag.Value {
	if o, ok := f.Value.(*onceValue); ok {
		return o.Value
	}
	return f.Value
}
