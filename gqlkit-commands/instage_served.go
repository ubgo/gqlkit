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
// fields.
func (inv *invocation) asServed(c *commandspec.Command, cl *call) map[string]any {
	vars, _ := output.Clone(cl.vars).(map[string]any)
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
	for _, k := range sortedKeys(vars) {
		vars[k] = inv.served(types[k], vars[k], nil)
	}
	return vars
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

// served is v as the server reads it for the GraphQL type typ: one value
// where a list goes is a list of it, an ID given as a number is its text,
// and an input object has the defaults of the fields left out of it.
// within are the fields whose defaults are being filled in, so one that
// holds itself ends.
func (inv *invocation) served(typ string, v any, within []*commandspec.InputField) any {
	inner := strings.TrimSuffix(typ, "!")
	if v == nil || inv.isPending(v) {
		return v
	}
	if strings.HasPrefix(inner, "[") {
		items, ok := v.([]any)
		if !ok {
			items = []any{v}
		}
		for i := range items {
			items[i] = inv.served(itemType(inner), items[i], within)
		}
		return items
	}
	obj, isObj := v.(map[string]any)
	it := inv.list.Inputs[inner]
	switch {
	case inner == idType:
		if n, ok := bigWhole(numberOf(v)); ok {
			return n.String()
		}
	case it != nil && isObj:
		for _, f := range it.Fields {
			x, given := obj[f.Name]
			switch {
			case given:
				obj[f.Name] = inv.served(f.Type, x, within)
			case f.HasDefault && !slices.Contains(within, f):
				d := output.Clone(f.Default)
				if n, isNumber := bigWhole(d); isNumber && (f.Kind == commandspec.ArgInt || f.Kind == commandspec.ArgFloat) {
					d = n // past int64, kept as its digits
				}
				obj[f.Name] = inv.served(f.Type, d, append(within[:len(within):len(within)], f))
			}
		}
	}
	return v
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
