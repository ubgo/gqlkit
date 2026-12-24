package commandgen

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// answerTypes shapes the answer of a command by its selection: a Result, and
// a Row for the items of a list.
func (p *plan) answerTypes(n *typeNamer, c *commandspec.Command, base, what string) {
	root := p.g.rootOf(c)
	rows, typed := p.g.rowsField(c)
	a := &answer{plan: p, n: n, base: base, what: what, ofRow: map[*goType]bool{}, typed: "`" + p.typed(c) + "`", rows: rows, hasRows: typed, list: c.List}
	_, secret := p.g.secretBy(root.ObjectDefinition, root.Name)
	t := root.Definition.Type
	at := len(p.types)
	p.results[c] = wrap(t, a.shape(t, root.SelectionSet, base+"Result", "", secret), inAnswer)
	p.rows[c] = a.row
	if p.nullable(c) {
		// A null that means "no such thing" is an error, never an answer.
		p.results[c] = strings.TrimPrefix(p.results[c], "*")
	}
	// The rows and what is in them stand last.
	slices.SortStableFunc(p.types[at:], func(x, y *goType) int { return boolInt(a.ofRow[x]) - boolInt(a.ofRow[y]) })
}

// rowsField is the path of the field that holds a command's rows, "" for the
// answer itself; known is false where Output.From is other jq, whose rows
// have no type.
func (g *generator) rowsField(c *commandspec.Command) (path string, known bool) {
	if from := strings.TrimPrefix(outputOf(c).From, "."); from != "" {
		return from, commandspec.IsFieldName(from)
	}
	if c.Paging != nil {
		return c.Paging.Items, true
	}
	return "", true
}

// answer makes the types of one answer.
type answer struct {
	*plan
	n                 *typeNamer
	base, what, typed string
	rows              string // the path of the rows
	hasRows, list     bool
	row               string // the type of a row, once it is shaped
	ofRow             map[*goType]bool
	within            string // the type whose field is being shaped
}

// shape is the Go type of one value: a struct of its own for an object, with
// the ones below it after it.
func (a *answer) shape(t *ast.Type, set ast.SelectionSet, name, path string, secret bool) string {
	if len(set) == 0 {
		return a.baseType(t.Name(), secret)
	}
	isRow := a.hasRows && path == a.rows
	// The items of a list are its rows, also where jq makes others of them.
	item := isRow && (a.list || path != "") || path == "" && t != nil && t.Elem != nil
	if item {
		name = a.base + "Row"
	}
	out := &goType{name: a.n.name(name, "Command", a.what)}
	a.types = append(a.types, out)
	a.ofRow[out] = a.hasRows && (path == a.rows || a.rows == "" || strings.HasPrefix(path, a.rows+"."))
	switch {
	case item:
		out.doc = fmt.Sprintf("%s is one item of %s.", out.name, a.typed)
	case path == "":
		out.doc = fmt.Sprintf("%s is the answer of %s.", out.name, a.typed)
	default:
		out.doc = fmt.Sprintf("%s is %s in %s.", out.name, path[strings.LastIndex(path, ".")+1:], a.within)
	}
	if isRow {
		a.row = out.name
	}
	fields := merged(set)
	var spelled []string
	for _, f := range fields {
		spelled = append(spelled, f.alias)
	}
	names := ownNames(spelled, goName)
	for _, f := range fields {
		inner := strings.TrimPrefix(path+"."+f.alias, ".")
		a.within = out.name
		x := a.field(f, out.name+names[f.alias], inner)
		x.name = names[f.alias]
		out.fields = append(out.fields, x)
	}
	return out.name
}

// field is one field of an answer. One only some members of a union have may
// be missing. An object's struct has the name typeName.
func (a *answer) field(f answerKey, typeName, path string) goField {
	if f.name == typenameField {
		return goField{goType: "string", json: f.alias}
	}
	secret := slices.ContainsFunc(f.of, func(d *ast.Definition) bool { _, is := a.g.secretBy(d, f.name); return is })
	t := wrap(f.typ, a.shape(f.typ, f.set, typeName, path, secret), inAnswer)
	if f.some {
		return goField{goType: optional(strings.TrimPrefix(t, "*")), json: f.alias, omit: true}
	}
	return goField{goType: t, json: f.alias, omit: !f.typ.NonNull}
}

// answerKey is one name of an answer with everything asked for under it.
type answerKey struct {
	alias, name string
	typ         *ast.Type
	of          []*ast.Definition // the types it is asked of
	set         ast.SelectionSet
	some        bool // only in a fragment
}

// merged are the names of a selection, those of its fragments with them: a
// name two of them ask for is one, with the fields of both.
func merged(set ast.SelectionSet) []answerKey {
	var out []answerKey
	var walk func(set ast.SelectionSet, some bool)
	walk = func(set ast.SelectionSet, some bool) {
		for _, s := range set {
			switch x := s.(type) {
			case *ast.InlineFragment:
				walk(x.SelectionSet, true)
			case *ast.FragmentSpread:
				walk(x.Definition.SelectionSet, true)
			case *ast.Field:
				i := slices.IndexFunc(out, func(k answerKey) bool { return k.alias == x.Alias })
				if i < 0 {
					i = len(out)
					out = append(out, answerKey{alias: x.Alias, name: x.Name, some: some})
					if x.Definition != nil {
						out[i].typ = x.Definition.Type
					}
				}
				out[i].set = append(out[i].set, x.SelectionSet...)
				out[i].of = append(out[i].of, x.ObjectDefinition)
				out[i].some = out[i].some && some
			}
		}
	}
	walk(set, false)
	return out
}

// nullable is whether a null answer means that there is no such thing: a query
// for one object.
func (p *plan) nullable(c *commandspec.Command) bool {
	t := p.g.ops[c].Field.Type
	return !t.NonNull && t.Elem == nil && c.Kind == commandspec.KindQuery && c.Selection != ""
}

// nullAnswer is whether a command's answer is a list or any JSON that may be
// null. Their Go types do not say so, as a pointer does for any other answer.
func (p *plan) nullAnswer(c *commandspec.Command) bool {
	t := p.g.ops[c].Field.Type
	return !t.NonNull && (t.Elem != nil || p.results[c] == "json.RawMessage")
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
