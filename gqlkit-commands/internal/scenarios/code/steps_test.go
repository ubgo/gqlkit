package code_test

import (
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// codePartial are K8, K15 and K25: what becomes of an answer that is
// not whole, is kept, or refuses the change.
func codePartial() []h.Step {
	const (
		first   = `{"data":{"parts":{"nodes":[{"id":"w1"},{"id":"w2"}],"pageInfo":{"hasNextPage":true,"endCursor":"c1"}}}}`
		broken  = `{"data":{"parts":{"nodes":[],"pageInfo":{"hasNextPage":false,"endCursor":null}}},"errors":[{"message":"a shard is down","extensions":{"code":"SHARD_DOWN"}}]}`
		dropped = `{"data":{"drop":false},"errors":[{"message":"the store is read-only","extensions":{"code":"STORE_READ_ONLY"}}]}`
		refused = `{"data":{"createProduct":{"product":null,"userErrors":[{"field":["title"],"message":"title is taken"}]},"deleteProduct":{"product":null,"userErrors":[{"field":["id"],"message":"no such product"}]}}}`
	)
	return []h.Step{
		h.Ln("K8: a count over a list that an error cut", "stats --org o").Answer(first, broken).Exits(11).Prints(`{"parts":2}`+"\n").Says("SHARD_DOWN", "a shard is down"),
		h.Ln("K8: which a handler that asked may take as it is", "stats --org o").Answer(first, broken).Env("BEST_EFFORT", "1").Exits(0).Prints(`{"parts":2}` + "\n"),
		h.Ln("K8: a change the server failed", "discard").Answer(dropped).Exits(11).Says("STORE_READ_ONLY"),
		h.Ln("K15: an answer the sender keeps", "one --id 1 --select id").With("KEPT").Exits(0).Prints(`{"id":"1"}` + "\n"),
		h.Ln("K15: is whole for the next run", "one --id 1").With("KEPT").Exits(0).Prints(`{"id":"1","name":"n","color":"red","paintedBy":null}` + "\n"),
		// Such an answer is exit 0: the app reads it.
		h.Ln("K25: a change refused in the answer", "product delete --id 1").Answer(refused).Exits(0).Shows("no such product"),
	}
}

// codeNumbers are K26: Go code gets a number with its digits.
func codeNumbers() []h.Step {
	const (
		rows = `{"data":{"rows":[{"id":9007199254740993,"color":"grey","price":1.10}]}}`
		done = `{"data":{"del":1}}`
	)
	return []h.Step{
		h.Ln("K26: maps of a handler", "again").Answer(rows, rows, done).Exits(0).Shows("9007199254740993").Never("9007199254740992").Sends("null", "null", `{"id":9007199254740993}`),
		h.Ln("ok: every format", "row list").Answer(rows).Exits(0).Shows("9007199254740993").Each(h.V("-o free"), h.V("-o yaml"), h.V("-o table"), h.V("--jq '.[0].id + 0'"), h.V("--jq '.[0].id | tostring'")),
	}
}

// codeFields are K27: code that reads fields gets them, or the line is
// refused.
func codeFields() []h.Step {
	const some = `{"data":{"gadgets":[{"id":"1","name":"Gear"}],"gadget":{"id":"1","name":"Gear"}}}`
	return []h.Step{
		h.Ln("K27: but where its author says so", "gadget show --id 1 --select 'id name'").Answer(some).Exits(0).Prints(`{"id":"1","name":"Gear"}` + "\n"),
	}
}

// codeCalls are the lines of k44 and k69: what Ctx.Call sends.
func codeCalls() []h.Step {
	page := func(id, end, more string) string {
		return `{"data":{"parts":{"nodes":[{"id":"` + id + `"}],"pageInfo":{"hasNextPage":` + more + `,"endCursor":"` + end + `"}}}}`
	}
	const (
		me    = `{"data":{"me":{"id":"o1"}}}`
		wiped = `{"data":{"wipe":1}}`
	)
	one, two := page("w1", "c1", "true"), page("w2", "c2", "false")
	as := func(value string, exit int, sent ...string) h.Step { return h.V(value).Exits(exit).Sends(sent...) }
	return []h.Step{
		h.Ln("ok: a wrapper that runs a change twice", "wipe --yes").Answer(me, wiped).Exits(1).Sends("null", `{"org":"o1"}`).Says(`"code":"internal"`),
		// The two calls share the lookup; Ctx.Call runs the generated wipe,
		// not its wrapper.
		h.Ln("ok: a list, then a change over it", "sweep").Answer(me, one, two, wiped).Exits(0).Sends("null", `"org":"o1"`, `"after":"c1"`, `{"ids":["w1","w2"],"org":"o1"}`),
		h.Ln("ok: and its dry run", "sweep --dry-run").Exits(0).Sends().Shows("me { id }"),
		h.Ln("ok: Go values as variables", "file-as --org T").Each(
			as("nothing", 0, `{"org":"T"}`), as("struct", 0, `"d":{"x":"ps","y":0}`), as("null-field", 0, `"d":{"x":null}`), as("time", 0, `"t":"2026-01-02T03:04:05Z"`), as("state", 0, `"e":"ON"`),
			as("empty-list", 0, `"ids":[]`), as("ids", 0, `"ids":["1","2"]`), as("number", 0, `"n":3`)),
	}
}

// codeEnds are the lines of k46 and k56: how a run ends.
func codeEnds() []h.Step {
	const own = "a handler's error"
	return []h.Step{
		h.Ln("ok: "+own, "fail").Each(
			h.V("nil").Exits(0).Prints(""), h.V("plain").Exits(1).Says("boom"), h.V("empty").Exits(1), h.V("missing").Exits(5).Says("not_found", "gone"), h.V("wrapped").Exits(5), h.V("own").Exits(70).Says("quota", "no more today"),
			h.V("zero").Exits(1), h.V("far").Exits(1), h.V("silent").Exits(3).Prints(""), h.V("silent-far").Exits(1), h.V("child").Exits(7), h.V("no-child").Exits(0), h.V("canceled").Exits(1), h.V("offline").Exits(1)),
		h.Ln("ok: a group by its alias", "p list --org x --jq length").Answer(`{"data":{"parts":{"nodes":[],"pageInfo":{"hasNextPage":false,"endCursor":null}}}}`).Exits(0).Sends(`"org":"x"`),
	}
}

// codeAnswers are the lines of p10 and t23: a failing answer ends
// alike whatever asks, and one answer prints alike however it is written.
func codeAnswers() []h.Step {
	fails := func(note, mode string, exit int) h.Step {
		return h.Ln("ok: "+note, "").Mode(mode).Exits(exit).Each(h.V("gadget list"), h.V("again"), h.V("row list"), h.V("gadget list -o table"), h.V("api graphql --query '{ rows { id } }'"))
	}
	const (
		one = `"id":"1","name":"é/x","n":1.5,"token":"` + stream + `","at":"2025-01-02T03:04:05Z","data":{"b":1,"a":[1,2]},"ok":true`
		two = `{"id":"2","name":"<b>","n":2,"token":null,"at":null,"data":null,"ok":false}`
	)
	// The JSON keeps the answer's order of keys, so another order of them
	// is compared as keys and values.
	written := func(note, user string, asJSON bool) h.Step {
		body := `{"data":{"users":[` + user + `,` + two + `]}}`
		over := []h.Step{h.V("-o kv").Prints("{\"1\":\"é/x\",\"2\":\"<b>\"}\n")}
		if asJSON { // --select's columns stand as the answer has them
			over = append(over, h.V("-o table --select 'id token'").Prints("ID  TOKEN\n1   ••••••\n2\n"), h.V("").Prints(`{"id":"1","name":"é/x","n":1.5,"token":"••••••","at":"2025-01-02T03:04:05Z","data":{"b":1,"a":[1,2]},"ok":true}`+"\n"+two+"\n"))
		}
		return h.Ln("ok: an answer "+note, "user list --all").Answer(body, `{"data":{"users":[]}}`).Exits(0).Each(over...)
	}
	return []h.Step{
		fails("signed out", `raw 401 {}`, 3), fails("too often", `raw 429 {}`, 7), fails("down", `raw 503 <html>`, 8), fails("cut short", `raw 200 {"data":`, 1),
		written("as it is", `{`+one+`}`, true),
		written("with escapes, a double key and an escaped secret one", `{"id":"0","id":"1","na\u006de":"\u00e9\/x","n":1.5,"tok\u0065n":"`+stream+`","at":"2025-01-02T03:04:05Z","data":{"b":1,"a":[1,2]},"ok":true}`, true),
		written("with spaces and in another order", `{ "ok" : true, "data" :{"b":1, "a":[ 1,2 ]},"at":"2025-01-02T03:04:05Z","token":"`+stream+`","n":1.5,"name":"é/x","id":"1"}`, false),
		written("with more than was asked", `{`+one+`,"password":"p","token2":"`+stream+`"}`, true),
	}
}
