package commandspec

// Paging is List.Paging: page size, the stop and the parts each style reads.
type Paging struct {
	Relay    *RelayPaging  `json:"relay,omitempty"`
	Cursor   *CursorPaging `json:"cursor,omitempty"`
	Offset   *OffsetPaging `json:"offset,omitempty"`
	PageSize int           `json:"pageSize,omitempty"`
	MaxItems int           `json:"maxItems,omitempty"`
}

// RelayPaging names the parts of a Relay connection.
type RelayPaging struct {
	First    string   `json:"first"`
	After    string   `json:"after"`
	PageInfo string   `json:"pageInfo"`
	HasNext  string   `json:"hasNext"`
	End      string   `json:"end"`
	Items    []string `json:"items"`
}

// CursorPaging names the parts of a cursor page.
type CursorPaging struct {
	Limit  []string `json:"limit"`
	Cursor []string `json:"cursor"`
	Next   []string `json:"next"`
	Items  string   `json:"items,omitempty"`
}

// OffsetPaging names the parts of an offset page.
type OffsetPaging struct {
	Limit  []string `json:"limit"`
	Offset []string `json:"offset"`
	Items  string   `json:"items,omitempty"`
}

// PagingSpec is how a command is paged: which arguments carry the page
// size and position, and jq paths into the answer. A hook hands one to
// Model.Page and the runner reads the finished one.
//
// With a Style alone (and Max), Model.Page finds the parts by that style's
// names (List.Paging), in an answer with one list; naming any part (Limit, Cursor, Offset, Page, Next,
// HasNext, TotalPages, Items) states them all instead.
type PagingSpec struct {
	Style  string `json:"style"`
	Limit  string `json:"limit,omitempty"`
	Cursor string `json:"cursor,omitempty"`
	Offset string `json:"offset,omitempty"`
	// Page is the argument that takes the page number (style page).
	Page string `json:"page,omitempty"`
	Next string `json:"next,omitempty"`
	// HasNext is a jq path to a boolean that says another page follows.
	HasNext string `json:"hasNext,omitempty"`
	// TotalPages is a jq path to the number of pages (style page).
	TotalPages string `json:"totalPages,omitempty"`
	// Start is the number of the first page (style page); nil means
	// DefaultPageStart. A pointer, because an API may count from 0.
	Start *int   `json:"start,omitempty"`
	Items string `json:"items"`
	// Keep are the fields the paths above read below the place --select
	// replaces ("id", "page.next"): a paged run refuses a --select without
	// them. Set by the generator after the hooks.
	Keep []string `json:"keep,omitempty"`
	// Max is the largest page the server allows (0: no known limit).
	Max int `json:"max,omitempty"`
}

// NamesParts reports whether the spec names any part of the paging (else
// Model.Page finds the parts by the style's names).
func (p *PagingSpec) NamesParts() bool {
	return p.Limit != "" || p.Cursor != "" || p.Offset != "" || p.Page != "" || p.Next != "" || p.HasNext != "" || p.TotalPages != "" || p.Items != ""
}

// FirstPage is the number of the first page (style page).
func (p *PagingSpec) FirstPage() int {
	if p.Start == nil {
		return DefaultPageStart
	}
	return *p.Start
}
