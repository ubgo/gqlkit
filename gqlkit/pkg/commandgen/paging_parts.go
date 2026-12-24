package commandgen

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The names of a page's parts say which way it goes and what is counted. Parts
// that contradict each other, or what their style reads, end a list after one
// page with no fault to be seen, since every request alone is a good one.

// The words of a name, without its case and signs. Any other says nothing:
// limit, cursor and next go with every style and both ways.
var (
	forwardWords  = []string{"first", "after", "endcursor", "hasnextpage"}
	backwardWords = []string{"last", "before", "startcursor", "prevcursor", "previouscursor", "haspreviouspage", "hasprevpage", "hasprevious", "hasprev"}
	unitWords     = map[string]string{
		"offset": countOffset, "skip": countOffset,
		"page": countPage, "pagenumber": countPage, "pageno": countPage, "pageindex": countPage,
		"totalcount": countItems, "totalitems": countItems,
		"totalpages": countPages, "pagecount": countPages,
	}
)

// What a number of a page counts, as a message says it.
const (
	countOffset = "the number of items to pass over"
	countPage   = "the number of a page"
	countItems  = "the number of items"
	countPages  = "the number of pages"
)

// partUnits is what a part counts; a page size may be called none of these.
var partUnits = map[string]string{"Limit": "the page size", "Offset": countOffset, "Page": countPage, "Total": countItems, "TotalPages": countPages}

// styleOf is the style that a number belongs to, where another one was named.
var styleOf = map[string]string{countOffset: "; the style offset takes one", countPage: "; the style page takes one"}

func partWord(path string) string {
	return strings.ToLower(strings.ReplaceAll(path[strings.LastIndex(path, ".")+1:], "_", ""))
}

// checkPartsAgree checks every part a style writes or reads against the others.
func checkPartsAgree(p *commandspec.PagingSpec) []error {
	var errs []error
	var forward, backward []string
	for _, part := range append(pageArgs(p), pageFields(p)...) {
		word := partWord(part.name)
		unit, counts := partUnits[part.setting]
		if is := unitWords[word]; counts && is != "" && is != unit {
			errs = append(errs, fmt.Errorf("the part Paging.%s is %s, by its name %s%s; it must be %s", part.setting, part.name, is, styleOf[is], unit))
		}
		switch is := "Paging." + part.setting + " is " + part.name; {
		case part.setting == "Total" || part.setting == "TotalPages" || strings.HasPrefix(part.setting, "Style"):
		case slices.Contains(forwardWords, word):
			forward = append(forward, is)
		case slices.Contains(backwardWords, word):
			backward = append(backward, is)
		}
	}
	says := func(parts []string, way string) string {
		if len(parts) == 1 {
			return parts[0] + ", which pages " + way
		}
		return joinAnd(parts) + ", which page " + way
	}
	switch {
	case len(backward) == 0:
	case p.Style == commandspec.PagingRelay:
		errs = append(errs, fmt.Errorf("%s, and the style relay pages forward: first and after", says(backward, "backward")))
	case p.Style != commandspec.PagingCursor:
		errs = append(errs, fmt.Errorf("%s, and the style %s pages forward", says(backward, "backward"), p.Style))
	case len(forward) > 0:
		errs = append(errs, fmt.Errorf("%s, and %s; name parts of one direction", says(backward, "backward"), says(forward, "forward")))
	}
	return errs
}
