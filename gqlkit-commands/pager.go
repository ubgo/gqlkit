package commands

import (
	"encoding/json"
	"fmt"
	"strings"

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
}

// runPaged runs a command page by page and prints the items.
func (inv *invocation) runPaged(c *commandspec.Command, cl *call, mayStream bool) error {
	f, err := inv.formatFor(c, true)
	if err != nil {
		return err
	}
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
	if inv.g.limit > 0 && inv.g.limit < p.max {
		p.max, p.limited = inv.g.limit, true
	}
	for more := true; more; {
		if more, err = p.next(); err != nil {
			return err
		}
	}
	if p.stream {
		return nil
	}
	return inv.printAs(c, p.items, f)
}

// next gets one page and reports whether another follows.
func (p *pager) next() (bool, error) {
	size := min(p.size, p.max-p.count)
	pg := *p.cl
	pg.vars = p.vars(size)
	ans, err := p.inv.send(&pg)
	if err != nil {
		return false, err
	}
	data, err := p.inv.unwrap(&pg, ans)
	if err != nil {
		return false, err
	}
	if !p.inv.showSecrets(p.c, p.f.def) {
		data = p.inv.mask(p.c, data)
	}
	items := orderedItems(data, p.spec.Items)
	if err := p.take(items); err != nil {
		return false, err
	}
	if p.count >= p.max {
		if !p.limited {
			_, _ = fmt.Fprintf(p.inv.app.errOut, "stopped at %d items, the most one run collects; pass --limit to choose a lower stop\n", p.count)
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
	next, more := nextPage(data, p.spec, got, size, p.page)
	if !more {
		return false, nil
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
func nextPage(data any, spec *commandspec.PagingSpec, got, size, page int) (any, bool) {
	plain := output.Plain(data)
	switch spec.Style {
	case commandspec.PagingOffset:
		return nil, got >= size
	case commandspec.PagingPage:
		switch {
		case spec.HasNext != "":
			v, ok, _ := jqx.One(spec.HasNext, plain, nil)
			return nil, ok && jqx.Truthy(v)
		case spec.TotalPages != "":
			v, ok, _ := jqx.One(spec.TotalPages, plain, nil)
			total, isNum := toInt(v)
			// Pages count from FirstPage: the last one is FirstPage+total-1.
			return nil, ok && isNum && page < spec.FirstPage()+total-1
		}
		return nil, spec.Limit != "" && got >= size
	}
	if spec.HasNext != "" {
		if v, ok, _ := jqx.One(spec.HasNext, plain, nil); !ok || !jqx.Truthy(v) {
			return nil, false
		}
	}
	v, ok, _ := jqx.One(spec.Next, plain, nil)
	if !ok || v == nil || v == "" {
		return nil, false
	}
	return v, true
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

// orderedItems extracts page items keeping key order, for the item paths
// the generator writes: ".", ".field", "[.a[].b]". Other paths go through
// jq (keys then print sorted).
func orderedItems(data any, path string) []any {
	switch {
	case path == "." || path == "":
		if arr, ok := data.([]any); ok {
			return arr
		}
		return []any{data}
	case strings.HasPrefix(path, "[.") && strings.HasSuffix(path, "]") && strings.Count(path, "[]") == 1:
		inner := strings.TrimSuffix(strings.TrimPrefix(path, "[."), "]")
		listField, itemField, _ := strings.Cut(inner, "[].")
		var out []any
		for _, x := range listAt(data, listField) {
			if o, ok := x.(*output.Object); ok {
				if v, ok := o.Get(itemField); ok {
					out = append(out, v)
				}
			}
		}
		return out
	case strings.HasPrefix(path, ".") && !strings.ContainsAny(path[1:], ".[]|( "):
		return listAt(data, path[1:])
	}
	res, err := jqx.Run(path, output.Plain(data), nil)
	if err != nil {
		return nil
	}
	if len(res) == 1 {
		if arr, ok := res[0].([]any); ok {
			return arr
		}
	}
	return res
}

func listAt(data any, field string) []any {
	o, ok := data.(*output.Object)
	if !ok {
		return nil
	}
	v, _ := o.Get(field)
	arr, _ := v.([]any)
	return arr
}

// streamItem writes one item as a JSON line (with --jq applied).
func (inv *invocation) streamItem(it any) error {
	if inv.g.jq == "" {
		return output.WriteJSONLine(inv.app.out, it)
	}
	res, err := jqx.Run(inv.g.jq, output.Plain(it), nil)
	if err != nil {
		return usage("--jq: %v", err)
	}
	for _, x := range res {
		if err := output.WriteJSONLine(inv.app.out, x); err != nil {
			return err
		}
	}
	return nil
}
