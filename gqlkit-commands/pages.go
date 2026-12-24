package commands

// Pager is how an API hands out a long list: one of the four structs below.
//
// The ...Var names are arguments, or fields of an input object
// ("page.limit"). Items, Next, HasNext and TotalPages are paths of fields in
// the root field's value ("page.next"); a path goes through lists
// ("edges.node"). Items "" is the answer itself.
//
// PageSize is what a page is asked for when nobody says, Max the most the API
// takes (0: no limit), and MaxItems where a run without --limit stops.
type Pager interface{ pager() pages }

// pages is what the paging loop asks of a style.
type pages interface{}

// PageRequest is what the person asked for.
type PageRequest struct {
	Limit *Flag[int]
	All   *Flag[bool]
}

// OffsetPages count items: the run ends on a page shorter than asked.
type OffsetPages struct {
	LimitVar, OffsetVar, Items string
	// Start is the schema's default of OffsetVar.
	Start                   int
	PageSize, Max, MaxItems int
}

// CursorPages follow a cursor: the run ends when Next is null or empty.
type CursorPages struct {
	LimitVar, CursorVar, Next, Items string
	PageSize, Max, MaxItems          int
}

// RelayPages follow pageInfo { hasNextPage endCursor }.
type RelayPages struct {
	FirstVar, AfterVar, Items string
	PageSize, Max, MaxItems   int
}

// NumberPages count pages. HasNext or TotalPages says where they end; without
// either a page shorter than asked does, which needs LimitVar.
type NumberPages struct {
	PageVar, LimitVar, HasNext, TotalPages, Items string
	// Start is the number of the first page.
	Start                   int
	PageSize, Max, MaxItems int
}

func (OffsetPages) pager() pages { return nil }
func (CursorPages) pager() pages { return nil }
func (RelayPages) pager() pages  { return nil }
func (NumberPages) pager() pages { return nil }

// Pages sends the request and prints the answer. With neither --limit nor
// --all it is one request, printed as the server answers. --limit N prints the
// first N items and --all every one, in as many requests as that takes; in a
// pipe that is one JSON item per line.
//
// What vars hold at the size and position arguments is the page size and
// where the run starts.
func (o *Output) Pages(c *Ctx, op *Operation, vars map[string]any, p Pager, req PageRequest) error {
	return errStub
}
