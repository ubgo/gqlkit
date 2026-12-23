package commands

import (
	"encoding/json"
	"fmt"
	"math/big"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Where the pages of a paged run end (pager).

// pageEnd is what a page says of the pages after it: whether another
// follows and where it starts (next), or why the run cannot go on though
// the server says more pages follow (cut; with the total pages a page
// said and the most an earlier page said). claimed: HasNext or TotalPages
// said so (more may also be read from a full page or a cursor).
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
	cutIdle             // maxIdlePages in a row gave no item
)

// page is one page of a run: its answer as the hooks left it (data) and as
// the server gave it (served), and the variables the hooks sent. said is
// where its paging values are read, plain: the server's answer, then the
// hooks' where they changed it.
type page struct {
	data, served any
	hooked       bool
	sent         map[string]any
	said         []any
}

// askedSize is the page size a page was asked with; known is false where the
// API chose it and the schema does not say which.
func (p *pager) askedSize(pg page) (size int, known bool) {
	a := p.limitArg
	if a == nil {
		return 0, false
	}
	v, there := getVar(pg.sent, a)
	if !there && !a.SendDefault {
		v = a.Default // the schema's, which the server applies
	}
	return toInt(v)
}

// full reports whether a page of got items may not be the last: it has as
// many as were asked for, or any where nothing says how many that is.
func (p *pager) full(pg page, got int) bool {
	size, known := p.askedSize(pg)
	return got > 0 && (!known || got >= size)
}

// nextPage reads what a page of got items says of the
// pages after it. A short page ends offset paging; the page style ends
// on hasNext false, the last page (totalPages), else a short page; relay
// and cursor styles with hasNext end on hasNext false, those without on
// no next cursor, or an empty page that gives no new one. A page that says more pages follow
// but is empty, gives no next cursor, or says fewer total pages than an
// earlier page said is cut (exit 11); hasNext that is not a boolean and
// total pages that are not a whole number are a wrong-shaped page (exit
// 1). A marker that is null or missing says nothing, so the style's other
// signs decide: an earlier page's total, a full page, a cursor. Where none
// can, and where a page after the first is null, the list is cut (exit
// 11): a run never ends with exit 0 because the server left the end out.
func (p *pager) nextPage(pg page, got int) (pageEnd, error) {
	if p.read > 1 && output.PageGone(pg.served, p.spec.Items) && output.PageGone(pg.data, p.spec.Items) {
		return pageEnd{cut: cutNull}, nil
	}
	if p.spec.Style == commandspec.PagingOffset {
		return pageEnd{more: p.full(pg, got)}, nil
	}
	pg.said = []any{output.Plain(pg.served)}
	if pg.hooked {
		pg.said = append(pg.said, output.Plain(pg.data))
	}
	if p.spec.Style == commandspec.PagingPage {
		return p.numberedEnd(pg, got)
	}
	return p.cursorEnd(pg, got)
}

// emptyCut is the cut of an empty page that says more pages follow.
var emptyCut = pageEnd{cut: cutEmpty}

// readPath reads a paging path of a page, nil where it says nothing: in the
// server's answer, else (nothing there, or of the wrong kind) in what the
// hooks left, which may have mended it. A path that fails would read
// as "no more pages" and cut the list short without a word: a path of field
// names fails only on an answer of the wrong shape (exit 1, api_error), any
// other jq may be the app's mistake. More than one result says neither yes
// nor no, so it is refused too. kind is what fits accepts, in words.
func (p *pager) readPath(pg page, name, path, kind string, fits func(v any) bool) (any, error) {
	var first error
	for _, plain := range pg.said {
		v, results, err := jqx.Only(path, plain, nil)
		switch {
		case err == nil && results > 1:
			err = internal("Paging.%s %s gives %s results; paging reads one", specText(name), specText(path), figure(results))
		case err == nil && v == nil:
			continue
		case err == nil && fits(v):
			return v, nil
		case err == nil:
			err = p.wrongShape(path, kind)
		case simplePath.MatchString(path):
			err = p.wrongShape(path, "there: a list or a plain value stands where the page has an object")
		default:
			err = internal("Paging.%s %s: %s", specText(name), specText(path), jqFailure(err))
		}
		if first == nil {
			first = err
		}
	}
	return nil, first
}

// hasNext reads the page's HasNext, which must be a boolean; said is false
// where it is null or missing (or the paging names none).
func (p *pager) hasNext(pg page) (more, said bool, err error) {
	if p.spec.HasNext == "" {
		return false, false, nil
	}
	v, err := p.readPath(pg, "HasNext", p.spec.HasNext, "true or false", func(v any) bool { _, ok := v.(bool); return ok })
	more, said = v.(bool)
	return more, said, err
}

// totalPages reads the most total pages the pages so far said (0: none
// did) and what this page said (said is false where it is null or missing).
func (p *pager) totalPages(pg page) (total int, said bool, err error) {
	if p.spec.TotalPages == "" {
		return 0, false, nil
	}
	v, err := p.readPath(pg, "TotalPages", p.spec.TotalPages, "a whole number", func(v any) bool { n, ok := toInt(v); return ok && n >= 0 })
	if err != nil || v == nil {
		return p.total, false, err
	}
	total, _ = toInt(v)
	return total, true, nil
}

// numberedEnd is pageEnd for the page style.
func (p *pager) numberedEnd(pg page, got int) (pageEnd, error) {
	spec := p.spec
	more, said, err := p.hasNext(pg)
	if err != nil {
		return pageEnd{}, err
	}
	if said {
		if more && got == 0 {
			return emptyCut, nil
		}
		return pageEnd{more: more, claimed: more}, nil
	}
	total, said, err := p.totalPages(pg)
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
		return pageEnd{more: more, claimed: more}, nil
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
	return pageEnd{more: p.full(pg, got)}, nil
}

// cursorEnd is pageEnd for the relay and cursor styles.
func (p *pager) cursorEnd(pg page, got int) (pageEnd, error) {
	spec := p.spec
	more, said, err := p.hasNext(pg)
	if err != nil || said && !more {
		return pageEnd{}, err
	}
	v, err := p.readPath(pg, "Next", spec.Next, "a string", func(v any) bool {
		switch v.(type) {
		case string, json.Number, float64, int, *big.Int:
			return true
		}
		return false
	})
	if err != nil {
		return pageEnd{}, err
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
	case none || got == 0 && p.asked(pg, v):
		// Without hasNext, no cursor is the end, and so is an empty page
		// that leads nowhere new: an API may give a cursor on its last page
		// too. An empty page with a new one is read on from: a filtered
		// scan gives such pages before its last items.
		return pageEnd{}, nil
	}
	return pageEnd{next: v, more: true, claimed: more}, nil
}

// asked reports whether the page at a cursor was read already: the page that
// gave it, or one after an earlier page that gave it.
func (p *pager) asked(pg page, cursor any) bool {
	key := fmt.Sprint(cursor)
	at, there := getVar(pg.sent, p.cursorArg)
	return p.seen[key] || there && fmt.Sprint(at) == key
}
