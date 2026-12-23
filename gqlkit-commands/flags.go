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

// translationFlags adds the translation flags a command needs, under the
// names the app chose. Each is added only where it fits: --all and --limit
// on paged commands, --yes on commands that confirm (on every command with
// Options.Flags[FlagYes].Everywhere), --show-secrets where
// the answer has secret fields, --no-headers where a table is possible
// (custom commands get --yes, --show-secrets and --no-headers, as their
// code decides; --all and --limit only when paged; never --select). The API's own
// arguments always keep their flag names: a translation flag whose name a
// command's argument already takes is added as --cli-<name> on that
// command, keeping its short form unless the command uses it. --select is added only where the answer has a
// selection. A flag in the command's NoFlags is never added. A clash with
// the app's persistent flags fails.
func (inv *invocation) translationFlags(root, cc *cobra.Command, c *commandspec.Command) error {
	g := &inv.g
	fs := cc.Flags()
	inApp := func(name, short string) string { return appFlag(root, name, short) }
	errs := ownFlagClashes(root, fs, c.Name)
	add := func(flag string, define func(name, short string)) {
		name, short, on := inv.flag(flag)
		if !on || slices.Contains(c.NoFlags, flag) {
			return
		}
		if t := inApp(name, short); t != "" {
			errs = append(errs, fmt.Sprintf("%s: translation flag %s clashes with a flag of the app; rename or turn it off with Options.Flags[%q]", c.Name, t, flag))
			return
		}
		if fs.Lookup(name) != nil {
			// The command's own (API) argument keeps the name; the short
			// form stays unless the command uses it (below).
			name = inv.app.clashPrefix + name
			if fs.Lookup(name) != nil || inApp(name, "") != "" {
				errs = append(errs, fmt.Sprintf("%s: translation flag --%s and its clash name --%s are both taken; rename it with Options.Flags[%q]", c.Name, strings.TrimPrefix(name, inv.app.clashPrefix), name, flag))
				return
			}
		}
		if short != "" && fs.ShorthandLookup(short) != nil {
			short = ""
		}
		define(name, short)
		if inv.mounted[cc] == nil {
			inv.mounted[cc] = map[string]string{}
		}
		inv.mounted[cc][flag] = name
	}
	add(commandspec.FlagOutput, func(n, s string) {
		formats := commandspec.FormatNames(inv.list, c)
		fs.StringVarP(&g.output, n, s, "", "output format: "+strings.Join(formats, ", "))
		inv.completeValues(cc, n, formats)
	})
	add(commandspec.FlagJSON, func(n, s string) { fs.BoolVarP(&g.json, n, s, false, "compact JSON (same as -o json)") })
	add(commandspec.FlagJQ, func(n, s string) { fs.StringVarP(&g.jq, n, s, "", "jq expression over the answer") })
	inv.fittingFlags(cc, c, add)
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

// fittingFlags adds the translation flags that go only where they fit.
// Where each goes is commandspec.RunnerAddsWith, which llms.txt and
// describe read too (a flag the app set Everywhere goes on every command).
func (inv *invocation) fittingFlags(cc *cobra.Command, c *commandspec.Command, add func(flag string, define func(name, short string))) {
	g := &inv.g
	fs := cc.Flags()
	fits := func(flag string) bool { return commandspec.RunnerAddsWith(inv.list, c, flag, inv.app.opts.Flags) }
	if fits(commandspec.FlagSelect) {
		add(commandspec.FlagSelect, func(n, s string) {
			fs.StringVarP(&g.selectSet, n, s, "", "GraphQL selection that replaces the default")
		})
	}
	if fits(commandspec.FlagAll) {
		add(commandspec.FlagAll, func(n, s string) { fs.BoolVarP(&g.all, n, s, false, "follow every page") })
	}
	if fits(commandspec.FlagLimit) {
		help := limitHelp
		if a := c.PageSizeArg(); a != nil {
			help = commandspec.PageSizeHelp(a)
		}
		add(commandspec.FlagLimit, func(n, s string) { fs.VarP((*itemCount)(&g.limit), n, s, help) })
	}
	if fits(commandspec.FlagYes) {
		add(commandspec.FlagYes, func(n, s string) { fs.BoolVarP(&g.yes, n, s, false, "answer yes to confirmations") })
	}
	if a := c.MatchArg(); a != nil && fits(commandspec.FlagConfirm) {
		help := "the value of " + commandspec.MatchLabel(a) + ", typed back to confirm"
		if yes, ok := inv.mounted[cc][commandspec.FlagYes]; ok {
			help += " (--" + yes + " does not skip it)"
		}
		add(commandspec.FlagConfirm, func(n, s string) { fs.StringVarP(&g.confirm, n, s, "", help) })
	}
	add(commandspec.FlagDryRun, func(n, s string) { fs.BoolVarP(&g.dryRun, n, s, false, "print the request and send nothing") })
	if fits(commandspec.FlagShowSecrets) {
		add(commandspec.FlagShowSecrets, func(n, s string) { fs.BoolVarP(&g.showSecrets, n, s, false, "print secret fields unmasked") })
	}
	if fits(commandspec.FlagNoHeaders) {
		add(commandspec.FlagNoHeaders, func(n, s string) { fs.BoolVarP(&g.noHeaders, n, s, false, "tables without a header row") })
	}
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
