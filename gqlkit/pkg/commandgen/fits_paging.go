package commandgen

import (
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/ubgo/gqlkit/gqlkit/pkg/jqshape"
)

// pagingPart is one part of a PagingSpec: the path or the argument it
// names, and the kinds of value the paging reads or fills there.
type pagingPart struct {
	name, text string
	takes      []valueKind
	says       string
}

var (
	pagingNumber   = []valueKind{kindNumber}
	pagingPosition = []valueKind{kindText, kindNumber}
)

// pagingPaths are the parts that read the answer.
func pagingPaths(p *commandspec.PagingSpec) []pagingPart {
	return []pagingPart{
		{"Paging.Items", p.Items, []valueKind{kindList}, "a list"},
		{"Paging.Next", p.Next, pagingPosition, "text or a number"},
		{"Paging.HasNext", p.HasNext, []valueKind{kindBool}, "a boolean"},
		{"Paging.TotalPages", p.TotalPages, pagingNumber, "a number"},
	}
}

// pagingArgs are the parts that name an argument.
func pagingArgs(p *commandspec.PagingSpec) []pagingPart {
	return []pagingPart{
		{"Paging.Limit", p.Limit, pagingNumber, "a number"},
		{"Paging.Cursor", p.Cursor, pagingPosition, "text or a number"},
		{"Paging.Offset", p.Offset, pagingNumber, "a number"},
		{"Paging.Page", p.Page, pagingNumber, "a number"},
	}
}

// pagingFits checks what the paging of a command reads and fills: the
// document selects each path and what is there is of the kind the paging
// takes, and each argument it names is one that can hold a position. A
// path that is misspelt, or that a hook's document leaves out, would
// answer null, which reads as "no more pages": the list would be cut short
// without a word.
func (g *generator) pagingFits(c *commandspec.Command) []error {
	p := c.Paging
	if p == nil || c.Document == "" {
		return nil
	}
	var errs []error
	answer := g.answer(c)
	if answer == nil {
		return nil // documentFits says so
	}
	for _, part := range pagingPaths(p) {
		v, err := jqFits(part.name, part.text, answer, false)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if part.text != "" && v.Name != "" && v.Kind != kindAny && !slices.Contains(part.takes, v.Kind) {
			errs = append(errs, &fitError{part.name, part.text, v.What() + ", not " + part.says})
		}
	}
	if p.Start != nil && *p.Start < 0 {
		errs = append(errs, misfit("Paging.Start", "%d; the first page is 0 or more", *p.Start))
	}
	if p.Max < 0 {
		errs = append(errs, misfit("Paging.Max", "%d; it must be 0 (no known limit) or more", p.Max))
	}
	if len(errs) == 0 {
		errs = rowsFit(p, answer)
	}
	return append(errs, g.pagingArgsFit(c)...)
}

// rowsFit checks that a run can count the rows the server put on a page,
// where only that says whether more follow, or where the next page starts:
// Items comes from one list of the answer, or is a list of it as it stands.
func rowsFit(p *commandspec.PagingSpec, answer *jqValue) []error {
	counts := p.Style == commandspec.PagingOffset || p.Style == commandspec.PagingPage && p.HasNext == "" && p.TotalPages == ""
	if !counts || answer.Kind != kindObject || p.Items == "" {
		return nil
	}
	lists := jqshape.Lists(p.Items, answer)
	out, _ := jqshape.Misses(p.Items, answer, false)
	inLists := out.Elem != nil && strings.Count(out.Elem.Name, "[]") > 1
	if len(lists) == 1 && !inLists || len(lists) == 0 && out.Name != "" {
		return nil
	}
	const way = "a run counts the rows of a page to tell where the pages end, so Items reads the items of one list it names ([.rows[] | select(.live)])"
	if inLists {
		return []error{misfit("Paging.Items", "%s gives the items of lists inside a list (%s); %s", p.Items, strings.TrimSuffix(out.Elem.Name, "[]"), way)}
	}
	if len(lists) == 0 {
		return []error{misfit("Paging.Items", "%s does not say which list of the answer it reads; %s", p.Items, way)}
	}
	return []error{misfit("Paging.Items", "%s reads %s; %s", p.Items, strings.Join(lists, " and "), way)}
}

// pagingArgsFit checks the arguments a paging spec names.
func (g *generator) pagingArgsFit(c *commandspec.Command) []error {
	var errs []error
	p, taken := c.Paging, map[string]string{}
	for _, part := range pagingArgs(p) {
		if part.text == "" {
			continue
		}
		a := c.Arg(part.text)
		if a == nil {
			errs = append(errs, misfit(part.name, "%s", c.NoArg(part.text)))
			continue
		}
		if by := taken[part.text]; by != "" {
			errs = append(errs, misfit(by, "it is the argument of %s too, %s", part.name, part.text))
			continue
		}
		taken[part.text] = part.name
		if t := g.sentType(c, a); t != nil {
			if v := g.namedValue("", t, nil); v.Kind != kindAny && (!slices.Contains(part.takes, v.Kind) || v.Enum != nil) {
				errs = append(errs, misfit(part.name, "argument %s is %s, not %s", part.text, t.String(), part.says))
			}
		}
	}
	return errs
}
