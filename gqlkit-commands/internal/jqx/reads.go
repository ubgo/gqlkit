package jqx

import (
	"slices"

	"github.com/itchyny/gojq"
)

// MayRead reports whether an expression over an object may read what stands
// at one of the paths (names of fields), itself, a part of it or what holds
// it. It follows paths, pipes and operators; whatever it does not follow (a
// function's input, an iteration, a variable's definition) counts as reading
// all there is, so false is certain.
func MayRead(expr string, paths [][]string) bool {
	q, err := gojq.Parse(expr)
	if err != nil {
		return true
	}
	r := &reader{paths: paths}
	if at := r.query(q, &place{}); at != nil {
		r.read(at)
	}
	return r.found
}

// place is where in the input a value stands; nil is a value the expression
// made.
type place struct{ path []string }

type reader struct {
	paths [][]string
	found bool
}

// read notes that the value at a place is looked at.
func (r *reader) read(at *place) {
	if at == nil {
		return
	}
	for _, p := range r.paths {
		n := min(len(p), len(at.path))
		r.found = r.found || slices.Equal(p[:n], at.path[:n])
	}
}

// query reads q over the value at in, and gives the place it leads to where
// it is no more than a path; that one is not read yet.
func (r *reader) query(q *gojq.Query, in *place) *place {
	switch {
	case q == nil:
		return nil
	case len(q.FuncDefs) > 0 || len(q.Patterns) > 0:
		r.read(&place{})
		return nil
	case q.Term != nil:
		return r.term(q.Term, in)
	case q.Op == gojq.OpPipe:
		return r.query(q.Right, r.query(q.Left, in))
	}
	r.read(r.query(q.Left, in))
	r.read(r.query(q.Right, in))
	return nil
}

func (r *reader) term(t *gojq.Term, in *place) *place {
	at, all := (*place)(nil), false
	switch t.Type {
	case gojq.TermTypeIdentity:
		at = in
	case gojq.TermTypeIndex:
		at, all = r.index(t.Index, in)
	case gojq.TermTypeQuery:
		at = r.query(t.Query, in)
	case gojq.TermTypeNull, gojq.TermTypeTrue, gojq.TermTypeFalse, gojq.TermTypeNumber:
	case gojq.TermTypeString:
		all = len(t.Str.Queries) > 0
	case gojq.TermTypeFunc:
		// Without arguments it reads its input, and nothing else.
		if all = len(t.Func.Args) > 0 || t.Func.Name[0] == '$'; !all {
			r.read(in)
		}
	default:
		all = true
	}
	for _, s := range t.SuffixList {
		if s.Index == nil {
			if s.Iter {
				r.read(at)
				at = nil
			}
			continue
		}
		var more bool
		at, more = r.index(s.Index, at)
		all = all || more
	}
	if all {
		r.read(&place{})
		return nil
	}
	return at
}

// index is the place of a field of the value at in; all says that it is not
// one spelled out.
func (r *reader) index(x *gojq.Index, in *place) (at *place, all bool) {
	name := x.Name
	if x.Str != nil && len(x.Str.Queries) == 0 {
		name = x.Str.Str
	}
	switch {
	case name == "" || x.Start != nil || x.End != nil || x.IsSlice:
		return nil, true
	case in == nil:
		return nil, false
	}
	return &place{append(slices.Clone(in.path), name)}, false
}
