package commandgen

import (
	"encoding/json"
	"slices"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// samples are made-up answers of a mutation, as JSON: the library runs --jq over
// them before it sends, and refuses one that fits none. A program that any real
// answer satisfies must pass, so what a value may be stands in one of them: a
// Boolean as true and false, an ID as text and as number, what may be null as
// null. A custom scalar that may be anything is left out, which jq reads as
// null: the library takes a failure there for no proof.
func (g *generator) samples(c *commandspec.Command) (out []string, anyJSON bool) {
	if c.Kind != commandspec.KindMutation || ownRequest(c) || g.runnerName(c, commandspec.FlagJQ) == "" {
		return nil, false
	}
	root := g.rootOf(c)
	// An answer that is null as a whole would satisfy nearly every program.
	answer := *root.Definition.Type
	answer.NonNull = true
	for _, s := range []sampleMaker{{g: g, anyJSON: &anyJSON}, {g: g, second: true, anyJSON: &anyJSON}, {g: g, nulls: true, anyJSON: &anyJSON}} {
		v, known := s.value(&answer, root.SelectionSet, false)
		if !known {
			return nil, false
		}
		b, _ := json.Marshal(v)
		if !slices.Contains(out, string(b)) {
			out = append(out, string(b))
		}
	}
	return out, anyJSON
}

// sampleMaker makes one answer: with the first of the values something may be,
// the second, or null wherever it may stand.
type sampleMaker struct {
	g             *generator
	second, nulls bool
	// anyJSON is set where a field may be any JSON, and is left out.
	anyJSON *bool
}

// value is a made-up value; known is false where it may be any JSON. absent says
// that the field may be missing, as one of another member of a union.
func (s sampleMaker) value(t *ast.Type, set ast.SelectionSet, absent bool) (v any, known bool) {
	if s.nulls && (absent || !t.NonNull) {
		return nil, true
	}
	if t.Elem != nil {
		item, known := s.value(t.Elem, set, false)
		if !known {
			return []any{}, true
		}
		return []any{item}, true
	}
	if len(set) > 0 {
		o := map[string]any{}
		s.fields(o, set, false)
		return o, true
	}
	if values := enumValues(s.g.schema.Types[t.Name()]); len(values) > 0 {
		if s.second {
			return values[len(values)-1], true
		}
		return values[0], true
	}
	pick := func(first, second any) (any, bool) {
		if s.second {
			return second, true
		}
		return first, true
	}
	if t.Name() == "ID" {
		return pick("abc", 7)
	}
	if s.g.anyScalar(t.Name()) {
		*s.anyJSON = true
		return nil, false
	}
	switch s.g.kindOf(t.Name()) {
	case commandspec.ArgInt, commandspec.ArgFloat:
		return pick(7, 0)
	case commandspec.ArgBool:
		return pick(true, false)
	case commandspec.ArgJSON:
		*s.anyJSON = true
		return nil, false
	case commandspec.ArgTime:
		return "2026-01-31T12:00:00Z", true
	case commandspec.ArgDate:
		return "2026-01-31", true
	}
	return "abc", true
}

// fields puts the fields of a selection into o. apart says that they stand in a
// fragment, whose type the object may not have.
func (s sampleMaker) fields(o map[string]any, set ast.SelectionSet, apart bool) {
	for _, x := range set {
		switch x := x.(type) {
		case *ast.Field:
			if x.Name == typenameField {
				o[x.Alias] = "abc"
			} else if v, known := s.value(x.Definition.Type, x.SelectionSet, apart); known {
				o[x.Alias] = v
			}
		case *ast.InlineFragment:
			s.fields(o, x.SelectionSet, true)
		case *ast.FragmentSpread:
			s.fields(o, x.Definition.SelectionSet, true)
		}
	}
}
