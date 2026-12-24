package commandspec

import "strings"

// What an input object holds before a person gives a field of it. The server
// uses an object's default only while the object is not in the request, so the
// first field in it would drop the default whole. A person who types a field
// asked for that, and every page says so (ReplacedByFields). A field that a
// value, a lookup, a hook's default or paging fills was asked for by nobody:
// it goes over the default, which is then sent with it. The runner builds the
// request with StartObject, and the pages say what a run uses from it
// (startedBy).

// StartObject makes the input objects on the way to field argument a of c in
// vars, for a field that nobody typed, and returns the one that holds the
// field with the field's name in it. An object that is there stays; one that
// is not starts as its default: the argument's own, then that of each field.
func (l *List) StartObject(c *Command, vars map[string]any, a *Arg) (in map[string]any, name string) {
	typ, def := l.serverObject(c, a.Var)
	in, name = vars, a.Var
	for _, next := range strings.Split(a.Field, ".") {
		v, there := in[name]
		obj, isObject := v.(map[string]any)
		if !isObject {
			obj = map[string]any{}
			if d, ok := def.(map[string]any); ok && !there {
				obj = copyJSON(d).(map[string]any)
			}
			in[name] = obj
		}
		f := l.Inputs[NamedType(typ)].field(next)
		if typ, def = "", nil; f != nil {
			typ, def = f.Type, f.Default
		}
		in, name = obj, next
	}
	return in, name
}

// FillField puts v in vars for argument a, which nobody typed: a whole
// argument at its variable, a field over its objects' defaults (StartObject).
func (l *List) FillField(c *Command, vars map[string]any, a *Arg, v any) {
	if a.Field == "" {
		vars[a.Var] = v
		return
	}
	in, name := l.StartObject(c, vars, a)
	in[name] = v
}

// serverObject is the type of the input object of variable name, and the
// default the server has for it. One that the app sends is not the server's:
// it is in the request before its fields are.
func (l *List) serverObject(c *Command, name string) (typ string, def any) {
	whole := wholeOf(c, name)
	if typ = whole.Type; whole.SendDefault {
		return typ, nil
	}
	if def = ServerDefault(c, whole); (def == nil || typ == "") && c != nil {
		// A hook took the default from the help, or the object's argument:
		// the document still has both, and the server uses it.
		docType, docDef := variableOf(c.Document, name)
		if typ == "" {
			typ = docType
		}
		if def == nil {
			def = docDef
		}
	}
	return typ, def
}

// wholeOf is the argument that is the whole input object of variable name, or
// a stand-in for one that a hook took away.
func wholeOf(c *Command, name string) *Arg {
	if c != nil {
		for _, a := range c.Args {
			if a.Var == name && a.Field == "" {
				return a
			}
		}
	}
	return &Arg{Name: name, Var: name, Kind: ArgObject}
}

// copyJSON is a copy of a JSON value that shares no object or list with it.
func copyJSON(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			out[k] = copyJSON(x)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = copyJSON(x)
		}
		return out
	}
	return v
}

// How the person gave the object at a path, for startedBy.
type givenBy int

const (
	byNobody givenBy = iota
	byField          // another field of it, by its own flag
	byJSON           // JSON that gives the object without the field asked about
)

// startedBy is what a run sends for input object whole, nil for nothing, once
// the person gave the object at path that way ("" is whole itself), beside
// what the app sends on every run. The value a filled field gets is not told:
// it is there.
func (l *List) startedBy(c *Command, whole *Arg, how givenBy, path string) any {
	vars := map[string]any{}
	if d, ok := whole.sentDefault().(map[string]any); ok && how != byJSON {
		vars[whole.Var] = copyJSON(d)
	}
	if how != byNobody {
		openObjects(vars, whole.Var, path)
	}
	if c == nil {
		return vars[whole.Var]
	}
	for _, f := range c.Args {
		if f.Var == whole.Var && l.alwaysTyped(whole, f) {
			openObjects(vars, whole.Var, parentPath(f.Field))
		}
	}
	for _, f := range c.Args {
		if f.Var == whole.Var && f.Field != "" && (l.alwaysFills(f) || f.Required && f.Source != nil) {
			l.FillField(c, vars, f, filledIn{})
		}
	}
	return vars[whole.Var]
}

// holds reports whether v, an object of type typ, has its needed field at path
// as the server reads it: an object left out on the way is its default, and
// where that is none and the object may stay out, the field may too.
func (l *List) holds(typ string, v any, path string) bool {
	for {
		name, rest, nested := strings.Cut(path, ".")
		obj, _ := v.(map[string]any)
		next, there := obj[name]
		if !nested {
			return next != nil
		}
		f := l.Inputs[NamedType(typ)].field(name)
		switch {
		case f == nil:
			typ = ""
		case !there && f.Default == nil && !f.Needed():
			return true
		case !there:
			next = f.Default
			fallthrough
		default:
			typ = f.Type
		}
		v, path = next, rest
	}
}

// filledIn stands for the value of a filled field.
type filledIn struct{}

// alwaysTyped reports whether every run has the person type field f of whole:
// one that a hook or the schema requires and that nothing else gives. The
// object's default then never counts.
func (l *List) alwaysTyped(whole, f *Arg) bool {
	return f.Required && f.Field != "" && f.Source == nil && f.sentDefault() == nil && at(whole.sentDefault(), f.Field) == nil
}

// openObjects makes the object of variable name and those on the way to path
// in it, empty where they are not there: a typed field starts them so.
func openObjects(vars map[string]any, name, path string) {
	names := []string{name}
	if path != "" {
		names = append(names, strings.Split(path, ".")...)
	}
	in := vars
	for _, name := range names {
		obj, ok := in[name].(map[string]any)
		if !ok {
			obj = map[string]any{}
			in[name] = obj
		}
		in = obj
	}
}

// parentPath is the path of the object that holds the field at path, "" for
// the argument itself.
func parentPath(path string) string { return path[:max(strings.LastIndex(path, "."), 0)] }
