package commands

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// The input stage's checks of a whole call (see instage.go for the
// contract): what one value cannot tell alone.

// admitCall checks a call's variables once every way in has given its
// values: each input-object field the object's JSON or a Call variable
// gave is admitted as its flag would be; then required arguments and
// fields at every depth, null items where a list takes none, and the page
// size. g.flagged are the arguments the person gave by flag or word, so an
// error blames that and nothing else; later those a source may still fill.
func (sc *valueScope) admitCall(g *gathered, c *commandspec.Command, vars map[string]any, later []*commandspec.Arg) error {
	for _, a := range c.Args {
		if a.Field == "" {
			continue
		}
		v, ok := getVar(vars, a)
		if !ok || v == nil || sc.isPending(v) {
			continue
		}
		n, err := sc.admit(a, inValue{way: inData, data: v, label: specText(a.Name)})
		if err != nil {
			return err
		}
		setVar(vars, a, n)
	}
	walks, err := sc.admitInputs(c, vars)
	if err != nil {
		return err
	}
	if err := sc.checkRequired(g, c, vars, later); err != nil {
		return err
	}
	for _, a := range c.Args {
		if w := walks[a]; w != nil {
			if objectAwaited(later, a.Var) {
				w.missing = nil // what is to come may hold it
			}
			if err := sc.checkWalk(c, a, w, g.flagged); err != nil {
				return err
			}
		}
	}
	if err := sc.checkFieldsOfSentObjects(c, vars); err != nil {
		return err
	}
	return sc.checkPageSize(g, c, vars)
}

// admitInputs checks every input object the call sends, whichever way it
// came in (its JSON inline, from a file or stdin, a Ctx.Call variable, its
// field flags), and every list of them, against its type in List.Inputs
// at every depth (admitTyped). The variable sent is the admitted one (an
// enum as the schema spells it, an ID given as a whole number as its
// text). What each argument lacks, or has null, is returned for checkWalk.
// A type the list does not hold is checked only at the fields that have
// flags.
func (inv *invocation) admitInputs(c *commandspec.Command, vars map[string]any) (map[*commandspec.Arg]*typeWalk, error) {
	walks := map[*commandspec.Arg]*typeWalk{}
	for _, a := range c.Args {
		if a.Field != "" || !inv.isInput(a) {
			continue
		}
		v, ok := vars[a.Var]
		if !ok {
			continue
		}
		w := &typeWalk{}
		n, err := inv.admitTyped(w, nil, a.Type, v, place{at: specText(a.Name)})
		if err != nil {
			return nil, err
		}
		vars[a.Var], walks[a] = n, w
	}
	return walks, nil
}

// labelOf is argLabel of an argument in this run: one that a named value
// fills is called by the value's flag where that gave it.
func (inv *invocation) labelOf(a *commandspec.Arg) specText {
	if a.Source != nil && a.Source.Value != "" {
		if inv.typed(a.Source.Value) {
			return "--" + specText(inv.valueFlag(a.Source.Value))
		}
	}
	return specText(argLabel(a))
}

// admitLookupVar reads a value as the variable of a lookup's document it
// fills: one of a type the list knows (varLeaf) by the rules of a flag of
// that type, a JSON value, an object, a list or an unknown type as its text.
func (inv *invocation) admitLookupVar(vd *ast.VariableDefinition, rv resolvedValue) (any, error) {
	leaf, known := inv.varLeaf(vd)
	if rv.pending || !known {
		return rv.v, nil
	}
	a := &commandspec.Arg{Name: vd.Variable, Type: vd.Type.String(), Kind: leaf.Kind, Choices: leaf.Choices, Required: vd.Type.NonNull, Source: &commandspec.ArgSource{Value: vd.Variable}}
	label := cmp.Or(rv.label, inv.labelOf(a))
	if takesJSON(leaf) || vd.Type.Elem != nil {
		v, err := inv.varValue(vd, rv.v, label)
		if err != nil {
			return nil, err
		}
		return inv.admitVar(vd, v, label)
	}
	return inv.admit(a, inValue{way: inText, words: []string{rv.v}, label: label})
}

// admitArgv refuses a secret argument, or the JSON of an object that
// holds a secret field, given on the command line: argv is visible to
// other users and shell history. It runs before anything is read
// (resolver lookups included), so a refused call sends nothing.
func (inv *invocation) admitArgv(fs Flags, c *commandspec.Command, preset map[string]any) error {
	for _, a := range c.Args {
		if _, ok := preset[a.Name]; ok || a.Positional > 0 || a.Flag == "" || !fs.Changed(a.Flag) {
			continue
		}
		if a.Secret {
			return usage("--%s is secret and cannot be given on the command line; use --%s-stdin or run on a terminal to be asked.", specText(a.Flag), specText(a.Flag))
		}
		if text := fs.String(a.Flag); inv.inlineJSON(a, text) {
			if f := heldSecret(c, a, text); f != nil {
				return usage("--%s holds the secret %s and cannot be given inline on the command line; use --%s - (stdin) or a file, or --%s-stdin for the field.", specText(a.Flag), specText(f.Name), specText(a.Flag), specText(f.Flag))
			}
		}
	}
	return nil
}

// heldSecret is the secret field argument of a whole-object argument that
// the object's JSON text holds (null included), or nil. JSON that does not
// parse holds a field when the field's name shows quoted in it; JSON that
// is not an object holds none (admit refuses it as not an object).
func heldSecret(c *commandspec.Command, whole *commandspec.Arg, text string) *commandspec.Arg {
	if whole.Kind != commandspec.ArgObject || whole.Field != "" || whole.Secret {
		return nil
	}
	var v any
	broken := json.Unmarshal([]byte(text), &v) != nil
	obj, isObj := v.(map[string]any)
	for _, a := range c.Args {
		if a.Var != whole.Var || a.Field == "" || !a.Secret {
			continue
		}
		name := a.Field[strings.LastIndex(a.Field, ".")+1:]
		if broken && strings.Contains(text, `"`+name+`"`) || isObj && holdsPath(obj, a.Field) {
			return a
		}
	}
	return nil
}

// holdsPath says whether a JSON object has a value, null included, at a
// dotted path.
func holdsPath(obj map[string]any, path string) bool {
	head, rest, nested := strings.Cut(path, ".")
	v, ok := obj[head]
	if !ok || !nested {
		return ok
	}
	inner, isObj := v.(map[string]any)
	return isObj && holdsPath(inner, rest)
}

// checkRequired refuses a call that leaves out a required argument, or a
// required input object that nothing fills, naming the flag that gives it. An
// object is judged once no field of it is waited for (later): a value, a
// lookup or the app may still start it.
func (sc *valueScope) checkRequired(g *gathered, c *commandspec.Command, vars map[string]any, later []*commandspec.Arg) error {
	for _, a := range c.Args {
		if !a.Required || a.Kind == commandspec.ArgObject {
			continue
		}
		if v, ok := getVar(vars, a); (!ok || g.byDefault(a) && v != any(awaited{})) && !objectAwaited(later, a.Var) && !sc.isPending(vars[a.Var]) {
			return usage("%s: %s is required", specText(c.Name), specText(argLabel(a)))
		}
	}
	for _, a := range c.Args {
		if _, sent := vars[a.Var]; !sent && a.Field == "" && a.Kind == commandspec.ArgObject && a.Needed() {
			if slices.ContainsFunc(later, func(f *commandspec.Arg) bool { return f.Var == a.Var && f.Field != "" }) {
				continue
			}
			return usage("%s: %s is required: give %s", specText(c.Name), specText(a.Name), joinedTexts(sc.waysOfObject(c, a), " or "))
		}
	}
	return nil
}

// objectAwaited reports whether the whole input object of variable name may
// still come from its source.
func objectAwaited(later []*commandspec.Arg, name string) bool {
	return slices.ContainsFunc(later, func(a *commandspec.Arg) bool { return a.Var == name && a.Field == "" })
}

// waysOfObject are the ways to give input object whole: its own flag, those
// of its fields, and those of the values that fill a field.
func (sc *valueScope) waysOfObject(c *commandspec.Command, whole *commandspec.Arg) []specText {
	ways, own := []specText{specText(argLabel(whole))}, false
	var values []specText
	for _, f := range c.Args {
		if f.Var != whole.Var || f.Field == "" {
			continue
		}
		own = own || f.Flag != "" && !f.HiddenFlag || f.Positional > 0
		if flags := sc.flagsFor(f); f.Source != nil && flags != "" && !slices.Contains(values, flags) {
			values = append(values, flags)
		}
	}
	if own {
		ways = append(ways, "its field flags")
	}
	return append(ways, values...)
}

// checkFieldsOfSentObjects is checkWalk of an input object whose
// whole-object argument a hook took out, so List.Inputs may not hold its
// type: the object must not be sent without a required field that has an
// argument. A field is needed only where its parent object is sent.
func (sc *valueScope) checkFieldsOfSentObjects(c *commandspec.Command, vars map[string]any) error {
	for _, a := range c.Args {
		if a.Field == "" || a.Default != nil || !strings.HasSuffix(a.Type, "!") || hasWhole(c, a) {
			continue
		}
		parent, ok := vars[a.Var].(map[string]any)
		parts := strings.Split(a.Field, ".")
		for _, p := range parts[:len(parts)-1] {
			if !ok {
				break
			}
			parent, ok = parent[p].(map[string]any)
		}
		if !ok {
			continue // the parent is not sent: nothing is needed of it
		}
		if v, has := parent[parts[len(parts)-1]]; !has || v == nil {
			return usage("%s: needs %s: give it in %s", specText(c.Name), specText(a.Name), cmp.Or(sc.flagsFor(a), specText(argLabel(a))))
		}
	}
	return nil
}

// hasWhole reports whether a field's input object is an argument itself.
func hasWhole(c *commandspec.Command, f *commandspec.Arg) bool {
	return slices.ContainsFunc(c.Args, func(a *commandspec.Arg) bool { return a.Var == f.Var && a.Field == "" })
}

// checkPageSize refuses a page size below 1 given through a paged
// command's page-size argument, as --limit 0 is refused: --all would
// otherwise replace it silently, and one page would send it as given. A
// page-size argument --limit fills is checked too: Call vars may give it.
// The generator's default, sent as it is, is not the person's.
func (inv *invocation) checkPageSize(g *gathered, c *commandspec.Command, vars map[string]any) error {
	if c.Paging == nil {
		return nil
	}
	a := c.Arg(c.Paging.Limit)
	if a == nil || g.byDefault(a) {
		return nil
	}
	v, ok := getVar(vars, a)
	if !ok || v == nil {
		return nil
	}
	n, isInt := toInt(v)
	if def, defInt := toInt(a.Default); a.SendDefault && defInt && n == def {
		return nil
	}
	if isInt && !pageSizeOK(n) {
		return usage("%s takes %s (the page size)", inv.labelOf(a), specText(pageSizeNoun))
	}
	return nil
}

// admitCustom refuses a run of a custom command the handler should never
// see: words beyond a new command's Positional (unless MoreArgs or
// Passthrough), a Required flag not given, an int or bool flag whose text
// is not one (read as an argument of that kind is), a value outside a
// flag's Choices (in any case where List.Flags.Enums.CaseInsensitive says
// so, as an enum's; the handler then reads the choice as the list spells
// it), a duration that does not parse.
func (inv *invocation) admitCustom(cc *cobra.Command, c *commandspec.Command, ctx *Ctx) error {
	cu := c.Custom
	if cu.Mode == commandspec.ModeAdd && !cu.MoreArgs && !cu.Passthrough && len(ctx.Args) > len(cu.Positional) {
		if len(cu.Positional) == 0 {
			return usage("%s takes no arguments; got %s", specText(c.Name), figure(len(ctx.Args)))
		}
		names := make([]string, len(cu.Positional))
		for i, p := range cu.Positional {
			names[i] = commandspec.EnvName(p)
		}
		return usage("%s takes %s argument(s): %s; got %s", specText(c.Name), figure(len(cu.Positional)), joined(names, " "), figure(len(ctx.Args)))
	}
	for _, key := range sortedKeys(cu.Flags) {
		d := cu.Flags[key]
		fl := cc.Flags().Lookup(key)
		if fl == nil {
			continue
		}
		label := "--" + specText(fl.Name)
		if !fl.Changed {
			if d.Required {
				return usage("%s: %s is required", specText(c.Name), label)
			}
			continue
		}
		if err := inv.admitCustomFlag(d, fl, ctx.Flags, key, label); err != nil {
			return err
		}
	}
	return nil
}

// admitCustomFlag checks the text one custom flag was given.
func (inv *invocation) admitCustomFlag(d *commandspec.CustomFlag, fl *pflag.Flag, flags Flags, key string, label specText) error {
	switch {
	case d.Type == commandspec.CustomFlagInt || d.Type == commandspec.CustomFlagBool:
		if _, err := inv.admitWord(&commandspec.Arg{Kind: customKinds[d.Type]}, fl.Value.String(), label); err != nil {
			return err
		}
	case d.Type == commandspec.CustomFlagDuration:
		if _, ok := commandspec.ReadAge(fl.Value.String()); !ok {
			return usage("%s takes a length of time (90m, 1h30m, 7d, 2w)", label)
		}
	case d.Type == commandspec.CustomFlagList && slices.ContainsFunc(flags.Strings(key), func(s string) bool {
		return commandspec.EmptyItem(inv.list, &commandspec.Arg{List: true, Kind: commandspec.ArgString, Choices: d.Choices}, s)
	}):
		return emptyItem(label)
	case len(d.Choices) > 0:
		list := d.Type == commandspec.CustomFlagList
		vals := []string{flags.String(key)}
		if list {
			vals = flags.Strings(key)
		}
		fold := commandspec.IsTrue(inv.list.Flags.Enums.CaseInsensitive)
		for i, v := range vals {
			ch, ok := commandspec.MatchChoice(d.Choices, v, fold)
			if !ok {
				return notAChoice(label, d.Choices)
			}
			vals[i] = ch
		}
		// The handler reads the choice as the list spells it, as an
		// enum argument sends it.
		if sv, ok := flagValueOf(fl).(pflag.SliceValue); ok && list {
			if len(vals) == 0 {
				return nil // the flag keeps its [], which reads as no items
			}
			if err := sv.Replace(vals); err != nil {
				return err
			}
		} else if err := flagValueOf(fl).Set(vals[0]); err != nil {
			return err
		}
	}
	return nil
}

// customKinds is the argument kind a custom flag of an int or bool type
// is read as.
var customKinds = map[string]string{commandspec.CustomFlagInt: commandspec.ArgInt, commandspec.CustomFlagBool: commandspec.ArgBool}

// Bool is a bool flag's value: a switch's, or the text of a custom
// command's bool flag or a bool argument's flag read as the input stage
// reads it (false when it is not one).
func (f Flags) Bool(name string) bool {
	fl := f.lookup(name)
	if fl == nil {
		return false
	}
	if _, ok := flagValueOf(fl).(*typedText); ok {
		b, _ := commandspec.ReadWord(commandspec.ArgBool, fl.Value.String())
		v, _ := b.(bool)
		return v
	}
	v, _ := f.cc.Flags().GetBool(name)
	return v
}

// Int is an int flag's value: the text of a custom command's int flag or
// a whole-number argument's flag, read as the input stage reads it (0
// when not given or not a whole number).
func (f Flags) Int(name string) int {
	fl := f.lookup(name)
	if fl == nil {
		return 0
	}
	n, _ := commandspec.ReadWord(commandspec.ArgInt, fl.Value.String())
	v, _ := n.(int64)
	return int(v)
}

// Strings is a list flag's values. They are read from the flag itself:
// GetStringArray goes through one line of CSV, where a single "" is lost
// and a line end inside a value changes. A custom command's list flag is
// split at commas as List.Flags.Lists.Comma says, as an argument's is.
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
	if d == nil {
		return items
	}
	return commandspec.SplitItems(f.comma, items, len(d.Choices) > 0, len(d.Choices) == 0)
}

// Duration is a duration flag's value (CustomFlagDuration): a Go duration
// or days and weeks ("7d", "2w"); 0 when not given.
func (f Flags) Duration(name string) time.Duration {
	d, _ := commandspec.ReadAge(f.String(name))
	return d
}
