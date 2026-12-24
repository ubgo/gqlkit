package commandspec

import (
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// CommandFacts is a command as the functions that say something of one of
// its arguments read it: ArgNotes, LeftOut, FlagNeeded, NeedsOf. What an
// argument has to ask of all the others (which object it is a field of, what
// the app sends of that object, what the document says) is worked out once
// for the command, not once for each argument: FactsOf comes before a loop
// over the arguments, never inside it. It must not outlive a change of the
// command or the list, and one goroutine uses it.
type CommandFacts struct {
	*Command // nil for an argument of no command
	list     *List
	objects  map[string]*objectFacts // by variable
	needs    map[*Arg]map[string]bool
	inputs   InputFields
	starts   map[started]any         // startedBy
	vars     map[string]documentVar  // nil until asked for
	byValue  map[string][]sourceNeed // nil until asked for
	uses     map[string]*valueUse    // nil until asked for (valueUses)
	named    func(name string) *InputField
}

// objectFacts is what the arguments of one variable say together.
type objectFacts struct {
	whole  *Arg   // the argument itself, nil where a hook took it away
	fields []*Arg // its fields that are arguments of their own
	byPath map[string]*Arg
	// byFlag and byApp are the objects ("" for the argument itself) that a
	// required field below them, or one the app fills on every run, always
	// sends. byApp is nil until asked for.
	byFlag, byApp map[string]bool
}

// FactsOf are the facts of c, a command of l; nil for an argument that is in
// no command.
func FactsOf(l *List, c *Command) *CommandFacts {
	f := &CommandFacts{Command: c, list: l, objects: map[string]*objectFacts{}, needs: map[*Arg]map[string]bool{}, inputs: InputFields{}, starts: map[started]any{}}
	if c == nil {
		return f
	}
	for _, a := range c.Args {
		o := f.objects[a.Var]
		if o == nil {
			o = &objectFacts{byPath: map[string]*Arg{}, byFlag: map[string]bool{}}
			f.objects[a.Var] = o
		}
		switch {
		case a.Field != "":
			o.fields = append(o.fields, a)
			if o.byPath[a.Field] == nil {
				o.byPath[a.Field] = a
			}
			if a.Required {
				addAbove(o.byFlag, a.Field)
			}
		case o.whole == nil:
			o.whole = a
		}
	}
	return f
}

// addAbove adds the paths of the objects above a field.
func addAbove(objects map[string]bool, field string) {
	for path := field; path != ""; {
		path = path[:max(strings.LastIndex(path, "."), 0)]
		objects[path] = true
	}
}

// object is what the command's arguments of a variable say.
func (f *CommandFacts) object(variable string) *objectFacts {
	if o := f.objects[variable]; o != nil {
		return o
	}
	return &objectFacts{}
}

// WholeOf is the argument of a variable that is given whole, nil where a hook
// took it away.
func (f *CommandFacts) WholeOf(variable string) *Arg { return f.object(variable).whole }

// FieldsOf are the arguments that are fields of a variable's input object.
func (f *CommandFacts) FieldsOf(variable string) []*Arg { return f.object(variable).fields }

// FieldAt is the argument that is the field at path of a variable's input
// object, or nil.
func (f *CommandFacts) FieldAt(variable, path string) *Arg { return f.object(variable).byPath[path] }

// wholeOf is the argument a field belongs to: one without a type where a
// hook took it away.
func (f *CommandFacts) wholeOf(a *Arg) *Arg {
	if whole := f.object(a.Var).whole; whole != nil {
		return whole
	}
	return &Arg{Name: a.Var, Var: a.Var, Kind: ArgObject}
}

// sentByApp reports whether a field below the object at path is filled
// whatever the person gives (alwaysFills).
func (f *CommandFacts) sentByApp(whole *Arg, path string) bool {
	o := f.object(whole.Var)
	if o.byApp == nil {
		o.byApp = map[string]bool{}
		for _, a := range o.fields {
			if f.list.alwaysFills(a) {
				addAbove(o.byApp, a.Field)
			}
		}
	}
	return o.byApp[path]
}

// needsField reports whether a whole object's Needs has a field.
func (f *CommandFacts) needsField(whole *Arg, field string) bool {
	set, ok := f.needs[whole]
	if !ok {
		set = make(map[string]bool, len(whole.Needs))
		for _, n := range whole.Needs {
			set[n] = true
		}
		f.needs[whole] = set
	}
	return set[field]
}

// variable is the type and the default of a variable of the document, ""
// and nil for none; has is false where the document gives no default, which
// null is one of.
func (f *CommandFacts) variable(name string) (typ string, def any, has bool) {
	if f.vars == nil {
		f.vars = map[string]documentVar{}
		if f.Command != nil {
			f.vars = documentVars(f.Document)
		}
	}
	v := f.vars[name]
	return v.typ, v.def, v.has
}

// documentVar is a variable that a document defines.
type documentVar struct {
	typ string
	def any
	has bool // def is its default, nil for null
}

// documentVars are a document's variables by name. A document without a
// default is not parsed: every command of a big list is asked at each run.
func documentVars(doc string) map[string]documentVar {
	vars := map[string]documentVar{}
	if strings.Contains(doc, "=") {
		if q, err := parser.ParseQuery(&ast.Source{Input: doc}); err == nil {
			for _, op := range q.Operations {
				for _, vd := range op.VariableDefinitions {
					if _, ok := vars[vd.Variable]; !ok {
						vars[vd.Variable] = documentVar{typ: vd.Type.String(), def: PlainValue(vd.DefaultValue), has: vd.DefaultValue != nil}
					}
				}
			}
			return vars
		}
	}
	for _, rest := range strings.Split(doc, "$")[1:] {
		name, typ, defined := strings.Cut(rest, ":")
		if _, ok := vars[name]; ok || !defined || strings.ContainsFunc(name, func(r rune) bool { return r > 0x7f || !isNameChar(byte(r)) }) {
			continue
		}
		typ = strings.TrimLeft(typ, " ")
		if end := strings.IndexFunc(typ, func(r rune) bool { return r > 0x7f || !isNameChar(byte(r)) && !strings.ContainsRune("[]!", r) }); end >= 0 {
			vars[name] = documentVar{typ: typ[:end]}
		}
	}
	return vars
}

// sourceNeed is an argument whose source lacks a value, and when a run needs it
// (SourceNeeded).
type sourceNeed struct {
	arg    *Arg
	when   string
	needed bool
}

// lacking are the arguments of the command whose sources lack the value.
func (f *CommandFacts) lacking(value string) []sourceNeed {
	if f.byValue == nil {
		f.byValue = map[string][]sourceNeed{}
		for _, a := range f.Args {
			if a.Source == nil {
				continue
			}
			need := sourceNeed{arg: a}
			need.when, need.needed = SourceNeeded(f, a)
			for _, name := range f.list.lacks(a, true) {
				f.byValue[name] = append(f.byValue[name], need)
			}
		}
	}
	return f.byValue[value]
}

// DocumentDefaults are the defaults a document gives its variables, by name;
// null is one: the server then uses no other.
func DocumentDefaults(doc string) map[string]any {
	out := map[string]any{}
	for name, v := range documentVars(doc) {
		if v.has {
			out[name] = v.def
		}
	}
	return out
}

// InputFields are the fields of input types by name, each type read once.
type InputFields map[*InputType]map[string]*InputField

// Field is the field of t with the given name, nil for none and for a type
// that a list does not hold.
func (in InputFields) Field(t *InputType, name string) *InputField {
	if t == nil {
		return nil
	}
	fields, ok := in[t]
	if !ok {
		fields = make(map[string]*InputField, len(t.Fields))
		for _, f := range t.Fields {
			if fields[f.Name] == nil {
				fields[f.Name] = f
			}
		}
		in[t] = fields
	}
	return fields[name]
}

// fieldAt is the input field at a dotted path of the input object type typ,
// nil where List.Inputs does not say.
func (f *CommandFacts) fieldAt(typ, path string) *InputField {
	var in *InputField
	for _, name := range strings.Split(path, ".") {
		if in = f.inputs.Field(f.list.Inputs[NamedType(typ)], name); in == nil {
			return nil
		}
		typ = in.Type
	}
	return in
}
