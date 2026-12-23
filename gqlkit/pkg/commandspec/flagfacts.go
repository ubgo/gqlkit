package commandspec

import (
	"bytes"
	"encoding/json"
	"reflect"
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

// FlagDefault is the default as the flag gives it (an Invert flag is
// false where its argument's default is true); ok is false when there is
// none, or the flag cannot give it (LeftOut).
func (a *Arg) FlagDefault() (v any, ok bool) {
	if a.Default == nil || a.Secret || a.File && !a.Switch() {
		return nil, false
	}
	yes, no, mapped := a.Sends()
	switch {
	case !mapped:
		return a.Default, true
	case reflect.DeepEqual(a.Default, yes):
		return true, true
	case reflect.DeepEqual(a.Default, no):
		return false, true
	}
	return nil, false
}

// LeftOut is the argument's default where no text of its flag means it: a
// BoolMap's third value, or the text a file argument stands for. nil when
// there is none. A secret's default is not told.
func (a *Arg) LeftOut() any {
	if _, ok := a.FlagDefault(); ok || a.Secret {
		return nil
	}
	return a.Default
}

// FalseForm is how a switch is given as false ("--replace=false"), "" for
// any other flag and for a switch that is false when it is left out and
// sends its value as it is.
func (a *Arg) FalseForm() string {
	if a.Flag == "" || a.Secret || !a.Switch() {
		return ""
	}
	if _, _, mapped := a.Sends(); !mapped && a.Default == false {
		return ""
	}
	return "--" + a.Flag + "=false"
}

// switchNote says how a switch gives each of its values: "--replace sends
// replace and --replace=false sends merge", "--archived=false for false".
func switchNote(a *Arg) string {
	form := a.FalseForm()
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

// defaultNote is the default in a flag's notes: "default 25", or "dog when
// left out" where the flag has no text for it (LeftOut).
func defaultNote(a *Arg) string {
	if v, ok := a.FlagDefault(); ok {
		if a.Kind == ArgJSON || a.Kind == ArgObject {
			return "default " + jsonText(v)
		}
		return "default " + shownValue(v)
	}
	if v := a.LeftOut(); v != nil {
		return shownValue(v) + " when left out"
	}
	return ""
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
// object is itself in Needs, or a required field flag below it sends it.
func NeedsOf(l *List, whole *Arg) []Need {
	var out []Need
	c := commandOf(l, whole)
	for _, n := range whole.Needs {
		out = append(out, Need{Field: n, When: sentWhen(c, whole, n)})
	}
	return out
}

// RequiredWhen is the optional object that makes a field's own flag
// required once it is given, by its argument name ("input.insurance", or
// "input" for an optional argument); "" for a flag that is required
// always or never.
func RequiredWhen(l *List, a *Arg) string {
	if a.Field == "" || a.Required || a.Default != nil || a.Source != nil || !strings.HasSuffix(a.Type, "!") {
		return ""
	}
	c := commandOf(l, a)
	if c == nil {
		return ""
	}
	// An object whose own argument a hook took away is sent by its field
	// flags alone; it is needed always only where one of them is Required.
	whole := &Arg{Name: a.Var, Var: a.Var}
	if i := slices.IndexFunc(c.Args, func(w *Arg) bool { return w.Var == a.Var && w.Field == "" }); i >= 0 {
		whole = c.Args[i]
	}
	if f := l.fieldAt(whole.Type, a.Field); f != nil && !f.Needed() {
		return "" // the schema has a default for it, which a hook hides
	}
	when := sentWhen(c, whole, a.Field)
	switch when {
	case "", whole.Name:
		return when
	}
	return whole.Name + "." + when
}

// sentWhen is the nearest object above a field path that is not always
// sent, "" when every one is (Need.When).
func sentWhen(c *Command, whole *Arg, path string) string {
	parts := strings.Split(path, ".")
	for i := len(parts) - 1; i > 0; i-- {
		above := strings.TrimRight(strings.Join(parts[:i], "."), "[]")
		if !slices.Contains(whole.Needs, above) && !sentByFlag(c, whole, above) {
			return above
		}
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
