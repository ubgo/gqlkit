package commandspec

import (
	"regexp"
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// Which values a run of a command may read. The generator gives a command
// the flags of these and no others, and the runner plans its lookups with
// the same names, so a flag that is taken is one something can read.

// jqVariable is a variable in a jq expression.
var jqVariable = regexp.MustCompile(`\$([A-Za-z_]\w*)`)

// LookupReads are the values a lookup's document has a variable for, needed or
// not, then those its pick reads. One that does not parse reads none.
func (l *List) LookupReads(doc, pick string) []string {
	var names []string
	add := func(name string) {
		if l.Values[name] != nil && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	if strings.Contains(doc, "$") {
		if q, err := parser.ParseQuery(&ast.Source{Input: doc}); err == nil {
			for _, op := range q.Operations {
				for _, vd := range op.VariableDefinitions {
					add(vd.Variable)
				}
			}
		}
	}
	for _, m := range jqVariable.FindAllStringSubmatch(pick, -1) {
		add(m[1])
	}
	return names
}

// FallbackReads are the values that looking up the value called name may
// read. A Default stands before the Fallback, which is then never sent.
func (l *List) FallbackReads(name string) []string {
	v := l.Values[name]
	if v == nil || v.Fallback == nil || v.Default != nil {
		return nil
	}
	return l.LookupReads(v.Fallback.Query, v.Fallback.Pick)
}

// SourceReads are the values argument a's source may read, needed or not: the
// one that fills it, or those its lookup Uses or has a variable for.
func (l *List) SourceReads(a *Arg) []string {
	switch {
	case a == nil || a.Source == nil:
		return nil
	case a.Source.Value != "":
		return []string{a.Source.Value}
	}
	b := l.Arguments[a.Source.Resolve]
	if b == nil || b.Resolve == nil {
		return nil
	}
	return append(slices.Clone(b.Resolve.Uses), l.LookupReads(b.Resolve.Query, "")...)
}

// ValuesBehind are names and the values their fallbacks may read, in turn.
func (l *List) ValuesBehind(names ...string) []string {
	var out []string
	for open := slices.Clone(names); len(open) > 0; open = open[1:] {
		if name := open[0]; l.Values[name] != nil && !slices.Contains(out, name) {
			out = append(out, name)
			open = append(open, l.FallbackReads(name)...)
		}
	}
	return out
}

// ValuesUsed are the values that a run of command c may read to fill its
// arguments.
func (l *List) ValuesUsed(c *Command) []string {
	var names []string
	for _, a := range c.Args {
		names = append(names, l.SourceReads(a)...)
	}
	return l.ValuesBehind(names...)
}
