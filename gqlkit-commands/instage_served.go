package commands

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// The input stage's view of a call as the server acts on it (see
// instage.go for the contract), which a confirmation's condition and text
// read: the request itself is sent as given.

// asServed is a copy of a call's variables with what the server puts in
// place of what is left out: a variable's default in the document, an
// argument's (the schema's), and at every depth the default of each field
// left out of an input object that is there (List.Inputs), read as its
// type takes it. null given stays null, and an object left out gets no
// fields. whole is false when there were too many to fill in all.
func (inv *invocation) asServed(c *commandspec.Command, cl *call) (vars map[string]any, whole bool) {
	vars, _ = output.Clone(cl.vars).(map[string]any)
	if vars == nil {
		vars = map[string]any{}
	}
	types := map[string]string{}
	if q, err := parser.ParseQuery(&ast.Source{Input: cl.doc}); err == nil {
		for _, op := range q.Operations {
			for _, vd := range op.VariableDefinitions {
				types[vd.Variable] = vd.Type.String()
				if _, given := vars[vd.Variable]; !given && vd.DefaultValue != nil {
					vars[vd.Variable] = commandspec.PlainValue(vd.DefaultValue)
				}
			}
		}
	}
	// Arg.Default says the same of a list whose documents or List.Inputs do
	// not (one made by hand, or generated before they did).
	for _, a := range c.Args {
		if a.Field == "" && types[a.Var] == "" {
			types[a.Var] = a.Type
		}
		if _, ok := getVar(vars, a); ok || a.Default == nil || a.Source != nil || !parentSent(vars, a) {
			continue
		}
		setVar(vars, a, output.Clone(a.Default))
	}
	s := &serving{inv: inv}
	for _, k := range sortedKeys(vars) {
		vars[k] = s.served(types[k], vars[k], nil)
	}
	return vars, s.fillDefaults()
}

// parentSent reports whether the input object a field argument belongs to
// is in the call: the server applies no field default of one left out.
func parentSent(vars map[string]any, a *commandspec.Arg) bool {
	if a.Field == "" {
		return true
	}
	above := &commandspec.Arg{Var: a.Var}
	if i := strings.LastIndex(a.Field, "."); i > 0 {
		above.Field = a.Field[:i]
	}
	p, _ := getVar(vars, above)
	_, isObj := p.(map[string]any)
	return isObj
}

// maxDefaults is how many fields left out of a call's objects are given
// their defaults: types that hold each other by default have no end of
// them that is worth the wait. The nearest come first.
const maxDefaults = 10000

// serving fills in what the server does, the objects of a call one level
// after the other.
type serving struct {
	inv   *invocation
	todo  []sentObject
	added int
}

// sentObject is an input object of type it. within are the fields whose
// defaults it stands in, so one that holds itself ends.
type sentObject struct {
	obj    map[string]any
	it     *commandspec.InputType
	within []*commandspec.InputField
}

// served is v as the server reads it for the GraphQL type typ: one value
// where a list goes is a list of it, an ID given as a number is its text,
// and an input object is put in todo.
func (s *serving) served(typ string, v any, within []*commandspec.InputField) any {
	inner := strings.TrimSuffix(typ, "!")
	if v == nil || s.inv.isPending(v) {
		return v
	}
	if strings.HasPrefix(inner, "[") {
		items, ok := v.([]any)
		if !ok {
			items = []any{v}
		}
		for i := range items {
			items[i] = s.served(itemType(inner), items[i], within)
		}
		return items
	}
	if inner == idType {
		if n, ok := bigWhole(numberOf(v)); ok {
			return n.String()
		}
	}
	if obj, isObj := v.(map[string]any); isObj && s.inv.list.Inputs[inner] != nil {
		s.todo = append(s.todo, sentObject{obj, s.inv.list.Inputs[inner], within})
	}
	return v
}

// fillDefaults gives every object of the call the defaults of the fields left
// out of it, each read as its type takes it; false when there are more
// than maxDefaults.
func (s *serving) fillDefaults() bool {
	for len(s.todo) > 0 {
		o := s.todo[0]
		s.todo = s.todo[1:]
		for _, f := range o.it.Fields {
			x, given := o.obj[f.Name]
			switch {
			case given:
				o.obj[f.Name] = s.served(f.Type, x, o.within)
			case f.HasDefault && !slices.Contains(o.within, f):
				if s.added++; s.added > maxDefaults {
					return false
				}
				d := output.Clone(f.Default)
				if n, isNumber := bigWhole(d); isNumber && (f.Kind == commandspec.ArgInt || f.Kind == commandspec.ArgFloat) {
					d = n // past int64, kept as its digits
				}
				o.obj[f.Name] = s.served(f.Type, d, append(o.within[:len(o.within):len(o.within)], f))
			}
		}
	}
	return true
}

// numberOf is a decoded number as JSON writes it, nil for any other value.
func numberOf(v any) any {
	if n, ok := wholeNumber(v); ok {
		b, _ := json.Marshal(n)
		return json.Number(b)
	}
	if n, ok := v.(json.Number); ok {
		return n
	}
	return nil
}
