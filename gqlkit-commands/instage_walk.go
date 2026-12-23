package commands

import (
	"slices"
	"strconv"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The input stage's walk of a value over its GraphQL type (see instage.go
// for the contract). It is the one check of what a type takes: an argument
// of the type, an input object's field of it and an api graphql variable
// of it, at every list level and depth.

// typeWalk is what one walk found and leaves to its caller to report, so
// an error names every such place at once and the flag that gives it.
type typeWalk struct {
	missing []place // required fields left out, or null, with no default
	nulls   []place // null where the type takes none
}

// place is a value in a walk: how an error names it
// (input.shelves[0].label), and its field path from the argument with no
// list positions (shelves.label), which finds its flag.
type place struct {
	at    specText
	field string
	item  bool // an item of a list
}

func (p place) down(f *commandspec.InputField) place {
	return place{at: p.at.field(specText(f.Name)), field: strings.TrimPrefix(p.field+"."+f.Name, ".")}
}

func (p place) nth(i int) place { return place{at: p.at.index(i), field: p.field, item: true} }

// admitTyped admits v as a value of the GraphQL type typ ("[ShelfInput!]",
// "ID!"): each list level's items one by one (one value where a list goes
// is its one item, as GraphQL takes it), an input object of List.Inputs
// field by field, and a scalar or an enum as an argument of its kind is
// (leaf says how it is read; nil where only an input object can be). What
// is missing or null where typ takes none goes into w.
func (inv *invocation) admitTyped(w *typeWalk, leaf *commandspec.Arg, typ string, v any, p place) (any, error) {
	inner, required := strings.CutSuffix(typ, "!")
	switch {
	case v == nil:
		if required {
			w.nulls = append(w.nulls, p)
		}
		return nil, nil
	case inv.isPending(v):
		return v, nil // a dry run's stand-in, sent for no one
	case strings.HasPrefix(inner, "["):
		item := itemType(inner)
		items, ok := v.([]any)
		if !ok {
			n, err := inv.admitTyped(w, leaf, item, v, p)
			return []any{n}, err
		}
		out := make([]any, len(items))
		for i, x := range items {
			n, err := inv.admitTyped(w, leaf, item, x, p.nth(i))
			if err != nil {
				return nil, err
			}
			out[i] = n
		}
		return out, nil
	}
	if it := inv.list.Inputs[inner]; it != nil {
		return inv.admitObject(w, it, inner, v, p)
	}
	if leaf == nil || leaf.Kind == commandspec.ArgJSON {
		return asJSONText(v), nil // JSON a scalar takes as it is
	}
	a := &commandspec.Arg{Name: leaf.Name, Type: typ, Kind: leaf.Kind, Choices: leaf.Choices, Required: required}
	if s, ok := v.(string); ok {
		if err := emptySecret(a, s, inData, p.at); err != nil {
			return nil, err
		}
	}
	return inv.admitDataItem(a, v, p.at)
}

// maxFieldsNamed caps the fields an unknown-field error lists.
const maxFieldsNamed = 20

// admitObject admits the fields of one input object of type it (named
// name): every key must be one of its fields, and every required field
// must be there.
func (inv *invocation) admitObject(w *typeWalk, it *commandspec.InputType, name string, v any, p place) (any, error) {
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, usage("%s must be an input object (%s)", p.at, specText(name))
	}
	out := make(map[string]any, len(obj))
	for _, key := range sortedKeys(obj) {
		f := it.Field(key)
		if f == nil {
			names := make([]specText, 0, len(it.Fields))
			for _, x := range it.Fields {
				names = append(names, specText(x.Name))
			}
			if len(names) > maxFieldsNamed {
				names = append(names[:maxFieldsNamed], specText(strconv.Itoa(len(names)-maxFieldsNamed))+" more")
			}
			return nil, usage("%s has no field%s; %s takes %s", p.at, userWord(key), specText(name), joinedTexts(names, ", "))
		}
		if obj[key] == nil && f.Needed() {
			out[key] = nil
			continue // reported below, with the fields left out
		}
		n, err := inv.admitTyped(w, &commandspec.Arg{Name: f.Name, Kind: f.Kind, Choices: f.Choices}, f.Type, obj[key], p.down(f))
		if err != nil {
			return nil, err
		}
		out[key] = n
	}
	for _, f := range it.Fields {
		if f.Needed() && obj[f.Name] == nil {
			w.missing = append(w.missing, p.down(f))
		}
	}
	return out, nil
}

// itemType is the type of a list type's items: "Genre!" of "[Genre!]!".
func itemType(typ string) string {
	return strings.TrimSuffix(strings.TrimPrefix(strings.TrimSuffix(typ, "!"), "["), "]")
}

// listType is a list argument's type: a list made by hand may leave its
// brackets to Arg.List.
func listType(a *commandspec.Arg) string {
	if strings.HasPrefix(a.Type, "[") {
		return a.Type
	}
	return "[" + a.Type + "]"
}

// leafOf is how the innermost value of an argument is read: as Arg.Items
// says for a list of lists, else as the argument is.
func leafOf(a *commandspec.Arg) *commandspec.Arg {
	if it := a.Items; it != nil {
		return &commandspec.Arg{Name: a.Name, Kind: it.Kind, Choices: it.Choices}
	}
	return a
}

// isInput reports whether an argument is an input object of List.Inputs
// or a list of them: it is walked once the call is gathered (admitInputs),
// since field flags may still fill it.
func (inv *invocation) isInput(a *commandspec.Arg) bool {
	return inv.list.Inputs[commandspec.NamedType(a.Type)] != nil
}

// nullHere refuses the nulls a walk found in a value of its own (not a
// call's input object, whose error names a flag: checkWalk).
func (w *typeWalk) nullHere() error {
	if len(w.nulls) == 0 {
		return nil
	}
	return usage("%s", w.nullText())
}

// nullText says where null was given and that none goes there.
func (w *typeWalk) nullText() specText {
	at := make([]specText, len(w.nulls))
	items := true
	for i, p := range w.nulls {
		at[i], items = p.at, items && p.item
	}
	if items {
		return joinedTexts(capNamed(at), ", ") + " is null, and its list takes no null items"
	}
	return joinedTexts(capNamed(at), ", ") + " is null, and it takes no null"
}

// checkWalk refuses a call whose argument a holds null where its type
// takes none or lacks a required field. It names the flag to give a missing
// field with, or the one a null came from (never "give it in", which reads
// as "give the null there"): the field's own where it has one (for a null,
// where that flag gave it, in flagged), else the argument's. A null the app
// gave (a Ctx.Call variable) came from no flag.
func (inv *invocation) checkWalk(c *commandspec.Command, a *commandspec.Arg, w *typeWalk, flagged map[*commandspec.Arg]bool) error {
	flagOf := func(field string) *commandspec.Arg {
		i := slices.IndexFunc(c.Args, func(f *commandspec.Arg) bool {
			return f.Var == a.Var && f.Field == field && field != "" && f.Flag != ""
		})
		if i < 0 {
			return nil
		}
		return c.Args[i]
	}
	if len(w.nulls) > 0 {
		if f := flagOf(w.nulls[0].field); f != nil && flagged[f] {
			return usage("%s: %s; it came from %s", specText(c.Name), w.nullText(), specText(argLabel(f)))
		}
		if flagged[a] {
			return usage("%s: %s; it came from %s", specText(c.Name), w.nullText(), inv.labelOf(a))
		}
		return usage("%s: %s", specText(c.Name), w.nullText()) // the app gave it
	}
	if len(w.missing) == 0 {
		return nil
	}
	at, labels := w.missingAt(), []specText{}
	add := func(label specText) {
		if label != "" && !slices.Contains(labels, label) {
			labels = append(labels, label)
		}
	}
	for _, p := range w.missing {
		if i := slices.IndexFunc(c.Args, func(f *commandspec.Arg) bool { return f.Var == a.Var && f.Field == p.field && p.field != "" }); i >= 0 {
			add(inv.flagsFor(c.Args[i]))
		}
		if f := flagOf(p.field); f != nil {
			add(specText(argLabel(f)))
		}
	}
	it := specText("it")
	if len(at) > 1 {
		it = "them"
	}
	return usage("%s: needs %s: give %s in %s", specText(c.Name), joinedTexts(at, ", "), it, joinedTexts(append(labels, inv.labelOf(a)), " or "))
}

// missingAt names the missing fields, sorted by field, a list's by item.
func (w *typeWalk) missingAt() []specText {
	slices.SortStableFunc(w.missing, func(x, y place) int { return strings.Compare(x.field, y.field) })
	at := make([]specText, len(w.missing))
	for i, p := range w.missing {
		at[i] = p.at
	}
	return capNamed(at)
}

// maxMissingNamed caps the fields an error names; the rest are counted.
const maxMissingNamed = 10

// capNamed keeps the first maxMissingNamed places and counts the rest.
func capNamed(at []specText) []specText {
	if len(at) <= maxMissingNamed {
		return at
	}
	return append(at[:maxMissingNamed], specText(strconv.Itoa(len(at)-maxMissingNamed))+" more")
}
