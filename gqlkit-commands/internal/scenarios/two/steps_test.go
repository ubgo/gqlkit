package two_test

import (
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

func steps() []h.Step {
	page := func(field, rows, info string) string {
		return h.Data(field, `{"data":{"items":`+rows+`},"page":`+info+`}`)
	}
	rows := h.RowsJSON
	kvs := func(items string) string { return h.Data("kvs", `{"data":{"items":`+items+`}}`) }
	wrap2 := func(items string) string { return h.Data("wrap2", `{"data":{"items":`+items+`}}`) }
	intPages := []string{h.Data("intCursor", `{"ints":[1,2,3],"next":3}`), h.Data("intCursor", `{"ints":[4],"next":null}`)}
	clashPages := []string{page("clashList", rows(1, 3), `{"next":"a"}`), page("clashList", rows(4, 1), `{"next":null}`)}
	nestedPages := []string{page("nested", rows(1, 2), `{"next":"a","more":true}`), page("nested", rows(3, 1), `{"next":null,"more":false}`)}
	pageOnly := []string{page("pageOnly", rows(1, 2), `{"last":2}`), page("pageOnly", rows(3, 1), `{"last":2}`)}

	lines := []h.Step{
		h.Ln("F62: a page of numbers as a table", "int-cursor --all -o table").Answer(intPages...).Exits(0).Shows("1\n2\n3\n4\n"),
		h.Ln("F63: a selection its format cannot read", "kvs --format kv --select 'page{next}'").Answer(h.Data("kvs", `{"page":{"next":"a"}}`)).Exits(2).Sends(),
	}
	for _, empty := range []string{"[]", "null"} {
		lines = append(lines,
			h.Ln("F72: a key-value format with From, no rows", "kvs").Answer(kvs(empty)).Exits(0).Prints(""),
			h.Ln("F72: with --jq", "kvs --jq .").Answer(kvs(empty)).Exits(0),
			h.Ln("F72: every style", "wrap2").Answer(wrap2(empty)).Exits(0).Each(h.V("-o kf").Prints(""), h.V("-o kj").Prints("{}\n"), h.V("-o kp").Prints("")))
	}
	lines = append(lines,
		h.Ln("F72: one row", "kvs").Answer(kvs(`[{"id":"1","name":"A","big":1}]`)).Exits(0).Prints("A=1\n"),
		h.Ln("F73: an empty ID in a list of required IDs", "bulk n ''").Exits(2).Sends(),
		h.Ln("F73: by its flag", "bulk n --ids ''").Exits(2).Sends(),
		h.Ln("F73: beside a good one", "bulk n 1 '' --dry-run").Exits(2).Sends(),
		h.Ln("F73: only spaces", "bulk n --ids ' ' --dry-run").Exits(2).Sends(),
		h.Ln("F73: one required ID", "t ''").Exits(2).Sends(),
		h.Ln("F73: by its flag", "set-t --id ''").Exits(2).Sends(),
	)
	return append(lines,
		h.Ln("ok: arguments named like the runner's flags", "clash --output x --json '{}' --jq .a --select s --limit 3 --all --yes --dry-run --no-headers h --o oo --y 4 -o table").Exits(0).
			Sends(`{"all":true,"dryRun":true,"jq":".a","json":"{}","limit":3,"noHeaders":"h","o":"oo","output":"x","select":"s","y":4,"yes":true}`).Shows("ID", "a"),
		h.Ln("ok: the runner's flags under --cli-", "clash").Each(h.V("--cli-dry-run --all=false").Exits(0).Sends().Shows(`"all":false`), h.V("--cli-jq .id").Exits(0).Prints(`"1"`+"\n"),
			h.V("--cli-select id").Exits(0).Prints(`{"id":"1"}`+"\n"), h.V("-o table --cli-no-headers").Exits(0).Never("NAME"), h.V("--cli-json -o yaml").Exits(2).Sends()),
		h.Ln("ok: --cli-limit", "clash-list --cli-limit 4 --jq length").Answer(clashPages...).Exits(0).Prints("4\n").Sends(`"first":3`, `"first":1`),
		h.Ln("ok: the API's --limit and --all", "clash-list --limit 4 --all").Answer(clashPages...).Exits(0).Sends(`{"all":true,"limit":4}`),
		h.Ln("ok: nested page paths", "nested").Answer(nestedPages...).Each(h.V("--q x --size 9 --all --jq length").Exits(0).Prints("3\n").Sends(`"size":2`, `"size":2,"token":"a"`),
			h.V("--q x --token T --all").Exits(0).Sends(`"token":"T"`, `"token":"a"`), h.V("").Exits(2).Sends().Says("missing --q")),
		h.Ln("ok: Int cursors", "int-cursor --all").Answer(intPages...).Exits(0).Prints("1\n2\n3\n4\n").Sends("", `"after":3`),
		h.Ln("ok: an Int cursor of 0", "int-cursor --all").Answer(h.Data("intCursor", `{"ints":[1,2,3],"next":0}`), intPages[1]).Exits(0).Sends("", `"after":0`),
		h.Ln("ok: pages without a size", "page-only --jq length").Answer(pageOnly...).Each(h.V("--all").Exits(0).Prints("3\n"), h.V("--limit 1").Exits(0).Prints("1\n")),
		h.Ln("ok: from a page", "page-only --page 2 --all --jq length").Answer(pageOnly[1]).Exits(0).Prints("1\n"),
		h.Ln("ok: an empty next is the end", "cur-before --all --jq length").Answer(page("curBefore", rows(1, 3), `{"next":"a"}`), page("curBefore", rows(4, 1), `{"next":""}`)).Exits(0).Prints("4\n"),
		h.Ln("ok: switches that send something else", "mapped --dry-run").Each(h.V("--replace").Shows(`"replace":"yes!"`), h.V("--replace=false").Shows(`"replace":"no!"`), h.V("--replace --preview").Shows(`"apply":false`),
			h.V("--replace --preview=false").Shows(`"apply":true`), h.V("--replace --mode ALPHA").Shows(`"mode":"Alpha"`), h.V("--replace --mode gamma").Exits(2), h.V("--replace=maybe").Exits(2), h.V("").Exits(2)),
		h.Ln("ok: schema defaults stay in the document", "def-obj --dry-run").Each(h.V("").Exits(0).Shows(`"variables":{}`), h.V(`--f-json '{"range":{}}'`).Exits(2), h.V("--user-name u --user-id x --id y").Exits(0).Shows(`"User_Name":"u"`, `"userId":"x"`, `"ID":"y"`)),
		h.Ln("ok: words and flags of one argument", "").Each(h.V("search t 1 2 --ids 3").Exits(2).Sends().Says("both give one value"), h.V("search --term t a --term b").Exits(2).Sends(), h.V("bulk n").Exits(2).Sends(), h.V("bulk n 1 2 --dry-run").Exits(0).Shows(`"ids":["1","2"]`)),
		h.Ln("ok: numbers in a template", "ts -o nums").Exits(0).Prints("1 big=99999999999999999999999 n=3 f=0.1234567890123456789 gt\n"),
		h.Ln("ok: a template for one row", "ts -o one").Exits(2).Sends(),
		h.Ln("ok: every format of a row", "ts").Each(h.V("-o parts").Exits(0).Prints("s1\n"), h.V("-o table").Exits(0).Shows("PARTS")),
		h.Ln("ok: a key that is no dotenv name", "ts -o kvb").Exits(12).Says("is not a name the dotenv style can write"),
		h.Ln("ok: every format of no row", "ts").Answer(h.Data("ts", "[]")).Each(h.V("-o nums").Exits(0).Prints(""), h.V("-o parts").Exits(0).Prints(""), h.V("-o kvb").Exits(0).Prints(""), h.V("-o json").Exits(0).Prints("[]\n"), h.V("-o table").Exits(0).Shows("ID")),
		h.Ln("ok: a format the command does not offer", "kvs --format ids").Exits(2).Sends(),
		h.Ln("ok: a selection without the format's fields", "kvs --format kv --select 'data{items{id}}'").Exits(2).Sends(),
	)
}
