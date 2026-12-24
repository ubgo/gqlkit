package pager_test

import (
	"fmt"

	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// pages are the variables of each page an offset run asks for.
func pages(line string, starts ...int) []string {
	var pages []string
	for _, at := range starts {
		pages = append(pages, fmt.Sprintf(line, at))
	}
	return pages
}

// pagerEnds are the findings about where a run ends and what it
// counts.
func pagerEnds() []h.Step {
	const ids = " --jq 'map(.id)'"
	return []h.Step{
		h.Ln("a null list is an empty page", "").Exits(0).Each(
			h.V("live --all"+ids).Mode("norows=1").Prints("[]\n"), h.V("live --all"+ids).Mode("norows=2").Prints(`["1","2"]`+"\n"), h.V("live -o ids").Mode("norows=1").Prints(""),
			h.V("live-num --all"+ids).Mode("norows=2").Prints(`["1","2"]`+"\n"), h.V("live-num --limit 3"+ids).Mode("norows=1").Prints("[]\n"), h.V("live-cur --all"+ids).Mode("norows=2").Prints(`["1","2","5","6"]`+"\n")),
		h.Ln("J37, J59: a null node is a row", "").Exits(0).Each(
			h.V("edge --all --jq length").Mode("n=9 null=1").Prints("9\n"), h.V("relay --all --jq length").Mode("n=9 null=1").Prints("9\n"), h.V("edge --all --jq length").Mode("n=9 null=4 noedge").Prints("9\n"),
			h.V("edge --limit 3"+ids).Mode("null=1").Sends(`{"first":2}`, `"first":1`).Prints(`[null,"2","3"]`+"\n"), h.V("relay --limit 3"+ids).Mode("null=1").Sends(`{"first":2}`, `"first":1`).Prints(`[null,"2","3"]`+"\n"),
			h.V("edge --all --select id").Mode("n=2 null=2").Prints(`{"id":"1"}`+"\nnull\n"), h.V("edge --all --jq 'map(select(. != null)) | length'").Mode("n=9 null=1").Prints("8\n")),
		h.Ln("J21: no such page", "").Mode("none").Exits(5).Says("not_found").Each(
			h.V("edge"), h.V("edge --all"), h.V("edge --limit 2"), h.V("live-cur"), h.V("live-cur --all"), h.V("cur-size --limit 1"), h.V("num-size --all"), h.V("live-cur --all --jq length")),
		h.Ln("J21: a list that is null is an empty one", "off-req").Mode("none").Exits(0).Each(h.V("--all"), h.V("--limit 2")),
		h.Ln("J16: the orders, not the warnings", "orders --all -o ids").Exits(0).Sends(pages(`{"limit":2,"offset":%d}`, 0, 2, 4, 6)...).Prints("1\n2\n3\n4\n5\n6\n"),
	}
}

// pagerStarts are the findings about where a run starts and what it
// lacks.
func pagerStarts() []h.Step {
	const ids = " --jq 'map(.id)'"
	pg := func(line string) string { return `{"pg":` + line + `}` }
	in := func(line string) string { return `{"page":` + line + `}` }
	return []h.Step{
		// The schema's offset 3 and limit 4, the hook's page 2, the schema's cursor.
		h.Ln("J2: a default of the schema's", "start").Exits(0).Each(
			h.V("--help").Shows("(default 3)"), h.V("").Sends("null"), h.V("--limit 2"+ids).Sends(`{"limit":2,"offset":3}`).Prints(`["4","5"]`+"\n"), h.V("--all"+ids).Sends(`"offset":3`, `"offset":5`, `"offset":6`).Prints(`["4","5","6"]`+"\n"), h.V("--all --offset 0 --jq length").Prints("6\n")),
		h.Ln("J2: for a cursor", "start-cur").Exits(0).Each(h.V("--limit 1"+ids).Prints(`["3"]`+"\n"), h.V("--all"+ids).Prints(`["3","4","5","6"]`+"\n")),
		h.Ln("J24: a start beside a size the API needs", "").Exits(0).Each(
			h.V("cur-size --after 3 --all"+ids).Sends(pg(`{"after":"3","limit":2}`), pg(`{"after":"5","limit":2}`)).Prints(`["4","5","6"]`+"\n"), h.V("cur-size --after 3 --limit 2").Sends(pg(`{"after":"3","limit":2}`)),
			h.V("off-size --offset 2 --all --jq length").Sends(pages(pg(`{"limit":2,"offset":%d}`), 2, 4, 6)...).Prints("4\n"), h.V("num-size --page 2 --all"+ids).Sends(pages(pg(`{"page":%d,"size":2}`), 2, 3)...).Prints(`["3","4","5","6"]`+"\n"),
			h.V("num-size --page 1 --all --jq length").Prints("6\n"), h.V("num-size --page 2 --limit 2"+ids).Sends(pg(`{"page":2,"size":2}`)).Prints(`["3","4"]`+"\n")),
		h.Ln("J24: one page alone has it too", "").Exits(0).Each(h.V("cur-size --after 3").Sends(pg(`{"after":"3","limit":2}`)), h.V("off-size --offset 2").Sends(pg(`{"limit":2,"offset":2}`)), h.V("num-size --page 2").Sends(pg(`{"page":2,"size":2}`))),
		h.Ln("J58: an object the run fills itself", "").Exits(0).Each(
			h.V("off-in --all --jq length").Sends(pages(in(`{"limit":2,"offset":%d}`), 0, 2, 4, 6)...).Prints("6\n"), h.V("off-in --limit 3 --jq length").Prints("3\n"), h.V("off-in --all --offset 4 --jq length").Prints("2\n"), h.V("off-req --all --jq length").Sends(pages(in(`{"limit":2,"offset":%d}`), 0, 2, 4, 6)...).Prints("6\n"),
			h.V("cur-in --all --jq length").Sends(in(`{"limit":2}`), in(`{"after":"2","limit":2}`), in(`{"after":"4","limit":2}`)).Prints("6\n"), h.V("off-in --all --dry-run").Sends().Shows(in(`{"limit":2,"offset":0}`))),
		h.Ln("J58: and a plain run sends it empty", "").Exits(0).Sends(in("{}")).Each(h.V("off-in"), h.V("cur-in")),
	}
}

// pagerSelects are the findings about --select and m.Select.
func pagerSelects() []h.Step {
	const page = `"pageInfo":{"hasNextPage":true,"endCursor":"2"}`
	return []h.Step{
		h.Ln("ok: Output.From gives the rows of a table", "picked").Exits(0).Each(h.V("-o table --no-headers --select 'id live'").Prints("1  true\n3  true\n4  true\n6  true\n"), h.V("--select id").Shows(`{"id":"2"}`)),
		h.Ln("J28: nor what Output.From reads", "picked --select id").Exits(2).Sends().Says("live").Each(h.V("-o table"), h.V("-o table --no-headers")),
		h.Ln("J28: on a terminal too", "picked --select id").Term("out").Exits(2).Sends().Says("live"),
		h.Ln("J28: a --jq result has rows of its own", "picked --select id -o table --jq '.[:2]'").Exits(0).Prints("ID\n1\n2\n"),
		h.Ln("J56: m.Select on a connection that is not paged", "").Exits(0).Each(
			h.V("conn --first 2").Prints(`{"nodes":[{"id":"1"},{"id":"2"}],`+page+"}\n"), h.V("edge-conn --first 2").Shows(`"node":{"id":"2"}`, page).Never(`"live"`)),
	}
}

// pagerRuns are lines of "Checked and right".
func pagerRuns() []h.Step {
	const row = `{"id":"1"}` + "\n"
	cur := func(next string) string { return `{"data":{"curIn":{"rows":[{"id":"1"}],"next":` + next + `}}}` }
	return []h.Step{
		h.Ln("ok: pages counted from 0", "zero").Exits(0).Each(h.V("").Sends("null"), h.V("--all --jq length").Sends(pages(`{"no":%d,"size":2}`, 0, 1, 2)...).Prints("6\n"), h.V("--no 1 --all --size 2 --jq length").Prints("4\n"), h.V("--size 4 --all --jq length").Sends(pages(`{"no":%d,"size":4}`, 0, 1)...).Prints("6\n")),
		h.Ln("ok: every row once", "").Mode("n=11").Exits(0).Each(h.V("relay --all --jq length").Prints("11\n"), h.V("edge --all --jq '[.[].n] | add'").Prints("66\n")),
		h.Ln("ok: more than a run collects", "relay").Mode("n=20").Each(h.V("--all --jq length").Exits(11).Prints("12\n").Says("paging_capped"), h.V("--limit 15 --jq length").Exits(0).Prints("15\n"), h.V("--limit 0").Exits(2).Sends()),
		h.Ln("ok: a cursor that repeats", "cur-in --all --json --select id").Answer(cur(`"7"`)).Exits(11).Prints(row).Says("paging_loop"),
		h.Ln("ok: a page that is not there", "cur-in --all --json --select id").Answer(cur(`"7"`), `{"data":{"curIn":null}}`).Exits(11).Prints(row).Says("paging_cut"),
		h.Ln("ok: an error on the second page", "cur-in --all --json --select id").Answer(cur(`"7"`), `{"errors":[{"message":"tired"}]}`).Exits(11).Prints(row).Says("tired", "a part"),
		h.Ln("ok: rows of null", "cur-in --all --jq length").Answer(`{"data":{"curIn":{"rows":null,"next":null}}}`).Exits(0).Prints("0\n"),
		h.Ln("ok: describe tells the paging", "describe --json edge").Exits(0).Shows(`"items":"edges.node"`),
	}
}
