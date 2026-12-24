package commandspec

import (
	"maps"
	"slices"
	"sync"
)

// IsText reports whether a value of the scalar name is text and nothing
// else: String, or a custom scalar the app gave the kind ArgString, which
// List.Types says. Of a scalar with no kind the server checks what it is.
func (l *List) IsText(name string) bool {
	t := l.Types[name]
	return name == "String" || t != nil && t.Kind == ArgString
}

// TypeNamed is how a value of the enum or custom scalar name is read (its
// Kind and Choices), or nil where the list does not say. The runner reads
// a variable of a document written by hand (api graphql, a lookup) by it.
// List.Types comes first, then the first field of List.Inputs, then the
// first argument of the type.
func (l *List) TypeNamed(name string) *InputField { return l.TypesNamed()(name) }

// TypesNamed is TypeNamed for many names: it reads the list once, at the
// first name.
func (l *List) TypesNamed() func(name string) *InputField {
	index := sync.OnceValue(func() map[string]*InputField {
		types := map[string]*InputField{}
		add := func(name string, t *InputField) {
			if types[name] == nil {
				types[name] = t
			}
		}
		for _, in := range slices.Sorted(maps.Keys(l.Inputs)) {
			for _, f := range l.Inputs[in].Fields {
				add(NamedType(f.Type), f)
			}
		}
		for _, c := range l.Commands {
			for _, a := range c.Args {
				if a.Items != nil {
					add(NamedType(a.Items.Type), a.Items)
					continue
				}
				name := NamedType(a.Type)
				add(name, &InputField{Name: a.Name, Type: name, Kind: a.Kind, Choices: a.Choices})
			}
		}
		return types
	})
	return func(name string) *InputField {
		if t := l.Types[name]; t != nil {
			return t
		}
		return index()[name]
	}
}
