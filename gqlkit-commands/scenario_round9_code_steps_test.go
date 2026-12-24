package commands

// round9CodePartial are K8, K15 and K25: what becomes of an answer that is
// not whole, is kept, or refuses the change.
func round9CodePartial() []step {
	const (
		first   = `{"data":{"parts":{"nodes":[{"id":"w1"},{"id":"w2"}],"pageInfo":{"hasNextPage":true,"endCursor":"c1"}}}}`
		broken  = `{"data":{"parts":{"nodes":[],"pageInfo":{"hasNextPage":false,"endCursor":null}}},"errors":[{"message":"a shard is down","extensions":{"code":"SHARD_DOWN"}}]}`
		dropped = `{"data":{"drop":false},"errors":[{"message":"the store is read-only","extensions":{"code":"STORE_READ_ONLY"}}]}`
		refused = `{"data":{"createProduct":{"product":null,"userErrors":[{"field":["title"],"message":"title is taken"}]},"deleteProduct":{"product":null,"userErrors":[{"field":["id"],"message":"no such product"}]}}}`
	)
	return []step{
		ln("K8: a count over a list that an error cut", "stats --org o").answer(first, broken).exits(11).prints(`{"parts":2}`+"\n").says("SHARD_DOWN", "a shard is down"),
		ln("K8: which a handler that asked may take as it is", "stats --org o").answer(first, broken).env("BEST_EFFORT", "1").exits(0).prints(`{"parts":2}` + "\n"),
		ln("K8: a change the server failed", "discard").answer(dropped).exits(11).says("STORE_READ_ONLY"),
		ln("K15: an answer the sender keeps", "one --id 1 --select id").with("KEPT").exits(0).prints(`{"id":"1"}` + "\n"),
		ln("K15: is whole for the next run", "one --id 1").with("KEPT").exits(0).prints(`{"id":"1","name":"n","color":"red","paintedBy":null}` + "\n"),
		ln("K25: a change refused in the answer, with the guide's hook", "product create --title x").answer(refused).each(
			v("").exits(6).says("the API refused the change: title is taken").never("had run"), v("-o table").exits(6).never("had run")),
		// agents.md: without the hook such an answer is exit 0.
		ln("K25: and without one", "product delete --id 1").answer(refused).exits(0).shows("no such product"),
	}
}

// round9CodeNumbers are K26: Go code gets a number with its digits.
func round9CodeNumbers() []step {
	const (
		rows = `{"data":{"rows":[{"id":9007199254740993,"color":"grey","price":1.10}]}}`
		done = `{"data":{"del":1}}`
	)
	return []step{
		ln("K26: an after hook that spells a color", "row list").answer(rows).exits(0).shows(`"color":"gray"`, `"id":9007199254740993`, `"price":1.10`),
		ln("K26: and what a script takes from it", "row list --jq '.[0].id'").answer(rows).exits(0).prints("9007199254740993\n"),
		ln("K26: maps of a handler", "again").answer(rows, rows, done).exits(0).shows("9007199254740993").never("9007199254740992").sends("null", "null", `{"id":9007199254740993}`),
		ln("ok: every format", "row list").answer(rows).exits(0).shows("9007199254740993").each(v("-o free"), v("-o yaml"), v("-o table"), v("--jq '.[0].id + 0'"), v("--jq '.[0].id | tostring'")),
	}
}

// round9CodeFields are K27: code that reads fields gets them, or the line is
// refused.
func round9CodeFields() []step {
	const some = `{"data":{"gadgets":[{"id":"1","name":"Gear"}],"gadget":{"id":"1","name":"Gear"}}}`
	return []step{
		ln("K27: a replaced command has no --select", "widget show --id 1").each(v("--select 'id name'").exits(2).sends(), v("").exits(0).prints(`{"color":"color-1","id":"id-1","name":"name-1"}`+"\n")),
		ln("K27: nor offers it", "widget show --help").exits(0).never("--select"),
		ln("K27: but where its author says so", "gadget show --id 1 --select 'id name'").answer(some).exits(0).prints(`{"id":"1","name":"Gear"}` + "\n"),
		ln("K27: a Go format names what it reads", "gadget list -o mark").answer(some).each(
			v("--select 'id name'").exits(0).prints("| 1 | Gear |\n"), v("--select id").exits(2).sends().says("name"), v("--jq 'map({id})'").exits(12).says("name")),
		ln("K27: on a list of something else", "row list -o mark").exits(2).sends(),
	}
}

// round9CodeCalls are the lines of k44 and k69: what Ctx.Call sends.
func round9CodeCalls() []step {
	page := func(id, end, more string) string {
		return `{"data":{"parts":{"nodes":[{"id":"` + id + `"}],"pageInfo":{"hasNextPage":` + more + `,"endCursor":"` + end + `"}}}}`
	}
	const (
		me    = `{"data":{"me":{"id":"o1"}}}`
		wiped = `{"data":{"wipe":1}}`
	)
	one, two := page("w1", "c1", "true"), page("w2", "c2", "false")
	as := func(value string, exit int, sent ...string) step { return v(value).exits(exit).sends(sent...) }
	return []step{
		ln("ok: a paged command that is replaced", "part list").answer(me, one, two).exits(0).each(
			v("").sends("null", `{"org":"o1","q":"from-go"}`), v("--all --jq length").prints("2\n").sends("null", `"org":"o1","q":"from-go"`, `"after":"c1"`)),
		ln("ok: with the org given", "part list --org x --all --jq length").answer(one, two).exits(0).prints("2\n").sends(`"org":"x"`, `"after":"c1"`),
		ln("ok: a wrapper that runs a change twice", "wipe --yes").answer(me, wiped).exits(0).sends("null", `{"org":"o1"}`, `{"org":"o1"}`),
		// The two calls share the lookup; Ctx.Call runs the generated wipe,
		// not its wrapper.
		ln("ok: a list, then a change over it", "sweep").answer(me, one, two, wiped).exits(0).sends("null", `"org":"o1"`, `"after":"c1"`, `{"ids":["w1","w2"],"org":"o1"}`),
		ln("ok: and its dry run", "sweep --dry-run").exits(0).sends().shows("part"),
		ln("ok: Go values as variables", "file-as --org T").each(
			as("nothing", 0, `"org":"T"`), as("org", 0, `"org":"G"`), as("empty-org", 2), as("struct", 0, `"d":{"org":"T","x":"ps","y":0}`), as("pointer", 0, `"d":{"org":"in","y":0}`), as("nil-pointer", 0, `"d":null`),
			as("dotted", 0, `"x":"b","y":3`), as("both", 0, `"x":"b"`), as("time", 0, `"t":"2026-01-02T03:04:05Z"`), as("age", 0, `"t":"2026-12-16T12:00:00Z"`), as("state", 0, `"e":"ON"`), as("no-state", 2),
			as("nil-slice", 0, `"ids":[]`), as("numbers", 0, `"ids":["1","2"]`), as("null-item", 2), as("whole", 0, `"n":3`), as("part", 2), as("digits", 0, `"n":4`), as("large", 2), as("unknown", 1)),
	}
}

// round9CodeEnds are the lines of k46 and k56: how a run ends.
func round9CodeEnds() []step {
	const own = "a handler's error"
	return []step{
		ln("ok: "+own, "fail").each(
			v("nil").exits(0).prints(""), v("plain").exits(1).says("boom"), v("empty").exits(1), v("missing").exits(5).says("not_found", "gone"), v("wrapped").exits(5), v("own").exits(70).says("quota", "no more today"),
			v("zero").exits(1), v("far").exits(1), v("silent").exits(3).prints(""), v("silent-far").exits(1), v("child").exits(7), v("no-child").exits(0), v("canceled").exits(1), v("offline").exits(1)),
		ln("ok: --yes by another name", "wipe --org x").with("FORCE").each(v("").exits(10).sends().says("--force").never("--yes"), v("--force").exits(0).sends(`{"org":"x"}`, `{"org":"x"}`), v("--yes").exits(2).sends()),
		ln("ok: a group by its alias", "p list --org x --jq length").answer(`{"data":{"parts":{"nodes":[],"pageInfo":{"hasNextPage":false,"endCursor":null}}}}`).exits(0).sends(`"org":"x"`),
	}
}

// round9CodeAnswers are the lines of p10 and t23: a failing answer ends
// alike whatever asks, and one answer prints alike however it is written.
func round9CodeAnswers() []step {
	fails := func(note, mode string, exit int) step {
		return ln("ok: "+note, "").mode(mode).exits(exit).each(v("gadget list"), v("again"), v("row list").never("after hook failed"), v("gadget list -o table"), v("api graphql --query '{ rows { id } }'"))
	}
	const (
		one = `"id":"1","name":"é/x","n":1.5,"token":"` + round9Stream + `","at":"2025-01-02T03:04:05Z","data":{"b":1,"a":[1,2]},"ok":true`
		two = `{"id":"2","name":"<b>","n":2,"token":null,"at":null,"data":null,"ok":false}`
	)
	// The JSON keeps the answer's order of keys, so another order of them
	// is compared as a table and as keys and values.
	written := func(note, user string, asJSON bool) step {
		body := `{"data":{"users":[` + user + `,` + two + `]}}`
		over := []step{v("-o kv").prints("{\"1\":\"é/x\",\"2\":\"<b>\"}\n"), v("-o table --select 'id token'").prints("ID  TOKEN\n1   ••••••\n2\n")}
		if asJSON {
			over = append(over, v("").prints(`{"id":"1","name":"é/x","n":1.5,"token":"••••••","at":"2025-01-02T03:04:05Z","data":{"b":1,"a":[1,2]},"ok":true}`+"\n"+two+"\n"))
		}
		return ln("ok: an answer "+note, "user list --all").answer(body).exits(0).each(over...)
	}
	return []step{
		fails("signed out", `raw 401 {}`, 3), fails("too often", `raw 429 {}`, 7), fails("down", `raw 503 <html>`, 8), fails("cut short", `raw 200 {"data":`, 1),
		written("as it is", `{`+one+`}`, true),
		written("with escapes, a double key and an escaped secret one", `{"id":"0","id":"1","na\u006de":"\u00e9\/x","n":1.5,"tok\u0065n":"`+round9Stream+`","at":"2025-01-02T03:04:05Z","data":{"b":1,"a":[1,2]},"ok":true}`, true),
		written("with spaces and in another order", `{ "ok" : true, "data" :{"b":1, "a":[ 1,2 ]},"at":"2025-01-02T03:04:05Z","token":"`+round9Stream+`","n":1.5,"name":"é/x","id":"1"}`, false),
		written("with more than was asked", `{`+one+`,"password":"p","token2":"`+round9Stream+`"}`, true),
	}
}
