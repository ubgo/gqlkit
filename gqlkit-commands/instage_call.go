package commands

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The input stage's checks of a whole call (see instage.go for the
// contract): what one value cannot tell alone.

// admitCall checks a call's variables once every way in has given its
// values: each input-object field the object's JSON or a Call variable
// gave is admitted as its flag would be; then required arguments and
// fields at every depth, null items where a list takes none, and the page
// size. flagged are the field arguments whose own flag gave their value,
// so an error blames that flag and not the object's JSON.
func (inv *invocation) admitCall(c *commandspec.Command, vars map[string]any, flagged map[*commandspec.Arg]bool) error {
	for _, a := range c.Args {
		if a.Field == "" || a.Source != nil {
			continue // a field a lookup or value fills is left to it
		}
		v, ok := getVar(vars, a)
		if !ok || v == nil {
			continue
		}
		n, err := inv.admit(a, inValue{way: inData, data: v, label: specText(a.Name)})
		if err != nil {
			return err
		}
		setVar(vars, a, n)
	}
	if err := inv.admitInputs(c, vars); err != nil {
		return err
	}
	if err := checkRequired(c, vars, flagged); err != nil {
		return err
	}
	return checkPageSize(c, vars)
}

// admitInputs checks every input object the call sends, whichever way it
// came in (its JSON inline, from a file or stdin, a Ctx.Call variable, its
// field flags), against its type in List.Inputs at every depth: a field
// the type does not have is refused, and each value is admitted as an
// argument of its field's type and kind would be (admitDataItem), in
// lists at every level. A null is left to the required checks. The
// variable sent is the admitted one (an enum as the schema spells it, an
// ID given as a whole number as its text). A type the list does not hold
// is checked only at the fields that have flags.
func (inv *invocation) admitInputs(c *commandspec.Command, vars map[string]any) error {
	for _, a := range c.Args {
		if a.Field != "" || inv.list.Inputs[commandspec.NamedType(a.Type)] == nil {
			continue
		}
		v, ok := vars[a.Var]
		if !ok || v == nil {
			continue
		}
		n, err := inv.admitTyped(nil, a.Type, v, specText(a.Name))
		if err != nil {
			return err
		}
		vars[a.Var] = n
	}
	return nil
}

// admitTyped admits v as a value of the GraphQL type typ ("[ShelfInput!]",
// "ID!"): an input object of List.Inputs, or the scalar or enum of the
// field f (nil at the argument itself, which is an input object or a list
// of them). label names the value in an error (input.shelves[0].label).
func (inv *invocation) admitTyped(f *commandspec.InputField, typ string, v any, label specText) (any, error) {
	if v == nil {
		return nil, nil
	}
	if t := strings.TrimSuffix(typ, "!"); strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
		inner := t[1 : len(t)-1]
		items, ok := asList(v)
		if !ok {
			// One value where a list goes, as GraphQL takes it: admitted
			// as the list's one item, and sent as given.
			return inv.admitTyped(f, inner, v, label)
		}
		out := make([]any, len(items))
		for i, x := range items {
			n, err := inv.admitTyped(f, inner, x, label.index(i))
			if err != nil {
				return nil, err
			}
			out[i] = n
		}
		return out, nil
	}
	name := commandspec.NamedType(typ)
	if it := inv.list.Inputs[name]; it != nil {
		return inv.admitObject(it, name, v, label)
	}
	if f == nil || f.Kind == commandspec.ArgJSON {
		return v, nil // JSON a scalar takes as it is
	}
	a := &commandspec.Arg{Name: f.Name, Type: typ, Kind: f.Kind, Choices: f.Choices, Required: strings.HasSuffix(typ, "!")}
	if s, ok := v.(string); ok {
		if err := emptySecret(a, s, inData, label); err != nil {
			return nil, err
		}
	}
	return inv.admitDataItem(a, v, label)
}

// maxFieldsNamed caps the fields an unknown-field error lists.
const maxFieldsNamed = 20

// admitObject admits the fields of one input object of type it (named
// name): every key must be one of its fields.
func (inv *invocation) admitObject(it *commandspec.InputType, name string, v any, label specText) (any, error) {
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, usage("%s must be an input object (%s)", label, specText(name))
	}
	out := make(map[string]any, len(obj))
	for _, key := range sortedKeys(obj) {
		f := it.Field(key)
		if f == nil {
			names := make([]specText, 0, len(it.Fields))
			for _, x := range it.Fields {
				names = append(names, specText(x.Name))
			}
			if len(names) > maxFieldsNamed {
				names = append(names[:maxFieldsNamed], specText(strconv.Itoa(len(names)-maxFieldsNamed))+" more")
			}
			return nil, usage("%s has no field%s; %s takes %s", label, userWord(key), specText(name), joinedTexts(names, ", "))
		}
		n, err := inv.admitTyped(f, f.Type, obj[key], label.field(specText(f.Name)))
		if err != nil {
			return nil, err
		}
		out[key] = n
	}
	return out, nil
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

// checkRequired refuses a call that leaves out a required argument, a
// required input object no flag gave, or a required field only the
// object's JSON gives (Arg.Needs), naming the flag that gives it. A value
// of the wrong shape on a Needs path (text where an object goes) is
// refused too: it can no more be sent than a missing field.
func checkRequired(c *commandspec.Command, vars map[string]any, flagged map[*commandspec.Arg]bool) error {
	for _, a := range c.Args {
		if !a.Required || a.Kind == commandspec.ArgObject {
			continue
		}
		if _, ok := getVar(vars, a); !ok {
			return usage("%s: %s is required", specText(c.Name), specText(argLabel(a)))
		}
	}
	for _, a := range c.Args {
		if a.Field != "" || a.Kind != commandspec.ArgObject && len(a.Needs) == 0 && len(a.NonNullItems) == 0 {
			continue
		}
		obj, sent := vars[a.Var]
		if !sent {
			if a.Kind == commandspec.ArgObject && a.Needed() {
				give := specText(argLabel(a))
				if commandspec.HasFieldFlags(c, a) {
					give += " or its field flags"
				}
				return usage("%s: %s is required: give %s", specText(c.Name), specText(a.Name), give)
			}
			continue
		}
		if err := checkNullItems(c, a, obj, flagged); err != nil {
			return err
		}
		var missing, wrong, labels []specText
		for _, p := range a.Needs {
			m, w := missingAt(obj, strings.Split(p, "."), specText(a.Name))
			// A field under an optional object can have a flag of its own.
			if i := slices.IndexFunc(c.Args, func(f *commandspec.Arg) bool { return f.Var == a.Var && f.Field == p && f.Flag != "" }); i >= 0 && len(m) > 0 {
				labels = append(labels, specText(argLabel(c.Args[i])))
			}
			missing = append(missing, m...)
			for _, at := range w {
				if !slices.Contains(wrong, at) {
					wrong = append(wrong, at)
				}
			}
		}
		if len(wrong) > 0 {
			slices.Sort(wrong)
			return usage("%s: %s must be an input object (or a list of them, where the type has one): give it in %s", specText(c.Name), joinedTexts(capNamed(wrong), ", "), specText(argLabel(a)))
		}
		missing = capNamed(missing)
		give := joinedTexts(append(labels, specText(argLabel(a))), " or ")
		switch {
		case len(missing) == 1:
			return usage("%s: needs %s: give it in %s", specText(c.Name), missing[0], give)
		case len(missing) > 1:
			return usage("%s: needs %s: give them in %s", specText(c.Name), joinedTexts(missing, ", "), give)
		}
	}
	return checkFieldsOfSentObjects(c, vars)
}

// maxMissingNamed caps the fields an error names; the rest are counted.
const maxMissingNamed = 10

// capNamed keeps the first maxMissingNamed places and counts the rest.
func capNamed(at []specText) []specText {
	if len(at) <= maxMissingNamed {
		return at
	}
	return append(at[:maxMissingNamed], specText(strconv.Itoa(len(at)-maxMissingNamed))+" more")
}

// missingAt walks one Arg.Needs path (split at its dots; a part ends in
// [] for each list level) through v, the value at at, and returns where
// its last field is missing: in every item of a list and wherever its
// parent is sent (a parent left out is named by its own path when it is
// required), as phones[1].number. wrong are the places on the path where
// an object goes and something else is (text, a number, a list item of
// either). One value where a list goes is that list's one item, as
// GraphQL takes it; a null item is NonNullItems' to refuse.
func missingAt(v any, path []string, at specText) (missing, wrong []specText) {
	if len(path) == 0 || v == nil {
		return nil, nil
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, []specText{at}
	}
	name := strings.TrimRight(path[0], "[]")
	here := at.field(specText(name))
	val, ok := obj[name]
	if !ok || val == nil {
		if len(path) == 1 {
			return []specText{here}, nil
		}
		return nil, nil
	}
	type item struct {
		v  any
		at specText
	}
	items := []item{{val, here}}
	for range strings.Count(path[0][len(name):], "[]") {
		var next []item
		for _, it := range items {
			l, isList := it.v.([]any)
			if !isList {
				next = append(next, it)
				continue
			}
			for i, x := range l {
				next = append(next, item{x, it.at.index(i)})
			}
		}
		items = next
	}
	for _, it := range items {
		m, w := missingAt(it.v, path[1:], it.at)
		missing, wrong = append(missing, m...), append(wrong, w...)
	}
	return missing, wrong
}

// checkFieldsOfSentObjects refuses an input object that is sent without a
// field its type requires (non-null, no default) where that field has a
// flag of its own: Arg.Required is false on it when the object is
// optional, and Needs leaves it out since the flag gives it, so `{}`
// through the object's JSON or Call vars would reach the server. A field
// is needed only where its parent object is sent.
func checkFieldsOfSentObjects(c *commandspec.Command, vars map[string]any) error {
	for _, a := range c.Args {
		if a.Field == "" || a.Default != nil || a.Source != nil || !strings.HasSuffix(a.Type, "!") {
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
			give := specText(argLabel(a))
			if w := wholeOf(c, a); w != nil {
				give += " or " + specText(argLabel(w))
			}
			return usage("%s: needs %s: give it in %s", specText(c.Name), specText(a.Name), give)
		}
	}
	return nil
}

// wholeOf is the whole-object argument a field argument belongs to.
func wholeOf(c *commandspec.Command, f *commandspec.Arg) *commandspec.Arg {
	for _, a := range c.Args {
		if a.Var == f.Var && a.Field == "" && a.Kind == commandspec.ArgObject {
			return a
		}
	}
	return nil
}

// nullItemsAt walks one Arg.NonNullItems path (split at its dots; a part
// ends in [] per list level, the last [] the level whose items may not be
// null) through v, the value at at, and returns where an item is null, as
// shelves[0] or shelves[1].sections[2].
func nullItemsAt(v any, path []string, at specText) []specText {
	obj, ok := v.(map[string]any)
	if !ok || len(path) == 0 {
		return nil
	}
	name := strings.TrimRight(path[0], "[]")
	levels := strings.Count(path[0][len(name):], "[]")
	type item struct {
		v  any
		at specText
	}
	items := []item{{obj[name], at.field(specText(name))}}
	var out []specText
	for level := 1; level <= levels; level++ {
		var next []item
		for _, it := range items {
			l, _ := it.v.([]any)
			for i, x := range l {
				here := it.at.index(i)
				if x == nil && level == levels && len(path) == 1 {
					out = append(out, here)
				}
				next = append(next, item{x, here})
			}
		}
		items = next
	}
	if len(path) == 1 {
		return out
	}
	for _, it := range items {
		out = append(out, nullItemsAt(it.v, path[1:], it.at)...)
	}
	return out
}

// checkNullItems refuses a null item in a list of an input object whose
// items may not be null (Arg.NonNullItems), at every depth. The error
// names where the list came from: its field's own flag when that flag
// gave it (flagged), else the object's JSON.
func checkNullItems(c *commandspec.Command, a *commandspec.Arg, obj any, flagged map[*commandspec.Arg]bool) error {
	var nulls []specText
	give := specText(argLabel(a))
	for _, p := range a.NonNullItems {
		n := nullItemsAt(obj, strings.Split(p, "."), specText(a.Name))
		if len(n) == 0 {
			continue
		}
		nulls = append(nulls, n...)
		field := strings.ReplaceAll(p, "[]", "")
		for f := range flagged {
			if f.Var == a.Var && f.Field == field && f.Flag != "" {
				give = specText(argLabel(f))
			}
		}
	}
	if len(nulls) == 0 {
		return nil
	}
	slices.Sort(nulls)
	return usage("%s: %s is null, and its list takes no null items: give it in %s", specText(c.Name), joinedTexts(capNamed(nulls), ", "), give)
}

// checkPageSize refuses a page size below 1 given through a paged
// command's page-size argument, as --limit 0 is refused: --all would
// otherwise replace it silently, and one page would send it as given. A
// page-size argument --limit fills is checked too: Call vars may give it.
// The generator's default, sent as it is, is not the person's.
func checkPageSize(c *commandspec.Command, vars map[string]any) error {
	if c.Paging == nil {
		return nil
	}
	a := c.Arg(c.Paging.Limit)
	if a == nil {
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
		return usage("%s takes %s (the page size)", specText(argLabel(a)), specText(pageSizeNoun))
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
		switch {
		case d.Type == commandspec.CustomFlagInt || d.Type == commandspec.CustomFlagBool:
			if _, err := inv.admitWord(&commandspec.Arg{Kind: customKinds[d.Type]}, fl.Value.String(), label); err != nil {
				return err
			}
		case d.Type == commandspec.CustomFlagDuration:
			if _, ok := parseAge(fl.Value.String()); !ok {
				return usage("%s takes a length of time (90m, 1h30m, 7d, 2w)", label)
			}
		case len(d.Choices) > 0:
			list := d.Type == commandspec.CustomFlagList
			vals := []string{ctx.Flags.String(key)}
			if list {
				vals = ctx.Flags.Strings(key)
			}
			fold := commandspec.IsTrue(inv.list.Flags.Enums.CaseInsensitive)
			for i, v := range vals {
				ch, ok := matchChoice(d.Choices, v, fold)
				if !ok {
					return notAChoice(label, d.Choices)
				}
				vals[i] = ch
			}
			// The handler reads the choice as the list spells it, as an
			// enum argument sends it.
			if sv, ok := flagValueOf(fl).(pflag.SliceValue); ok && list {
				if err := sv.Replace(vals); err != nil {
					return err
				}
			} else if err := flagValueOf(fl).Set(vals[0]); err != nil {
				return err
			}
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
		b, _ := wordAs(commandspec.ArgBool, fl.Value.String())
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
	n, _ := wordAs(commandspec.ArgInt, fl.Value.String())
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
	return commaItems(f.comma, items, len(d.Choices) > 0)
}

// Duration is a duration flag's value (CustomFlagDuration): a Go duration
// or days and weeks ("7d", "2w"); 0 when not given.
func (f Flags) Duration(name string) time.Duration {
	d, _ := parseAge(f.String(name))
	return d
}
