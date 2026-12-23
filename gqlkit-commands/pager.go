package commands

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// pager follows the pages of one command for --all and --limit.
type pager struct {
	inv  *invocation
	c    *commandspec.Command
	cl   *call
	spec *commandspec.PagingSpec
	// out prints each page's items as it arrives when it streams; without
	// it (or not streaming) the pages are collected and printed as one
	// list only when every page came back, so a failing page prints
	// nothing. A --jq run collects: its expression sees the whole list.
	out    *stage
	stream bool
	// size is the page size asked for, max where the run stops and limited
	// whether --limit set that stop.
	size, max int
	limited   bool

	limitArg, cursorArg, offsetArg, pageArg *commandspec.Arg

	// Where the next page starts.
	offset, page int
	cursor       any
	// seen are the cursors the server gave: one it gives again is never
	// followed, so a broken API cannot make the run loop.
	seen map[string]bool

	count int
	// read counts the pages read; total is the most total pages a page
	// said (the page style's TotalPages).
	read, total int
	// claimed: the page before said, in HasNext, that another follows.
	claimed bool
	// items are the kept items (real values), pages the pages they came
	// from: the stage masks a page, whose secret paths lead from it.
	items []any
	pages []keptPage
	// partial is the first page's answer that had data and errors (its
	// items are kept), or where the pages could not be followed: the run
	// ends with that error (exit 11).
	partial *Error
}

// runPaged runs a command page by page and prints the items through its
// output stage, streaming them when the output allows.
func (inv *invocation) runPaged(c *commandspec.Command, cl *call, out *stage) error {
	p := inv.newPagerTo(c, cl, out, inv.g.limit)
	if err := p.run(); err != nil {
		return err
	}
	if p.stream {
		if p.partial != nil {
			return p.partial
		}
		return nil
	}
	res, err := p.result()
	if err != nil {
		return err
	}
	return inv.printResult(p.c, res)
}

// newPagerTo is the pager of a paged run of c, at its first page,
// stopping after limit items (0: at the list's MaxItems stop, which ends
// the run with exit 11 when more items follow; a limit above it is the
// person's stop and raises it). With an output stage that streams, each
// page's items print as they come.
func (inv *invocation) newPagerTo(c *commandspec.Command, cl *call, out *stage, limit int) *pager {
	spec := c.Paging
	p := &pager{
		inv: inv, c: c, cl: cl, spec: spec, out: out,
		stream: out != nil && out.streams(),
		size:   inv.list.Paging.PageSize, max: inv.list.Paging.MaxItems,
		limitArg: c.Arg(spec.Limit), cursorArg: c.Arg(spec.Cursor), offsetArg: c.Arg(spec.Offset), pageArg: c.Arg(spec.Page),
		page: spec.FirstPage(), seen: map[string]bool{}, items: []any{},
	}
	if spec.Max > 0 && p.size > spec.Max {
		p.size = spec.Max
	}
	if limit > 0 {
		p.max, p.limited = limit, true
	}
	p.startAt(cl.vars)
	return p
}

// result is the collected items as one list Result (real values).
func (p *pager) result() (*Result, error) {
	res, err := newResult(p.c, p.cl.doc, p.items, p.partial)
	if err != nil {
		return nil, err
	}
	res.items, res.pages = true, p.pages
	return res, nil
}

// run gets every page up to the stop.
func (p *pager) run() error {
	for more := true; more; {
		var err error
		if more, err = p.next(); err != nil {
			return err
		}
	}
	return nil
}

// pageSize is the size the next request asks for: never more than the
// items left before the person's --limit stop, and one more than those
// left before the MaxItems stop, so a page that reaches it tells whether
// more items follow (numbered pages keep one size).
func (p *pager) pageSize() int {
	if p.pageArg != nil {
		return p.size
	}
	left := p.max - p.count
	if !p.limited {
		left++
	}
	return min(p.size, left)
}

// firstVars are the variables of the first page's request.
func (p *pager) firstVars() map[string]any { return p.vars(p.pageSize()) }

// startAt takes the page size and the position the person gave: --all then
// reads from there on, in pages of that size.
func (p *pager) startAt(vars map[string]any) {
	n, given := p.inv.pagingInt(vars, p.limitArg)
	if p.cl.sized && p.limitArg != nil {
		v, _ := getVar(vars, p.limitArg)
		n, given = toInt(v)
	}
	if !given && p.limited && p.limitArg != nil && p.limitArg.Global == commandspec.FlagLimit {
		// --limit is this command's page size too: pages of N items.
		n, given = p.max, true
	}
	if given && n > 0 {
		p.size = n
		if p.spec.Max > 0 {
			p.size = min(n, p.spec.Max)
		}
	}
	if n, ok := p.inv.pagingInt(vars, p.offsetArg); ok {
		p.offset = n
	}
	if n, ok := p.inv.pagingInt(vars, p.pageArg); ok {
		p.page = n
	}
	if p.pageArg != nil && !given {
		// Where page 2 starts depends on the size, so a run of numbered
		// pages has one size from its first page to its last.
		p.size = min(p.size, p.max)
	}
}

// pagingInt is a whole number the person gave for a paging argument. The
// runner's own --limit (Arg.Global) says where to stop, and a default is
// the generator's, so neither counts.
func (inv *invocation) pagingInt(vars map[string]any, a *commandspec.Arg) (int, bool) {
	if a == nil || a.Global != "" {
		return 0, false
	}
	v, ok := getVar(vars, a)
	if !ok {
		return 0, false
	}
	n, ok := toInt(v)
	if def, isInt := toInt(a.Default); a.SendDefault && isInt && n == def && !inv.flags.Changed(a.Flag) {
		return 0, false
	}
	return n, ok
}

// next gets one page and reports whether another follows.
func (p *pager) next() (bool, error) {
	size := p.pageSize()
	pg := *p.cl
	pg.vars = p.vars(size)
	data, partial, err := p.inv.call(&pg)
	if err != nil {
		return false, err
	}
	if p.partial == nil {
		p.partial = partial
	}
	p.read++
	items, got, err := output.PageItems(data, p.c.Paging.Items)
	if errors.Is(err, output.ErrNotList) {
		return false, failure(commandspec.CodeAPIError, commandspec.ExitAPIError, "%s: page %s's items (%s) are not a list", specText(p.c.Name), figure(p.read), specText(p.spec.Items))
	}
	if err != nil {
		return false, err
	}
	end, err := p.nextPage(data, got, size)
	if err != nil {
		return false, err
	}
	p.claimed = end.claimed
	left := len(items) > p.max-p.count
	if err := p.take(data, items); err != nil {
		return false, err
	}
	if p.count >= p.max {
		if !p.limited && (left || end.more || end.cut != cutNone) {
			p.stop(p.cappedError())
		}
		return false, nil
	}
	if end.cut != cutNone {
		p.stop(p.cutError(end))
		return false, nil
	}
	if !end.more {
		return false, nil
	}
	return p.advance(end.next, got)
}

// stop ends the run where the server's pages cannot be followed: the
// items read before print, and the run ends with exit 11. A partial
// page's error, which came first, stays the run's error, and a note says
// the list was cut too.
func (p *pager) stop(err *Error) {
	if p.partial != nil {
		p.inv.note("%s: the pages were cut short too; stopped after %s items", specText(p.c.Name), figure(p.count))
		return
	}
	p.partial = err
}

// cappedError is the exit-11 error of a run that reached the list's
// MaxItems stop while more items follow: the count printed is "at least".
func (p *pager) cappedError() *Error {
	name, kept := specText(p.c.Name), figure(p.count)
	if _, ok := p.inv.flagText(commandspec.FlagLimit); ok {
		return failure(commandspec.CodePagingCapped, commandspec.ExitPartial, "%s: stopped at %s items, the most one run collects, and more items follow; pass %s N to read up to N items", name, kept, specText(p.inv.flagName(commandspec.FlagLimit)))
	}
	return failure(commandspec.CodePagingCapped, commandspec.ExitPartial, "%s: stopped at %s items, the most one run collects, and more items follow", name, kept)
}

// cutError is the exit-11 error of a page that says more pages follow
// but gives no way to read them.
func (p *pager) cutError(end pageEnd) *Error {
	name, page, kept := specText(p.c.Name), figure(p.read), figure(p.count)
	switch end.cut {
	case cutNoCursor:
		return failure(commandspec.CodePagingCut, commandspec.ExitPartial, "%s: page %s gave no next cursor (%s) though %s said more pages follow; stopped after %s items", name, page, specText(p.spec.Next), specText(p.spec.HasNext), kept)
	case cutNull:
		return failure(commandspec.CodePagingCut, commandspec.ExitPartial, "%s: page %s is null where a page was due; stopped after %s items", name, page, kept)
	case cutUnsaid:
		says := cmp.Or(p.spec.HasNext, p.spec.TotalPages)
		return failure(commandspec.CodePagingCut, commandspec.ExitPartial, "%s: page %s does not say whether more pages follow (%s is null); stopped after %s items", name, page, specText(says), kept)
	case cutShrunk:
		return failure(commandspec.CodePagingCut, commandspec.ExitPartial, "%s: page %s says %s pages where an earlier page said %s; stopped after %s items", name, page, figure(end.total), figure(end.said), kept)
	}
	return failure(commandspec.CodePagingCut, commandspec.ExitPartial, "%s: page %s was empty though the server said more pages follow; stopped after %s items", name, page, kept)
}

// wrongShape is the error of a page whose paging value at path (HasNext,
// TotalPages, Next) is not of the kind the paging reads: the answer is
// not what the schema says (exit 1).
func (p *pager) wrongShape(path, kind string) error {
	return failure(commandspec.CodeAPIError, commandspec.ExitAPIError, "%s: page %s's %s is not %s", specText(p.c.Name), figure(p.read), specText(path), specText(kind))
}

// vars is the call's variables with the page's size and position.
func (p *pager) vars(size int) map[string]any {
	vars := output.Clone(p.cl.vars).(map[string]any)
	if p.limitArg != nil {
		setVar(vars, p.limitArg, size)
	}
	if p.cursorArg != nil && p.cursor != nil {
		setVar(vars, p.cursorArg, p.cursor)
	}
	if p.offsetArg != nil && p.spec.Style == commandspec.PagingOffset {
		setVar(vars, p.offsetArg, p.offset)
	}
	if p.pageArg != nil {
		setVar(vars, p.pageArg, p.page)
	}
	return vars
}

// take prints or keeps a page's items, up to the stop.
func (p *pager) take(page any, items []any) error {
	n := min(len(items), p.max-p.count)
	p.count += n
	if p.stream {
		return p.out.streamPage(page, n)
	}
	p.items = append(p.items, items[:n]...)
	p.pages = append(p.pages, keptPage{data: page, n: n})
	return nil
}

// advance moves to the page after one that gave got items, and reports
// whether there is one; next is the cursor the page gave.
func (p *pager) advance(next any, got int) (bool, error) {
	switch p.spec.Style {
	case commandspec.PagingOffset:
		p.offset += got
		return true, nil
	case commandspec.PagingPage:
		p.page++
		return true, nil
	}
	key := fmt.Sprint(next)
	if p.seen[key] {
		// Every page so far gave one new cursor.
		p.stop(failure(commandspec.CodePagingLoop, commandspec.ExitPartial, "%s: page %s gave a next cursor the server already gave; stopped after %s items instead of reading the same pages again", specText(p.c.Name), figure(p.read), figure(p.count)))
		return false, nil
	}
	p.seen[key] = true
	p.cursor = next
	return true, nil
}

// pageEnd is what a page says of the pages after it: whether another
// follows and where it starts (next), or why the run cannot go on though
// the server says more pages follow (cut; with the total pages a page
// said and the most an earlier page said). claimed: HasNext said so (more
// may also be read from a full page or a cursor).
type pageEnd struct {
	next        any
	more        bool
	claimed     bool
	cut         cutKind
	total, said int
}

// cutKind is why a run's pages cannot be followed.
type cutKind int

const (
	cutNone     cutKind = iota
	cutEmpty            // an empty page that says more follow
	cutNoCursor         // more pages said, no next cursor given
	cutShrunk           // fewer total pages than an earlier page said
	cutNull             // a page that is null, after the first
	cutUnsaid           // its end marker is null, and nothing else tells
)

// nextPage reads what a page that gave got of size items says of the
// pages after it. A short page ends offset paging; the page style ends
// on hasNext false, the last page (totalPages), else a short page; relay
// and cursor styles with hasNext end on hasNext false, those without on
// no next cursor or an empty page. A page that says more pages follow
// but is empty, gives no next cursor, or says fewer total pages than an
// earlier page said is cut (exit 11); hasNext that is not a boolean and
// total pages that are not a whole number are a wrong-shaped page (exit
// 1). A marker that is null or missing says nothing, so the style's other
// signs decide: an earlier page's total, a full page, a cursor. Where none
// can, and where a page after the first is null, the list is cut (exit
// 11): a run never ends with exit 0 because the server left the end out.
func (p *pager) nextPage(data any, got, size int) (pageEnd, error) {
	if p.read > 1 && output.PageGone(data, p.spec.Items) {
		return pageEnd{cut: cutNull}, nil
	}
	plain := output.Plain(data)
	switch p.spec.Style {
	case commandspec.PagingOffset:
		return pageEnd{more: got > 0 && got >= size}, nil
	case commandspec.PagingPage:
		return p.numberedEnd(plain, got, size)
	}
	return p.cursorEnd(plain, got)
}

// emptyCut is the cut of an empty page that says more pages follow.
var emptyCut = pageEnd{cut: cutEmpty}

// readPath reads a paging path of a page. A path that fails would read
// as "no more pages" and cut the list short without a word: a path of field
// names fails only on an answer of the wrong shape (exit 1, api_error), any
// other jq may be the app's mistake. More than one result says neither yes
// nor no, so it is refused too.
func (p *pager) readPath(plain any, name, path string) (any, error) {
	v, results, err := jqx.Only(path, plain, nil)
	switch {
	case err == nil && results > 1:
		return nil, internal("Paging.%s %s gives %s results; paging reads one", specText(name), specText(path), figure(results))
	case err == nil:
		return v, nil
	case simplePath.MatchString(path):
		return nil, p.wrongShape(path, "there: a list or a plain value stands where the page has an object")
	}
	return nil, internal("Paging.%s %s: %s", specText(name), specText(path), jqFailure(err))
}

// hasNext reads the page's HasNext, which must be a boolean; said is false
// where it is null or missing (or the paging names none).
func (p *pager) hasNext(plain any) (more, said bool, err error) {
	if p.spec.HasNext == "" {
		return false, false, nil
	}
	v, err := p.readPath(plain, "HasNext", p.spec.HasNext)
	if err != nil || v == nil {
		return false, false, err
	}
	more, said = v.(bool)
	if !said {
		return false, false, p.wrongShape(p.spec.HasNext, "true or false")
	}
	return more, true, nil
}

// totalPages reads the most total pages the pages so far said (0: none
// did) and what this page said (said is false where it is null or missing).
func (p *pager) totalPages(plain any) (total int, said bool, err error) {
	if p.spec.TotalPages == "" {
		return 0, false, nil
	}
	v, err := p.readPath(plain, "TotalPages", p.spec.TotalPages)
	if err != nil || v == nil {
		return p.total, false, err
	}
	total, said = toInt(v)
	if !said || total < 0 {
		return 0, false, p.wrongShape(p.spec.TotalPages, "a whole number")
	}
	return total, true, nil
}

// numberedEnd is pageEnd for the page style.
func (p *pager) numberedEnd(plain any, got, size int) (pageEnd, error) {
	spec := p.spec
	more, said, err := p.hasNext(plain)
	if err != nil {
		return pageEnd{}, err
	}
	if said {
		if more && got == 0 {
			return emptyCut, nil
		}
		return pageEnd{more: more, claimed: more}, nil
	}
	total, said, err := p.totalPages(plain)
	if err != nil {
		return pageEnd{}, err
	}
	if said || total > 0 {
		earlier := p.total
		p.total = max(p.total, total)
		// Pages count from FirstPage: the last one is FirstPage+total-1.
		more := p.page < spec.FirstPage()+total-1
		switch {
		case more && got == 0:
			return emptyCut, nil
		case !more && p.page < spec.FirstPage()+earlier-1:
			return pageEnd{cut: cutShrunk, total: total, said: earlier}, nil
		}
		return pageEnd{more: more}, nil
	}
	switch {
	case got == 0 && p.claimed:
		return emptyCut, nil
	case got == 0:
		return pageEnd{}, nil
	case spec.Limit == "":
		// No page size, so a short page cannot tell either.
		return pageEnd{cut: cutUnsaid}, nil
	}
	return pageEnd{more: got >= size}, nil
}

// cursorEnd is pageEnd for the relay and cursor styles.
func (p *pager) cursorEnd(plain any, got int) (pageEnd, error) {
	spec := p.spec
	more, said, err := p.hasNext(plain)
	if err != nil || said && !more {
		return pageEnd{}, err
	}
	v, err := p.readPath(plain, "Next", spec.Next)
	if err != nil {
		return pageEnd{}, err
	}
	switch v.(type) {
	case nil, string, json.Number, float64, int, *big.Int:
	default:
		return pageEnd{}, p.wrongShape(spec.Next, "a string")
	}
	none := v == nil || v == ""
	switch {
	case got == 0 && (more || !said && p.claimed):
		return emptyCut, nil
	case more && none:
		return pageEnd{cut: cutNoCursor}, nil
	case got > 0 && none && spec.HasNext != "":
		// The page has a hasNext, left null, and no cursor to try.
		return pageEnd{cut: cutUnsaid}, nil
	case none || got == 0:
		// Without hasNext, no cursor or an empty page is the end: an API
		// may give a cursor on its last page too.
		return pageEnd{}, nil
	}
	return pageEnd{next: v, more: true, claimed: more}, nil
}

// toInt reads a JSON number as an int; false for one that is not whole.
func toInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), n == math.Trunc(n) && math.Abs(n) <= jqx.MaxExact
	case json.Number:
		i, err := n.Int64()
		return int(i), err == nil
	}
	return 0, false
}
