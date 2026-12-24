package commandspec

import (
	"reflect"
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// What a run uses for an argument that is left out. For a field of an input
// object that is not one value: the server takes the default of the nearest
// object that is not in the request, so `opts: Opts = {days: 0}` gives days
// 0 until another field of opts is given, and from then on the 30 of
// `days: Int = 30`. Help, describe, llms.txt and the generator's Changes
// all read LeftOut, so none of them tells a default the run does not use.

// Default is what a run uses for an argument that is left out.
type Default struct {
	// When is the object that must be given, by another of its fields or as
	// JSON, for this default to count ("opts", "input.auth"); "" for the
	// first, which counts until then.
	When string
	// Value is the default as the argument's flag gives it (an Invert flag
	// is false where its argument is true); with NoFlag, the argument's
	// value that no text of the flag means: a BoolMap's third value, or the
	// text a file argument stands for.
	Value  any
	NoFlag bool
	// None: the server gets no value and has no default for it.
	None bool
	// ByJSON: only JSON that gives When without the field makes it count.
	// The app sends a default for the object, which a field flag adds to and
	// JSON replaces.
	ByJSON bool

	json bool // the flag takes JSON: a text shows in quotes
}

// text is a default inside a note: 25, ASC, {"days":0}, none.
func (d Default) text() string {
	switch {
	case d.None:
		return "none"
	case d.json && !d.NoFlag:
		return jsonText(d.Value)
	}
	return shownValue(d.Value)
}

// LeftOut are the defaults of an argument of c, each from the moment its
// object is given; nil when there is none to tell (a secret's never is).
// Those no run can meet are left out: the default of an object with a field
// that every run has the person type is never used.
func LeftOut(l *List, c *Command, a *Arg) []Default {
	switch {
	case a.Secret, l.sourceGives(a, a.SendDefault):
		return nil // a value or a lookup comes before the default
	case a.Field != "" && !a.SendDefault && c != nil:
		return l.fieldDefaults(c, a)
	case ServerDefault(c, a) == nil:
		return nil
	case a.Kind == ArgObject && a.Field == "" && !a.SendDefault && c != nil && slices.ContainsFunc(c.Args, func(f *Arg) bool { return f.Var == a.Var && l.alwaysTyped(a, f) }):
		return nil
	}
	return []Default{a.asFlag(ServerDefault(c, a))}
}

// ServerDefault is the default a run without a whole argument uses: its
// own, which the app sends or the schema has, unless c's document gives the
// variable another one, as a document a hook wrote may. The document's
// counts before the schema's, null too (nil: none is used).
func ServerDefault(c *Command, a *Arg) any {
	if c == nil || a.Field != "" || a.SendDefault || a.Default == nil {
		return a.Default
	}
	if def, has := DocumentDefault(c.Document, a.Var); has {
		return def
	}
	return a.Default
}

// ReplacedByFields reports whether a whole object's default is the server's
// and goes, all of it, with the first field flag given: the run then sends
// an object with that field alone. A default a hook set is sent, and the
// field flags change it. A field that nobody typed changes neither
// (StartObject).
func ReplacedByFields(l *List, c *Command, whole *Arg) bool {
	return whole.Kind == ArgObject && whole.Field == "" && !whole.SendDefault && HasFieldFlags(c, whole) && len(LeftOut(l, c, whole)) > 0
}

// asFlag is a value of the argument as its flag gives it.
func (a *Arg) asFlag(v any) Default {
	yes, no, mapped := a.Sends()
	switch {
	case a.File && !a.Switch():
	case !mapped || v == nil:
		return Default{Value: v, json: a.Kind == ArgJSON || a.Kind == ArgObject}
	case reflect.DeepEqual(v, yes):
		return Default{Value: true}
	case reflect.DeepEqual(v, no):
		return Default{Value: false}
	}
	return Default{Value: v, NoFlag: true}
}

// fieldPath is where a field stands: the names on the way to it from its
// argument, and the type of the object that holds each.
type fieldPath struct {
	arg   *Arg
	names []string
	types []*InputType
}

// fieldDefaults are LeftOut of a field: from the argument's own default down
// to the field's.
func (l *List) fieldDefaults(c *Command, a *Arg) []Default {
	whole := wholeOf(c, a.Var)
	p, own := l.pathOf(c, a)
	var f *InputField
	above := own != nil // an object above the field has a default
	for i, name := range p.names {
		if f = p.types[i].field(name); f != nil {
			above = above || i < len(p.names)-1 && f.Default != nil
		}
	}
	switch {
	case a.Default == nil && (!above || f != nil && f.Default != nil):
		return nil // none, or one of the schema's that a hook took from the help
	case !above:
		return []Default{a.asFlag(a.Default)}
	}
	return p.told(p.steps(l, c, whole, own), own != nil)
}

// pathOf is the way to field argument a, and the default of its argument.
func (l *List) pathOf(c *Command, a *Arg) (p fieldPath, own any) {
	typ, own := l.serverObject(c, a.Var)
	if whole := wholeOf(c, a.Var); whole.SendDefault {
		own = whole.Default
	}
	p = fieldPath{arg: a, names: strings.Split(a.Field, ".")}
	for i, name := range p.names {
		p.types = append(p.types, l.Inputs[NamedType(typ)])
		if f := p.types[i].field(name); f != nil {
			typ = f.Type
		} else {
			typ = ""
		}
	}
	return p, own
}

// mayLack reports whether a run may have no value for field argument a, given
// nothing or another field of an object above it: neither its default nor
// that of the object holds it then.
func (l *List) mayLack(c *Command, a *Arg) bool {
	whole := wholeOf(c, a.Var)
	p, own := l.pathOf(c, a)
	steps := p.steps(l, c, whole, own)
	if AlwaysNeeded(l, whole) {
		steps = steps[1:] // no run leaves the object out
	}
	return slices.ContainsFunc(steps, func(s step) bool { return !s.there || s.d.None || s.d.Value == nil })
}

// step is what the server uses for a field left out once the object when is
// in the request. there is false where nothing gives an object that could
// hold the field.
type step struct {
	when  string
	d     Default
	there bool
}

// steps are a field's, the object nearest to the root first: a run with
// nothing given, then with another field of each object above it, then with
// that object as JSON. Each is what the run sends then (startedBy).
func (p fieldPath) steps(l *List, c *Command, whole *Arg, own any) []step {
	path := func(i int) string { return strings.Join(p.names[:i], ".") }
	when := func(i int) string { return strings.TrimSuffix(p.arg.Var+"."+path(i), ".") }
	bare := l.startedBy(c, whole, byNobody, "")
	if bare == nil {
		bare = own // nothing is sent: the server has its default
	}
	out := []step{p.in("", bare)}
	for i := range p.names {
		out = append(out, p.in(when(i), l.startedBy(c, whole, byField, path(i))))
	}
	if whole.sentDefault() != nil && whole.Flag != "" {
		for i := range p.names {
			s := p.in(when(i), l.startedBy(c, whole, byJSON, path(i)))
			s.d.ByJSON = true
			out = append(out, s)
		}
	}
	return out
}

// in is the step where v is what the argument is.
func (p fieldPath) in(when string, v any) step {
	for i := range p.names {
		obj, isObject := v.(map[string]any)
		if !isObject {
			return step{when: when, d: Default{None: true}}
		}
		f := p.types[i].field(p.names[i])
		next, given := obj[p.names[i]]
		switch {
		case given:
		case i < len(p.names)-1:
			if f != nil {
				next = f.Default
			}
		case p.arg.Default == nil && (f == nil || !f.HasDefault):
			return step{when: when, d: Default{None: true}, there: true}
		default:
			next = p.arg.Default
		}
		v = next
	}
	return step{when: when, d: p.arg.asFlag(likeType(p.arg, v)), there: true}
}

// told are the steps that tell something: each that differs from the one
// before. Where the argument has no default of its own (own), a field's
// counts once its object is given, as every page says of all of them.
func (p fieldPath) told(steps []step, own bool) []Default {
	var out []Default
	value := false
	last := Default{}
	for i, s := range steps {
		switch {
		case !s.there && len(out) == 0 && !own:
			continue
		case s.d.None && len(out) > 0 && strings.HasSuffix(p.arg.Type, "!"):
			continue // the run is refused: RequiredWhen says so
		}
		same := s.d
		same.ByJSON = false
		if len(out) > 0 && reflect.DeepEqual(last, same) {
			continue
		}
		if last, value = same, value || !s.d.None; len(out) > 0 {
			s.d.When = steps[i].when
		}
		out = append(out, s.d)
	}
	if !value {
		return nil
	}
	return out
}

// field is Field of a type an older list does not hold.
func (t *InputType) field(name string) *InputField {
	if t == nil {
		return nil
	}
	return t.Field(name)
}

// likeType is a value written in an object's default as the server reads it
// for the argument: one value of a list type is a list of it, and a number
// given for an ID its text, unless the field's own default is told as a
// number too.
func likeType(a *Arg, v any) any {
	if v == nil {
		return nil
	}
	if _, isList := v.([]any); a.List && !isList {
		return []any{v}
	}
	if _, isText := v.(string); !a.List && !isText && NamedType(a.Type) == "ID" {
		if _, number := a.Default.(string); a.Default == nil || number {
			return jsonText(v)
		}
	}
	return v
}

// variableOf is the type and the default of a document's variable, "" and
// nil for none. A document without a default is not parsed: every command of
// a big list is asked at each run.
func variableOf(doc, name string) (typ string, def any) {
	_, rest, found := strings.Cut(doc, "$"+name+":")
	if !found {
		return "", nil
	}
	end := strings.IndexFunc(rest, func(r rune) bool { return r > 0x7f || !isNameChar(byte(r)) && !strings.ContainsRune("[]! ", r) })
	if end < 0 {
		return "", nil
	}
	typ = strings.TrimSpace(rest[:end])
	if i := strings.IndexByte(typ, ' '); i >= 0 {
		typ = typ[:i]
	}
	if rest[end] != '=' {
		return typ, nil
	}
	if vd := variable(doc, name); vd != nil {
		return vd.Type.String(), PlainValue(vd.DefaultValue)
	}
	return typ, nil
}

// DocumentDefault is the default a document gives its variable name; has is
// false where it gives none. null is one: the server then uses no other.
func DocumentDefault(doc, name string) (def any, has bool) {
	if !strings.Contains(doc, "=") {
		return nil, false // as variableOf: most have none
	}
	vd := variable(doc, name)
	if vd == nil || vd.DefaultValue == nil {
		return nil, false
	}
	return PlainValue(vd.DefaultValue), true
}

// variable is a document's definition of the variable name, or nil.
func variable(doc, name string) *ast.VariableDefinition {
	q, err := parser.ParseQuery(&ast.Source{Input: doc})
	if err != nil {
		return nil
	}
	for _, op := range q.Operations {
		if vd := op.VariableDefinitions.ForName(name); vd != nil {
			return vd
		}
	}
	return nil
}

// defaultNote is the defaults of an argument in its flag's notes: "default
// 25", "default 0, or 30 once another field of opts is given", or "dog when
// left out" where the flag has no text for it.
func defaultNote(l *List, c *Command, a *Arg, defaults []Default) string {
	text := DefaultText(defaults)
	if ReplacedByFields(l, c, a) {
		text += ", which any field flag replaces"
	}
	return text
}

// DefaultText is defaults in words, "" for none.
func DefaultText(defaults []Default) string {
	texts := make([]string, len(defaults))
	for i, d := range defaults {
		texts[i] = d.Text()
	}
	return strings.Join(texts, ", or ")
}

// Text is a default in words: "default 25", "dog when left out", "30 once
// another field of opts is given".
func (d Default) Text() string {
	switch {
	case d.ByJSON:
		return d.text() + " once JSON gives " + d.When + " without it"
	case d.When != "":
		return d.text() + " once another field of " + d.When + " is given"
	case d.None:
		return "no default"
	case d.NoFlag:
		return d.text() + " when left out"
	}
	return "default " + d.text()
}
