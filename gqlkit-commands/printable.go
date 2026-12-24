package commands

import (
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/ubgo/gqlkit/gqlkit/pkg/jqshape"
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
	// types are what a generated command's list says of the fields below
	// path ("" for the root field), typ the GraphQL type of a plain value.
	types *answerTypes
	path  string
	typ   string
	// gql is the GraphQL type of the printed value as the schema writes it
	// ("[Todo!]!"), "" where nothing says: it may be null then.
	gql string
	// outputs are List.Outputs: the GraphQL types of the fields, by the
	// object type and the field's own name; on is the type of the object
	// whose selection set is, "" where nothing says.
	outputs map[string]map[string]string
	on      string
	// made is a row that jq makes of the value (at), where the document's
	// own fields do not say what it is.
	made *jqshape.Value
	// wrapped: the command's wrapper may change the answer, so only the
	// fields of a row are judged, as the document asks for them.
	wrapped bool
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
func printedShape(l *commandspec.List, c *commandspec.Command, doc string) rowShape {
	sh := answerShape(l, c, doc)
	if c != nil && c.Paging != nil {
		return pageShape(c, sh)
	}
	return sh
}

// answerShape is the shape of the answer to the document: the root field's
// value, or for api graphql (c nil) the data object.
func answerShape(l *commandspec.List, c *commandspec.Command, doc string) rowShape {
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
	sh.path, sh.wrapped = "", c.Custom != nil
	if doc == c.Document && !sh.wrapped {
		sh.types = answerTypesOf(c.Answer)
	}
	if sh.gql = c.Returns; foundNothing(c) {
		sh.gql += "!" // a null one ends the run with exit 5, unread
	}
	sh.typ = bareType(c.Returns)
	sh.on, sh.outputs = sh.typ, l.Outputs
	depth := strings.Count(c.Returns, "[")
	sh.list, sh.nested = depth > 0 || c.List && c.Paging == nil, depth > 1
	if !sh.known {
		// A leaf: the command's type says whether it is a plain value; a
		// custom scalar may hold anything.
		if sh.types != nil && sh.types.scalars[""] == commandspec.ScalarEnum {
			sh.typ = commandspec.ScalarEnum
		}
		sh.scalar = (commandspec.ScalarKind(sh.typ) != "" || sh.typ == commandspec.ScalarEnum) && !sh.nested
		sh.known = sh.scalar || sh.nested
	}
	return sh
}

// pageShape is the shape of the items of a page of shape sh.
func pageShape(c *commandspec.Command, sh rowShape) rowShape {
	items, missing := sh.at(c.Paging.Items)
	if missing {
		return rowShape{}
	}
	items.list = true
	return items
}

// read is the response names of a selection, its fragments' in place;
// known is false for a fragment the document lacks.
func (s rowShape) read(set ast.SelectionSet) (map[string]bool, bool) {
	out := map[string]bool{}
	known := eachAsked(set, s.frags, func(f *ast.Field, when asked) {
		if when == askedNever {
			return
		}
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
	eachAsked(set, s.frags, func(f *ast.Field, when asked) {
		if responseKey(f) == name && when != askedNever {
			inner, found = append(inner, f.SelectionSet...), true
		}
	})
	return inner, found
}

// at is the shape at a path of the value (field names, or one field of
// each element of a list), or what other jq makes of it (jqRows); unknown
// for a leaf, since a custom scalar may hold anything. missing says the value has no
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
		return s.jqRows(path)
	}
	if s.held {
		return s.heldAt(path, strings.Split(list[1:], "."), each)
	}
	set, gql, on := s.set, s.gql, s.on
	for _, n := range strings.Split((list + each)[1:], ".") {
		if s.types != nil {
			gql, _ = s.fieldType(set, bareType(gql), n)
		}
		typ, _ := s.fieldType(set, on, n)
		on = bareType(typ)
		next, ok := s.child(set, n)
		switch {
		case !ok:
			return rowShape{}, true
		case len(next) == 0 && s.types != nil:
			return s.jqRows(path) // its type may say what it holds
		case len(next) == 0:
			return rowShape{}, false
		}
		set = next
	}
	out := rowShape{known: true, set: set, frags: s.frags, types: s.types, wrapped: s.wrapped, path: strings.TrimPrefix(s.path+list+each, "."), gql: gql, outputs: s.outputs, on: on}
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
	case bare && commandspec.IsFieldName(path):
		return path
	case simplePath.MatchString(path):
		return path[1:]
	}
	return ""
}

// columns are the fields the document asks of each row, for the columns of a
// table (output.Options.Fields); nil where it does not say them.
func (s rowShape) columns() []output.Field {
	if !s.known || s.held || s.nested || s.fields == nil {
		return nil
	}
	var out []output.Field
	eachOn(s.on, s.set, s.frags, func(f *ast.Field, on string, when asked) {
		if when == askedNever {
			return
		}
		kind, typ := output.FieldLeaf, s.outputs[on][f.Name]
		switch {
		case f.Name == "__typename" || typ != "" && rowType(typ) == "" && len(f.SelectionSet) == 0:
			kind = output.FieldPlain
		case typ != "" || len(f.SelectionSet) > 0:
			kind = output.FieldNested
		}
		always := when == askedAlways && on == s.on
		if i := slices.IndexFunc(out, func(x output.Field) bool { return x.Key == responseKey(f) }); i >= 0 {
			// Asked twice, or of two types: GraphQL has one shape under a name.
			if out[i].Kind == output.FieldLeaf {
				out[i].Kind = kind
			}
			out[i].Always = out[i].Always || always
			return
		}
		out = append(out, output.Field{Key: responseKey(f), Kind: kind, Always: always})
	})
	return out
}

// hasColumn reports whether a table of the rows may have a column.
func (s rowShape) hasColumn() bool {
	return slices.ContainsFunc(s.columns(), func(f output.Field) bool { return f.Kind != output.FieldNested })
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
