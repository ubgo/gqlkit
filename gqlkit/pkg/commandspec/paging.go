package commandspec

// PagingSpec is how a command is paged. Every part is named: arguments by
// their name ("limit", "list.offset") and answer fields by their path from
// the root field ("rows", "page.total", "edges.node").
type PagingSpec struct {
	// Style is PagingOffset, PagingCursor, PagingRelay or PagingPage.
	Style string
	// Limit is the page size argument.
	Limit string
	// Offset (offset), Cursor (cursor and relay) and Page (page) are the
	// position argument.
	Offset, Cursor, Page string
	// Items is where the items are; "" only where the answer is the list.
	Items string
	// Next is the next cursor (cursor; relay reads pageInfo).
	Next string
	// HasNext says whether another page follows (page, cursor).
	HasNext string
	// Total is the number of items (offset), TotalPages of pages (page).
	Total, TotalPages string
	// Start is the first page's number (page); nil is DefaultPageStart.
	Start *int
	// Max is the largest page the server gives; 0 is not known.
	Max int
}

// FirstPage is the number of the first page.
func (p *PagingSpec) FirstPage() int {
	if p.Start == nil {
		return DefaultPageStart
	}
	return *p.Start
}
