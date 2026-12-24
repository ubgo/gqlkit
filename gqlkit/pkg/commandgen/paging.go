package commandgen

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// The parts of a Relay connection, beside its items.
const (
	relayPageInfo = "pageInfo"
	relayHasNext  = "pageInfo.hasNextPage"
	relayEnd      = "pageInfo.endCursor"
)

// pagePart is one named part of a PagingSpec.
type pagePart struct {
	setting, name string
	kinds         []string // what it may be; nil is any plain value
}

var (
	wholeKind = []string{commandspec.ArgInt}
	boolKind  = []string{commandspec.ArgBool}
)

// pageArgs are the arguments a style writes; the last is the position.
func pageArgs(p *commandspec.PagingSpec) []pagePart {
	position := pagePart{"Cursor", p.Cursor, nil}
	switch p.Style {
	case commandspec.PagingOffset:
		position = pagePart{"Offset", p.Offset, wholeKind}
	case commandspec.PagingPage:
		position = pagePart{"Page", p.Page, wholeKind}
	}
	return []pagePart{{"Limit", p.Limit, wholeKind}, position}
}

// pageFields are the fields of the answer a style reads, beside the items.
func pageFields(p *commandspec.PagingSpec) []pagePart {
	switch p.Style {
	case commandspec.PagingOffset:
		return []pagePart{{"Total", p.Total, wholeKind}}
	case commandspec.PagingCursor:
		return []pagePart{{"Next", p.Next, nil}}
	case commandspec.PagingRelay:
		return []pagePart{{"Style relay", relayHasNext, boolKind}, {"Style relay", relayEnd, nil}}
	}
	return []pagePart{{"HasNext", p.HasNext, boolKind}, {"TotalPages", p.TotalPages, wholeKind}}
}

// pagedBy is the paging part that writes an argument, or "".
func (g *generator) pagedBy(c *commandspec.Command, a *commandspec.Arg) string {
	if c.Paging == nil {
		return ""
	}
	for _, p := range pageArgs(c.Paging) {
		if p.name == a.Name {
			return p.setting
		}
	}
	return ""
}

// pagedWord is the paging part that writes an argument, or a field of it, "" for
// none: a question before it could not say what is sent.
func (g *generator) pagedWord(c *commandspec.Command, a *commandspec.Arg) string {
	if c.Paging != nil {
		for _, p := range pageArgs(c.Paging) {
			if p.name == a.Name || strings.HasPrefix(p.name, a.Name+".") {
				return p.setting
			}
		}
	}
	return ""
}

// pageSize is what a page is asked for when nobody says.
func (g *generator) pageSize(p *commandspec.PagingSpec) int {
	if p.Max > 0 {
		return min(g.list.Paging.PageSize, p.Max)
	}
	return g.list.Paging.PageSize
}

// startPaging gives the arguments the paging writes and the schema requires
// the values of the first page, so that nobody has to type --page 1.
func (g *generator) startPaging(c *commandspec.Command) {
	if c.Paging == nil {
		return
	}
	p := c.Paging
	first := map[string]int{p.Offset: 0, p.Page: p.FirstPage(), p.Limit: g.pageSize(p)}
	for _, a := range c.Args {
		if v, paged := first[a.Name]; paged && a.Default == nil && strings.HasSuffix(a.Type, "!") {
			g.pageStart[a] = json.Number(strconv.Itoa(v))
		}
	}
}

// checkPaging checks that a command's paging names parts the schema has.
func (g *generator) checkPaging(c *commandspec.Command) error {
	p := c.Paging
	if !slices.Contains(commandspec.PagingStyleValues, p.Style) {
		return fmt.Errorf("Paging.Style %q is not one of %s", p.Style, strings.Join(commandspec.PagingStyleValues, ", "))
	}
	if c.Kind != commandspec.KindQuery {
		return errors.New("the setting Paging is for queries, and this is a mutation")
	}
	errs := append(g.strayParts(p), checkPartsAgree(p)...)
	bad := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	args := pageArgs(p)
	for i, part := range args {
		if part.name == "" {
			if i == len(args)-1 {
				bad("Paging of style %s names no %s argument; %s", p.Style, part.setting, g.argsThere(c))
			}
			continue
		}
		a := c.Arg(part.name)
		switch {
		case a == nil:
			bad("Paging.%s: there is no argument %s; %s", part.setting, part.name, g.argsThere(c))
		case a.List, part.kinds != nil && !slices.Contains(part.kinds, a.Kind), a.Kind == commandspec.ArgBool, a.Kind == commandspec.ArgEnum, a.Kind == commandspec.ArgJSON:
			bad("Paging.%s: argument %s is %s, which cannot be a %s; %s", part.setting, part.name, kindText(a), pageWords[part.setting], g.argsThere(c))
		default:
			if object, value := g.defaultAbove(c, part.name); object != "" {
				bad("Paging.%s: argument %s is a field of %s, which has a default in the schema (%s); a page would replace all of it, its order and filters too. Leave the paging out, or take the default out of the schema", part.setting, part.name, object, value)
			}
		}
	}
	if args[0].name == args[1].name && args[0].name != "" {
		bad("Paging.%s and Paging.%s both name the argument %s; each is an argument of its own", args[0].setting, args[1].setting, args[0].name)
	}
	answer := g.ops[c].Field.Type
	if _, err := g.itemsAt(answer, p.Items); err != nil {
		bad("Paging.Items %w; %s", err, g.listsThere(answer))
	}
	for _, part := range pageFields(p) {
		if part.name == "" {
			if part.setting == "Next" {
				bad("Paging of style cursor names no Next, the field of the next cursor; %s", g.fieldsThere(answer))
			}
			continue
		}
		t, err := g.fieldAt(answer, part.name)
		switch {
		case err != nil:
			bad("Paging.%s %w; %s", part.setting, err, g.fieldsThere(answer))
		case t.Elem != nil, g.isObject(t), part.kinds == nil && g.kindOf(t.Name()) == commandspec.ArgBool, part.kinds != nil && !slices.Contains(part.kinds, g.kindOf(t.Name())):
			bad("Paging.%s: %s is %s, which cannot be a %s; %s", part.setting, part.name, t, pageWords[part.setting], g.fieldsThere(answer))
		}
	}
	return errors.Join(errs...)
}

// defaultAbove is the object around an argument that has a default object in the
// schema, and that default; "" for none.
func (g *generator) defaultAbove(c *commandspec.Command, name string) (object, value string) {
	names := strings.Split(name, ".")
	var def *ast.Value
	var t *ast.Type
	if a := g.ops[c].Field.Arguments.ForName(names[0]); a != nil {
		def, t = a.DefaultValue, a.Type
	}
	for i := 1; i < len(names) && t != nil; i++ {
		if def != nil && def.Kind != ast.NullValue {
			return strings.Join(names[:i], "."), def.String()
		}
		f := g.schema.Types[t.Name()].Fields.ForName(names[i])
		if f == nil {
			break
		}
		def, t = f.DefaultValue, f.Type
	}
	return "", ""
}

// pageWords says what a part is.
var pageWords = map[string]string{
	"Limit": "page size", "Offset": "position", "Cursor": "position", "Page": "page number",
	"Total": "number of items", "TotalPages": "number of pages", "HasNext": "yes or no", "Next": "cursor", "Style relay": "part of pageInfo",
}

// strayParts refuses a part the style does not read: it would do nothing.
func (g *generator) strayParts(p *commandspec.PagingSpec) []error {
	reads := map[string]bool{}
	for _, part := range append(pageArgs(p), pageFields(p)...) {
		reads[part.setting] = true
	}
	var errs []error
	for _, part := range []pagePart{
		{"Offset", p.Offset, nil}, {"Cursor", p.Cursor, nil}, {"Page", p.Page, nil}, {"Next", p.Next, nil},
		{"HasNext", p.HasNext, nil}, {"Total", p.Total, nil}, {"TotalPages", p.TotalPages, nil},
	} {
		if part.name != "" && !reads[part.setting] {
			errs = append(errs, fmt.Errorf("the part Paging.%s does nothing in the style %s", part.setting, p.Style))
		}
	}
	if p.Start != nil && p.Style != commandspec.PagingPage {
		errs = append(errs, fmt.Errorf("Paging.Start does nothing in the style %s", p.Style))
	}
	if p.HasNext != "" && p.TotalPages != "" {
		errs = append(errs, errors.New("the setting Paging has both HasNext and TotalPages; name one"))
	}
	if p.Max < 0 {
		errs = append(errs, errors.New("the setting Paging.Max is less than 0"))
	}
	return errs
}

func (g *generator) isObject(t *ast.Type) bool {
	d := g.schema.Types[t.Name()]
	return d != nil && isComposite(d)
}

// fieldAt is the type of the field at a dotted path below a type.
func (g *generator) fieldAt(t *ast.Type, path string) (*ast.Type, error) {
	for _, name := range strings.Split(path, ".") {
		d := g.schema.Types[t.Name()]
		if t.Elem != nil || d == nil || d.Fields.ForName(name) == nil {
			return nil, fmt.Errorf("%s: %s has no field %q", path, t, name)
		}
		t = d.Fields.ForName(name).Type
	}
	return t, nil
}

// itemsAt is the list at a path below the answer, "" for the answer itself:
// the type of one item. The path goes through one list ("edges.node").
func (g *generator) itemsAt(t *ast.Type, path string) (*ast.Type, error) {
	var list *ast.Type
	into := func(t *ast.Type) (*ast.Type, error) {
		if t.Elem == nil {
			return t, nil
		}
		if list != nil {
			return nil, fmt.Errorf("%s goes through two lists", path)
		}
		list = t
		return t.Elem, nil
	}
	if path != "" && slices.Contains(strings.Split(path, "."), "") { // jq, as earlier releases took it
		return nil, fmt.Errorf("%q is not a path of fields (rows, edges.node); the answer itself is \"\"", path)
	}
	t, err := into(t)
	if err != nil {
		return nil, err
	}
	for _, name := range strings.FieldsFunc(path, func(r rune) bool { return r == '.' }) {
		d := g.schema.Types[t.Name()]
		if t.Elem != nil || d == nil || d.Fields.ForName(name) == nil {
			return nil, fmt.Errorf("%s: %s has no field %q", path, t, name)
		}
		if t, err = into(d.Fields.ForName(name).Type); err != nil {
			return nil, err
		}
	}
	if list == nil && path == "" {
		return nil, errors.New("is empty, and the answer is no list itself")
	}
	if list == nil {
		return nil, fmt.Errorf("%s is no list", path)
	}
	return t, nil
}

// argsThere lists the arguments a paging can write.
func (g *generator) argsThere(c *commandspec.Command) string {
	var names []string
	for _, a := range c.Args {
		if plain(a) && !a.List && a.Kind != commandspec.ArgBool && a.Kind != commandspec.ArgEnum {
			names = append(names, a.Name+" "+a.Type)
		}
	}
	return "the command has " + someNames(names)
}

// listsThere lists the lists of an answer, two levels down.
func (g *generator) listsThere(t *ast.Type) string {
	return "the answer's lists are " + someNames(g.paths(t, func(t *ast.Type) bool { return t.Elem != nil }))
}

// fieldsThere lists the plain fields of an answer.
func (g *generator) fieldsThere(t *ast.Type) string {
	return "the answer has " + someNames(g.paths(t, func(t *ast.Type) bool { return t.Elem == nil && !g.isObject(t) }))
}

// paths are the fields of an answer that are fit, with their types, down to
// two levels and not into lists.
func (g *generator) paths(t *ast.Type, fit func(*ast.Type) bool) []string {
	var out []string
	var walk func(t *ast.Type, prefix string, level int)
	walk = func(t *ast.Type, prefix string, level int) {
		d := g.schema.Types[t.Name()]
		if d == nil || t.Elem != nil || level > 2 {
			return
		}
		for _, f := range d.Fields {
			if strings.HasPrefix(f.Name, "__") {
				continue
			}
			if fit(f.Type) {
				out = append(out, prefix+f.Name+" "+f.Type.String())
			}
			walk(f.Type, prefix+f.Name+".", level+1)
		}
	}
	walk(t, "", 1)
	return out
}
