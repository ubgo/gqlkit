package commands

// round9PagesArguments are K59: a style alone fills the operation's own
// argument, whatever a filter's fields are called.
func round9PagesArguments() []step {
	const ids = ` --jq 'map(.id) | join(" ")'`
	return []step{
		ln("K59: a cursor beside a filter that has one", "event list --all"+ids).exits(0).prints(`"u1 u2 u3 u4 u5 u6 u7"` + "\n").sends(`{"first":3}`, `{"after":"3","first":3}`, `{"after":"6","first":3}`),
		ln("K59: and with the filter given", "event list --all --after 4 --filter-after 2026-01-02"+ids).exits(0).prints(`"u5 u6 u7"` + "\n").sends(`{"after":"4","filter":{"after":"2026-01-02T00:00:00Z"},"first":3}`),
		ln("K59: a size beside one", "user list --all"+ids).exits(0).prints(`"u1 u2 u3 u4 u5 u6 u7"` + "\n").sends(`{"limit":3,"offset":0}`, `{"limit":3,"offset":3}`, `{"limit":3,"offset":6}`),
		ln("K59: and an item limit", "user list --limit 4"+ids).exits(0).prints(`"u1 u2 u3 u4"` + "\n").sends(`{"limit":3,"offset":0}`, `"offset":3`),
	}
}

// round9PagesRaw are K57 and K62: only what is secret is masked, and a list
// stays a list.
func round9PagesRaw() []step {
	const row = `{"id":"u1","name":"User 1","key":{"id":"••••••"}}`
	return []step{
		ln("K57: the bytes of collected pages", "raw").exits(0).shows(row).each(v("'user list'"), v("'order list'"), v("'event list'"), v("'crate list'")),
		ln("K57: as the list prints them", "").exits(0).shows(row).each(v("user list --all"), v("order list --all"), v("crate list --all")),
		ln("K62: a secret list by its command", "crate create --name a").exits(0).prints(`{"id":"c1","codes":["••••••","••••••"]}` + "\n"),
		// Which masks every field named like a secret one, the id too.
		ln("K62: and by the same document", `api graphql --query 'mutation { createCrate(name: "a") { id codes } }'`).exits(0).prints(`{"createCrate":{"id":"••••••","codes":["••••••","••••••"]}}` + "\n"),
		ln("K62: an item of it", `api graphql --query 'mutation { createCrate(name: "a") { codes } }' --jq '.createCrate.codes[0]'`).exits(0).prints(`"••••••"` + "\n"),
	}
}

// round9PagesTables are K6, K30 and K58: a table's rows and columns.
func round9PagesTables() []step {
	const (
		one   = `{"data":{"widget":{"id":"x","s":"S","j":{"a":1},"n":1}}}`
		many  = `{"data":{"widgets":[{"id":"x","s":"S","j":{"a":1},"n":1}]}}`
		none  = `{"data":{"users":[],"widgets":[]}}`
		table = "ID  S  J        N\nx   S  {\"a\":1}  1\n"
	)
	return []step{
		ln("K6: a page's items by the hint's line", "medium list -o table").exits(0).shows("ID ", "NAME").never("HAS NEXT PAGE"),
		ln("K30: one object", "widget get -o table").answer(one).exits(0).prints(table),
		ln("K30: as in the list", "widget list -o table").answer(many).exits(0).prints(table),
		ln("K30: and by a selection", "widget list -o table --select 'id j'").answer(many).exits(0).prints("ID  J\nx   {\"a\":1}\n"),
		ln("K30: where the value is a text", "widget get -o table").answer(`{"data":{"widget":{"id":"x","s":"S","j":"text","n":null}}}`).exits(0).prints("ID  S  J     N\nx   S  text\n"),
		ln("K58: a table of no rows has its header", "-o table").answer(none).exits(0).each(
			v("widget list").prints("ID  S  J  N\n"), v("widget list --select 'id s'").prints("ID  S\n"), v("user list --select 'id name'").prints("ID  NAME\n"), v("user list --all --select 'id name'").prints("ID  NAME\n"),
			// Under --jq the columns are not known.
			v("user list --jq .").prints("")),
	}
}

// round9PagesRuns are lines of "Checked and right".
func round9PagesRuns() []step {
	const ran = "(the change had run)"
	return []step{
		ln("ok: the first N lines of --all", "").exits(0).each(
			v("order list --limit 4 --jq length").prints("4\n").sends(`{"limit":3}`, `"after":"3"`), v("crate list --limit 4 --jq length").prints("4\n"), v("event list --limit 7 --jq length").prints("7\n"), v("event list --limit 9 --jq length").prints("7\n"), v("user list --all --offset 5 --jq length").prints("2\n")),
		// The default object's dir and archived go with every page.
		ln("ok: a default page object keeps its other fields", "feed").exits(0).each(
			v("").sends("null"), v("--all --jq length").prints("7\n").sends(`"archived":false,"dir":"DESC","first":3`, `"after":"3","archived":false,"dir":"DESC"`, `"after":"6","archived":false,"dir":"DESC"`), v("--limit 1 --jq length").prints("1\n").sends(`"archived":false,"dir":"DESC"`)),
		ln("ok: a change whose answer cannot be printed", "widget create --name a").answer(`{"data":{"createWidget":{"id":"x1","s":"bad key=\n","j":null,"n":5}}}`).exits(12).sends(`"name":"a"`).says(ran).each(
			v("--jq '.s | tonumber'"), v("-o tenth"), v("-o env")),
		ln("ok: nor written", "widget create --name a").full(1).exits(12).says(ran),
		ln("ok: what is known before is not sent", "widget create --name a").exits(2).sends().each(v("--select id -o env"), v(`--jq 'error("x")'`)),
	}
}
