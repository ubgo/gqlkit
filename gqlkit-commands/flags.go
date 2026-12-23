package commands

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// limitHelp is the help of the runner's --limit; where it fills a paged
// command's page-size argument, commandspec.PageSizeHelp says more.
const limitHelp = "stop after N items"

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
	if _, ok := fl.Value.(*typedText); ok || fl.Value.Type() == pflagString {
		return fl.Value.String()
	}
	return ""
}

// Bool is a bool flag's value.
func (f Flags) Bool(name string) bool {
	if f.lookup(name) == nil {
		return false
	}
	v, _ := f.cc.Flags().GetBool(name)
	return v
}

// Int is an int flag's value.
func (f Flags) Int(name string) int {
	if f.lookup(name) == nil {
		return 0
	}
	v, _ := f.cc.Flags().GetInt(name)
	return v
}

// Strings is a list flag's values. They are read from the flag itself:
// GetStringArray goes through one line of CSV, where a single "" is lost
// and a line end inside a value changes. A custom command's list flag is
// split at commas as List.Flags.Lists.Comma says.
func (f Flags) Strings(name string) []string {
	fl := f.lookup(name)
	if fl == nil {
		return nil
	}
	v, ok := fl.Value.(pflag.SliceValue)
	if !ok {
		return nil
	}
	items := v.GetSlice()
	d := f.custom[name]
	if d == nil || f.comma != commandspec.CommaAll && (f.comma != commandspec.CommaEnums || len(d.Choices) == 0) {
		return items
	}
	var out []string
	for _, it := range items {
		for _, p := range strings.Split(it, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

// Duration is a duration flag's value (CustomFlagDuration): a Go duration
// or days and weeks ("7d", "2w"); 0 when not given.
func (f Flags) Duration(name string) time.Duration {
	d, _ := parseAge(f.String(name))
	return d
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
		commandspec.FlagJSON: func(n, s string) { fs.BoolVarP(&g.json, n, s, false, "compact JSON (same as -o json)") },
		commandspec.FlagJQ:   func(n, s string) { fs.StringVarP(&g.jq, n, s, "", "jq expression over the answer") },
		commandspec.FlagSelect: func(n, s string) {
			fs.StringVarP(&g.selectSet, n, s, "", "GraphQL selection that replaces the default")
		},
		commandspec.FlagAll: func(n, s string) { fs.BoolVarP(&g.all, n, s, false, "follow every page") },
		commandspec.FlagLimit: func(n, s string) {
			help := limitHelp
			if a := c.PageSizeArg(); a != nil {
				help = commandspec.PageSizeHelp(a)
			}
			fs.VarP((*itemCount)(&g.limit), n, s, help)
		},
		commandspec.FlagYes: func(n, s string) { fs.BoolVarP(&g.yes, n, s, false, yesHelp) },
		commandspec.FlagConfirm: func(n, s string) {
			help := "the value of " + commandspec.MatchLabel(c.MatchArg()) + ", typed back to confirm"
			if yes, ok := m.Get(commandspec.FlagYes); ok {
				help += " (--" + yes.Name + " does not skip it)"
			}
			fs.StringVarP(&g.confirm, n, s, "", help)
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
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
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
func (inv *invocation) valueFlags(fs *pflag.FlagSet, values []string) {
	for _, name := range values {
		v := inv.list.Values[name]
		if v == nil || commandspec.OrDefault(v.Flag, "") == "" || fs.Lookup(*v.Flag) != nil {
			continue
		}
		doc := v.Doc
		if doc == "" {
			doc = name
		}
		fs.StringP(*v.Flag, v.Short, "", doc)
	}
}

// customFlags mounts the flags a custom command declares, their notes
// (required, choices, forms) after the doc as an argument's are.
func (inv *invocation) customFlags(fs *pflag.FlagSet, c *commandspec.CustomSpec) {
	for _, name := range sortedKeys(c.Flags) {
		if fs.Lookup(name) != nil {
			continue
		}
		d := c.Flags[name]
		doc := d.Doc
		if notes := commandspec.CustomFlagNotes(d); len(notes) > 0 {
			doc = strings.TrimSpace(doc + " (" + strings.Join(notes, "; ") + ")")
		}
		switch d.Type {
		case commandspec.CustomFlagBool:
			fs.BoolP(name, d.Short, false, doc)
		case commandspec.CustomFlagInt:
			fs.IntP(name, d.Short, 0, doc)
		case commandspec.CustomFlagList:
			fs.StringArrayP(name, d.Short, nil, doc)
		default:
			fs.StringP(name, d.Short, "", doc)
		}
	}
}

// checkCustom refuses a run of a custom command the handler should never
// see: words beyond a new command's Positional (unless MoreArgs or
// Passthrough), a Required flag not given, a value outside a flag's
// Choices, a duration that does not parse.
func (inv *invocation) checkCustom(cc *cobra.Command, c *commandspec.Command, ctx *Ctx) error {
	cu := c.Custom
	if cu.Mode == commandspec.ModeAdd && !cu.MoreArgs && !cu.Passthrough && len(ctx.Args) > len(cu.Positional) {
		want := "no arguments"
		if len(cu.Positional) > 0 {
			names := make([]string, len(cu.Positional))
			for i, p := range cu.Positional {
				names[i] = commandspec.EnvName(p)
			}
			want = fmt.Sprintf("%d argument(s): %s", len(cu.Positional), strings.Join(names, " "))
		}
		return usage("%s takes %s; got %d", c.Name, want, len(ctx.Args))
	}
	for _, name := range sortedKeys(cu.Flags) {
		d := cu.Flags[name]
		fl := cc.Flags().Lookup(name)
		if fl == nil {
			continue
		}
		if !fl.Changed {
			if d.Required {
				return usage("%s: --%s is required", c.Name, name)
			}
			continue
		}
		switch {
		case d.Type == commandspec.CustomFlagDuration:
			if _, ok := parseAge(fl.Value.String()); !ok {
				return usage("--%s takes a length of time (90m, 1h30m, 7d, 2w)", name)
			}
		case len(d.Choices) > 0:
			vals := []string{ctx.Flags.String(name)}
			if d.Type == commandspec.CustomFlagList {
				vals = ctx.Flags.Strings(name)
			}
			for _, v := range vals {
				if !slices.Contains(d.Choices, v) {
					return usage("--%s must be one of %s", name, strings.Join(d.Choices, ", "))
				}
			}
		}
	}
	return nil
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
		doc := inv.argHelp(h)
		switch {
		case a.Secret:
			fs.BoolP(a.Flag+"-stdin", a.Short, false, inv.secretHelp(h))
			fs.String(a.Flag, "", "")
			_ = fs.MarkHidden(a.Flag)
		case a.Bool != nil || a.Invert != nil || (a.Kind == commandspec.ArgBool && !a.List):
			fs.BoolP(a.Flag, a.Short, false, doc)
		case a.List:
			fs.StringArrayP(a.Flag, a.Short, nil, doc)
		case a.Kind == commandspec.ArgInt || a.Kind == commandspec.ArgFloat:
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

// argHelp is an argument's description with its notes after it.
func (inv *invocation) argHelp(a *commandspec.Arg) string {
	notes := commandspec.ArgNotes(inv.list, a)
	if len(notes) == 0 {
		return a.Doc
	}
	return strings.TrimSpace(a.Doc + " (" + strings.Join(notes, "; ") + ")")
}

// secretHelp is the help of a secret's --<flag>-stdin switch: its
// description, then that it takes no value, when it is required and that
// it is secret.
func (inv *invocation) secretHelp(a *commandspec.Arg) string {
	notes := strings.Join(append(commandspec.ArgNotes(inv.list, a), "secret"), "; ")
	if a.Doc == "" {
		return "read " + a.Name + " from stdin (" + notes + ")"
	}
	return a.Doc + " (" + notes + ")"
}

// flagValueInError matches pflag's `invalid argument "VALUE" for` so a flag
// error never echoes a value.
var flagValueInError = regexp.MustCompile(`invalid argument ".*" for`)

// flagNameShape is a word that may be named back as a flag: lowercase
// letters, digits and hyphens, starting with a letter. Anything else (a
// pasted token, a value glued on) is never repeated.
var flagNameShape = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

// shortNameShape is a short flag's letter that may be named back.
var shortNameShape = regexp.MustCompile(`^[a-zA-Z0-9]$`)

// safeFlagError is a flag error without any value given on the command
// line. pflag quotes the value, and so does the reason a value gives
// (strconv's `parsing "VALUE"`): a reason that holds the value is replaced
// by the kind the flag takes. An unknown flag is cut at its first space,
// tab or `=` (a flag and its value passed as one word, `"--password X"`),
// and named only when it has a flag name's shape; an unknown short flag is
// named only when it stands alone (in `-xVALUE` the rest may be a value);
// bad syntax and a missing value never quote the word.
func safeFlagError(c *cobra.Command, err error) string {
	var missing *pflag.NotExistError
	if errors.As(err, &missing) {
		return unknownFlagError(c, missing)
	}
	var needs *pflag.ValueRequiredError
	if errors.As(err, &needs) {
		if f := needs.GetFlag(); f != nil {
			return fmt.Sprintf("flag --%s needs a value", f.Name)
		}
		return "a flag needs a value"
	}
	var syntax *pflag.InvalidSyntaxError
	if errors.As(err, &syntax) {
		return "bad flag syntax: a flag is --name or -x"
	}
	var bad *pflag.InvalidValueError
	if !errors.As(err, &bad) {
		return flagValueInError.ReplaceAllString(err.Error(), "invalid value for")
	}
	f := bad.GetFlag()
	name := "--" + f.Name
	if f.Shorthand != "" && f.ShorthandDeprecated == "" {
		name = "-" + f.Shorthand + ", " + name
	}
	reason := "it takes " + flagKindNoun(f.Value.Type())
	if cause := bad.Unwrap(); cause != nil && (bad.GetValue() == "" || !strings.Contains(cause.Error(), bad.GetValue())) {
		reason = cause.Error()
	}
	return fmt.Sprintf("invalid value for %q flag: %s", name, reason)
}

// unknownFlagError names an unknown flag without what came after it.
func unknownFlagError(c *cobra.Command, e *pflag.NotExistError) string {
	if shorts := e.GetSpecifiedShortnames(); shorts != "" {
		name := e.GetSpecifiedName()
		if len(shorts) == 1 && shortNameShape.MatchString(name) {
			return "unknown shorthand flag: -" + name
		}
		return "unknown shorthand flag in a group of short flags (-xyz); pass a flag's value as -x VALUE"
	}
	name := e.GetSpecifiedName()
	cut := strings.IndexAny(name, " \t\n\r=")
	if cut >= 0 {
		name = name[:cut]
	}
	if !flagNameShape.MatchString(name) {
		return "unknown flag; run --help to list the flags"
	}
	if cut >= 0 && c != nil && c.Flags().Lookup(name) != nil {
		return fmt.Sprintf("--%s and its value came as one word; pass them as two words or as --%s=VALUE", name, name)
	}
	return "unknown flag: --" + name
}

// flagKindNoun is what a flag of pflag's type takes, in words.
func flagKindNoun(typ string) string {
	switch {
	case typ == "bool":
		return "true or false"
	case typ == "duration":
		return "a length of time"
	case strings.HasPrefix(typ, "int"), strings.HasPrefix(typ, "uint"):
		return "a whole number"
	case strings.HasPrefix(typ, "float"):
		return "a number"
	}
	return "a " + typ
}

// itemCount is the --limit flag: 1 or more, so "--limit 0" is an error and
// not silently every item.
type itemCount int

func (n *itemCount) String() string { return strconv.Itoa(int(*n)) }

func (n *itemCount) Set(s string) error {
	v, err := strconv.Atoi(s)
	if err != nil || v < 1 {
		return errors.New("it takes a whole number, 1 or more")
	}
	*n = itemCount(v)
	return nil
}

func (n *itemCount) Type() string { return commandspec.ArgInt }

// typedText is a string flag whose help names another kind (int, float):
// the runner parses the text with the rest of the values, so a wrong value
// is a usage error that names the flag, but help still says "int".
type typedText struct {
	text string
	kind string
}

func (t *typedText) String() string { return t.text }

func (t *typedText) Set(v string) error { t.text = v; return nil }

func (t *typedText) Type() string { return t.kind }
