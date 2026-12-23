package commands

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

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
	// size is the page size asked for (0: left to the API), max where the run stops and limited
	// whether --limit set that stop.
	size, max int
	limited   bool

	limitArg, cursorArg, offsetArg, pageArg *commandspec.Arg

	// unsent are what unsentObjects says, by variable.
	unsent map[string]any

	// Where the next page starts.
	offset, page int
	cursor       any
	// seen are the cursors the server gave: one it gives again is never
	// followed, so a broken API cannot make the run loop.
	seen map[string]bool

	count int
	// read counts the pages read, idle those since one gave an item; total
	// is the most total pages a page said (the page style's TotalPages).
	read, idle, total int
	// claimed: the page before said (HasNext, TotalPages) that another
	// follows.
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
	p.unsent = p.unsentObjects()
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
	if n, ok := p.position(vars, p.offsetArg); ok {
		p.offset = n
	}
	if n, ok := p.position(vars, p.pageArg); ok {
		p.page = n
	}
	switch {
	case p.pageArg == nil || given:
	case p.page > p.spec.FirstPage() && !sizeNeeded(p.limitArg):
		// Where page 3 starts depends on the size: the API's own, as
		// where the page is asked for alone.
		p.size = 0
	case p.page > p.spec.FirstPage():
		// The API's own is none: the list's.
	default:
		// A run of numbered pages has one size from its first page to its
		// last.
		p.size = min(p.size, p.max)
	}
}

// sizeNeeded reports whether the API has no page size of its own for a field
// of an input object, which is sent for the run's sake.
func sizeNeeded(a *commandspec.Arg) bool {
	return a != nil && a.Field != "" && a.Default == nil && strings.HasSuffix(a.Type, "!")
}

// position is where the run starts by argument a (an offset, a page number):
// what is sent for it, else the schema's default, which the server puts in
// for a run without paging too and help shows.
func (p *pager) position(vars map[string]any, a *commandspec.Arg) (int, bool) {
	if a == nil {
		return 0, false
	}
	v, ok := getVar(vars, a)
	if !ok {
		v = a.Default
		if x, held := getVar(p.unsent, a); held {
			v = x
		}
	}
	return toInt(v)
}

// unsentObjects are the schema's defaults of the input objects that hold a
// paging argument and that the call leaves out, or sends for the runner's
// --limit alone. A page's size and position go into such an object, which
// then stands in place of its whole default.
func (p *pager) unsentObjects() map[string]any {
	out := map[string]any{}
	for _, a := range []*commandspec.Arg{p.limitArg, p.cursorArg, p.offsetArg, p.pageArg} {
		if a == nil || a.Field == "" {
			continue
		}
		if sent, there := p.cl.vars[a.Var]; there {
			obj, _ := sent.(map[string]any)
			_, limited := obj[a.Field]
			if a.Global == "" || !limited || len(obj) > 1 {
				continue
			}
		}
		if whole := p.c.Whole(a.Var); whole != nil && whole.Default != nil {
			out[a.Var] = whole.Default
		}
	}
	return out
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

// next gets one page and reports whether another follows. What follows is
// read from the server's own answer and the variables really sent: a hook
// that drops rows, or asks for a smaller page, ends no list early.
func (p *pager) next() (bool, error) {
	call := *p.cl
	call.vars = p.vars(p.pageSize())
	ans, partial, err := p.inv.answered(&call)
	if err != nil {
		return false, err
	}
	if p.partial == nil {
		p.partial = partial
	}
	p.read++
	if v := ans.value(&call); v == nil && p.read == 1 && partial == nil && foundNothing(p.c) {
		return false, foundNone(p.c)
	}
	pg := page{data: ans.value(&call), served: ans.servedValue(&call), hooked: ans.hooked, sent: ans.sent}
	items, got, err := pageRows(pg.data, p.spec.Items)
	if errors.Is(err, output.ErrNotList) {
		return false, failure(commandspec.CodeAPIError, commandspec.ExitAPIError, "%s: page %s's items (%s) are not a list", specText(p.c.Name), figure(p.read), specText(p.spec.Items))
	}
	if err != nil {
		return false, err
	}
	if pg.hooked {
		if _, n, err := pageRows(pg.served, p.spec.Items); err == nil {
			got = n
		}
	}
	end, err := p.nextPage(pg, got)
	if err != nil {
		return false, err
	}
	p.claimed = end.claimed
	kept, left := p.count, len(items) > p.max-p.count
	if err := p.take(pg.data, items); err != nil {
		return false, err
	}
	if p.idle++; p.count > kept {
		p.idle = 0
	}
	if p.count >= p.max {
		switch {
		case p.limited:
			return false, nil
		case left || end.claimed || end.cut != cutNone:
			p.stop(p.cappedError())
			return false, nil
		}
		// A full page or a cursor may be the last: the next page tells
		// whether more items follow.
	}
	if end.more && p.idle >= maxIdlePages {
		end = pageEnd{cut: cutIdle}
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

// maxIdlePages is how many pages in a row may give the run no item (empty
// ones that lead on, or whose rows a hook dropped) before it stops with exit
// 11: a server that always names one more page never holds it.
const maxIdlePages = 100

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
	case cutIdle:
		return failure(commandspec.CodePagingCut, commandspec.ExitPartial, "%s: %s pages in a row gave no item, and more may follow; stopped after %s items", name, figure(p.idle), kept)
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
	for name, v := range p.unsent {
		vars[name] = output.Clone(v)
	}
	if p.limitArg != nil && size > 0 {
		setVar(vars, p.limitArg, size)
	}
	if a := p.cursorArg; a != nil {
		if whole := p.c.Whole(a.Var); a.Field != "" && whole != nil && whole.Needed() && vars[a.Var] == nil {
			vars[a.Var] = map[string]any{} // the first page has no cursor yet
		}
		if p.cursor != nil {
			setVar(vars, a, p.cursor)
		}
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
		err := p.out.streamPage(page, n)
		if err != nil && p.partial != nil {
			return notWholeEither(err, p.partial)
		}
		return err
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
