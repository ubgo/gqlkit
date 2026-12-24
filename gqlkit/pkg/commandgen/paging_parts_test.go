package commandgen

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// P31: a part whose name says another direction, or another unit, than its style
// reads would give a piece of the list for the whole, exit 0.
func TestThePartsOfAPageGoTogether(t *testing.T) {
	t.Parallel()
	const sdl = `
type Query { items(first: Int, after: String, last: Int, before: String, limit: Int, offset: Int, skip: Int, page: Int, pageSize: Int, cursor: String, in: In): C! }
input In { last: Int before: String page: Int }
type C { nodes: [I!]! pageInfo: P! total: Int totalCount: Int totalPages: Int next: String prevCursor: String hasNext: Boolean hasPrevious: Boolean pages: N } type I { id: ID! } type N { total: Int last: Int }
type P { hasNextPage: Boolean! endCursor: String hasPreviousPage: Boolean! startCursor: String }`
	relay := func(limit, cursor string) commandspec.PagingSpec {
		return commandspec.PagingSpec{Style: commandspec.PagingRelay, Limit: limit, Cursor: cursor}
	}
	cursor := func(limit, cursor, next string) commandspec.PagingSpec {
		return commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: limit, Cursor: cursor, Next: next}
	}
	offset := func(limit, offset, total string) commandspec.PagingSpec {
		return commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: limit, Offset: offset, Total: total}
	}
	page := func(limit, page, hasNext, pages string) commandspec.PagingSpec {
		return commandspec.PagingSpec{Style: commandspec.PagingPage, Limit: limit, Page: page, HasNext: hasNext, TotalPages: pages}
	}
	for _, tc := range []struct {
		spec commandspec.PagingSpec
		want string // "" generates
	}{
		{relay("first", "after"), ""},
		{relay("", "after"), ""},
		{relay("limit", "cursor"), ""},
		{relay("last", "before"), "Paging.Limit is last and Paging.Cursor is before, which page backward, and the style relay pages forward: first and after"},
		{relay("first", "before"), "Paging.Cursor is before, which pages backward, and the style relay pages forward: first and after"},
		{relay("in.last", "after"), "Paging.Limit is in.last, which pages backward"},
		{cursor("limit", "cursor", "next"), ""},
		{cursor("limit", "before", "next"), ""},
		{cursor("last", "before", "pageInfo.startCursor"), ""},
		{cursor("limit", "cursor", "prevCursor"), ""},
		{cursor("last", "before", "pageInfo.endCursor"), "Paging.Limit is last and Paging.Cursor is before, which page backward, and Paging.Next is pageInfo.endCursor, which pages forward"},
		{cursor("first", "before", "pageInfo.startCursor"), "and Paging.Limit is first, which pages forward"},
		{cursor("first", "after", "pageInfo.startCursor"), "Paging.Next is pageInfo.startCursor, which pages backward"},
		{cursor("limit", "after", "hasNext"), "Paging.Next: hasNext is Boolean, which cannot be a cursor"},
		{offset("limit", "offset", "total"), ""},
		{offset("limit", "skip", "totalCount"), ""},
		{offset("last", "offset", ""), "Paging.Limit is last, which pages backward, and the style offset pages forward"},
		{offset("limit", "page", ""), "Paging.Offset is page, by its name the number of a page; the style page"},
		{offset("limit", "in.page", ""), "Paging.Offset is in.page"},
		{offset("limit", "offset", "totalPages"), "Paging.Total is totalPages, by its name the number of pages"},
		{offset("page", "offset", ""), "Paging.Limit is page"},
		{page("pageSize", "page", "hasNext", ""), ""},
		{page("pageSize", "page", "", "totalPages"), ""},
		{page("pageSize", "page", "", "pages.total"), ""},
		{page("pageSize", "page", "", "pages.last"), ""},
		{page("pageSize", "page", "hasPrevious", ""), "Paging.HasNext is hasPrevious, which pages backward"},
		{page("pageSize", "page", "", "totalCount"), "Paging.TotalPages is totalCount, by its name the number of items"},
		{page("pageSize", "skip", "hasNext", ""), "Paging.Page is skip, by its name the number of items to pass over; the style offset"},
		{page("offset", "page", "hasNext", ""), "Paging.Limit is offset"},
	} {
		tc.spec.Items = "nodes"
		_, err := front(t, sdl, Config{InputObjects: InputObjects{Flatten: commandspec.Ptr(1)}}, Hook(func(m *Model) error { return m.Page(m.Field("items"), tc.spec) }))
		if (err != nil) != (tc.want != "") || err != nil && !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%+v: %v, want %q", tc.spec, err, tc.want)
		}
	}
}
