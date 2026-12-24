package commands

import (
	"fmt"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// round8PagerProbes are paging settings generation refuses, and the hints
// it gives instead.
func round8PagerProbes() []scenProbe {
	page := func(note, field, fails string, spec commandspec.PagingSpec) scenProbe {
		return scenProbe{note: note, fails: fails, builds: fails == "", opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error { return m.Page(m.Field(field), spec) })}}
	}
	offset := func(items string) commandspec.PagingSpec {
		return commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: items}
	}
	cursor := func(next, hasNext string) commandspec.PagingSpec {
		return commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "limit", Cursor: "after", Next: next, HasNext: hasNext, Items: ".rows"}
	}
	return []scenProbe{
		page("J16: a style alone where an answer has two lists", "orders", "warnings", commandspec.PagingSpec{Style: commandspec.PagingOffset}),
		page("J16: the cursor style too", "ordersCur", "facets", commandspec.PagingSpec{Style: commandspec.PagingCursor}),
		{note: "J15, J16: what the hints say of both", builds: true, reports: []string{`Items: "[.edges[].node]"`, ".facets", `Items: ".orders"`}, report: func(res *commandgen.Result, _ error) string {
			var hints []string
			for _, line := range strings.Split(res.Summary.Text(), "\n") {
				if strings.Contains(line, "m.Page(") || strings.Contains(line, ".orders") {
					hints = append(hints, strings.TrimSpace(line))
				}
			}
			return strings.Join(hints, "\n")
		}},
		page("J15: the hint as printed", "edgeOff", "", offset("[.edges[].node]")),
		page("J22: items of two lists", "orders", "Items", offset("[.warnings[], .orders[]]")),
		page("J22: items of no list it names", "live", "Items", offset("[.. | objects]")),
		page("ok: a path nothing has", "liveCur", ".nxt", cursor(".nxt", "")),
		page("ok: an end that is no Boolean", "liveCur", "HasNext", cursor(".next", ".total")),
		page("ok: a style nobody knows", "live", "sideways", commandspec.PagingSpec{Style: "sideways"}),
		page("ok: an argument the command has not", "live", "skip", commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "skip", Items: ".rows"}),
	}
}

// round8Pages are the variables of each page an offset run asks for.
func round8Pages(line string, starts ...int) []string {
	var pages []string
	for _, at := range starts {
		pages = append(pages, fmt.Sprintf(line, at))
	}
	return pages
}

// round8PagerEnds are the findings about where a run ends and what it
// counts.
func round8PagerEnds() []step {
	const ids = " --jq 'map(.id)'"
	live := v("--all" + ids).prints(`["1","3","4","6"]` + "\n")
	return []step{
		ln("J22: a filter ends no offset run", "live").exits(0).each(
			live.sends(round8Pages(`{"limit":2,"offset":%d}`, 0, 2, 4, 6)...), v("--limit 3"+ids).prints(`["1","3","4"]`+"\n"), v("--all -o ids").prints("1\n3\n4\n6\n"), v("--limit 2 --offset 1"+ids).prints(`["3","4"]`+"\n")),
		ln("J22: nor a numbered one", "live-num").exits(0).each(live.sends(round8Pages(`{"page":%d,"size":2}`, 1, 2, 3, 4)...), v("--limit 3"+ids).prints(`["1","3","4"]`+"\n")),
		ln("J22: as by cursor", "live-cur").exits(0).each(live.sends(`{"limit":2}`, `"after":"2"`, `"after":"4"`)),
		ln("a null list is an empty page", "").exits(0).each(
			v("live --all"+ids).mode("norows=1").prints("[]\n"), v("live --all"+ids).mode("norows=2").prints(`["1"]`+"\n"), v("live -o ids").mode("norows=1").prints(""),
			v("live-num --all"+ids).mode("norows=2").prints(`["1"]`+"\n"), v("live-num --limit 3"+ids).mode("norows=1").prints("[]\n"), v("live-cur --all"+ids).mode("norows=2").prints(`["1","6"]`+"\n")),
		ln("J37, J59: a null node is a row", "").exits(0).each(
			v("edge --all --jq length").mode("n=9 null=1").prints("9\n"), v("relay --all --jq length").mode("n=9 null=1").prints("9\n"), v("edge --all --jq length").mode("n=9 null=4 noedge").prints("9\n"),
			v("edge --limit 3"+ids).mode("null=1").sends(`{"first":2}`, `"first":1`).prints(`[null,"2","3"]`+"\n"), v("relay --limit 3"+ids).mode("null=1").sends(`{"first":2}`, `"first":1`).prints(`[null,"2","3"]`+"\n"),
			v("edge --all --select id").mode("n=2 null=2").prints(`{"id":"1"}`+"\nnull\n"), v("edge --all --jq 'map(select(. != null)) | length'").mode("n=9 null=1").prints("8\n")),
		ln("J21: no such page", "").mode("none").exits(5).says("not_found").each(
			v("edge"), v("edge --all"), v("edge --limit 2"), v("live-cur"), v("live-cur --all"), v("cur-size --limit 1"), v("num-size --all"), v("live-cur --all --jq length")),
		ln("J21: a list that is null is an empty one", "off-req").mode("none").exits(0).each(v("--all"), v("--limit 2")),
		ln("J16: the orders, not the warnings", "orders --all -o ids").exits(0).sends(round8Pages(`{"limit":2,"offset":%d}`, 0, 2, 4, 6)...).prints("1\n2\n3\n4\n5\n6\n"),
	}
}

// round8PagerStarts are the findings about where a run starts and what it
// lacks.
func round8PagerStarts() []step {
	const ids = " --jq 'map(.id)'"
	pg := func(line string) string { return `{"pg":` + line + `}` }
	in := func(line string) string { return `{"page":` + line + `}` }
	return []step{
		// The schema's offset 3 and limit 4, the hook's page 2, the schema's cursor.
		ln("J2: a default of the schema's", "start").exits(0).each(
			v("--help").shows("(default 3)"), v("").sends("null"), v("--limit 2"+ids).sends(`{"limit":2,"offset":3}`).prints(`["4","5"]`+"\n"), v("--all"+ids).sends(`"offset":3`, `"offset":5`).prints(`["4","5","6"]`+"\n"), v("--all --offset 0 --jq length").prints("6\n")),
		ln("J2: of a hook's, for a page", "start-num").exits(0).each(v("").sends(`{"no":2}`), v("--limit 1"+ids).sends(`"no":2`).prints(`["2"]`+"\n"), v("--all --size 2"+ids).prints(`["3","4","5","6"]`+"\n"), v("--all --no 1 --size 3 --jq length").prints("6\n")),
		ln("J2: for a cursor", "start-cur").exits(0).each(v("--limit 1"+ids).prints(`["3"]`+"\n"), v("--all"+ids).prints(`["3","4","5","6"]`+"\n")),
		ln("J2: a value's default, for size and start", "valued").exits(0).each(v("").sends(`{"limit":3,"offset":2}`), v("--all"+ids).sends(`{"limit":3,"offset":2}`, `{"limit":3,"offset":5}`).prints(`["3","4","5","6"]`+"\n"), v("--from 4 --all"+ids).prints(`["5","6"]`+"\n")),
		ln("J24: a start beside a size the API needs", "").exits(0).each(
			v("cur-size --after 3 --all"+ids).sends(pg(`{"after":"3","limit":2}`), pg(`{"after":"5","limit":2}`)).prints(`["4","5","6"]`+"\n"), v("cur-size --after 3 --limit 2").sends(pg(`{"after":"3","limit":2}`)),
			v("off-size --offset 2 --all --jq length").sends(round8Pages(pg(`{"limit":2,"offset":%d}`), 2, 4, 6)...).prints("4\n"), v("num-size --page 2 --all"+ids).sends(round8Pages(pg(`{"page":%d,"size":2}`), 2, 3)...).prints(`["3","4","5","6"]`+"\n"),
			v("num-size --page 1 --all --jq length").prints("6\n"), v("num-size --page 2 --limit 2"+ids).sends(pg(`{"page":2,"size":2}`)).prints(`["3","4"]`+"\n")),
		ln("J24: one page alone still needs it", "").exits(2).sends().each(v("cur-size --after 3").says("--limit"), v("off-size --offset 2").says("--limit"), v("num-size --page 2").says("--size")),
		ln("J58: an object the run fills itself", "").exits(0).each(
			v("off-in --all --jq length").sends(round8Pages(in(`{"limit":2,"offset":%d}`), 0, 2, 4, 6)...).prints("6\n"), v("off-in --limit 3 --jq length").prints("3\n"), v("off-in --all --offset 4 --jq length").prints("2\n"), v("off-req --all --jq length").sends(round8Pages(in(`{"limit":2,"offset":%d}`), 0, 2, 4, 6)...).prints("6\n"),
			v("cur-in --all --jq length").sends(in(`{"limit":2}`), in(`{"after":"2","limit":2}`), in(`{"after":"4","limit":2}`)).prints("6\n"), v("off-in --all --dry-run").sends().shows(in(`{"limit":2,"offset":0}`))),
		ln("J58: but not one a plain run needs", "").exits(2).sends().each(v("off-in"), v("cur-in")),
	}
}

// round8PagerSelects are the findings about --select and m.Select.
func round8PagerSelects() []step {
	const page = `"pageInfo":{"hasNextPage":true,"endCursor":"2"}`
	return []step{
		ln("J28: --select without what Items reads", "live-num --select id").exits(2).sends().says("live").each(v("-o table"), v("-o ids"), v("--all"), v("--limit 2"), v("-o table --no-headers")),
		ln("J28: on a terminal with no format", "live-num --select id").term("out").exits(2).sends().says("live"),
		ln("J28: JSON prints the page", "live-num --select id -o json").exits(0).shows(`"rows":[{"id":"1"},{"id":"2"},{"id":"3"},{"id":"4"}]`),
		ln("J28: with it", "live-num --select 'live id' -o ids").exits(0).prints("1\n3\n4\n"),
		ln("ok: Output.From gives the rows of a table", "picked").exits(0).each(v("-o table --no-headers --select 'id live'").prints("1  true\n3  true\n4  true\n6  true\n"), v("--select id").shows(`{"id":"2"}`)),
		ln("J28: nor what Output.From reads", "picked --select id").exits(2).sends().says("live").each(v("-o table"), v("-o table --no-headers")),
		ln("J28: on a terminal too", "picked --select id").term("out").exits(2).sends().says("live"),
		ln("J28: a --jq result has rows of its own", "picked --select id -o table --jq '.[:2]'").exits(0).prints("ID\n1\n2\n"),
		ln("J29: the cursor's field itself", "posts --all --json --select").exits(2).sends().says("id").each(
			v("'x: id'"), v("'id: parent'"), v("'id: live'"), v("'id @skip(if: true)'"), v("'... @include(if: false) { id }'"), v("n")),
		ln("J29: beside another", "posts --all --json --select 'id x: parent'").exits(0).sends(`{"first":2}`, `"startAfter":"2"`, `"startAfter":"4"`, `"startAfter":"6"`).shows(`{"id":"6","x":"8"}`),
		ln("J56: m.Select on a connection that is not paged", "").exits(0).each(
			v("conn --first 2").prints(`{"nodes":[{"id":"1"},{"id":"2"}],`+page+"}\n"), v("edge-conn --first 2").shows(`"node":{"id":"2"}`, page).never(`"live"`)),
	}
}

// round8PagerRuns are lines of "Checked and right".
func round8PagerRuns() []step {
	const row = `{"id":"1"}` + "\n"
	cur := func(next string) string { return `{"data":{"curIn":{"rows":[{"id":"1"}],"next":` + next + `}}}` }
	twice := func(l *commandspec.List) {
		l.Command("relay").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
	}
	return []step{
		ln("ok: pages counted from 0", "zero").exits(0).each(v("").sends("null"), v("--all --jq length").sends(round8Pages(`{"no":%d,"size":2}`, 0, 1, 2)...).prints("6\n"), v("--no 1 --all --size 2 --jq length").prints("4\n"), v("--size 4 --all --jq length").sends(round8Pages(`{"no":%d,"size":4}`, 0, 1)...).prints("6\n")),
		ln("ok: every row once", "").mode("n=11").exits(0).each(v("relay --all --jq length").prints("11\n"), v("posts --all --jq length").prints("11\n"), v("edge --all --jq '[.[].n] | add'").prints("66\n")),
		ln("ok: more than a run collects", "relay").mode("n=20").each(v("--all --jq length").exits(11).prints("12\n").says("paging_capped"), v("--limit 15 --jq length").exits(0).prints("15\n"), v("--limit 0").exits(2).sends()),
		ln("ok: a cursor that repeats", "cur-in --all --json").answer(cur(`"7"`)).exits(11).prints(row + row).says("paging_loop"),
		ln("ok: a page that is not there", "cur-in --all --json").answer(cur(`"7"`), `{"data":{"curIn":null}}`).exits(11).prints(row).says("paging_cut"),
		ln("ok: an error on the second page", "cur-in --all --json").answer(cur(`"7"`), `{"errors":[{"message":"tired"}]}`).exits(1).prints(row).says("tired"),
		ln("ok: rows of null", "cur-in --all --jq length").answer(`{"data":{"curIn":{"rows":null,"next":null}}}`).exits(0).prints("0\n"),
		ln("ok: a wrapper that reads the pages twice", "relay --all --jq length").edited(twice).registered(func(a *App, _ *scenRun) {
			a.Wrap("relay", func(_ *Ctx, next func() (*Result, error)) (*Result, error) {
				if _, err := next(); err != nil {
					return nil, err
				}
				return next()
			})
		}).exits(0).prints("6\n"),
		ln("ok: describe tells the paging", "describe --json edge").exits(0).shows(`"items":"[.edges[].node]"`),
	}
}
