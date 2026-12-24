package jqshape

import (
	"context"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/itchyny/gojq"
)

// How many values an expression gives is found by running it, over samples of
// what it reads: a list whose length changes the count is one the values come
// from, however the expression nests, joins, flattens or rebuilds them.

// Sizes of the lists of a sample: the one that is counted, the others, and
// the other whose length is tried.
const (
	countedSize = 3
	otherSize   = 2
	triedSize   = 5
)

// sampleTime is the longest an expression runs over one sample, at
// generation: as maxRun, more than one that ends takes on a busy machine.
const sampleTime = 2 * time.Second

// CountedBy are the lists of in, beside the one called counted, whose length
// changes how many values the expression gives: its rows are not those of
// counted alone. What a filter drops at some runs (select, unique, a slice, a
// branch) does not count. Where no sample can be read, they are the lists
// inside counted that the expression reads, since nothing tells.
func CountedBy(text string, in *Value, counted string) []string {
	c := &check{}
	c.expression(text, in)
	var out []string
	for _, name := range lengths(in, ".", nil) {
		if name == counted {
			continue
		}
		if changes, known := changesCount(text, in, counted, name); changes || !known && slices.Contains(c.lists, name) {
			out = append(out, name)
		}
	}
	return out
}

// changesCount runs the expression over samples that differ in the length of
// one list; known is false when none could be read.
func changesCount(text string, in *Value, counted, name string) (changes, known bool) {
	for _, b := range branches {
		code := unfiltered(text, b)
		if code == nil {
			return false, false
		}
		for _, words := range []func(int) string{
			strconv.Itoa,
			func(n int) string { return time.Unix(int64(n), 0).UTC().Format(time.RFC3339) },
			func(n int) string { return "t" + strconv.Itoa(n) },
		} {
			count := func(size int) (int, bool) {
				s := &sample{sizes: map[string]int{counted: countedSize, name: size}, words: words}
				return countOf(code, s.of(in, "."))
			}
			few, ok := count(otherSize)
			many, too := count(triedSize)
			if ok && too {
				if known = true; few != many {
					return true, true
				}
				break
			}
		}
	}
	return false, known
}

// countOf is how many values an expression gives: the items of the one list
// it gives, or its results; false when it fails.
func countOf(code *gojq.Code, v any) (int, bool) {
	ctx, stop := context.WithTimeout(context.Background(), sampleTime)
	defer stop()
	n, items := 0, -1
	for it := code.RunWithContext(ctx, v); ; {
		x, more := it.Next()
		if !more {
			break
		}
		if _, failed := x.(error); failed {
			return 0, false
		}
		if n++; n == 1 {
			if list, ok := x.([]any); ok {
				items = len(list)
			}
		}
	}
	if n == 1 && items >= 0 {
		return items, true
	}
	return n, true
}

// sample makes a value of a shape. Its texts and numbers differ, so nothing
// is grouped away.
type sample struct {
	sizes map[string]int
	words func(int) string
	n     int
}

func (s *sample) of(v *Value, path string) any {
	path = nameOr(v, path)
	s.n++
	switch size, sized := s.sizes[path]; {
	case v.Kind == List:
		if !sized {
			size = otherSize
		}
		out := make([]any, size)
		for i := range out {
			out[i] = s.of(v.Elem, path+"[]")
		}
		return out
	case v.Kind == Object:
		out := map[string]any{}
		if v.Keys == nil {
			return out
		}
		for _, k := range v.Keys() {
			if f := v.Field(k); f != nil {
				out[k] = s.of(f, under(path, k))
			}
		}
		return out
	case v.Kind == Unknown && !v.Scalar && sized:
		out := make([]any, size) // a custom scalar that holds a list
		for i := range out {
			out[i] = map[string]any{}
		}
		return out
	case v.Kind == Number:
		return s.n
	case v.Kind == Bool:
		return true
	case len(v.Enum) > 0:
		return v.Enum[0]
	}
	return s.words(s.n)
}

// lengths are the lists of a value, at every depth, and the values that may
// be one (a custom scalar).
func lengths(v *Value, path string, out []string) []string {
	path = nameOr(v, path)
	switch {
	case v.Kind == List:
		return lengths(v.Elem, path+"[]", append(out, path))
	case v.Kind == Object && v.Keys != nil:
		for _, k := range v.Keys() {
			if f := v.Field(k); f != nil {
				out = lengths(f, under(path, k), out)
			}
		}
	case v.Kind == Unknown && !v.Scalar:
		out = append(out, path)
	}
	return out
}

func nameOr(v *Value, path string) string {
	if v.Name != "" {
		return v.Name
	}
	return path
}

func under(path, field string) string {
	return strings.TrimSuffix(path, ".") + "." + field
}

// keepers stand in for jq's functions that drop values at some runs: they
// pass everything, and a group is one item. limit(1; f) is first(f).
var keepers = func() []*gojq.FuncDef {
	q, err := gojq.Parse(`def select(f): .; def unique: .; def unique_by(f): .; def group_by(f): map([.]);
		def limit(n; f): if n == 1 then first(f) else f end; .`)
	if err != nil {
		panic(err) // the text above
	}
	return q.FuncDefs
}()

// branches are the ways an if is read: its first branch, the elif ones, the
// else.
var branches = []branch{{"true", "true"}, {"false", "true"}, {"false", "false"}}

// branch is what the conditions of an if are taken for.
type branch struct{ is, elif string }

// unfiltered is an expression that keeps what it would drop at some runs:
// keepers, no slice, and every if in one branch; nil when it does not compile.
func unfiltered(text string, b branch) *gojq.Code {
	q, err := gojq.Parse(text)
	if err != nil {
		return nil
	}
	b.take(reflect.ValueOf(q))
	q.FuncDefs = append(slices.Clone(keepers), q.FuncDefs...)
	code, err := gojq.Compile(q)
	if err != nil {
		return nil
	}
	return code
}

// take changes every part of a parsed expression to read it so.
func (b branch) take(v reflect.Value) {
	always := func(text string) *gojq.Query {
		q, _ := gojq.Parse(text) // true or false
		return q
	}
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return
		}
		switch x := v.Interface().(type) {
		case *gojq.If:
			x.Cond = always(b.is)
		case *gojq.IfElif:
			x.Cond = always(b.elif)
		case *gojq.Term:
			x.SuffixList = slices.DeleteFunc(x.SuffixList, func(s *gojq.Suffix) bool { return s.Index != nil && s.Index.IsSlice })
			if x.Index != nil && x.Index.IsSlice {
				x.Type, x.Index = gojq.TermTypeIdentity, nil
			}
		}
		b.take(v.Elem())
	case reflect.Struct:
		for i := range v.NumField() {
			b.take(v.Field(i))
		}
	case reflect.Slice:
		for i := range v.Len() {
			b.take(v.Index(i))
		}
	}
}
