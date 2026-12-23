package commandspec

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// appNamePattern is the allowed shape of List.App.Name.
var appNamePattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// flagPattern is a flag name a shell and pflag take: no blank, no "=".
var flagPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)

// helpShort is cobra's -h.
const helpShort = "h"

// ValidateList checks the list against the closed sets and rules (a
// one-letter short flag, a known format kind, an exit code in range). It
// expects FillList to have run; every problem is reported, by where it is.
func ValidateList(l *List) error {
	ck := &checker{list: l}
	ck.app()
	ck.values()
	ck.arguments()
	ck.flags()
	ck.output()
	ck.secrets()
	ck.positive("Paging.PageSize", ck.list.Paging.PageSize)
	ck.positive("Paging.MaxItems", ck.list.Paging.MaxItems)
	ck.errors()
	ck.hooks()
	ck.inputs()
	for _, c := range l.Commands {
		ck.command(c)
	}
	ck.secretLookups()
	ck.circles()
	slices.SortFunc(ck.errs, func(a, b error) int { return strings.Compare(a.Error(), b.Error()) })
	return errors.Join(ck.errs...)
}

// checker collects the problems of one list, a method per section.
type checker struct {
	list *List
	errs []error
}

// bad records a problem.
func (ck *checker) bad(format string, args ...any) {
	ck.errs = append(ck.errs, fmt.Errorf(format, args...))
}

// oneOf records a value outside its closed set.
func (ck *checker) oneOf(key, v string, set []string) {
	if !slices.Contains(set, v) {
		ck.bad("%s: %q is not one of %s", key, v, strings.Join(set, ", "))
	}
}

// valueName records a name that is not in List.Values.
func (ck *checker) valueName(key, name string) {
	if _, ok := ck.list.Values[name]; !ok {
		ck.bad("%s: no value named %q in Values", key, name)
	}
}

// short records a short flag of more than one byte (pflag panics on it),
// and a dash, a blank or a control character, which can never be typed.
func (ck *checker) short(key, s string) {
	if len(s) > 1 || s == "-" || s != "" && s <= " " || s == "\x7f" {
		ck.bad("%s %q must be one letter", key, s)
	}
}

// positive records a count below 1 (0 was replaced by the default).
func (ck *checker) positive(key string, n int) {
	if n < 1 {
		ck.bad("%s is %d; it must be 1 or more", key, n)
	}
}

func (ck *checker) app() {
	// An empty App.Name is the app's root command's name (commands.Mount).
	if name := ck.list.App.Name; name != "" && !appNamePattern.MatchString(name) {
		ck.bad("App.Name %q must be lower case, [a-z][a-z0-9-]*", name)
	}
}

func (ck *checker) values() {
	for name, v := range ck.list.Values {
		if v.Fallback != nil && (v.Fallback.Query == "" || v.Fallback.Pick == "") {
			ck.bad("Values[%q].Fallback needs Query and Pick", name)
		}
		ck.short(fmt.Sprintf("Values[%q].Short", name), v.Short)
	}
}

func (ck *checker) arguments() {
	for name, b := range ck.list.Arguments {
		key := fmt.Sprintf("Arguments[%q].Resolve", name)
		r := b.Resolve
		if r == nil || r.Query == "" || r.Pick == "" {
			ck.bad("%s needs Query and Pick", key)
			continue
		}
		for _, u := range r.Uses {
			ck.valueName(key+".Uses", u)
		}
		ck.oneOf(key+".Cache", r.Cache, CacheValues)
	}
}

func (ck *checker) flags() {
	ck.oneOf("Flags.Lists.Comma", ck.list.Flags.Lists.Comma, CommaValues)
}

func (ck *checker) output() {
	o := &ck.list.Output
	ck.oneOf("Output.Pretty", o.Pretty, PrettyValues)
	ck.oneOf("Output.Table.Time", o.Table.Time, TimeValues)
	ck.positive("Output.Table.MaxColumns", o.Table.MaxColumns)
	for key, name := range map[string]string{"TTY": o.Default.TTY, "Pipe": o.Default.Pipe} {
		if _, ok := FormatDef(ck.list, nil, name); name != "" && !ok {
			ck.oneOf("Output.Default."+key, name, FormatNames(ck.list, nil))
		}
	}
	for name, f := range o.Formats {
		key := "Output.Formats." + name
		if slices.Contains(BuiltinFormatNames, name) {
			ck.bad("%s would replace the built-in %s format for every command; define it for one command in its Output.Define", key, name)
		}
		ck.format(key, f)
	}
}

// commandFormats checks the format names of a command: each one exists, and
// the ones used when nobody names a format are among those it allows
// (otherwise the command fails on every plain run).
func (ck *checker) commandFormats(key string, c *Command) {
	o := c.Output
	for _, name := range o.Formats {
		if _, ok := FormatDef(ck.list, c, name); !ok {
			ck.bad("%s.Formats: no format named %q", key, name)
		}
	}
	allowed := FormatNames(ck.list, c)
	if o.Default != "" {
		ck.oneOf(key+".Default", o.Default, allowed)
		return
	}
	for _, tty := range []bool{true, false} {
		name := DefaultFormat(ck.list, c, c.List, tty)
		if !slices.Contains(allowed, name) {
			ck.bad("%s.Default is needed: %s, the format of a plain run, is not one of Formats (%s)", key, name, strings.Join(allowed, ", "))
			return
		}
	}
}

// formatReads are the settings each kind of format reads. Any other one
// set would be ignored without a word, so it is refused.
var formatReads = map[string][]string{
	FormatKeyValue: {"Key", "Value", "From", "Style"},
	FormatTable:    {"Columns", "From"},
	FormatLines:    {"Path"},
	FormatTemplate: {"Text"},
	FormatGo:       {"Name"},
}

// formatSettings are the names of the settings f has, but its Kind.
func formatSettings(f *Format) []string {
	var out []string
	for _, s := range []struct {
		name string
		set  bool
	}{
		{"Columns", len(f.Columns) > 0},
		{"From", f.From != ""},
		{"Key", f.Key != ""},
		{"Value", f.Value != ""},
		{"Style", f.Style != ""},
		{"Path", f.Path != ""},
		{"Text", f.Text != ""},
		{"Name", f.Name != ""},
	} {
		if s.set {
			out = append(out, s.name)
		}
	}
	return out
}

func (ck *checker) format(key string, f *Format) {
	ck.oneOf(key+".Kind", f.Kind, FormatKindValues)
	if slices.Contains(FormatKindValues, f.Kind) {
		for _, name := range formatSettings(f) {
			if !slices.Contains(formatReads[f.Kind], name) {
				ck.bad("%s: %s reads no %s; remove it", key, f.Kind, name)
			}
		}
	}
	switch f.Kind {
	case FormatKeyValue:
		if f.Key == "" || f.Value == "" {
			ck.bad("%s: keyvalue needs Key and Value", key)
		}
		ck.oneOf(key+".Style", f.Style, KVStyleValues)
	case FormatLines:
		if f.Path == "" {
			ck.bad("%s: lines needs Path", key)
		}
	case FormatTemplate:
		if f.Text == "" {
			ck.bad("%s: template needs Text", key)
		}
	}
}

func (ck *checker) secrets() {
	s := &ck.list.Secrets
	for k, flag := range s.When {
		if !slices.Contains(s.Fields, k) {
			ck.bad("Secrets.When[%q]: not in Secrets.Fields", k)
		} else if flag == "" {
			ck.bad("Secrets.When[%q]: names no field", k)
		}
	}
}

func (ck *checker) errors() {
	e := &ck.list.Errors
	ck.exits("Errors.Exact", e.Exact)
	ck.exits("Errors.Prefix", e.Prefix)
	ck.exits("Errors.Segment", e.Segment)
	ck.exits("Errors.HTTP", e.HTTP)
	for status := range e.HTTP {
		if status == HTTP5xx {
			continue
		}
		if n, err := strconv.Atoi(status); err != nil || n < 100 || n > 599 {
			ck.bad("Errors.HTTP.%s: not an HTTP status or \"5xx\"", status)
		}
	}
	for code := range e.Exits {
		n, err := strconv.Atoi(code)
		if err != nil || n < ExitAppMin || n > ExitAppMax {
			ck.bad("Errors.Exits.%s: app exit codes are %d to %d", code, ExitAppMin, ExitAppMax)
		}
	}
}

// exits checks that a map gives only base exit codes and the app's own
// named ones.
func (ck *checker) exits(key string, exits map[string]int) {
	for code, exit := range exits {
		if _, base := ExitNames[exit]; base {
			continue
		}
		if _, ok := ck.list.Errors.Exits[strconv.Itoa(exit)]; !ok {
			ck.bad("%s.%s: exit %d is neither a base exit code nor named in Errors.Exits", key, code, exit)
		}
	}
}

func (ck *checker) hooks() {
	for i, h := range slices.Concat(ck.list.Hooks.Before, ck.list.Hooks.After) {
		if h.Hook == "" {
			ck.bad("Hooks entry %d: hook name is required", i)
		}
	}
}

func (ck *checker) command(c *Command) {
	key := "command " + c.Name
	ck.oneOf(key+": Kind", c.Kind, KindValues)
	if c.Kind == KindCustom && c.Custom == nil {
		ck.bad("%s: a custom command needs Custom", key)
	}
	if c.Custom != nil {
		ck.custom(key+": Custom", c)
	}
	for _, v := range c.Values {
		ck.valueName(key+": Values", v)
	}
	ck.oneOf(key+": Secrets", c.Secrets, SecretsValues)
	for _, f := range c.NoFlags {
		ck.oneOf(key+": NoFlags", f, GlobalFlagValues)
	}
	for _, a := range c.Args {
		ck.arg(key+": argument "+a.Name, c, a)
		ck.literals(key+": argument "+a.Name, a)
		if w := secretWhole(c, a); w != nil && a.Flag != "" {
			ck.bad("%s: argument %s: a field of the secret %s has a flag (--%s), which would put it on the command line; the generator drops it", key, a.Name, w.Name, a.Flag)
		}
	}
	if c.SelectPlaceholder != "" && c.Document != "" && !strings.Contains(c.Document, c.SelectionText()) {
		ck.bad("%s: Document does not contain the text %q, so --select would send the document unchanged; build the selection from SelectPlaceholder (\"{ \" + c.SelectPlaceholder + \" }\") or use Model.Select", key, c.SelectionText())
	}
	ck.positionals(key, c)
	ck.confirmReads(key, c)
	ck.confirmMessage(key, c)
	ck.commandFlags(key, c)
	if o := c.Output; o != nil {
		ck.short(key+": Output.FormatShort", o.FormatShort)
		if o.FormatShort != "" && o.FormatFlag == "" {
			ck.bad("%s: Output.FormatShort needs Output.FormatFlag", key)
		}
		for name, f := range o.Define {
			ck.format(key+": Output.Define."+name, f)
		}
		ck.commandFormats(key+": Output", c)
	}
	if p := c.Paging; p != nil {
		ck.oneOf(key+": Paging.Style", p.Style, PagingStyleValues)
		if p.Items == "" {
			ck.bad("%s: Paging.Items is required (a jq path, \".\" for the answer itself)", key)
		}
	}
}

// commandFlags checks the names and short forms of the flags a command
// mounts: pflag panics on a taken one, at start-up, on every run.
func (ck *checker) commandFlags(key string, c *Command) {
	names, shorts := map[string]string{FlagHelp: "cobra's help"}, map[string]string{helpShort: "cobra's help"}
	for _, f := range ownFlags(ck.list, c) {
		if !flagPattern.MatchString(f.name) {
			ck.bad("%s: %s: %q is not a flag name", key, f.from, f.name)
		}
		if by, taken := names[f.name]; taken {
			ck.bad("%s: %s: the flag --%s is taken by %s", key, f.from, f.name, by)
		}
		names[f.name] = f.from
		if by, taken := shorts[f.short]; taken && f.short != "" {
			ck.bad("%s: %s: the short flag -%s is taken by %s", key, f.from, f.short, by)
		}
		shorts[f.short] = f.from
	}
}

// confirmMessage checks that every {placeholder} of Confirm.Message names
// something the question can show (ConfirmNames): a typo would print raw.
func (ck *checker) confirmMessage(key string, c *Command) {
	if c.Confirm == nil {
		return
	}
	names := ConfirmNames(ck.list, c)
	for _, m := range Placeholder.FindAllString(c.Confirm.Message, -1) {
		name := m[1 : len(m)-1]
		if names[name] {
			continue
		}
		if arg, field := ck.list.unflagged(c, name); arg != "" {
			ck.bad("%s: Confirm.Message: {%s}: %s.%s is an input field with no flag of its own, which the question cannot show; {%s} shows the whole object", key, name, arg, field, arg)
			continue
		}
		ck.bad("%s: Confirm.Message: {%s} names no argument, input field with a flag, or value of the command; it would print as typed", key, name)
	}
}

// confirmReads checks what a confirmation reads of the request. An added
// command has no request: the runner asks its plain question before the
// handler, and a question that depends on anything is the handler's.
// Match names an argument a person can type back (a string, int or enum;
// not secret, not a list).
func (ck *checker) confirmReads(key string, c *Command) {
	if c.Confirm == nil {
		return
	}
	if c.Custom != nil && c.Custom.Mode == ModeAdd {
		for _, f := range []struct {
			name string
			set  bool
		}{{"When", c.Confirm.When != ""}, {"If", c.Confirm.If != nil}, {"Match", c.Confirm.Match != ""}} {
			if f.set {
				ck.bad("%s: Confirm.%s reads the request's variables, and an added command has none; ask in its handler (Ctx.Confirm)", key, f.name)
			}
		}
		return
	}
	if c.Confirm.Match == "" {
		return
	}
	key += ": Confirm.Match"
	a := c.MatchArg()
	switch {
	case a == nil:
		if arg, field := ck.list.unflagged(c, c.Confirm.Match); arg != "" {
			ck.bad("%s: %s.%s is an input field with no flag of its own, which cannot be typed back", key, arg, field)
			return
		}
		ck.bad("%s: %s", key, c.NoArg(c.Confirm.Match))
	case a.Secret:
		ck.bad("%s: argument %s is secret; typing it back would show it", key, a.Name)
	case a.List:
		ck.bad("%s: argument %s is a list; name one value to type back", key, a.Name)
	case a.File:
		ck.bad("%s: argument %s is read from a file, which is not a value to type back", key, a.Name)
	case !slices.Contains(MatchKinds, a.Kind):
		ck.bad("%s: argument %s is %s; only a string, int or enum (a name or an id) can be typed back", key, a.Name, a.Kind)
	}
}

func (ck *checker) positionals(key string, c *Command) {
	at := map[int]*Arg{}
	for _, a := range c.Args {
		if a.Positional == 0 {
			continue
		}
		if by := at[a.Positional]; by != nil {
			ck.bad("%s: arguments %s and %s have the same position %d", key, by.Name, a.Name, a.Positional)
		}
		at[a.Positional] = a
	}
	n := len(at)
	for i := 1; i <= n; i++ {
		switch a := at[i]; {
		case a == nil:
			ck.bad("%s: no argument at position %d of %d", key, i, n)
		case a.Variadic && (i != n || !a.List):
			ck.bad("%s: argument %s: a variadic argument must be a list and the last positional", key, a.Name)
		}
	}
}

func (ck *checker) custom(key string, c *Command) {
	cu := c.Custom
	ck.oneOf(key+".Mode", cu.Mode, ModeValues)
	if (cu.Mode == ModeWrap || cu.Mode == ModeReplace) && c.Document == "" {
		ck.bad("%s: mode %s is for a generated command (one with a Document); a new command is mode %s", key, cu.Mode, ModeAdd)
	}
	if cu.Mode == ModeWrap && (cu.Passthrough || len(cu.Positional) > 0) {
		ck.bad("%s: a wrapped command takes the arguments of the generated one; Positional and Passthrough are for modes %s and %s", key, ModeAdd, ModeReplace)
	}
	if cu.MoreArgs && cu.Mode != ModeAdd {
		ck.bad("%s: MoreArgs is for a new command (mode %s)", key, ModeAdd)
	}
	for name, f := range cu.Flags {
		ck.oneOf(key+".Flags."+name+".Type", f.Type, CustomFlagValues)
		ck.short(key+".Flags."+name+".Short", f.Short)
		if len(f.Choices) > 0 && f.Type != CustomFlagString && f.Type != CustomFlagList {
			ck.bad("%s.Flags.%s.Choices: only a %s or %s flag has choices", key, name, CustomFlagString, CustomFlagList)
		}
		if f.Required && f.Type == CustomFlagBool {
			ck.bad("%s.Flags.%s.Required: a bool flag cannot be required", key, name)
		}
	}
}

// secretWhole is the secret whole-object argument a field argument belongs
// to, or nil.
func secretWhole(c *Command, a *Arg) *Arg {
	if a.Field == "" {
		return nil
	}
	for _, w := range c.Args {
		if w.Kind == ArgObject && w.Field == "" && w.Var == a.Var && w.Secret {
			return w
		}
	}
	return nil
}

// secretValue refuses a flag on a value that fills the secret where names:
// the flag would take the secret on the command line.
func (ck *checker) secretValue(where, name string) {
	v := ck.list.Values[name]
	if v == nil || v.Flag == nil || *v.Flag == "" {
		return
	}
	ck.bad("%s: it is secret, but the value %q that fills it has the flag --%s, which would take the secret on the command line; give the value no flag (Values[%q].Flag = commandspec.Ptr(\"\")) and let the app, a default or a lookup give it", where, name, *v.Flag, name)
}

// secretLookups refuses a flag on a value a lookup's document passes to a
// secret argument.
func (ck *checker) secretLookups() {
	check := func(key, doc string) {
		q, _ := parser.ParseQuery(&ast.Source{Input: doc}) // nil: the generator checks documents
		vars := SecretsIn(ck.list, q).Vars
		for _, name := range slices.Sorted(maps.Keys(vars)) {
			for _, u := range vars[name] {
				if u.Arg != nil {
					ck.secretValue(fmt.Sprintf("%s.Query: argument %s of %s", key, u.Arg.Name, u.Cmd.Field), name)
					break
				}
			}
		}
	}
	for name, v := range ck.list.Values {
		if v.Fallback != nil {
			check(fmt.Sprintf("Values[%q].Fallback", name), v.Fallback.Query)
		}
	}
	for name, b := range ck.list.Arguments {
		if b.Resolve != nil {
			check(fmt.Sprintf("Arguments[%q].Resolve", name), b.Resolve.Query)
		}
	}
}

// inputs checks List.Inputs: each field's kind, and an input object
// field's type in Inputs.
func (ck *checker) inputs() {
	for _, name := range slices.Sorted(maps.Keys(ck.list.Inputs)) {
		t := ck.list.Inputs[name]
		if t == nil {
			ck.bad("Inputs[%s]: nil", name)
			continue
		}
		for _, f := range t.Fields {
			key := "Inputs[" + name + "]." + f.Name
			ck.oneOf(key+": Kind", f.Kind, ArgKindValues)
			if f.Kind == ArgObject && ck.list.Inputs[NamedType(f.Type)] == nil {
				ck.bad("%s: input object %s is not in Inputs", key, NamedType(f.Type))
			}
		}
	}
}

// argShape checks what an argument says of the values inside it (Needs,
// Items).
func (ck *checker) argShape(key string, a *Arg) {
	switch {
	case len(a.Needs) == 0:
	case a.Kind != ArgObject && a.Kind != ArgJSON || a.Field != "":
		ck.bad("%s: Needs is for a whole input-object argument (kind object or json, not a field)", key)
	case ck.list.Inputs[NamedType(a.Type)] == nil:
		ck.bad("%s: Needs, but its type %s is not in Inputs, so nothing would check them", key, NamedType(a.Type))
	}
	if a.Items != nil {
		if a.Kind != ArgJSON || !a.List || a.Field != "" {
			ck.bad("%s: Items is for a list of lists (kind json, List, not a field)", key)
		}
		ck.oneOf(key+": Items.Kind", a.Items.Kind, ArgKindValues)
	}
}

func (ck *checker) arg(key string, c *Command, a *Arg) {
	ck.oneOf(key+": Kind", a.Kind, ArgKindValues)
	ck.short(key+": Short", a.Short)
	if a.Secret && a.Positional > 0 {
		ck.bad("%s: a secret cannot be positional (a secret never comes from argv)", key)
	}
	ck.argShape(key, a)
	if a.Secret && (a.Kind != ArgString && a.Kind != ArgJSON && a.Kind != ArgObject || a.List) {
		ck.bad("%s: only a single string, JSON or input-object argument can be secret", key)
	}
	var ways []string
	for _, w := range []struct {
		name string
		set  bool
	}{{"Bool", a.Bool != nil}, {"Invert", a.Invert != nil}, {"File", a.File}} {
		if w.set {
			ways = append(ways, w.name)
		}
	}
	if len(ways) > 1 {
		ck.bad("%s: %s: each says how the flag is read; keep one", key, strings.Join(ways, " and "))
	}
	// The runner mounts and reads the flag named by Flag; a different name
	// here would be a flag that does not exist.
	if a.Invert != nil && a.Invert.Flag != "" && a.Invert.Flag != a.Flag {
		ck.bad("%s: Invert.Flag %q differs from Flag %q (the generator copies it into Flag; a list made by hand sets both)", key, a.Invert.Flag, a.Flag)
	}
	if a.Bool != nil && a.Bool.Flag != "" && a.Bool.Flag != a.Flag {
		ck.bad("%s: Bool.Flag %q differs from Flag %q (the generator copies it into Flag; a list made by hand sets both)", key, a.Bool.Flag, a.Flag)
	}
	s := a.Source
	if s == nil {
		return
	}
	switch {
	case s.Value != "" && s.Resolve != "":
		ck.bad("%s: Source.Value and Source.Resolve are exclusive", key)
	case s.Value != "":
		ck.valueName(key+": Source.Value", s.Value)
		if a.Secret || secretWhole(c, a) != nil {
			ck.secretValue(key, s.Value)
		}
	case s.Resolve != "":
		if _, ok := ck.list.Arguments[s.Resolve]; !ok {
			ck.bad("%s: Source.Resolve %q is not in Arguments", key, s.Resolve)
		}
	}
}
