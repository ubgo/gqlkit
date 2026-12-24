package commands

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Pager is how an API hands out a long list: one of the four structs below.
//
// The ...Var names are arguments, or fields of an input object
// ("page.limit"). Items, Next, Total, HasNext and TotalPages are paths of
// fields in the root field's value ("page.next"); a path goes through lists
// ("edges.node"). Items "" is the answer itself.
//
// PageSize is what a page is asked for when nobody says, Max the most the API
// takes (0: no limit), and MaxItems where a run without --limit stops.
type Pager interface{ pager() pages }

// pages is a style with the parts every style has; step says after each page
// where the next one starts.
type pages struct {
	limitVar, positionVar, items string
	pageSize, max, maxItems      int
	// start is the position of the first page when nobody says; nil sends none.
	start any
	// sameSize asks every page in one size: where page N starts depends on it.
	sameSize bool
	step     func(page any, rows int, position any) (next any, more moreState, err error)
	// total is the path of the count that ends the run, "" for none.
	total string
	// reads are the paths step reads.
	reads []string
}

// moreState is whether more items follow a page.
type moreState int

const (
	ended    moreState = iota
	unsaid             // the answer does not say: the next page does
	follows            // the server said so
	unmarked           // the end mark is null, and no page follows
)

// PageRequest is what the person asked for.
type PageRequest struct {
	Limit *Flag[int]
	All   *Flag[bool]
}

// OffsetPages count the rows received. The run ends at Total, the path of the
// number of all rows, or on an empty page without one or past it, since such a
// total is wrong. A short page may only mean that the server caps the page size.
type OffsetPages struct {
	LimitVar, OffsetVar, Items, Total string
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
// either, or past TotalPages, an empty page does.
type NumberPages struct {
	PageVar, LimitVar, HasNext, TotalPages, Items string
	// Start is the number of the first page.
	Start                   int
	PageSize, Max, MaxItems int
}

func (p OffsetPages) pager() pages {
	return pages{
		limitVar: p.LimitVar, positionVar: p.OffsetVar, items: p.Items, pageSize: p.PageSize, max: p.Max, maxItems: p.MaxItems, start: p.Start, total: p.Total, reads: []string{p.Total},
		step: func(page any, rows int, position any) (any, moreState, error) {
			at, err := wholeAt(position, "")
			if err != nil {
				return nil, ended, err
			}
			next := *at + rows
			total, err := countAt(page, p.Total)
			switch {
			case err != nil:
				return nil, ended, err
			case total != nil && next < *total:
				return next, follows, nil
			case rows == 0 && total == nil && p.Total != "":
				return nil, unmarked, nil
			case rows == 0, total != nil && next == *total:
				return nil, ended, nil
			}
			// There is no total, or more rows than it says came: it is wrong.
			return next, unsaid, nil
		},
	}
}

func (p CursorPages) pager() pages {
	return pages{
		limitVar: p.LimitVar, positionVar: p.CursorVar, items: p.Items, pageSize: p.PageSize, max: p.Max, maxItems: p.MaxItems, reads: []string{p.Next},
		step: func(page any, _ int, _ any) (any, moreState, error) {
			if in, _, nested := cutLast(p.Next); nested && output.At(page, in) == nil {
				return nil, unmarked, nil // what holds the cursor is null
			}
			return cursorAt(page, p.Next, ended)
		},
	}
}

func (p RelayPages) pager() pages {
	return pages{
		limitVar: p.FirstVar, positionVar: p.AfterVar, items: p.Items, pageSize: p.PageSize, max: p.Max, maxItems: p.MaxItems, reads: []string{"pageInfo.hasNextPage", "pageInfo.endCursor"},
		step: func(page any, _ int, _ any) (any, moreState, error) {
			more, err := boolAt(page, "pageInfo.hasNextPage")
			if err != nil || more != nil && !*more {
				return nil, ended, err
			}
			state := unmarked
			if more != nil {
				state = follows
			}
			return cursorAt(page, "pageInfo.endCursor", state)
		},
	}
}

func (p NumberPages) pager() pages {
	return pages{
		limitVar: p.LimitVar, positionVar: p.PageVar, items: p.Items, pageSize: p.PageSize, max: p.Max, maxItems: p.MaxItems, start: p.Start, sameSize: true, total: p.TotalPages, reads: []string{p.HasNext, p.TotalPages},
		step: func(page any, rows int, position any) (any, moreState, error) {
			at, err := wholeAt(position, "")
			if err != nil {
				return nil, ended, err
			}
			next := *at + 1
			more, err := boolAt(page, p.HasNext)
			if err != nil {
				return nil, ended, err
			}
			total, err := countAt(page, p.TotalPages)
			if err != nil {
				return nil, ended, err
			}
			switch {
			case more != nil && *more, total != nil && next < p.Start+*total:
				return next, follows, nil
			case rows == 0 && more == nil && total == nil && p.HasNext+p.TotalPages != "":
				return nil, unmarked, nil
			case more != nil, rows == 0, total != nil && next == p.Start+*total:
				return nil, ended, nil
			}
			return next, unsaid, nil
		},
	}
}

// cursorAt is the next cursor of a page; none leaves state.
func cursorAt(page any, path string, state moreState) (any, moreState, error) {
	switch next := output.Plain(output.At(page, path)).(type) {
	case nil:
		return nil, state, nil
	case string:
		if next == "" {
			return nil, state, nil
		}
		return next, follows, nil
	case json.Number:
		return next, follows, nil
	}
	return nil, ended, wrongPage(path, "a cursor")
}

func boolAt(page any, path string) (*bool, error) {
	switch v := output.At(page, path).(type) {
	case nil:
		return nil, nil
	case bool:
		return &v, nil
	default:
		if path == "" {
			return nil, nil
		}
		return nil, wrongPage(path, "true or false")
	}
}

// countAt is the count a page gives at a path, nil where the pager names none.
func countAt(page any, path string) (*int, error) {
	if path == "" {
		return nil, nil
	}
	return wholeAt(page, path)
}

func wholeAt(page any, path string) (*int, error) {
	v := output.At(page, path)
	if v == nil {
		return nil, nil
	}
	n, err := readInt(output.Text(v))
	if err != nil {
		return nil, wrongPage(path, "a whole number")
	}
	return &n, nil
}

func wrongPage(path, kind string) error {
	return &Error{Code: CodeAPIError, Message: "the page's " + cmpText(path, "answer") + " is not " + kind, Exit: ExitAPIError}
}

// Pages sends the request and prints the answer. With neither --limit nor
// --all it is one request, printed as the server answers. --limit N prints the
// first N items and --all every one, in as many requests as that takes; in a
// pipe that is one JSON item per line.
//
// What vars hold at the size and position arguments is the page size and
// where the run starts.
func Pages[V, R any](c *Ctx, _ *Output, op *Operation[V, R], vars V, p Pager, req PageRequest) error {
	limit, limited, err := req.Limit.Get()
	if err != nil {
		return err
	}
	all, _, err := req.All.Get()
	if err != nil {
		return err
	}
	o := operation(*op)
	sent, err := varsOf(c, o.Document, vars)
	if err != nil {
		return err
	}
	pages := p.pager()
	if err := pages.sized(sent); err != nil {
		return err
	}
	if !limited && !all {
		return c.runOnce(&o, sent, reflect.TypeFor[R]())
	}
	w := &walk{c: c, op: &o, answer: reflect.TypeFor[R](), pages: pages, vars: sent, limited: limited, seen: map[string]bool{}}
	w.most = w.maxItems
	if limited {
		w.most = limit
	}
	w.begin()
	return w.run()
}

// sized refuses a page size no page can have, on one request too: the server
// would answer it with nothing, or with a page of its own size.
func (p pages) sized(vars map[string]any) error {
	given := valueAt(vars, p.limitVar)
	if p.limitVar == "" || given == nil {
		return nil
	}
	if size, err := readInt(output.Text(given)); err != nil || size < 1 {
		return usage("the page size (%s) must be 1 or more", p.limitVar)
	}
	return nil
}

// walk is one run through the pages.
type walk struct {
	pages
	c      *Ctx
	op     *operation
	answer reflect.Type
	vars   map[string]any

	format Format
	// stream prints each page's items as they come.
	stream bool
	// size is the page size to ask for; 0 leaves it to the API.
	size     int
	position any
	// most is where the run stops; limited whether --limit set it.
	most    int
	limited bool

	kept  []any
	count int
	// idle are the pages in a row that gave no item.
	idle int
	seen map[string]bool
	// said is the largest total a page gave, shrunk that a later one gave less.
	said   int
	shrunk bool
	// last are the items of the page before.
	last []any
	// taken is whether a page was read to its end, gap which end mark the last one
	// lacks against the schema.
	taken bool
	gap   string
	// partial is the first error of a page that came with data, or why the
	// pages could not be followed to their end.
	partial error
}

// maxIdle is how many pages in a row may give no item: a server that filters
// after it cut the pages gives some, a broken one gives them for ever.
const maxIdle = 100

func (w *walk) begin() {
	c := w.c
	w.format = c.format()
	w.stream = w.format.f.Kind == commandspec.FormatJSON && !c.flags.jq.given && !c.app.terminal().Out
	w.size = w.pageSize
	given := valueAt(w.vars, w.limitVar)
	if w.limitVar == "" {
		w.size = 0
	}
	if given != nil && w.limitVar != "" {
		w.size, _ = readInt(output.Text(given)) // sized has read it
	}
	if w.max > 0 {
		w.size = min(w.size, w.max)
	}
	w.position = valueAt(w.vars, w.positionVar)
	if w.sameSize {
		switch {
		case given != nil: // where the run starts depends on it
		case w.position != nil:
			w.size = 0 // "page 3" means the third of the API's own pages
		default:
			w.size = min(w.size, w.most)
		}
	}
	if w.position == nil {
		w.position = w.start
	}
}

func (w *walk) run() error {
	for {
		page, err := w.next()
		done := page == nil || err != nil
		if !done {
			done, err = w.take(page)
		}
		if err = w.part(err); err != nil {
			return err
		}
		if done {
			break
		}
		w.taken = true
	}
	if !w.stream {
		if w.kept == nil {
			w.kept = []any{}
		}
		if err := w.c.show(w.kept, w.format, ""); err != nil {
			return err
		}
	}
	return w.partial
}

// part makes err, which ends the run before the end of the list, the reason why
// what came is a part of it; it is err itself where nothing came yet, on Ctrl-C
// and where the items cannot be printed.
func (w *walk) part(err error) error {
	var e *Error
	if !w.taken && w.count == 0 || w.c.run.ctx.Err() != nil || !errors.As(err, &e) || e.Exit == ExitOutputFailed {
		return err
	}
	said := *e
	said.Exit, said.Message = ExitPartial, fmt.Sprintf("%s (the list is a part: the run ended after %d items)", e.Message, w.count)
	w.partial = &said
	return nil
}

// next asks for the next page.
func (w *walk) next() (*answer, error) {
	vars := w.vars
	if w.size > 0 {
		size := w.size
		if !w.sameSize {
			// Past the most, one more item tells whether any follow.
			size = min(size, max(w.most-w.count, 1))
		}
		vars = withAt(vars, w.limitVar, size)
	}
	if w.position != nil {
		vars = withAt(vars, w.positionVar, w.position)
	}
	a, err := w.c.ask(w.op, vars, true)
	var e *Error
	if errors.As(err, &e) && e.Code == CodeNotFound && len(w.seen) > 0 && w.op.Nullable {
		w.cut(CodePagingCut, "the server said that more items follow and gave no page there; stopped after %d", w.count)
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	w.seen[output.Text(w.position)] = true
	if a.partial != nil {
		w.partial = cmp.Or(w.partial, error(a.partial))
		return a, nil
	}
	if why := lacks(a.v, w.answer, w.items, "data"); why != "" {
		return nil, wrongAnswer(why)
	}
	for _, path := range w.reads {
		w.gap = cmpText(w.gap, lacks(a.v, w.answer, path, "data"))
	}
	if err = w.c.fits(a, w.answer); err != nil && w.gap != "" && strings.HasSuffix(err.Error(), w.gap) {
		err = nil // the items are printed before the run says so
	}
	return a, err
}

// lacks says which field on a path the paging reads is missing from a page, or
// null where t allows none. --select leaves these fields in the document and
// takes the type off the answer, and without them a cut list looks whole.
func lacks(v any, t reflect.Type, path, at string) string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	o, is := v.(*output.Object)
	if path == "" || !is || t.Kind() != reflect.Struct {
		return "" // the end, a null that may be, or the items
	}
	name, rest, _ := strings.Cut(path, ".")
	for i := range t.NumField() {
		f := t.Field(i)
		key, options, _ := strings.Cut(f.Tag.Get("json"), ",")
		x, has := o.Values[name]
		switch {
		case key != name:
			continue
		case !has:
			return at + " has no field " + name
		case x == nil && f.Type.Kind() != reflect.Pointer && !strings.Contains(options, "omitzero"):
			return at + "." + name + " is null, and must not be"
		}
		return lacks(x, f.Type, rest, at+"."+name)
	}
	return ""
}

// withAt is vars with v at a path; what is on the way is copied.
func withAt(vars map[string]any, path string, v any) map[string]any {
	out := maps.Clone(vars)
	if out == nil {
		out = map[string]any{}
	}
	name, rest, nested := strings.Cut(path, ".")
	if nested {
		inner, _ := out[name].(map[string]any)
		v = withAt(inner, rest, v)
	}
	out[name] = v
	return out
}

// take prints or keeps a page's items, and finds where the next page starts.
func (w *walk) take(a *answer) (done bool, err error) {
	page, shown := a.v, w.c.masked(a.v, a.secrets, w.op.ShowSecrets, w.format)
	items, ok := output.ListAt(shown, w.items)
	if !ok {
		return true, wrongPage(cmpText(w.items, "answer"), "a list")
	}
	if raw, _ := output.ListAt(page, w.items); a.partial == nil && w.again(raw) {
		w.cut(CodePagingLoop, "the server sent the same page again; stopped after %d items", w.count)
		return true, nil
	}
	left := w.most - w.count
	kept := items[:min(len(items), left)]
	w.count += len(kept)
	if err := w.keep(kept); err != nil {
		return true, err
	}
	if w.gap != "" {
		w.cut(CodePagingCut, "%s, so nothing says whether more items follow; stopped after %d", w.gap, w.count)
		return true, nil
	}
	next, more, err := w.step(page, len(items), w.position)
	if err != nil {
		return true, err
	}
	if err := w.compareTotal(page); err != nil {
		return true, err
	}
	return w.follow(next, more, len(items), len(items) > len(kept)), nil
}

// again is whether a page is the one before it, or the start of it where only
// so many items were asked for. Two equal rows in that one show that the rows do not
// tell the items apart, as a list of states does, and then it proves nothing.
func (w *walk) again(items []any) bool {
	before := w.last
	w.last = items
	if len(items) == 0 || len(items) > len(before) || len(items) < len(before) && (w.sameSize || len(items) < w.most-w.count) || !reflect.DeepEqual(items, before[:len(items)]) {
		return false
	}
	for i, row := range before {
		if slices.ContainsFunc(before[:i], func(other any) bool { return reflect.DeepEqual(row, other) }) {
			return false
		}
	}
	return true
}

// compareTotal notes a total smaller than an earlier page's. Rows were deleted
// meanwhile, which moves later ones to pages already read, or the server
// miscounts: either way the list may not be whole.
func (w *walk) compareTotal(page any) error {
	if w.total == "" {
		return nil
	}
	total, err := wholeAt(page, w.total)
	if err != nil || total == nil {
		return err
	}
	w.shrunk = w.shrunk || *total < w.said
	w.said = max(w.said, *total)
	return nil
}

func (w *walk) keep(items []any) error {
	if !w.stream {
		w.kept = append(w.kept, items...)
		return nil
	}
	var text bytes.Buffer
	for _, x := range items {
		if err := JSON.f.Write(&text, x, output.Options{}); err != nil {
			return w.c.printError(err)
		}
	}
	_, err := w.c.run.out.Write(text.Bytes())
	return w.c.printError(err)
}

// follow decides whether another page is asked for. rows are those the server
// sent, over says that some of them were past the most.
func (w *walk) follow(next any, more moreState, rows int, over bool) (done bool) {
	if w.count >= w.most {
		switch {
		case w.limited:
			return true
		case over || more == follows:
			w.cut(CodePagingCapped, "stopped at %d items, the most one run collects, and more follow; pass --%s N to read up to N", w.count, w.limitName())
			return true
		}
	}
	w.idle++
	if rows > 0 {
		w.idle = 0
	}
	switch {
	case more == ended && w.shrunk:
		w.cut(CodePagingCut, "the server's total became smaller while its pages were read, so items may be missing; stopped after %d", w.count)
		return true
	case more == ended:
		return true
	case more == unmarked:
		w.cut(CodePagingCut, "the page's end mark is null, so nothing says whether more items follow; stopped after %d", w.count)
		return true
	case next == nil:
		w.cut(CodePagingCut, "the server says that more items follow and gives no way to read them; stopped after %d", w.count)
		return true
	case rows == 0 && w.start != nil:
		// By count or by number an empty page is past the end, whatever it says.
		w.cut(CodePagingCut, "the server says that more items follow and sent an empty page; stopped after %d", w.count)
		return true
	case w.idle >= maxIdle:
		w.cut(CodePagingCut, "%d pages in a row had no item; stopped after %d", maxIdle, w.count)
		return true
	}
	if w.start == nil {
		if key := output.Text(next); w.seen[key] {
			w.cut(CodePagingLoop, "the server gave a next cursor it had already given; stopped after %d items instead of reading the same pages again", w.count)
			return true
		}
	}
	w.position = next
	return false
}

func (w *walk) limitName() string {
	name, _ := w.c.app.nameOn(w.c.Cmd, FlagLimit)
	return cmpText(name, FlagLimit)
}

func (w *walk) cut(code, format string, args ...any) {
	if w.partial != nil {
		return
	}
	var e *Error
	if errors.As(internal(format, args...), &e) {
		e.Code, e.Exit = code, ExitPartial
		w.partial = e
	}
}
