package commandgen

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// Which argument a paging style alone fills. Many arguments may have one of
// its names (after beside a filter's after), and what is written into the
// wrong one filters or cuts the list without a word.

// styleArg is the argument a style's names give for one part of a page.
type styleArg struct {
	name string
	// among are the arguments the names do not choose between: of one
	// depth, in different objects.
	among []string
}

// styleArgs finds the arguments of a style's parts (names, by the part's
// name in a PagingSpec); ok is false where one has none.
func (g *generator) styleArgs(cmd *commandspec.Command, f *ast.FieldDefinition, names map[string][]string) (found map[string]styleArg, ok bool) {
	found = map[string]styleArg{}
	for part, of := range names {
		if found[part] = g.styleArg(cmd, f, of, part != partCursor); found[part].name == "" {
			return nil, false
		}
	}
	// A page's parts belong together: beside page.offset, the size is
	// page.limit, not the filter's.
	for part, tied := range found {
		for _, other := range found {
			i := slices.IndexFunc(tied.among, func(a string) bool { return holderOf(a) == holderOf(other.name) })
			if len(other.among) == 0 && i >= 0 {
				found[part] = styleArg{name: tied.among[i]}
			}
		}
	}
	return found, true
}

// holderOf is the input object an argument is a field of: "" for the
// operation's own.
func holderOf(arg string) string { return arg[:max(strings.LastIndex(arg, "."), 0)] }

// The parts of a page that an argument carries, by their names in a
// PagingSpec.
const (
	partLimit  = "Limit"
	partCursor = "Cursor"
	partOffset = "Offset"
)

// styleArg finds the argument with one of the names, directly or as the last
// part of a flattened input field ("pagination.limit"), whose type can hold
// the part: the one in the fewest objects, so the operation's own before a
// field of its filter, whatever their order; in one object, by the order of
// the names. A name with a dot ("page.limit") is a place, and is taken
// before all others. Where no type fits, the one the names give is returned
// all the same: the paging check names it and its type. An argument the app
// fills counts: m.Fill before m.Page gives what m.Page before m.Fill does.
func (g *generator) styleArg(cmd *commandspec.Command, f *ast.FieldDefinition, names []string, number bool) styleArg {
	var fit, unfit []string
	for _, n := range names {
		for _, a := range cmd.Args {
			if a.Kind == commandspec.ArgObject || a.Name != n && !strings.HasSuffix(a.Name, "."+n) {
				continue
			}
			switch {
			case !g.carries(g.fieldArgType(f, a.Name), number):
				unfit = append(unfit, a.Name)
			case strings.Contains(n, "."):
				return styleArg{name: a.Name}
			default:
				fit = append(fit, a.Name)
			}
		}
	}
	if len(fit) == 0 {
		name, _ := nearestArg(unfit)
		return styleArg{name: name}
	}
	name, among := nearestArg(fit)
	return styleArg{name, among}
}

// nearestArg is the first of the arguments in the fewest objects, and one of
// each object where they are in different ones.
func nearestArg(args []string) (name string, among []string) {
	if len(args) == 0 {
		return "", nil
	}
	depth := func(arg string) int { return strings.Count(arg, ".") }
	least := depth(slices.MinFunc(args, func(a, b string) int { return depth(a) - depth(b) }))
	var objects []string
	for _, arg := range args {
		if depth(arg) == least && !slices.Contains(objects, holderOf(arg)) {
			objects, among = append(objects, holderOf(arg)), append(among, arg)
		}
	}
	if len(among) == 1 {
		return among[0], nil
	}
	return among[0], among
}

// fieldArgType is the schema's type of a root field's argument or of a field
// of its input objects ("page.limit"); nil when there is none.
func (g *generator) fieldArgType(f *ast.FieldDefinition, name string) *ast.Type {
	parts := strings.Split(name, ".")
	arg := f.Arguments.ForName(parts[0])
	if arg == nil {
		return nil
	}
	return g.inputFieldType(arg.Type, parts[1:])
}

// carries reports whether an argument of a type can carry a part of a page:
// a number, or a cursor (text or a number).
func (g *generator) carries(t *ast.Type, number bool) bool {
	if t == nil {
		return true
	}
	takes := pagingPosition
	if number {
		takes = pagingNumber
	}
	switch v := g.namedValue("", t, nil); {
	case v.Enum != nil:
		return false
	case v.Kind != kindAny:
		return slices.Contains(takes, v.Kind)
	}
	// A custom scalar is what Config.Scalars says it is.
	switch g.cfg.Scalars[t.Name()] {
	case commandspec.ArgBool:
		return false
	case commandspec.ArgTime, commandspec.ArgDate:
		return !number
	}
	return true
}

// argsToName says what a hook names for a command some part of whose page
// more than one argument may carry.
func (g *generator) argsToName(op *Operation, c *commandspec.Command, found shape) string {
	spec, of := *found.paging, []string{}
	for _, part := range []struct {
		name string
		text *string
	}{{partLimit, &spec.Limit}, {partCursor, &spec.Cursor}, {partOffset, &spec.Offset}} {
		if len(found.args[part.name].among) > 0 {
			*part.text, of = "", append(of, part.name)
		}
	}
	items := g.likelyItems(op.Field, found.lists)
	if len(found.lists) < 2 && !strings.Contains(items, "[]") {
		items = spec.Items
	}
	if c.Output != nil && c.Output.From != "" {
		items = c.Output.From
	}
	if spec.Items = items; items == "" {
		of = append(of, fmt.Sprintf("Items (%s)", strings.Join(found.lists, " or ")))
	}
	return fmt.Sprintf("more than one argument can carry its %s, and the %s style alone does not choose; in a hook, page it with %s and the right %s", severalArgs(found.args), spec.Style, partsText(spec), strings.Join(of, " and "))
}

// severalArgs says which parts of a style's page more than one argument may
// carry ("Limit: filter.limit or page.limit"); "" for none.
func severalArgs(args map[string]styleArg) string {
	var out []string
	for _, part := range sortedKeys(args) {
		if among := args[part].among; len(among) > 0 {
			out = append(out, fmt.Sprintf("%s (%s)", part, strings.Join(among, " or ")))
		}
	}
	return strings.Join(out, ", ")
}
