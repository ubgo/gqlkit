package commandspec

import (
	"bytes"
	"cmp"
	"encoding/json"
	"slices"
	"strings"
)

// What a flag is, beside the argument it fills: a hook can make the flag
// of a String argument a switch (BoolMap), or turn a Boolean around
// (Invert). The mounted flag, help, describe and llms.txt all read these
// functions, so none of them speaks of the argument's schema type where
// the person gives a flag.

// Switch reports whether the argument is given as a bool flag: --flag, or
// --flag=false.
func (a *Arg) Switch() bool {
	return a.Bool != nil || a.Invert != nil || a.Kind == ArgBool && !a.List
}

// FlagKind is the kind of the argument's flag: ArgBool for a Switch, else
// the argument's Kind.
func (a *Arg) FlagKind() string {
	if a.Switch() {
		return ArgBool
	}
	return a.Kind
}

// Sends is what a switch with a BoolMap or an Invert sends when it is
// true and when it is false; ok is false for any other argument, which
// sends what it is given.
func (a *Arg) Sends() (yes, no any, ok bool) {
	switch {
	case a.Bool != nil:
		return a.Bool.True, a.Bool.False, true
	case a.Invert != nil:
		return false, true, true
	}
	return nil, nil, false
}

// FalseForm is how a switch is given as false ("--replace=false"), "" for
// any other flag and for a switch that is false whenever it is left out
// (LeftOut) and sends its value as it is.
func FalseForm(l *List, c *Command, a *Arg) string {
	return falseForm(a, LeftOut(l, c, a))
}

func falseForm(a *Arg, defaults []Default) string {
	if a.Flag == "" || a.Secret || !a.Switch() {
		return ""
	}
	isTrue := func(d Default) bool { return d.Value != false }
	if _, _, mapped := a.Sends(); !mapped && len(defaults) > 0 && !slices.ContainsFunc(defaults, isTrue) {
		return ""
	}
	return "--" + a.Flag + "=false"
}

// switchNote says how a switch gives each of its values: "--replace sends
// replace and --replace=false sends merge", "--archived=false for false".
func switchNote(a *Arg, defaults []Default) string {
	form := falseForm(a, defaults)
	if form == "" {
		return ""
	}
	yes, no, mapped := a.Sends()
	if !mapped {
		return form + " for false"
	}
	note := "--" + a.Flag + " sends " + shownValue(yes) + " and " + form + " sends " + shownValue(no)
	if a.Invert != nil {
		note = "the opposite of " + a.Name + ": " + note
	}
	return note
}

// shownValue is a value inside a note: a plain word as it is, any other
// text quoted, and the rest as JSON.
func shownValue(v any) string {
	if s, ok := v.(string); ok && s != "" && !strings.ContainsAny(s, " \t\r\n\",;()`") {
		return s
	}
	return jsonText(v)
}

// jsonText is v as one line of JSON.
func jsonText(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return ""
	}
	return strings.TrimSpace(b.String())
}

// Need is one required field of an input object that its JSON must hold
// (Arg.Needs), and when: always, or only where the optional object above
// it is given.
type Need struct {
	Field string `json:"field"`
	// When is the nearest object above the field that may be left out, as
	// a path like Field ("auth.tls"), or the argument's name when the
	// argument itself is optional; "" when the field is always needed. A
	// Field with [] is needed in each item of that list.
	When string `json:"when,omitempty"`
}

// NeedsOf is the Needs of a whole-object or JSON argument with the
// condition of each. An object above a field is always sent when the
// object is itself in Needs, or a field below it sends it: a required
// field flag, or one the app fills on every run (alwaysSends).
func NeedsOf(l *List, whole *Arg) []Need {
	var out []Need
	c := commandOf(l, whole)
	for _, n := range whole.Needs {
		out = append(out, Need{Field: n, When: l.whenNeeded(c, whole, n)})
	}
	return out
}

// RequiredWhen is the optional object that makes a field's own flag
// required once it is given, by its argument name ("input.insurance", or
// "input" for an optional argument); "" for a flag that is required
// always (AlwaysNeeded) or never.
func RequiredWhen(l *List, a *Arg) string {
	if a.Source != nil {
		return ""
	}
	when, _ := l.neededWhen(commandOf(l, a), a)
	return when
}

// AlwaysNeeded reports whether every run needs the argument from the
// person: one the schema requires (Needed), or a required field of an
// optional object that the app sends on every run, since a default, a
// value or a lookup fills another field of it. An object that a default or a
// lookup fills with nothing given (objectFilled) is not; a secret one is
// asked for whole.
func AlwaysNeeded(l *List, a *Arg) bool {
	switch {
	case a.Source != nil:
		return false
	case a.Field == "":
		return a.Needed() && (a.Kind != ArgObject || a.Secret || !l.objectFilled(commandOf(l, a), a))
	}
	when, needed := l.neededWhen(commandOf(l, a), a)
	return needed && when == ""
}

// neededWhen says when a field of c is needed: "" on every run, else once the
// object it names is given (RequiredWhen); needed is false where the run
// never asks for it. Whether a source fills it is the caller's to ask.
func (l *List) neededWhen(c *Command, a *Arg) (when string, needed bool) {
	if a.Field == "" || a.Default != nil || !a.Required && !strings.HasSuffix(a.Type, "!") {
		return "", false
	}
	if c == nil {
		return "", a.Required
	}
	// An object whose own argument a hook took away is sent by its field
	// flags alone; it is needed always only where one of them is Required.
	whole := wholeOf(c, a.Var)
	if f := l.fieldAt(whole.Type, a.Field); !a.Required && f != nil && !f.Needed() {
		return "", false // the schema has a default for it, which a hook hides
	}
	if l.sourceGives(whole, true) {
		return whole.Name, true // what fills the object holds the field; JSON in its place may not
	}
	if a.Required && at(whole.sentDefault(), a.Field) == nil {
		return "", true
	}
	when = l.whenNeeded(c, whole, a.Field)
	if when != "" && when != whole.Name {
		when = whole.Name + "." + when
	}
	return when, true
}

// whenNeeded is the object that has to be given for its field at path to be
// needed: the nearest one not always sent (sentWhen), or the first below that
// one whose default, which holds the field, goes once a field of it is typed
// (startedBy); where the app sends the default, once JSON takes its place.
func (l *List) whenNeeded(c *Command, whole *Arg, path string) string {
	when := l.sentWhen(c, whole, path)
	if strings.Contains(path, "[") {
		return when // a list's items hold what they hold
	}
	holds := func(how givenBy, above string) bool {
		return l.holds(whole.Type, l.startedBy(c, whole, how, above), path)
	}
	parts := strings.Split(path, ".")
	from := 0
	switch when {
	case "":
		if !holds(byNobody, "") {
			return ""
		}
	case whole.Name:
	default:
		from = strings.Count(when, ".") + 1
	}
	for _, how := range []givenBy{byField, byJSON} {
		for i := from; i < len(parts); i++ {
			if above := strings.Join(parts[:i], "."); !holds(how, above) {
				return cmp.Or(above, whole.Name)
			}
		}
	}
	return whole.Name
}

// sentWhen is the nearest object above a field path that is not always
// sent, "" when every one is (Need.When).
func (l *List) sentWhen(c *Command, whole *Arg, path string) string {
	parts := strings.Split(path, ".")
	for i := len(parts) - 1; i > 0; i-- {
		above := strings.TrimRight(strings.Join(parts[:i], "."), "[]")
		if !slices.Contains(whole.Needs, above) && !sentByFlag(c, whole, above) && !l.alwaysSends(c, whole, above) {
			return above
		}
	}
	if l.alwaysSends(c, whole, "") {
		return ""
	}
	// Required on the object or on a field of it says it is always sent; a
	// non-null one without either has a default in the schema, which a hook
	// may have hidden.
	if whole.Default == nil && strings.HasSuffix(whole.Type, "!") && (whole.Required || sentByFlag(c, whole, "")) {
		return ""
	}
	return whole.Name
}

// sentByFlag reports whether a required field flag below the object at
// path ("" for the argument itself) always sends it.
func sentByFlag(c *Command, whole *Arg, path string) bool {
	return c != nil && slices.ContainsFunc(c.Args, func(f *Arg) bool {
		return f.Var == whole.Var && f.Required && f.Field != "" && (path == "" || strings.HasPrefix(f.Field, path+"."))
	})
}

// alwaysSends reports whether the app itself sends the object at path (""
// for the argument) on every run: its default holds it, or a field below it
// is filled whatever the person gives.
func (l *List) alwaysSends(c *Command, whole *Arg, path string) bool {
	v := at(whole.sentDefault(), path)
	if _, isObject := v.(map[string]any); isObject {
		return true // a list's items hold what they hold
	}
	return c != nil && slices.ContainsFunc(c.Args, func(f *Arg) bool {
		return f.Var == whole.Var && f.Field != "" && (path == "" || strings.HasPrefix(f.Field, path+".")) && l.alwaysFills(f)
	})
}

// alwaysFills reports whether the app gives an argument a value on every
// run: its default is sent, or its value has a default, or its lookup reads
// only values that have one. A value the app or a lookup may leave unset
// does not count.
func (l *List) alwaysFills(a *Arg) bool { return a.sentDefault() != nil || l.sourceGives(a, false) }

// sentDefault is the default the runner sends for an argument, or nil.
func (a *Arg) sentDefault() any {
	if !a.SendDefault {
		return nil
	}
	return a.Default
}

// at is the value at a dotted path inside an input object's JSON, nil where
// there is none; "" is the object itself.
func at(v any, path string) any {
	if path == "" {
		return v
	}
	for _, name := range strings.Split(path, ".") {
		obj, _ := v.(map[string]any)
		v = obj[name]
	}
	return v
}

// commandOf is the command an argument belongs to, or nil.
func commandOf(l *List, a *Arg) *Command {
	for _, c := range l.Commands {
		if slices.Contains(c.Args, a) {
			return c
		}
	}
	return nil
}

// needsNotes are NeedsOf in words, one note per condition: "must hold
// name, owner", "must hold auth.tls.privateKey when auth.tls is given".
func needsNotes(l *List, whole *Arg) []string {
	fields := map[string][]string{}
	var order []string
	for _, n := range NeedsOf(l, whole) {
		if fields[n.When] == nil {
			order = append(order, n.When)
		}
		fields[n.When] = append(fields[n.When], n.Field)
	}
	slices.SortStableFunc(order, func(x, y string) int { return strings.Compare(x, y) })
	var notes []string
	for _, when := range order {
		note := "must hold " + strings.Join(fields[when], ", ")
		if when != "" {
			note += " when " + when + " is given"
		}
		notes = append(notes, note)
	}
	return notes
}

// HasFieldFlags reports whether a whole-object argument's fields can be
// given by flags of their own.
func HasFieldFlags(c *Command, whole *Arg) bool {
	return c != nil && slices.ContainsFunc(c.Args, func(f *Arg) bool {
		return f.Var == whole.Var && f.Field != "" && (f.Flag != "" || f.Positional > 0 || f.Source != nil)
	})
}

// FieldFlagLevels is how deep the fields of a whole-object argument have
// flags of their own: 1 for its own fields, 2 for those of an object in it,
// 0 for none.
func FieldFlagLevels(c *Command, whole *Arg) int {
	deepest := 0
	for _, f := range c.Args {
		if f.Var == whole.Var && f.Field != "" && (f.Flag != "" || f.Positional > 0) {
			deepest = max(deepest, strings.Count(f.Field, ".")+1)
		}
	}
	return deepest
}

// DeepField is a field of an input object that a walk over nested ones
// found: its path, the type and field it is, and whether a type on the way
// holds itself and was entered again.
type DeepField struct {
	Path, Field string
	Again       bool
}

// NearestFields are the paths of the fields found, at most limit. A field
// inside a type entered again is the one above it once more: it counts only
// where that one was not found (it has a flag of its own), at its nearest.
func NearestFields(found []DeepField, limit int) []string {
	depth := func(f DeepField) int { return strings.Count(f.Path, ".") }
	nearest := map[string]int{}
	for _, f := range found {
		at := depth(f)
		if !f.Again {
			at = -1
		}
		if n, ok := nearest[f.Field]; !ok || at < n {
			nearest[f.Field] = at
		}
	}
	var out []string
	for _, f := range found {
		if len(out) < limit && (!f.Again || nearest[f.Field] == depth(f)) {
			out = append(out, f.Path)
		}
	}
	return out
}

// ConfirmInCode is what stands for a condition that is a Go function
// (Confirm.If), whose text no page can show.
const ConfirmInCode = "a condition in the app's code"

// Condition is when the question is asked: "" always, the jq expression
// of When, or ConfirmInCode for If, which wins over When.
func (c *Confirm) Condition() string {
	if c.If != nil {
		return ConfirmInCode
	}
	return c.When
}
