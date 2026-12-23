package commands

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// checkRequired refuses a call that leaves out a required argument, a
// required input object no flag gave, or a required field only the
// object's JSON gives (Arg.Needs), naming the flag that gives it.
func checkRequired(c *commandspec.Command, vars map[string]any) error {
	for _, a := range c.Args {
		if !a.Required || a.Kind == commandspec.ArgObject {
			continue
		}
		if _, ok := getVar(vars, a); !ok {
			return usage("%s: %s is required", c.Name, argLabel(a))
		}
	}
	for _, a := range c.Args {
		if a.Field != "" || a.Kind != commandspec.ArgObject && len(a.Needs) == 0 && len(a.NonNullItems) == 0 {
			continue
		}
		obj, sent := vars[a.Var]
		if !sent {
			if a.Kind == commandspec.ArgObject && a.Needed() {
				return usage("%s: %s is required: give %s or its field flags", c.Name, a.Name, argLabel(a))
			}
			continue
		}
		if err := checkNullItems(c, a, obj); err != nil {
			return err
		}
		var missing, labels []string
		for _, p := range a.Needs {
			m := missingAt(obj, strings.Split(p, "."), a.Name)
			// A field under an optional object can have a flag of its own.
			if i := slices.IndexFunc(c.Args, func(f *commandspec.Arg) bool { return f.Var == a.Var && f.Field == p && f.Flag != "" }); i >= 0 && len(m) > 0 {
				labels = append(labels, argLabel(c.Args[i]))
			}
			missing = append(missing, m...)
		}
		if len(missing) > maxMissingNamed {
			missing = append(missing[:maxMissingNamed], fmt.Sprintf("%d more", len(missing)-maxMissingNamed))
		}
		give := strings.Join(append(labels, argLabel(a)), " or ")
		switch {
		case len(missing) == 1:
			return usage("%s: needs %s: give it in %s", c.Name, missing[0], give)
		case len(missing) > 1:
			return usage("%s: needs %s: give them in %s", c.Name, strings.Join(missing, ", "), give)
		}
	}
	return checkFieldsOfSentObjects(c, vars)
}

// maxMissingNamed caps the fields an error names; the rest are counted.
const maxMissingNamed = 10

// missingAt walks one Arg.Needs path (split at its dots; a part ends in
// [] for each list level) through v, the value at at, and returns where
// its last field is missing: in every item of a list and wherever its
// parent is sent (a parent left out is named by its own path when it is
// required), as phones[1].number.
func missingAt(v any, path []string, at string) []string {
	obj, ok := v.(map[string]any)
	if !ok || len(path) == 0 {
		return nil // not an object (a null item): the server's to check
	}
	name := strings.TrimRight(path[0], "[]")
	here := at + "." + name
	val, ok := obj[name]
	if !ok || val == nil {
		if len(path) == 1 {
			return []string{here}
		}
		return nil
	}
	type item struct {
		v  any
		at string
	}
	items := []item{{val, here}}
	for range strings.Count(path[0][len(name):], "[]") {
		var next []item
		for _, it := range items {
			l, _ := it.v.([]any)
			for i, x := range l {
				next = append(next, item{x, fmt.Sprintf("%s[%d]", it.at, i)})
			}
		}
		items = next
	}
	var out []string
	for _, it := range items {
		out = append(out, missingAt(it.v, path[1:], it.at)...)
	}
	return out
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
			give := argLabel(a)
			if w := wholeOf(c, a); w != nil {
				give += " or " + argLabel(w)
			}
			return usage("%s: needs %s: give it in %s", c.Name, a.Name, give)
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
