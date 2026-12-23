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

// rowShape is what a request's document says the value a format prints
// holds, read before the request is sent: a format that cannot print it is
// refused then, so a mutation never runs only to fail at the printing.
type rowShape struct {
	known  bool // false: something the document does not say (a fragment the reader cannot follow)
	list   bool // the printed value is a list of rows
	scalar bool // a row is a plain value
	// fields are a row's response names; true for a plain (leaf) one.
	fields map[string]bool
	// set is the row's selection, to walk a path further.
	set   ast.SelectionSet
	frags ast.FragmentDefinitionList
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
	sh := root.at("." + c.Field)
	if c.Paging != nil {
		sh = sh.at(c.Paging.Items)
		sh.list = true
	} else {
		sh.list = c.List
	}
	return sh
}

// read is the response names of a selection, inline fragments and named
// fragments merged; known is false for a fragment the document lacks.
func (s rowShape) read(set ast.SelectionSet) (map[string]bool, bool) {
	out := map[string]bool{}
	for _, sel := range set {
		var inner ast.SelectionSet
		switch x := sel.(type) {
		case *ast.Field:
			name := x.Alias
			if name == "" {
				name = x.Name
			}
			out[name] = out[name] || len(x.SelectionSet) == 0
			continue
		case *ast.InlineFragment:
			inner = x.SelectionSet
		case *ast.FragmentSpread:
			f := s.frags.ForName(x.Name)
			if f == nil {
				return nil, false
			}
			inner = f.SelectionSet
		}
		more, ok := s.read(inner)
		if !ok {
			return nil, false
		}
		for k, v := range more {
			out[k] = out[k] || v
		}
	}
	return out, true
}

// child is the selection of one response name, fragments followed.
func (s rowShape) child(set ast.SelectionSet, name string) (ast.SelectionSet, bool) {
	for _, sel := range set {
		switch x := sel.(type) {
		case *ast.Field:
			if x.Alias == name || x.Alias == "" && x.Name == name {
				return x.SelectionSet, true
			}
		case *ast.InlineFragment:
			if got, ok := s.child(x.SelectionSet, name); ok {
				return got, true
			}
		case *ast.FragmentSpread:
			if f := s.frags.ForName(x.Name); f != nil {
				if got, ok := s.child(f.SelectionSet, name); ok {
					return got, true
				}
			}
		}
	}
	return nil, false
}

// at is the shape at a path of the value (field names, or one field of
// each element of a list); unknown for any other jq path. "" and "." are
// the value itself, and a path over a list reads the list (output.Items).
func (s rowShape) at(path string) rowShape {
	if !s.known || path == "" || path == "." || s.list && (simplePath.MatchString(path) || elementItems.MatchString(path)) {
		return s
	}
	var names []string
	switch m := elementItems.FindStringSubmatch(path); {
	case simplePath.MatchString(path):
		names = strings.Split(path[1:], ".")
	case m != nil:
		names = append(strings.Split(m[1][1:], "."), strings.Split(m[2][1:], ".")...)
	default:
		return rowShape{}
	}
	set := s.set
	for _, n := range names {
		next, ok := s.child(set, n)
		if !ok {
			return rowShape{}
		}
		set = next
	}
	out := rowShape{known: true, set: set, frags: s.frags, scalar: len(set) == 0}
	if !out.scalar {
		out.fields, out.known = out.read(set)
	}
	return out
}

// firstName is the field a key, value or line path reads first: a bare
// field name ("id", where bare names are fields: a key-value format's Key
// and Value), or the first name of a path of names (".owner.name"); ""
// for anything else (other jq), which is not checked.
func firstName(path string, bare bool) string {
	switch {
	case path == "" || path == ".":
		return ""
	case !strings.HasPrefix(path, "."):
		if bare {
			return path
		}
		return ""
	case simplePath.MatchString(path):
		return strings.Split(path[1:], ".")[0]
	}
	return ""
}

// checkPrintable refuses, before the request is sent, a format that
// cannot print what the document asks for: a table of rows with no plain
// field, a key-value, lines or template format that reads a field the rows
// do not have, or a field of a list or of a plain value. --jq results have
// shapes of their own, checked as they come (printAs); a default table
// gives way to JSON instead.
func (inv *invocation) checkPrintable(c *commandspec.Command, doc string) error {
	if inv.g.jq != "" {
		return nil
	}
	f, err := inv.formatFor(c, c != nil && c.List)
	if err != nil {
		return err
	}
	return inv.checkShape(c, f, printedShape(c, doc))
}

// checkShape refuses a format that cannot print a value of shape sh (what a
// document asks for, or a value already in hand); an unknown shape passes.
func (inv *invocation) checkShape(c *commandspec.Command, f format, sh rowShape) error {
	if !sh.known {
		return nil
	}
	refuse := func(why string) error {
		return usage("%s: format %s cannot print this answer: %s; use %s", commandName(c), f.name, why, inv.formatHint(commandspec.FormatJSON))
	}
	field := func(rows rowShape, path string, bare bool) error {
		name := firstName(path, bare)
		switch {
		case !rows.known || name == "" || rows.fields == nil && !rows.scalar:
			// fields nil: an empty list in hand, whose rows are unknown.
			return nil
		case rows.scalar:
			return refuse("it reads " + path + " of each row, and a row is a plain value")
		case !hasField(rows, name):
			return refuse("it reads " + path + ", which the rows do not have")
		}
		return nil
	}
	switch f.def.Kind {
	case commandspec.FormatTable:
		return inv.tableMisfit(c, f, sh)
	case commandspec.FormatKeyValue:
		rows := sh.at(f.def.From)
		if err := field(rows, f.def.Key, true); err != nil {
			return err
		}
		return field(rows, f.def.Value, true)
	case commandspec.FormatLines:
		return field(sh, f.def.Path, false)
	case commandspec.FormatTemplate:
		t, err := parse.Parse("output", f.def.Text, "", "", nil)
		if err != nil {
			return nil // the template's own error comes when it runs
		}
		if why := templateMisfit(t["output"].Root, shapeDot(sh)); why != "" {
			return refuse(why)
		}
	}
	return nil
}

// tableMisfit refuses a table named with -o whose rows have no plain
// field. A default table gives way to JSON, and columns a hook or the
// format set decide for themselves.
func (inv *invocation) tableMisfit(c *commandspec.Command, f format, sh rowShape) error {
	if f.byDefault || len(f.def.Columns) > 0 || c != nil && c.Output != nil && len(c.Output.Columns) > 0 && inv.g.selectSet == "" {
		return nil
	}
	from := f.def.From
	if from == "" && c != nil && c.Output != nil {
		from = c.Output.From
	}
	if rows := sh.at(from); rows.known && !rows.scalar && rows.fields != nil && !hasPlain(rows) {
		return inv.noColumns(c)
	}
	return nil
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
	// plainRows: a list's rows are plain values.
	plainRows bool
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
		return tdot{kind: dotList, fields: s.fields, plainRows: s.scalar}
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

// checkValue refuses a format that cannot print a value in hand. A table
// is left to the writer, which lays out the rows it gets (one object of
// objects is a row per key) and refuses rows with nothing to show.
func (inv *invocation) checkValue(c *commandspec.Command, f format, v any) error {
	if f.def.Kind == commandspec.FormatTable {
		return nil
	}
	return inv.checkShape(c, f, valueShape(v))
}

// valueShape is the shape of a value in hand (a custom command's c.Print,
// a --jq result), for the checks a request document gets before sending:
// its fields are the keys it has, a list's merged over its rows. An empty
// list is a list of unknown rows; null, or a list of objects and plain
// values together, is unknown.
func valueShape(v any) rowShape {
	v = output.Plain(v)
	if l, ok := v.([]any); ok {
		if len(l) == 0 {
			return rowShape{known: true, list: true}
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
