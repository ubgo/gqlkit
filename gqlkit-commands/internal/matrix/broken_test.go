package matrix

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// A list that breaks on the way: a server that gives the same page again, one
// whose page lacks the mark that says whether more follow, and one that fails.
// Each has one right end, whatever the style and the format: what came is
// printed once, and the exit says that it is a part.

const brokenRows = 20

// breakage is what goes wrong, and what the error line must say.
type breakage struct {
	fault string
	// styles it makes sense for; nil is all.
	styles []string
	// from is the first page it can happen on.
	from int
	// keeps says that the page it happens on gives its rows.
	keeps bool
	// onward says that the run may read on, since only a mark is null: to exit 0
	// if the whole list comes and a later page has its mark, else to exit 11. The
	// number style may do so without one: its empty page ends the list too.
	onward bool
	// code and says are of the error line.
	code, says string
}

var (
	withMark = []string{"relay", "cursor", "window", "number", "pages"}
	breaks   = []breakage{
		{"stuck", nil, 2, false, false, "paging_loop", ""},
		{"stuck, new cursors", []string{"relay", "cursor"}, 2, false, false, "paging_loop", ""},
		{"no end", withMark, 1, true, false, "paging_cut", ""},
		{"null end", []string{"relay"}, 1, true, false, "paging_cut", ""},
		{"null end", []string{"window", "number", "pages"}, 2, true, true, "paging_cut", ""},
		{"null end from here", []string{"window", "number", "pages"}, 2, true, true, "paging_cut", ""},
		{"null flag", []string{"relay"}, 1, true, true, "paging_cut", ""},
		{"null flag from here", []string{"relay"}, 1, true, true, "", "stopped after"},
		{"no flag", []string{"relay"}, 1, true, false, "paging_cut", ""},
		{"error", nil, 2, false, false, "", "the list broke"},
		{"gone", nil, 2, false, false, "", "connection lost"},
		{"503", nil, 2, false, false, "", "503"},
		{"429", nil, 2, false, false, "", "429"},
		{"401", nil, 2, false, false, "", "401"},
	}
)

// ways are the formats, and how a row's id is found in each.
var ways = [][]string{
	nil, {"--json"}, {"--jq", ".[].id"}, {"--select", "id"}, {"-o", "yaml", "--select", "id"}, {"-o", "table", "--no-headers", "--select", "id"},
}

func printedIDs(out string) []string {
	var rows []struct{ ID string }
	if json.Unmarshal([]byte(out), &rows) == nil {
		out = ""
		for _, r := range rows {
			out += r.ID + "\n"
		}
	}
	return ids(strings.ReplaceAll(out, "- id: ", ""))
}

func numbers(to int) []string {
	out := make([]string, 0, to)
	for i := range to {
		out = append(out, strconv.Itoa(i))
	}
	return out
}

// loosened is the schema with every end mark nullable.
var loosened = strings.NewReplacer("pageInfo: PageInfo!", "pageInfo: PageInfo", "hasNextPage: Boolean!", "hasNextPage: Boolean", "total: Int!", "total: Int",
	"hasMore: Boolean!", "hasMore: Boolean", "totalPages: Int!", "totalPages: Int")

// TestBrokenLists breaks every style in every way, on every early page, in
// every format, and reads it whole or up to a limit.
func TestBrokenLists(t *testing.T) {
	t.Parallel()
	report := newReport(t)
	apps := []app{{name: "strictly", sdl: pagingSDL, hook: pagingApp}, {name: "loosely", sdl: loosened.Replace(pagingSDL), hook: pagingApp}}
	for i := range apps {
		for _, s := range styles {
			apps[i].recipes = append(apps[i].recipes, recipe{s.field, s.field, func(m *commandgen.Model, c *commandspec.Command) error { return m.Page(c, s.spec) }})
		}
	}
	program := compile(t, apps, func(name, why string) { t.Errorf("%s does not compile: %s", name, why) })
	var runs []job
	for _, a := range apps {
		for _, s := range styles {
			if s.needs != "" {
				continue
			}
			for _, size := range []int{1, 4} {
				for _, limit := range []int{0, 1, 7, brokenRows, brokenRows + 5} {
					for _, way := range ways {
						line := run{App: a.name, Command: s.field, Args: append([]string{"--all"}, way...)}
						if limit > 0 {
							line.Args = append([]string{"--limit", strconv.Itoa(limit)}, way...)
						}
						runs = append(runs, breakings(report, s, line, size, limit)...)
					}
				}
			}
		}
	}
	t.Logf("%d command lines", program.play(t, slices.Values(runs)))
}

// breakings are the runs of one command line against every breakage.
func breakings(report *report, s style, line run, size, limit int) (out []job) {
	most := brokenRows
	if limit > 0 {
		most = min(limit, brokenRows)
	}
	add := func(b breakage, srv server, rows, exit int) {
		srv.Rows, srv.Cap, srv.Size = brokenRows, size, size
		line.Server = &srv
		r := line
		out = append(out, job{r, func(got seen) {
			var last struct{ Code, Message string }
			lines := strings.Split(strings.TrimSpace(got.Err), "\n")
			_ = json.Unmarshal([]byte(lines[len(lines)-1]), &last)
			printed := printedIDs(got.Out)
			right := got.Exit == exit && slices.Equal(printed, numbers(rows)) && (b.code == "" || last.Code == b.code) && strings.Contains(last.Message, b.says)
			if b.onward {
				whole := slices.Equal(printed, numbers(most))
				part := len(printed) >= rows && slices.Equal(printed, numbers(len(printed))) && got.Exit == exitPaging && (b.code == "" || last.Code == b.code)
				marked := most == limit || s.field == "number" || !strings.HasSuffix(b.fault, "from here")
				right = part || whole && got.Exit == 0 && marked
			}
			if got.Panic == "" && right {
				return
			}
			report.add(b.fault+" | "+s.field+" | "+line.App, fmt.Sprintf("server    %+v\n$ %s\ngot       exit %d %v after %d requests %s\nexpected  exit %d %s %q, the first %d rows", srv, r.line(), got.Exit, printedIDs(got.Out), len(got.Sent), strings.TrimSpace(got.Err), exit, b.code, b.says, rows))
		}})
	}
	const last = 3
	for _, b := range breaks {
		if b.styles != nil && !slices.Contains(b.styles, s.field) {
			continue
		}
		for at := b.from; at <= last; at++ {
			before := (at - 1) * size
			if before >= most {
				continue // the run has what it wants before
			}
			rows := min(before, most)
			if b.keeps {
				if rows = min(before+size, most); rows == limit {
					continue // whole without a mark
				}
			}
			add(b, server{Fault: b.fault, FaultAt: at}, rows, exitPaging)
			if strings.HasPrefix(b.fault, "stuck") {
				break // from its second page on
			}
		}
	}
	// A mark that is null on every page is none: an empty page ends the list.
	if line.App == "loosely" && slices.Contains([]string{"window", "number", "pages"}, s.field) {
		add(breakage{fault: "never a mark"}, server{Fault: "never a mark"}, most, 0)
	}
	return out
}
