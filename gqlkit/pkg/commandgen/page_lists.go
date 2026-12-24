package commandgen

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// Which list of an answer holds a page's items, where it has several. The
// schema does not say, so nothing is paged on a guess: a hint or an error
// names every list, and a line to paste only for the likeliest.

// itemListNames are the names APIs give the list of a page's items, and
// sideListNames those of the lists they put beside it.
var (
	itemListNames = []string{"nodes", "items", "results", "rows", "records", "entries", "data", "list"}
	sideListNames = []string{"errors", "userErrors", "warnings", "messages", "facets", "aggregations"}
)

// likelyItems is the jq path of the list, of those in lists, that most
// likely holds the items of root field f's page: a connection's items, else
// the one whose name (an item list's, or what the operation is named after)
// and type (objects, with an id) say so best; "" when none stands out.
func (g *generator) likelyItems(f *ast.FieldDefinition, lists []string) string {
	def := g.schema.Types[f.Type.Name()]
	if def == nil || f.Type.Elem != nil {
		return ""
	}
	if items, _ := g.connectionItems(def); items != "" {
		return items
	}
	// It leads by two: an id alone does not tell the items from the users
	// beside them.
	best, most, next := "", 0, 0
	for _, path := range lists {
		at, in := def, (*ast.FieldDefinition)(nil)
		for _, name := range fieldNames(path) {
			if in = at.Fields.ForName(name); in == nil {
				return ""
			}
			if in.Type.Elem == nil {
				at = g.schema.Types[in.Type.Name()]
			}
		}
		items, score := path, listScore(f.Name, in.Name, g.schema.Types[in.Type.Name()])
		if inner, _ := g.connectionItems(at); at != def && inner != "" {
			if !strings.Contains(inner, "."+in.Name) {
				continue // its nodes are the items, not its edges
			}
			items, score = strings.Replace(inner, ".", strings.TrimSuffix(path, in.Name), 1), score+3
		}
		if score > most {
			best, most, next = items, score, most
		} else {
			next = max(next, score)
		}
	}
	if most-next < 2 {
		return ""
	}
	return best
}

// listScore is how much a list called name, of item type item, looks like
// the items of a page of the operation op.
func listScore(op, name string, item *ast.Definition) int {
	score := 0
	if slices.Contains(itemListNames, name) {
		score += 3
	}
	if namedAfter(op, name) {
		score += 3
	}
	if isSideList(name) {
		score -= 2
	}
	if item != nil && isComposite(item) {
		score++
		if item.Fields.ForName("id") != nil {
			score++
		}
	}
	return score
}

// namedAfter reports whether operation op is named after a list.
func namedAfter(op, list string) bool {
	one := strings.TrimSuffix(strings.ToLower(list), "s")
	return len(one) > 2 && strings.Contains(strings.ToLower(op), one)
}

// isSideList reports whether a list has a name of sideListNames, or one
// that ends in errors or warnings (checkoutUserErrors).
func isSideList(name string) bool {
	last := strings.ToLower(name)
	return slices.Contains(sideListNames, name) || strings.HasSuffix(last, "errors") || strings.HasSuffix(last, "warnings")
}

// sideList reports whether the list at a path of op's answer is one beside
// the items, by its name; one op is named after is not.
func sideList(op, path string) bool {
	names := fieldNames(path)
	name := names[len(names)-1]
	return isSideList(name) && !namedAfter(op, name)
}

// severalLists is the error of a style alone on an answer with more than
// one list.
func (g *generator) severalLists(command string, f *ast.FieldDefinition, style string, found shape) error {
	likely := g.likelyItems(f, found.lists)
	parts := partsText(namedParts(*found.paging, likely))
	how := fmt.Sprintf("name its parts: %s, and Items, the one that does", parts)
	if likely != "" {
		how = fmt.Sprintf("if %s does, name its parts: %s", likely, parts)
	}
	return fmt.Errorf("Page %s: the answer of %s has more than one list (%s), and the %s style alone cannot tell which holds the items; %s", command, f.Name, strings.Join(found.lists, ", "), style, how)
}

// namedParts is a style's spec with every part named, as a hook must give
// it to name Items, the list that holds the items.
func namedParts(spec commandspec.PagingSpec, items string) commandspec.PagingSpec {
	spec.Items = items
	return spec
}
