package pages_test

import (
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// pagesArguments are K59: a style alone fills the operation's own
// argument, whatever a filter's fields are called.
func pagesArguments() []h.Step {
	const ids = ` --jq 'map(.id) | join(" ")'`
	return []h.Step{
		h.Ln("K59: a cursor beside a filter that has one", "event list --all"+ids).Exits(0).Prints(`"u1 u2 u3 u4 u5 u6 u7"`+"\n").Sends(`{"first":3}`, `{"after":"3","first":3}`, `{"after":"6","first":3}`),
		h.Ln("K59: and with the filter given", "event list --all --after 4 --filter-after 2026-01-02"+ids).Exits(0).Prints(`"u5 u6 u7"` + "\n").Sends(`{"after":"4","filter":{"after":"2026-01-02T00:00:00Z"},"first":3}`),
		h.Ln("K59: a size beside one", "user list --all"+ids).Exits(0).Prints(`"u1 u2 u3 u4 u5 u6 u7"`+"\n").Sends(`{"limit":3,"offset":0}`, `{"limit":3,"offset":3}`, `{"limit":3,"offset":6}`, `{"limit":3,"offset":7}`),
		h.Ln("K59: and an item limit", "user list --limit 4"+ids).Exits(0).Prints(`"u1 u2 u3 u4"`+"\n").Sends(`{"limit":3,"offset":0}`, `"offset":3`),
	}
}

// pagesRaw are K57 and K62: only what is secret is masked, and a list
// stays a list.
func pagesRaw() []h.Step {
	const row = `{"id":"u1","name":"User 1","key":{"id":"••••••"}}`
	return []h.Step{
		h.Ln("K57: pages the app's Go collects", "every-user").Exits(0).Shows(row),
		h.Ln("K57: as the list prints them", "").Exits(0).Shows(row).Each(h.V("user list --all"), h.V("order list --all"), h.V("crate list --all")),
		h.Ln("K62: a secret list by its command", "crate create --name a").Exits(0).Prints(`{"id":"c1","codes":["••••••","••••••"]}` + "\n"),
		// A crate's id is public beside a key's.
		h.Ln("K62: and by the same document", `api graphql --query 'mutation { createCrate(name: "a") { id codes } }'`).Exits(0).Prints(`{"createCrate":{"id":"••••••","codes":["••••••","••••••"]}}` + "\n"),
		h.Ln("K62: an item of it", `api graphql --query 'mutation { createCrate(name: "a") { codes } }' --jq '.createCrate.codes[0]'`).Exits(0).Prints(`"••••••"` + "\n"),
	}
}

// pagesTables are K6, K30 and K58: a table's rows and columns.
func pagesTables() []h.Step {
	const (
		one   = `{"data":{"widget":{"id":"x","s":"S","j":{"a":1},"n":1}}}`
		many  = `{"data":{"widgets":[{"id":"x","s":"S","j":{"a":1},"n":1}]}}`
		none  = `{"data":{"users":[],"widgets":[]}}`
		table = "ID  S  J        N\nx   S  {\"a\":1}  1\n"
	)
	return []h.Step{
		h.Ln("K6: a page's items by the hint's line", "medium list -o table").Exits(0).Shows("ID ", "NAME").Never("HAS NEXT PAGE"),
		h.Ln("K30: one object", "widget get -o table").Answer(one).Exits(0).Prints(table),
		h.Ln("K30: as in the list", "widget list -o table").Answer(many).Exits(0).Prints(table),
		h.Ln("K30: noted difference: a JSON object by a selection has no column", "widget list -o table --select 'id j'").Answer(many).Exits(0).Prints("ID\nx\n"),
		h.Ln("K30: where the value is a text", "widget get -o table").Answer(`{"data":{"widget":{"id":"x","s":"S","j":"text","n":null}}}`).Exits(0).Prints("ID  S  J     N\nx   S  text\n"),
		h.Ln("K58: a table of no rows has its header", "-o table").Answer(none).Exits(0).Each(
			h.V("widget list").Prints("ID  S  J  N\n"),
			// Under --jq the columns are not known. Noted difference: nor under
			// --select, where v1 printed the header.
			h.V("widget list --select 'id s'").Prints(""),
			h.V("user list --jq .").Prints("")),
	}
}

// pagesRuns are lines of "Checked and right".
func pagesRuns() []h.Step {
	const ran = "(the change had run)"
	return []h.Step{
		h.Ln("ok: the first N lines of --all", "").Exits(0).Each(
			h.V("order list --limit 4 --jq length").Prints("4\n").Sends(`{"limit":3}`, `"after":"3"`), h.V("crate list --limit 4 --jq length").Prints("4\n"), h.V("event list --limit 7 --jq length").Prints("7\n"), h.V("event list --limit 9 --jq length").Prints("7\n"), h.V("user list --all --offset 5 --jq length").Prints("2\n")),
		// Noted difference: v1 paged feed and sent the default's dir and archived with
		// every page; now the generation refuses that paging, so there is no --all.
		h.Ln("ok: a page object that is given keeps its other fields", "feed").Exits(0).Each(
			h.V("").Sends("null"), h.V("--page-json '{\"dir\":\"DESC\",\"archived\":false,\"first\":3}' --jq '.edges|length'").Prints("3\n").Sends(`"archived":false,"dir":"DESC","first":3`)),
		h.Ln("ok: noted difference: its pages are not followed", "feed --all").Exits(2).Sends(),
		h.Ln("ok: a change whose answer cannot be printed", "widget create --name a").Answer(`{"data":{"createWidget":{"id":"x1","s":"bad key=\n","j":null,"n":5}}}`).Exits(12).Sends(`"name":"a"`).Says(ran).Each(
			h.V("--jq '.s | tonumber'"), h.V("-o env")),
		h.Ln("ok: nor written", "widget create --name a").Full(1).Exits(12).Says(ran),
		h.Ln("ok: what is known before is not sent", "widget create --name a").Exits(2).Sends().Each(h.V("--select id -o env")),
	}
}
