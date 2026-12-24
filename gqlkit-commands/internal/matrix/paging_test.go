package matrix

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const pagingSDL = `
type Row { id: ID! name: String! }
type PageInfo { hasNextPage: Boolean! endCursor: String }
type Relay { rows: [Row!]! pageInfo: PageInfo! }
type Cursor { rows: [Row!]! next: String }
type Window { rows: [Row!]! total: Int! }
type Number { rows: [Row!]! hasMore: Boolean! }
type Pages { rows: [Row!]! totalPages: Int! }
input WindowInput { limit: Int offset: Int }
input StrictInput { limit: Int offset: Int sort: String! }
input FilteredInput { limit: Int offset: Int state: String = "open" }
input ListInput { size: Int page: Int }
type Query {
  relay(first: Int, after: String): Relay!
  cursor(size: Int, token: String): Cursor!
  offset(limit: Int, offset: Int): [Row!]!
  window(window: WindowInput): Window!
  strict(window: StrictInput): Window!
  filtered(window: FilteredInput): Window!
  number(size: Int, page: Int): Number!
  pages(list: ListInput): Pages!
}
`

// style is one way to page, with the flags of its command: sizeFlag is ""
// where the size has none beside --limit.
type style struct {
	field               string
	spec                commandspec.PagingSpec
	sizeFlag, startFlag string
	// numbered pages start at a page, the others at a row.
	numbered bool
	// faults are the ones that make sense for it.
	faults []string
	// needs is the flag of another field that the object of the page requires.
	needs string
}

// everyFault are the errors a server or a network tells of itself.
var everyFault = []string{"error", "partial", "gone"}

var styles = []style{
	{"relay", commandspec.PagingSpec{Style: commandspec.PagingRelay, Limit: "first", Cursor: "after", Items: "rows"}, "--first", "--after", false, []string{"no end", "null end", "no items", "loop", "no way on"}, ""},
	{"cursor", commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "size", Cursor: "token", Next: "next", Items: "rows"}, "--size", "--token", false, []string{"no end", "no items", "loop"}, ""},
	{"offset", commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset"}, "", "--offset", false, nil, ""},
	{"window", commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "window.limit", Offset: "window.offset", Items: "rows", Total: "total"}, "", "--offset", false, []string{"no end", "null end", "no items", "shrinks", "counts none", "counts less", "repeats", "equal"}, ""},
	{"strict", commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "window.limit", Offset: "window.offset", Items: "rows", Total: "total"}, "", "--offset", false, []string{"no end", "shrinks"}, "--sort"},
	{"number", commandspec.PagingSpec{Style: commandspec.PagingPage, Limit: "size", Page: "page", HasNext: "hasMore", Items: "rows"}, "--size", "--page", true, []string{"no end", "null end", "no items"}, ""},
	{"pages", commandspec.PagingSpec{Style: commandspec.PagingPage, Limit: "list.size", Page: "list.page", TotalPages: "totalPages", Items: "rows"}, "--size", "--page", true, []string{"no end", "null end", "no items", "shrinks", "counts none", "counts less", "repeats", "equal"}, ""},
}

// contradicted are the faults the rows themselves put right, and pages that are
// honestly equal: the whole list has to come.
var contradicted = []string{"counts none", "counts less", "equal"}

// server is the player's (testdata/player/server.go).
type server struct {
	Rows, Cap, Size, EmptyEvery int
	Fault                       string
	FaultAt                     int
}

const (
	mostItems  = 30 // Paging.MaxItems
	exitPaging = 11
)

// reading is one run of a paged command, and what it must read.
type reading struct {
	run    run
	want   []string
	capped bool // stops at mostItems with more to come
	// refused is a page in an object that lacks the field it needs.
	refused bool
	size    int
}

// random makes a run and a server.
func random(r *rand.Rand, s style) reading {
	const most = 48
	srv := &server{Rows: r.IntN(most), Cap: 1 + r.IntN(14), Size: 1 + r.IntN(12)}
	if r.IntN(4) == 0 {
		srv.EmptyEvery = 2 + r.IntN(3)
	}
	if r.IntN(3) == 0 {
		faults := append(slices.Clone(everyFault), s.faults...)
		srv.Fault, srv.FaultAt = faults[r.IntN(len(faults))], 1+r.IntN(4)
	}
	out := reading{run: run{App: "paging", Command: s.field, Server: srv}}
	add := func(args ...string) { out.run.Args = append(out.run.Args, args...) }
	from, page := 0, srv.Size
	if s.sizeFlag != "" && r.IntN(3) == 0 {
		out.size = 1 + r.IntN(12)
		page = out.size
		add(s.sizeFlag, strconv.Itoa(out.size))
	}
	page = min(page, srv.Cap)
	if page == 1 && srv.Fault == "equal" {
		srv.Fault = "" // equal pages of one row are the same page again
	}
	if r.IntN(3) == 0 && srv.Fault != "repeats" { // which has no page past its end
		start := r.IntN(20)
		from = start
		if s.numbered {
			start = 1 + r.IntN(4)
			from = (start - 1) * page
		}
		add(s.startFlag, strconv.Itoa(start))
	}
	to := min(srv.Rows, from+mostItems)
	how := r.IntN(6)
	switch {
	case how == 0: // one page, as the server answers
		to = min(srv.Rows, from+page)
	case how < 4:
		add("--all")
		out.capped = srv.Rows > to
	}
	if how == 4 || how == 5 || how == 1 {
		limit := 1 + r.IntN(most+4)
		add("--limit", strconv.Itoa(limit))
		to, out.capped = min(srv.Rows, from+limit), false
	}
	if s.needs != "" {
		if r.IntN(3) > 0 {
			add(s.needs, "x")
		} else { // without a page nor a start there is no such object
			out.refused = how != 0 || slices.Contains(out.run.Args, s.startFlag)
		}
	}
	rows := ".[]"
	if how == 0 && s.field != "offset" {
		rows = ".rows[]"
	}
	switch mode := r.IntN(5); {
	case mode == 1:
		add("--select", "id", "--jq", rows+".id")
	case mode == 2 && how != 0:
		add("--select", "id")
	case mode == 3 && how != 0:
		add("-o", "table", "--no-headers", "--select", "id")
	case mode == 0 && how != 0: // JSON lines
	default:
		add("--jq", rows+".id")
	}
	for i := from; i < to; i++ {
		id := strconv.Itoa(i)
		if srv.Fault == "equal" {
			id = "same"
		}
		out.want = append(out.want, id)
	}
	return out
}

// ids are the rows a run printed, in any of its formats.
func ids(out string) []string {
	var got []string
	for _, line := range strings.Split(out, "\n") {
		var row struct{ ID string }
		switch line = strings.TrimSpace(line); {
		case line == "":
		case json.Unmarshal([]byte(line), &row) == nil && row.ID != "":
			got = append(got, row.ID)
		default:
			got = append(got, strings.Trim(line, `"`))
		}
	}
	return got
}

// check holds a run against the rows of its server: all of them once and in
// order, or an exit that says it is not so.
func (g reading) check(s seen) string {
	got, srv := ids(s.Out), g.run.Server
	faulty := srv.Fault != "" && !slices.Contains(contradicted, srv.Fault) && len(s.Sent) >= srv.FaultAt
	whole := slices.Equal(got, g.want)
	switch {
	case s.Panic != "":
		return "a panic"
	case g.refused && (s.Exit != exitUsage || len(s.Sent) > 0 || !strings.Contains(s.Err, "missing --sort")):
		return "a page in an object without the field it needs"
	case g.refused:
		return ""
	case srv.Fault == "repeats" && (!whole || s.Exit != 0 && s.Exit != exitPaging):
		return "another list than up to the page that comes again"
	case s.Exit == 0 && !whole:
		return "exit 0 with a list that is not whole"
	case s.Exit == 0 && g.capped:
		return "exit 0 though more follow"
	case srv.Fault == "repeats":
	case s.Exit == 0 && faulty && slices.Contains(everyFault, srv.Fault):
		return "exit 0 though the server gave an error"
	case s.Exit == 0:
	case faulty && srv.FaultAt > 1 && s.Exit != exitPaging:
		return "a later page's failure that does not say that the list is a part"
	case faulty && srv.FaultAt > 1 && srv.EmptyEvery == 0 && len(got) == 0 && len(g.want) > 0:
		return "a later page's failure that loses the pages before it"
	case !faulty && !g.capped:
		return "a failure of a server that did nothing wrong"
	case g.capped && !faulty && (s.Exit != exitPaging || !whole):
		return "another end than paging_capped"
	case len(got) > len(g.want) || !slices.Equal(got, g.want[:len(got)]):
		return "rows that are not the first ones, once and in order"
	}
	if g.size > 0 && len(s.Sent) > 0 && !asksFor(s.Sent[0], g.size) {
		return "another page size than the one typed"
	}
	return ""
}

// asksFor says whether a request has the size, or less for a small --limit.
func asksFor(vars json.RawMessage, size int) bool {
	var v struct {
		First, Size *int
		List        struct{ Size *int }
	}
	if json.Unmarshal(vars, &v) != nil {
		return false
	}
	for _, sent := range []*int{v.First, v.Size, v.List.Size} {
		if sent != nil {
			return *sent > 0 && *sent <= size
		}
	}
	return false
}

func pagingApp(m *commandgen.Model) error {
	m.Paging.PageSize, m.Paging.MaxItems = 10, mostItems
	return nil
}

// TestPaging reads random lists from random servers.
func TestPaging(t *testing.T) {
	t.Parallel()
	report := newReport(t)
	a := app{name: "paging", sdl: pagingSDL, hook: pagingApp}
	for _, s := range styles {
		a.recipes = append(a.recipes, recipe{s.field, s.field, func(m *commandgen.Model, c *commandspec.Command) error { return m.Page(c, s.spec) }})
	}
	program := compile(t, []app{a}, func(name, why string) { t.Errorf("%s does not compile: %s", name, why) })
	seeds, each := []uint64{1, 2}, 1500 // runs of a style
	if long {
		seeds, each = []uint64{1, 2, 3, 4, 5, 6, 7, 8}, 10000
	}
	t.Logf("seeds %d, %d runs of each style", seeds, each)
	for _, seed := range seeds {
		r := rand.New(rand.NewPCG(seed, 0))
		var all []job
		for _, s := range styles {
			for range each {
				g := random(r, s)
				all = append(all, job{g.run, func(s seen) { g.judge(report, seed, s) }})
			}
		}
		program.play(t, slices.Values(all))
	}
}

func (g reading) judge(report *report, seed uint64, s seen) {
	wrong := g.check(s)
	if wrong == "" {
		return
	}
	group := g.run.Command + " | " + wrong
	if g.run.Server.Fault != "" {
		group += " | " + g.run.Server.Fault
	}
	if slices.Contains(g.run.Args, "--select") {
		group += " | --select"
	}
	report.add(group, fmt.Sprintf("hook      %s, seed %d\nserver    %+v\n$ %s\ngot       exit %d %v after %d requests %s\nexpected  %v, capped %t",
		g.run.Command, seed, *g.run.Server, g.run.line(), s.Exit, ids(s.Out), len(s.Sent), s.fault(), g.want, g.capped))
}
