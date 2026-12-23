package commands

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"text/template/parse"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// rowShape is the one shape model of the output stage's check (misfit):
// what a request's document says the value a format prints holds, read
// before the request is sent (a format that cannot print it is refused
// then, so a mutation never runs only to fail at the printing), or the
// shape of a value in hand (valueShape: an answer, a c.Print value, a
// --jq result), read before it is written.
type rowShape struct {
	known  bool // false: something the document does not say (a fragment the reader cannot follow)
	list   bool // the printed value is a list of rows
	scalar bool // a row is a plain value
	nested bool // a row is a list itself ([[Todo]])
	// fields are a row's response names; true for a plain (leaf) one.
	fields map[string]bool
	// set is the row's selection, to walk a path further.
	set   ast.SelectionSet
	frags ast.FragmentDefinitionList
	// held: the shape of a value in hand (value), not of a document;
	// records says a document selected its objects (output.Options).
	held    bool
	value   any
	records bool
	// mask is the text of a masked secret in value.
	mask string
}

// simplePath is a path of field names (".a.b"); elementItems one field of
// each element of a list ("[.edges[].node]").
var (
	simplePath   = regexp.MustCompile(`^(\.[A-Za-z_][A-Za-z0-9_]*)+$`)
	elementItems = regexp.MustCompile(`^\[((?:\.[A-Za-z_][A-Za-z0-9_]*)+)\[\]((?:\.[A-Za-z_][A-Za-z0-9_]*)+)\]$`)
)

// printedShape is the shape of what c's formats print for the document:
// the root field's value (a page's items for a paged command), or for api
// graphql (c nil) the data object.
func printedShape(c *commandspec.Command, doc string) rowShape {
	q, err := parser.ParseQuery(&ast.Source{Input: doc})
	if err != nil || len(q.Operations) != 1 {
		return rowShape{}
	}
	root := rowShape{known: true, set: q.Operations[0].SelectionSet, frags: q.Fragments}
	root.fields, root.known = root.read(root.set)
	if c == nil {
		return root
	}
	sh, missing := root.at("." + c.Field)
	if missing {
		return rowShape{}
	}
	if c.Paging != nil {
		if sh, missing = sh.at(c.Paging.Items); missing {
			return rowShape{}
		}
		sh.list = true
		return sh
	}
	typ := strings.ReplaceAll(c.Returns, "!", "")
	depth := strings.Count(typ, "[")
	sh.list, sh.nested = c.List || depth > 0, depth > 1
	if !sh.known {
		// A leaf: the command's type says whether it is a plain value; a
		// custom scalar may hold anything.
		sh.scalar = varKinds[strings.Trim(typ, "[]")] != "" && !sh.nested
		sh.known = sh.scalar || sh.nested
	}
	return sh
}

// read is the response names of a selection, its fragments' in place;
// known is false for a fragment the document lacks.
func (s rowShape) read(set ast.SelectionSet) (map[string]bool, bool) {
	out := map[string]bool{}
	known := eachField(set, s.frags, func(f *ast.Field) {
		out[responseKey(f)] = out[responseKey(f)] || len(f.SelectionSet) == 0
	})
	if !known {
		return nil, false
	}
	return out, true
}

// child is the selection of one response name, fragments followed: the
// fields of every place that asks for it, merged.
func (s rowShape) child(set ast.SelectionSet, name string) (inner ast.SelectionSet, found bool) {
	eachField(set, s.frags, func(f *ast.Field) {
		if responseKey(f) == name {
			inner, found = append(inner, f.SelectionSet...), true
		}
	})
	return inner, found
}

// at is the shape at a path of the value (field names, or one field of
// each element of a list); unknown for any other jq path, and for a leaf,
// since a custom scalar may hold anything. missing says the value has no
// such field. "" and "." are the value itself, and a path over a list
// reads the list (output.Items).
func (s rowShape) at(path string) (sh rowShape, missing bool) {
	if !s.known || path == "" || path == "." || s.list && (simplePath.MatchString(path) || elementItems.MatchString(path)) {
		return s, false
	}
	list, each := path, ""
	if m := elementItems.FindStringSubmatch(path); m != nil {
		list, each = m[1], m[2]
	} else if !simplePath.MatchString(path) {
		return rowShape{}, false
	}
	if s.held {
		return s.heldAt(path, strings.Split(list[1:], "."), each)
	}
	set := s.set
	for _, n := range strings.Split((list + each)[1:], ".") {
		next, ok := s.child(set, n)
		switch {
		case !ok:
			return rowShape{}, true
		case len(next) == 0:
			return rowShape{}, false
		}
		set = next
	}
	out := rowShape{known: true, set: set, frags: s.frags}
	out.fields, out.known = out.read(set)
	return out, false
}

// lacks reports whether the rows have no field at a path of field names
// ("owner.name"): a name none of the rows' objects has. What a leaf holds
// is not known.
func (s rowShape) lacks(path string) bool {
	set := s.set
	for _, n := range strings.Split(strings.TrimPrefix(path, "."), ".") {
		next, ok := s.child(set, n)
		if !ok {
			return true
		}
		if len(next) == 0 {
			return false
		}
		set = next
	}
	return false
}

// fieldsPath is the path of field names a key, value, line or column path
// reads ("owner.name"): a path of names (".owner.name"), or a bare name
// where bare names are fields (a key-value format's Key and Value); ""
// for anything else (other jq), which is not checked.
func fieldsPath(path string, bare bool) string {
	switch {
	case path == "" || path == ".":
		return ""
	case !strings.HasPrefix(path, "."):
		if bare {
			return path
		}
		return ""
	case simplePath.MatchString(path):
		return path[1:]
	}
	return ""
}

func hasField(s rowShape, name string) bool { _, ok := s.fields[name]; return ok }

func hasPlain(s rowShape) bool {
	for _, plain := range s.fields {
		if plain {
			return true
		}
	}
	return false
}

// tdot is what "." is at one point of a template.
type tdot struct {
	kind   int // dotUnknown, dotList, dotRow, dotScalar
	fields map[string]bool
	// plainRows: a list's rows are plain values; listRows: lists.
	plainRows, listRows bool
}

const (
	dotUnknown = iota
	dotList
	dotRow
	dotScalar
)

func shapeDot(s rowShape) tdot {
	switch {
	case s.list:
		return tdot{kind: dotList, fields: s.fields, plainRows: s.scalar, listRows: s.nested}
	case s.scalar:
		return tdot{kind: dotScalar}
	}
	return tdot{kind: dotRow, fields: s.fields}
}

// templateMisfit is why a template cannot run over the value, or "": it
// reads a field of a list (range over it first), of a plain value, or one
// the rows do not have. Only "." and {{range .}} are followed; what other
// actions make of "." is not checked.
func templateMisfit(n parse.Node, d tdot) string {
	switch x := n.(type) {
	case *parse.ListNode:
		if x == nil {
			return ""
		}
		for _, c := range x.Nodes {
			if why := templateMisfit(c, d); why != "" {
				return why
			}
		}
	case *parse.ActionNode:
		return pipeMisfit(x.Pipe, d)
	case *parse.IfNode:
		return firstOf(pipeMisfit(x.Pipe, d), templateMisfit(x.List, d), templateMisfit(x.ElseList, d))
	case *parse.RangeNode:
		body := tdot{}
		switch {
		case isDot(x.Pipe) && d.kind == dotList && d.plainRows:
			body = tdot{kind: dotScalar}
		case isDot(x.Pipe) && d.kind == dotList && d.listRows:
			body = tdot{kind: dotList, fields: d.fields}
		case isDot(x.Pipe) && d.kind == dotList:
			body = tdot{kind: dotRow, fields: d.fields}
		case isDot(x.Pipe) && d.kind == dotScalar:
			return "it ranges over the answer, which is a plain value"
		case isDot(x.Pipe) && d.kind == dotRow:
			return "it ranges over the answer, which is one object, not a list"
		}
		return firstOf(pipeMisfit(x.Pipe, d), templateMisfit(x.List, body), templateMisfit(x.ElseList, d))
	case *parse.WithNode:
		return firstOf(pipeMisfit(x.Pipe, d), templateMisfit(x.List, tdot{}), templateMisfit(x.ElseList, d))
	}
	return ""
}

func firstOf(whys ...string) string {
	for _, w := range whys {
		if w != "" {
			return w
		}
	}
	return ""
}

func isDot(p *parse.PipeNode) bool {
	if p == nil || len(p.Cmds) != 1 || len(p.Cmds[0].Args) != 1 {
		return false
	}
	_, ok := p.Cmds[0].Args[0].(*parse.DotNode)
	return ok
}

func pipeMisfit(p *parse.PipeNode, d tdot) string {
	if p == nil {
		return ""
	}
	for _, c := range p.Cmds {
		for _, a := range c.Args {
			switch x := a.(type) {
			case *parse.FieldNode:
				name := x.Ident[0]
				switch {
				case d.kind == dotList:
					return fmt.Sprintf("it reads .%s, and the answer is a list (range over it: {{range .}}...{{end}})", name)
				case d.kind == dotScalar:
					return fmt.Sprintf("it reads .%s, and the answer is a plain value", name)
				case d.kind == dotRow && d.fields != nil && !hasField(rowShape{fields: d.fields}, name):
					return fmt.Sprintf("it reads .%s, which the answer does not have", name)
				}
			case *parse.PipeNode:
				if why := pipeMisfit(x, d); why != "" {
					return why
				}
			}
		}
	}
	return ""
}

// valueShape is the shape of a value in hand (an answer, a custom
// command's c.Print, a --jq result), for the checks a request document
// gets before sending: its fields are the keys it has, a list's merged
// over its rows. An empty list is a list of unknown rows; null, or a list
// of objects and plain values together, is unknown. records: a document
// selected the value's objects (the table's layout, output.Options).
// A value that is the mask, or a list of it, has no shape to judge: the
// secret under it had one.
func (s *stage) valueShape(v any, records bool) rowShape {
	mask := s.inv.list.Secrets.Mask
	sh := heldShape(output.Plain(v))
	rows, list := v.([]any)
	secret := func(r any) bool { return r == any(mask) }
	if secret(v) || list && slices.ContainsFunc(rows, secret) {
		sh = rowShape{}
	}
	sh.held, sh.value, sh.records, sh.mask = true, v, records, mask
	return sh
}

func heldShape(v any) rowShape {
	if l, ok := v.([]any); ok {
		if len(l) == 0 {
			return rowShape{known: true, list: true}
		}
		if nestedRows(l) {
			return rowShape{known: true, list: true, nested: true}
		}
		set, scalar, known := rowsSelection(l)
		if !known {
			return rowShape{}
		}
		sh := rowShape{known: true, list: true, scalar: scalar, set: set}
		if !scalar {
			sh.fields, _ = sh.read(set)
		}
		return sh
	}
	switch t := v.(type) {
	case nil:
		return rowShape{}
	case map[string]any:
		sh := rowShape{known: true, set: objectSelection(t)}
		sh.fields, _ = sh.read(sh.set)
		return sh
	}
	return rowShape{known: true, scalar: true}
}

// nestedRows reports whether every row of a list is a list itself (nulls
// skipped).
func nestedRows(rows []any) bool {
	nested := false
	for _, r := range rows {
		if _, list := r.([]any); !list && r != nil {
			return false
		}
		nested = nested || r != nil
	}
	return nested
}

// rowsSelection is the selection of a list's rows: their keys merged
// (nulls skipped), or scalar when every row is a plain value.
func rowsSelection(rows []any) (set ast.SelectionSet, scalar, known bool) {
	objects, plain := 0, 0
	seen := map[string]bool{}
	for _, r := range rows {
		switch t := r.(type) {
		case nil:
		case map[string]any:
			objects++
			for _, f := range objectSelection(t) {
				if name := f.(*ast.Field).Name; !seen[name] {
					seen[name] = true
					set = append(set, f)
				}
			}
		default:
			plain++
		}
	}
	switch {
	case objects > 0 && plain == 0:
		return set, false, true
	case plain > 0 && objects == 0:
		return nil, true, true
	}
	return nil, false, false
}

// objectSelection is a selection with a field per key of o: an object or a
// list of objects selects its own keys, anything else is a leaf.
func objectSelection(o map[string]any) ast.SelectionSet {
	set := make(ast.SelectionSet, 0, len(o))
	for _, k := range slices.Sorted(maps.Keys(o)) {
		f := &ast.Field{Name: k}
		switch t := o[k].(type) {
		case map[string]any:
			f.SelectionSet = objectSelection(t)
		case []any:
			if inner, scalar, known := rowsSelection(t); known && !scalar {
				f.SelectionSet = inner
			}
		}
		if len(f.SelectionSet) == 0 {
			f.SelectionSet = nil
		}
		set = append(set, f)
	}
	return set
}
