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
		if a.Field != "" || a.Kind != commandspec.ArgObject && len(a.Needs) == 0 {
			continue
		}
		obj, sent := vars[a.Var]
		if !sent {
			if a.Kind == commandspec.ArgObject && a.Needed() {
				return usage("%s: %s is required: give %s or its field flags", c.Name, a.Name, argLabel(a))
			}
			continue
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
	return nil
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
