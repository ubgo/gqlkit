package commands

import (
	"encoding/json"
	"fmt"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// pager follows the pages of one command for --all (and for --limit above
// the page-size maximum).
type pager struct {
	inv  *invocation
	c    *commandspec.Command
	cl   *call
	spec *commandspec.PagingSpec
	f    format
	// stream prints every item as one JSON line as it arrives; without it
	// the items are collected and printed as one list only when every page
	// came back, so a failing page prints nothing.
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
	items []any
	// partial is the first page's answer that had data and errors: its
	// items are kept, and the run ends with that error (exit 11).
	partial *Error
}

// runPaged runs a command page by page and prints the items, streaming
// them when the output allows.
func (inv *invocation) runPaged(c *commandspec.Command, cl *call) error {
	f, err := inv.formatFor(c, true)
	if err != nil {
		return err
	}
	p := inv.newPager(c, cl, f, true)
	if err := p.run(); err != nil {
		return err
	}
	if !p.stream {
		if err := inv.printAs(c, p.items, f); err != nil {
			return err
		}
	}
	if p.partial != nil {
		return p.partial
	}
	return nil
}

// newPager is the pager of a paged run of c, at its first page, stopping
// at the run's --limit. With mayStream a piped JSON run prints each item
// as it comes.
func (inv *invocation) newPager(c *commandspec.Command, cl *call, f format, mayStream bool) *pager {
	return inv.newPagerTo(c, cl, f, mayStream, inv.g.limit)
}

// newPagerTo is newPager stopping after limit items (0: only the list's
// MaxItems stop).
func (inv *invocation) newPagerTo(c *commandspec.Command, cl *call, f format, mayStream bool, limit int) *pager {
	spec := c.Paging
	p := &pager{
		inv: inv, c: c, cl: cl, spec: spec, f: f,
		stream: mayStream && !inv.app.tty(stdout) && commandspec.IsTrue(inv.list.Output.ListStream) && f.def.Kind == commandspec.FormatJSON,
		size:   inv.list.Paging.PageSize, max: inv.list.Paging.MaxItems,
		limitArg: c.Arg(spec.Limit), cursorArg: c.Arg(spec.Cursor), offsetArg: c.Arg(spec.Offset), pageArg: c.Arg(spec.Page),
		page: spec.FirstPage(), seen: map[string]bool{}, items: []any{},
	}
	if spec.Max > 0 && p.size > spec.Max {
		p.size = spec.Max
	}
	if limit > 0 && limit < p.max {
		p.max, p.limited = limit, true
	}
	p.startAt(cl.vars)
	return p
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
// items left before the stop (numbered pages keep one size).
func (p *pager) pageSize() int {
	if p.pageArg == nil {
		return min(p.size, p.max-p.count)
	}
	return p.size
}

// firstVars are the variables of the first page's request.
func (p *pager) firstVars() map[string]any { return p.vars(p.pageSize()) }

// startAt takes the page size and the position the person gave: --all then
// reads from there on, in pages of that size.
func (p *pager) startAt(vars map[string]any) {
	n, given := p.inv.pagingInt(vars, p.limitArg)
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

// needsPager reports whether --limit needs more than one request of the
// given size: more items than a page may hold (Max, or the size the person
// gave), an API that takes no page size, or a later page whose place a
// smaller size would move.
func (inv *invocation) needsPager(c *commandspec.Command, vars map[string]any) bool {
	n := inv.g.limit
	if n == 0 || c.Paging == nil {
		return false
	}
	size := c.Arg(c.Paging.Limit)
	if size == nil || c.Paging.Max > 0 && n > c.Paging.Max {
		return true
	}
	given, ok := inv.pagingInt(vars, size)
	_, numbered := inv.pagingInt(vars, c.Arg(c.Paging.Page))
	return ok && (n > given || numbered)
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
	if !p.inv.showSecrets(p.c, p.f.def) {
		data = p.inv.mask(p.c, data, false)
	}
	items, err := output.Items(data, p.spec.Items)
	if err != nil {
		return false, err
	}
	if err := p.take(items); err != nil {
		return false, err
	}
	if p.count >= p.max {
		if !p.limited {
			note := fmt.Sprintf("stopped at %d items, the most one run collects", p.count)
			if flag, ok := p.inv.flagText(commandspec.FlagLimit); ok {
				note += "; pass " + flag + " to choose a lower stop"
			}
			_, _ = fmt.Fprintln(p.inv.app.errOut, note)
		}
		return false, nil
	}
	if len(items) == 0 {
		return false, nil
	}
	return p.advance(data, len(items), size)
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
func (p *pager) take(items []any) error {
	items = items[:min(len(items), p.max-p.count)]
	p.count += len(items)
	if !p.stream {
		p.items = append(p.items, items...)
		return nil
	}
	for _, it := range items {
		if err := p.inv.streamItem(it); err != nil {
			return err
		}
	}
	return nil
}

// advance moves to the page after one that gave got of size items, and
// reports whether there is one.
func (p *pager) advance(data any, got, size int) (bool, error) {
	next, more, err := nextPage(data, p.spec, got, size, p.page)
	if err != nil || !more {
		return false, err
	}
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
		return false, &Error{Code: commandspec.CodePagingLoop, Message: fmt.Sprintf("%s: page %d gave a next cursor the server already gave; stopped instead of reading the same pages again", p.c.Name, len(p.seen)+1), Exit: commandspec.ExitAPIError}
	}
	p.seen[key] = true
	p.cursor = next
	return true, nil
}

// nextPage reads where the next page starts and whether there is one: a
// short page ends offset paging; the page style ends on hasNext false,
// the last page (totalPages), else a short page; relay ends on hasNext
// false; cursor styles end without a next cursor.
func nextPage(data any, spec *commandspec.PagingSpec, got, size, page int) (any, bool, error) {
	plain := output.Plain(data)
	// A path that fails would read as "no more pages" and cut the list
	// short without a word.
	read := func(name, path string) (any, bool, error) {
		v, ok, err := jqx.One(path, plain, nil)
		if err != nil {
			return nil, false, internal("Paging.%s %s: %v", name, path, err)
		}
		return v, ok && v != nil, nil
	}
	switch spec.Style {
	case commandspec.PagingOffset:
		return nil, got >= size, nil
	case commandspec.PagingPage:
		switch {
		case spec.HasNext != "":
			v, ok, err := read("HasNext", spec.HasNext)
			return nil, ok && jqx.Truthy(v), err
		case spec.TotalPages != "":
			v, ok, err := read("TotalPages", spec.TotalPages)
			total, isNum := toInt(v)
			// Pages count from FirstPage: the last one is FirstPage+total-1.
			return nil, ok && isNum && page < spec.FirstPage()+total-1, err
		}
		return nil, spec.Limit != "" && got >= size, nil
	}
	if spec.HasNext != "" {
		if v, ok, err := read("HasNext", spec.HasNext); err != nil || !ok || !jqx.Truthy(v) {
			return nil, false, err
		}
	}
	v, ok, err := read("Next", spec.Next)
	return v, ok && v != "", err
}

// toInt reads a JSON number as an int.
func toInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	case json.Number:
		i, err := n.Int64()
		return int(i), err == nil
	}
	return 0, false
}

// streamItem writes one item as a JSON line (with --jq applied).
func (inv *invocation) streamItem(it any) error {
	if inv.g.jq == "" {
		return output.WriteJSONLine(inv.app.out, it)
	}
	res, err := jqx.Run(inv.g.jq, output.Plain(it), nil)
	if err != nil {
		return usage("%s: %v", inv.flagName(commandspec.FlagJQ), err)
	}
	for _, x := range res {
		if err := output.WriteJSONLine(inv.app.out, x); err != nil {
			return err
		}
	}
	return nil
}
