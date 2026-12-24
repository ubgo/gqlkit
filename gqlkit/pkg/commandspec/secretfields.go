package commandspec

import (
	"cmp"
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
)

// Where the secret fields of a selection are in its answer. The generator
// asks it of a command's own document (Command.SecretPaths) and the runner
// of the one --select writes, so both mask the same fields: a field by its
// type, never by its name alone.

// SecretField is what List.Secrets.Types says of one output field.
type SecretField struct {
	// Type is the field's GraphQL type ("[Variable!]!"), of a secret field
	// and of one that leads on to a field with the name of a secret one.
	Type string `json:"type,omitempty"`
	// By are the Secrets.Fields entries that make the field secret; none
	// for a public field that only has the name of a secret one.
	By []string `json:"by,omitempty"`
}

// SecretTypesKnown reports whether Secrets.Types speaks for every entry of
// Secrets.Fields: false for a list generated before it, and for one whose
// Fields Go code added to at run time.
func SecretTypesKnown(l *List) bool {
	return !slices.ContainsFunc(l.Secrets.Fields, func(key string) bool {
		typ, name, _ := strings.Cut(key, ".")
		return !slices.Contains(l.Secrets.Types[typ][name].By, key)
	})
}

// SecretFieldsAsked are the paths of the secret fields that a selection of
// the type typ asks for, below path, and the conditions of those that have
// one (Command.SecretPaths, SecretWhen). What Secrets.Types does not know
// (a field the server has got since) is secret by its name, on every row.
func SecretFieldsAsked(l *List, typ, path string, set ast.SelectionSet, frags ast.FragmentDefinitionList) (paths []string, when map[string]string) {
	w := secretWalk{l: l, frags: frags, when: map[string]string{}, asked: map[string][]string{}}
	w.walk([]string{typ}, path, set)
	// A condition holds only where its own field answers under its name.
	for p, field := range w.when {
		beside := keyPath(p[:strings.LastIndex(p, ".")+1] + field)
		if slices.ContainsFunc(w.asked[beside], func(name string) bool { return name != field }) {
			delete(w.when, p)
		}
	}
	return w.paths, w.when
}

// secretWalk is one SecretFieldsAsked.
type secretWalk struct {
	l     *List
	frags ast.FragmentDefinitionList
	paths []string
	when  map[string]string
	// asked are the fields asked for under each response key (keyPath).
	asked map[string][]string
}

// keyPath is a path without its list marks.
func keyPath(path string) string { return strings.ReplaceAll(path, "[]", "") }

// walk reads a selection of an object that is of every one of types: the
// type asked and those of the fragments around the selection.
func (w *secretWalk) walk(types []string, path string, set ast.SelectionSet) {
	for _, s := range set {
		switch v := s.(type) {
		case *ast.InlineFragment:
			w.walk(append(slices.Clip(types), v.TypeCondition), path, v.SelectionSet)
		case *ast.FragmentSpread:
			if f := w.frags.ForName(v.Name); f != nil {
				w.walk(append(slices.Clip(types), f.TypeCondition), path, f.SelectionSet)
			}
		case *ast.Field:
			w.field(types, path, v)
		}
	}
}

func (w *secretWalk) field(types []string, path string, v *ast.Field) {
	typ, secret, when := w.look(types, v.Name)
	p := strings.TrimSuffix(path, ".") + "." + cmp.Or(v.Alias, v.Name)
	w.asked[keyPath(p)] = append(w.asked[keyPath(p)], v.Name)
	if strings.HasPrefix(typ, "[") {
		p += "[]"
	}
	switch {
	case !secret:
	case !slices.Contains(w.paths, p):
		w.paths = append(w.paths, p)
		if when != "" {
			w.when[p] = when
		}
	case w.when[p] != when:
		// Two members of a union answer one path under different
		// conditions: masked always, since the path cannot tell them.
		delete(w.when, p)
	}
	w.walk([]string{NamedType(typ)}, p, v.SelectionSet)
}

// look is what Secrets.Types says of a field of an object that is of every
// one of types. Each speaks for all its objects, so one that calls the
// field public or gives a condition is right, whatever another says.
func (w *secretWalk) look(types []string, name string) (typ string, secret bool, when string) {
	known := false
	for _, t := range types {
		f, ok := w.l.Secrets.Types[t][name]
		if !ok {
			continue
		}
		s, c := SecretBy(w.l, f.By)
		typ, when = cmp.Or(typ, f.Type), cmp.Or(when, c)
		secret, known = s && (secret || !known), true
	}
	if !known {
		secret = slices.ContainsFunc(w.l.Secrets.Fields, func(key string) bool {
			_, field, _ := strings.Cut(key, ".")
			return strings.EqualFold(field, name)
		})
	}
	return typ, secret, when
}

// SecretBy reports whether a field that the entries by make secret is one
// in this list, and the condition they agree on ("": always secret).
func SecretBy(l *List, by []string) (secret bool, when string) {
	for _, key := range by {
		if !slices.Contains(l.Secrets.Fields, key) {
			continue
		}
		if secret && l.Secrets.When[key] != when {
			return true, ""
		}
		secret, when = true, l.Secrets.When[key]
	}
	return secret, when
}
