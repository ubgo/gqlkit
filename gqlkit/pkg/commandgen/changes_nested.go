package commandgen

import (
	"reflect"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// inputPlaces are the fields the input objects of one command's arguments
// hold, at every depth (List.Inputs), and what changed of each. A change
// belongs to the field of a type, so it is one line however many paths of
// the JSON lead there: a filter that holds itself has no end of them. A
// list written before Inputs has none, and nothing is said.
type inputPlaces struct {
	diffs *inputDiffs
	prev  *commandspec.Command
	now   *commandspec.Command
	pairs []typePair               // in the order they are met
	paths map[typePair][]inputPath // the first ways to each
	more  map[typePair]bool        // there are more ways than paths
	field map[string]string        // an argument's name -> its field
}

// typePair is an input object type of the old list and the one that is in
// its place now.
type typePair struct{ was, now string }

// inputPath is a way to an input object: the argument, and the path from
// it ("phones[]", "" for the argument itself).
type inputPath struct {
	whole *commandspec.Arg
	path  string
}

// field is the path of a field of the object.
func (p inputPath) field(name string) string {
	if p.path == "" {
		return name
	}
	return p.path + "." + name
}

// inputDiffs compares the types of two lists, each pair once for all
// commands.
type inputDiffs struct {
	old, cur *commandspec.List
	same     bool
	known    map[typePair][]fieldDiff
}

// fieldDiff is a change of one field of an input object type.
type fieldDiff struct {
	name string
	factDiff
}

func newInputDiffs(old, cur *commandspec.List) *inputDiffs {
	return &inputDiffs{old: old, cur: cur, same: reflect.DeepEqual(old.Inputs, cur.Inputs), known: map[typePair][]fieldDiff{}}
}

// maxWays is how many ways to one type are followed: enough to name the
// first and maxAlso more, and to know that there are others.
const maxWays = maxAlso + 2

// findInputs walks the input objects of the arguments prev and now share.
// The ways to a type are met shortest first, and each type is entered
// maxWays times at most, so a type that holds itself ends.
func findInputs(d *inputDiffs, prev, now *commandspec.Command) *inputPlaces {
	n := &inputPlaces{diffs: d, prev: prev, now: now, paths: map[typePair][]inputPath{}, more: map[typePair]bool{}, field: map[string]string{}}
	if d.same {
		return n
	}
	type step struct {
		pair typePair
		at   inputPath
	}
	var todo []step
	enter := func(was, now string, at inputPath) {
		p := typePair{commandspec.NamedType(was), commandspec.NamedType(now)}
		if d.old.Inputs[p.was] == nil || d.cur.Inputs[p.now] == nil {
			return
		}
		at.path += strings.Repeat("[]", strings.Count(now, "["))
		todo = append(todo, step{p, at})
	}
	for _, a := range now.Args {
		if before := argOf(prev, a); before != nil && a.Field == "" {
			enter(before.Type, a.Type, inputPath{whole: a})
		}
	}
	for len(todo) > 0 {
		s := todo[0]
		todo = todo[1:]
		if len(n.paths[s.pair]) == maxWays {
			n.more[s.pair] = true
			continue
		}
		if n.paths[s.pair] == nil {
			n.pairs = append(n.pairs, s.pair)
		}
		n.paths[s.pair] = append(n.paths[s.pair], s.at)
		before, after := d.old.Inputs[s.pair.was], d.cur.Inputs[s.pair.now]
		for _, f := range before.Fields {
			n.field[s.at.whole.Name+"."+s.at.field(f.Name)] = s.pair.field(f.Name)
		}
		for _, f := range after.Fields {
			n.field[s.at.whole.Name+"."+s.at.field(f.Name)] = s.pair.field(f.Name)
			if prev := before.Field(f.Name); prev != nil {
				enter(prev.Type, f.Type, inputPath{whole: s.at.whole, path: s.at.field(f.Name)})
			}
		}
	}
	return n
}

// field names a field of the pair in the schema.
func (p typePair) field(name string) string { return p.was + ">" + p.now + "." + name }

// report adds what changed of the fields to set, at the places no flag of
// its own tells of it.
func (n *inputPlaces) report(set *changeSet) {
	for _, pair := range n.pairs {
		for _, d := range n.diffs.of(pair) {
			p := place{field: pair.field(d.name), more: n.more[pair]}
			for _, at := range n.paths[pair] {
				if in := wholeText(at.whole); in != "" && !n.told(at.whole.Name, at.field(d.name), d.factDiff) {
					p.names = append(p.names, spot{in: in, name: at.field(d.name)})
				}
			}
			set.addAt(p, d.factDiff)
		}
	}
}

// wholeText is how a person gives an argument whole, "" when no flag or
// word does.
func wholeText(a *commandspec.Arg) string {
	switch {
	case a.Flag == "" && a.Positional > 0:
		return commandspec.EnvName(a.Name)
	case a.Flag == "":
		return ""
	case a.Secret:
		return "--" + a.Flag + "-stdin"
	}
	return "--" + a.Flag
}

// told reports whether a flag's own line tells of a change of the field at
// path: the field's flag, or, for an object every run must hold now, the
// flag of a required field in it.
func (n *inputPlaces) told(whole, path string, d factDiff) bool {
	had, has := hasFlag(n.prev, whole, path), hasFlag(n.now, whole, path)
	switch d.what {
	case whatNumber, whatNull:
		return false // only JSON holds them
	case "removed":
		return had
	case "required":
		return has || slices.ContainsFunc(n.now.Args, func(a *commandspec.Arg) bool {
			return a.Flag != "" && a.Needed() && strings.HasPrefix(a.Name, whole+"."+path+".")
		})
	}
	return had && has
}

// hasFlag is whether a field of a whole argument has a flag of its own.
func hasFlag(c *commandspec.Command, whole, path string) bool {
	a := c.Arg(whole + "." + path)
	return a != nil && a.Flag != ""
}

// of are the changes of a pair of types.
func (d *inputDiffs) of(p typePair) []fieldDiff {
	if out, ok := d.known[p]; ok {
		return out
	}
	var out []fieldDiff
	before, after := d.old.Inputs[p.was], d.cur.Inputs[p.now]
	for _, f := range before.Fields {
		if after.Field(f.Name) == nil {
			out = append(out, fieldDiff{f.Name, factDiff{kind: ChangeFlagRemoved, what: "removed", text: "removed", breaks: true}})
		}
	}
	for _, f := range after.Fields {
		switch prev := before.Field(f.Name); {
		case prev != nil:
			for _, diff := range factDiffs(inputFacts(d.old, prev), inputFacts(d.cur, f)) {
				out = append(out, fieldDiff{f.Name, diff})
			}
		case f.Needed():
			out = append(out, fieldDiff{f.Name, factDiff{kind: ChangeRequired, what: "required", text: "added, required", breaks: true}})
		}
	}
	d.known[p] = out
	return out
}

// inputFacts reads a field's flagFacts.
func inputFacts(l *commandspec.List, f *commandspec.InputField) flagFacts {
	out := flagFacts{typ: f.Type, reads: readKind(f.Kind, f.Type), enum: f.Kind == commandspec.ArgEnum, object: l.Inputs[commandspec.NamedType(f.Type)] != nil, values: f.Choices, json: true, noEmpty: needsID(f.Type)}
	if f.Needed() {
		out.needed = always
	}
	switch {
	case f.Default != nil:
		out.def = jsonOf(f.Default)
	case f.HasDefault && l.Outputs == nil:
		out.unsaid = true // an older list says only that there is one
	}
	return out
}
