package probe_test

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// relay is one relay page.
func relay(rows, hasNext, end string) string {
	return h.Data("relay", `{"nodes":`+rows+`,"pageInfo":{"hasNextPage":`+hasNext+`,"endCursor":`+end+`}}`)
}

// tens are n pages of ten rows each.
func tens(n int) []string {
	pages := make([]string, n)
	for i := range pages {
		pages[i] = h.Data("off", h.RowsJSON(10*i+1, 10))
	}
	return pages
}

// nullTotal is a numbered list whose server does not say how much there is: it
// is read until a page is empty, and nothing says that this was the end (P13).
func nullTotal(note, field, total string) h.Step {
	page := func(rows string) string { return h.Data(field, `{"rows":`+rows+`,`+total+`}`) }
	line := map[string]string{"num": "num --all", "numMore": "num-more --all"}[field]
	return h.Ln(note, line).Answer(page(h.RowsJSON(1, 10)), page(h.RowsJSON(11, 1)), page("[]")).Exits(11).Says("paging_cut").Shows(`"id":"11"`)
}

func probeFindings() []h.Step {
	var steps []h.Step
	add := func(more ...h.Step) { steps = append(steps, more...) }

	for _, name := range []string{"a\r\nb", "\n", "  x\ny", "\n  a\n b", "? a", "\t", ".inf", ".nan", "\x1b[31m", "12:30:45", "a:", "- a", "null", "line one\r\nline two"} {
		b, _ := json.Marshal(name)
		st := h.Ln("F51: yaml keeps "+strconv.Quote(name), "item 1 -o yaml").Answer(h.Data("item", `{"id":"1","name":`+string(b)+`}`)).Exits(0).YAML("name", name)
		switch name {
		case ".inf", ".nan", "\x1b[31m", "12:30:45", "\t", "? a":
			// Other parsers read these otherwise, so they are quoted.
			st = st.Expect(func(r h.Result, _ []h.Request, _ func(string) string) error {
				if !strings.Contains(r.Stdout, `name: "`) && !strings.Contains(r.Stdout, `name: '`) || strings.Contains(r.Stdout, "\x1b") {
					return fmt.Errorf("not quoted: %q", r.Stdout)
				}
				return nil
			})
		}
		add(st)
	}
	two := h.Data("items", `[{"id":"1","name":"a"},{"id":"2","name":"b"}]`)
	add(
		h.Ln("F51: a key with a line break", "json --jq . -o yaml").Answer(h.Data("json", `{"a\nb":1}`)).Exits(0).YAML("a\nb", uint64(1)).Never("|-"),
		h.Ln("F52: several results are several documents", "items --jq '.[]' -o yaml").Answer(two).Exits(0).Shows("\n---\n", "id: \"1\"\nname: a\n", "id: \"2\"\nname: b\n"),
		h.Ln("F52: of a paged command", "relay --limit 2 --jq '.[]' -o yaml").Exits(0).Shows("\n---\n"),

		h.Ln("F60: a null page after one that claimed more", "relay --all").Answer(relay(h.RowsJSON(1, 1), "true", `"a"`), h.Data("relay", "null")).Exits(11).Says("paging_cut"),
		h.Ln("F60: the cursor style", "cur --all").Answer(h.Data("cur", `{"items":`+h.RowsJSON(1, 1)+`,"nextCursor":"a"}`), h.Data("cur", "null")).Exits(11).Says("paging_cut"),
		h.Ln("F60: a null hasNextPage", "relay --all").Answer(relay(h.RowsJSON(1, 1), "null", `"x"`), relay(h.RowsJSON(2, 1), "false", "null")).Expect(allOrCut(2)),
		nullTotal("F60: a full page with a null total", "num", `"totalPages":null`).Sends(`"page":1`, `"page":2`, `"page":3`),
		nullTotal("F60: a full page with a null parent of hasNext", "numMore", `"meta":null`).Sends(`"page":0`, `"page":1`, `"page":2`),
		h.Ln("F60: a null page after a known total", "num --all").Answer(h.Data("num", `{"rows":`+h.RowsJSON(1, 10)+`,"totalPages":3}`), h.Data("num", "null")).Exits(11).Says("paging_cut"),
	)
	for _, n := range []struct{ line, value, flag string }{
		{"opt --f .5", "0.5", "--f"}, {"opt --f 5.", "5", "--f"}, {"opt --f +1.5", "1.5", "--f"}, {"opt --f 007", "7", "--f"}, {"opt --f 00.5", "0.5", "--f"},
		{"opt --f 0x1p3", "8", "--f"}, {"opt --f 1_0", "10", "--f"}, {"opt --ff .5", "0.5", "--ff"}, {"pos-float .5", "0.5", "F"}, {"put --f .5", "0.5", "--f"},
		{"put --dec +1.5", "1.5", "--dec"}, {`put --input-json '{"f":".5"}'`, "0.5", "f"}, {`put --input-json '{"f":".5"}' --dry-run`, "0.5", "f"}, {"opt --f .5 --dry-run", "0.5", "--f"},
		{"api graphql --query 'query($f: Float){opt(f:$f)}' --var f=.5", "0.5", "--var"},
	} {
		add(h.Ln("F53: a number spelled another way", n.line).Expect(number(n.value, n.flag)).Never("unavailable", "marshal"))
	}
	notUnavailable := func(r h.Result, log []h.Request, _ func(string) string) error {
		if r.Code == 0 || r.Code == commandspec.ExitUnavailable || len(log) > 0 {
			return fmt.Errorf("exit %d, %d requests: a value that is no JSON is the app's mistake, not a server that is away", r.Code, len(log))
		}
		return nil
	}
	refused := func(note, line string, says ...string) h.Step { return h.Ln(note, line).Exits(2).Sends().Says(says...) }
	add(
		h.Ln("F53: a handler's broken raw JSON", "typed rawbad").Expect(notUnavailable),
		h.Ln("F53: a handler's NaN", "typed nan").Expect(notUnavailable),

		h.Ln("F54: a list of lists as an argument converts", "opt --grid '[[1]]'").Exits(0).Sends(`{"grid":[[1]]}`),
		refused("F54: and is checked", "opt --grid '[[2147483648]]'", "--grid"),
		refused("F54: and is checked", "opt --grid null", "--grid"),
		refused("F54: and is checked", "opt --grid '[[1,null]]'", "--grid"),
		h.Ln("F54: enums in it", `opt --egrid '[["red"]]'`).Exits(0).Sends(`{"egrid":[["RED"]]}`),
		h.Ln("F54: as a field", "put --grid '[[1]]'").Exits(0).Sends(`{"input":{"grid":[[1]]}}`),
		refused("F54: a text is no number", `opt --grid '[["1"]]'`, "--grid"),
		refused("F54: as a field", "put --grid '[[2147483648]]'", "grid"),
		h.Ln("F54: as a field", "put --grid null").Exits(0).Sends(`{"input":{"grid":null}}`),
		h.Ln("F54: as a field", `put --egrid '[["red"]]'`).Exits(0).Sends(`{"input":{"egrid":[["RED"]]}}`),

		refused("F55: a list item without its required field", "put-many --inputs '{}'", "--inputs", "w"),
		refused("F55: a null item", "put-many --inputs null", "--inputs"),
		refused("F55: an optional list", "put-opt --inputs '{}'", "--inputs", "w"),
		refused("F55: a list of lists", "put-matrix --m '[[{}]]'", "--m", "w"),
		refused("F55: a list of lists", "put-matrix --m '[[null]]'", "--m"),
		h.Ln("F55: help says it", "put-many --help").Exits(0).Shows("must hold"),

		refused("F56: null for a required object", "put --input-json null"),
		h.Ln("F56: from stdin", "put --input-json -").Input("null").Exits(2).Sends(),
		refused("F56: a required JSON word", "pos-json --j null"),
		refused("F56: a required field with a default", `put-req --name n --ident 1 --n 1 --c red --tags a --input-json '{"size":{"w":1},"note":null}'`, "note"),

		refused("F58: a switch given twice", "opt --b=false --b=true", "--b"),
		refused("F58: a switch given twice", "opt --b --b=false", "--b"),
		refused("F58: an added command's", "echo-print --bo=true --bo=false", "--bo"),

		h.Ln("F59: a file that is not UTF-8", "text-file --body «tmp»/latin.txt").File("latin.txt", "caf\xe9\n").Exits(2).Sends().Says("--body", "UTF-8"),
		h.Ln("F59: a word", `opt --s $'caf\xe9'`).Exits(2).Sends().Says("--s", "UTF-8"),
		h.Ln("F59: a JSON file", "put --input-json @«tmp»/bad.json").File("bad.json", "{\"s\":\"\xff\"}").Exits(2).Sends().Says("--input-json", "UTF-8"),
		h.Ln("F59: a secret", "login --user u --phrase-stdin").Input("«phrase»\xff\n").Exits(2).Sends().Says("--phrase-stdin", "UTF-8"),

		h.Ln("F61: the page size given in JSON", `off-in --page-json '{"limit":5}' --all --jq length`).Mode("cap5").Exits(0).Prints("23\n").Sends(`"limit":5`, `"limit":5`, `"limit":5`, `"limit":5`, `"limit":5`, `"limit":5`),
		h.Ln("F62: a page of texts on a terminal", "num-str").Term("in,out").Exits(0).Shows("Item 1\nItem 2\n"),
		h.Ln("F62: as a table", "num-str -o table").Exits(0).Shows("Item 1\nItem 2\n"),
		h.Ln("F62: every page", "num-str --all -o table").Exits(0).Shows("Item 1\nItem 2\n", "Item 23\n"),
		h.Ln("F62: a list of lists on a terminal", "item-grid").Term("in,out").Answer(grid).Exits(0).Shows(`"id": "1"`, `"id": "2"`),

		refused("F63: a table that a Boolean cannot fill", `put-many --inputs '{"w":1}' -o kv`),
		refused("F63: a lines format", `put-many --inputs '{"w":1}' -o ids`),
		refused("F63: on a delete", "del 1 --yes -o kv"),
		refused("F63: an object without its fields", "deep -o kv"),
	)
	// Since J10 of blind test 8 the built-in table shows a result's own fields.
	for _, own := range [][2]string{{"items --jq 'map({n:.id})' -o table", "N\n1\n2\n"}, {"items --jq '[.[]|{(.id):.name}]|add' -o table", "1  2\na  b\n"}} {
		add(h.Ln("F64, J10: a --jq result with fields of its own", own[0]).Answer(two).Exits(0).Prints(own[1]))
	}
	for _, line := range []string{
		"items --jq '{}' -o table",
	} {
		add(h.Ln("F64: a --jq result without the table's fields", line).Answer(two).Exits(12).Says("output_failed").Prints(""))
	}
	return append(steps,
		h.Ln("F65: dotenv, a value that ends with a backslash", "items -o kv").Answer(h.Data("items", `[{"id":"DATA_DIR","name":"C:\\data\\"},{"id":"B","name":"2"}]`)).
			Never(`DATA_DIR='C:\data\'`).Expect(func(r h.Result, _ []h.Request, _ func(string) string) error {
			if r.Code == 12 && r.Stdout == "" || r.Code == 0 && strings.Contains(r.Stdout, `DATA_DIR="C:\\data\\"`) {
				return nil
			}
			return fmt.Errorf("neither double quotes nor exit 12: exit %d %q", r.Code, r.Stdout)
		}),
		refused("F67: --limit above a GraphQL Int", "cur --limit 2147483648", "limit"),
		refused("F69: which variable", "api graphql --query 'query($a: Int, $b: Int){ a: opt(i:$a) b: opt(i:$b) }' --var a=1 --var b=x", "--var b"),
		h.Ln("F70: a table", "json -o table").Answer(h.Data("json", `[{"id":"1"}]`)).Exits(0).Prints("ID\n1\n"),
		h.Ln("F71: a list where the page should be", "relay --all").Answer(h.Data("relay", "[]")).Exits(1).Says(`"code":"api_error"`).Never("Paging.HasNext"),
	)
}

// number expects a number given in an odd spelling to be sent as value, or
// refused with exit 2 naming the flag and nothing sent.
func number(value, flag string) h.Expect {
	return func(r h.Result, log []h.Request, _ func(string) string) error {
		if r.Code == commandspec.ExitUsage && len(log) == 0 && strings.Contains(r.Stderr, flag) {
			return nil
		}
		if r.Code == 0 && (len(log) == 1 && strings.Contains(log[0].Vars, value) || len(log) == 0 && strings.Contains(r.Stdout, value)) {
			return nil
		}
		return fmt.Errorf("neither %s sent nor exit 2 naming %s: exit %d %s", value, flag, r.Code, strings.TrimSpace(r.Stderr))
	}
}

// allOrCut expects every item, exit 11, or an answer refused as a whole: never
// a cut list with exit 0.
func allOrCut(items int) h.Expect {
	return func(r h.Result, _ []h.Request, _ func(string) string) error {
		if r.Code == commandspec.ExitPartial && strings.Contains(r.Stderr, "paging_cut") || r.Code == 0 && strings.Count(r.Stdout, "\n") == items {
			return nil
		}
		if r.Code == commandspec.ExitAPIError && r.Stdout == "" && strings.Contains(r.Stderr, "api_error") {
			return nil // a value the schema does not allow
		}
		return fmt.Errorf("a cut list with exit %d: %q", r.Code, r.Stdout)
	}
}

// probeInput is the "Checked and right" list of the input side.
func probeInput() []h.Step {
	ok := func(words, vars string) h.Step { return h.V(words).Exits(0).Sends(vars).AsDryRun() }
	bad := func(words string) h.Step { return h.V(words).Exits(2).Sends() }
	needs := `{"name":"n","ident":"1","n":1,"c":"red","tags":["a"],"size":{"w":1}}`
	return []h.Step{
		h.Ln("ok: one value of each kind", "opt").Each(
			bad("--i 2147483648"), ok("--i ' 5 '", `{"i":5}`), bad("--i 1.0"), ok("--i 007", `{"i":7}`), ok("--i -2147483648", `{"i":-2147483648}`), bad("--i 1e3"), bad("--i ''"),
			ok("--big 99999999999999999999999", `{"big":99999999999999999999999}`), ok("--dec 1.2345678901234567890123", `{"dec":1.2345678901234567890123}`),
			ok("--e red", `{"e":"RED"}`), ok("--e DEEP_BLUE", `{"e":"deep_blue"}`), bad("--e PURPLE"), bad("--e ''"),
			ok("--t 1h", `{"t":"2026-12-23T11:00:00Z"}`), ok("--t=-1h", `{"t":"2026-12-23T11:00:00Z"}`), ok("--t +1h30m", `{"t":"2026-12-23T13:30:00Z"}`), bad("--t 7D"), bad("--t 1y"), bad("--t null"),
			ok("--s= --i=0 --b=false --j null", `{"b":false,"i":0,"j":null,"s":""}`), ok("--s '<&>'", `{"s":`), ok("--s 'é漢🚚'", `{"s":"é漢🚚"}`), ok("--s @x", `{"s":"@x"}`), ok("--s null", `{"s":"null"}`),
			ok("--ss a --ss b,c", `{"ss":["a","b,c"]}`), ok("--ee 'red,blue'", `{"ee":["RED","BLUE"]}`), bad("--ee red,PURPLE"), ok("--ii 1 --ii 2", `{"ii":[1,2]}`), bad("--ii x"),
			ok("--grid '[[1],[2,3]]'", `{"grid":[[1],[2,3]]}`), ok(`--jj '[{"a":1.10}]'`, `{"jj":[{"a":1.10}]}`), bad("--s a --s b"), bad("--i 1 --i 1"),
			ok(`--j '{"a":1.10,"b":98765432109876543210}'`, `98765432109876543210`), bad("--j tru"), bad("--b yes"), h.V("").Exits(0).Sends("null"),
		),
		h.Ln("ok: a schema default is not sent", "def").Exits(0).Sends("null"),
		h.Ln("ok: a hook's default is", "hdef").Exits(0).Sends(`{"b":true,"e":"BLUE","f":2.5,"i":42,"j":{"k":1},"s":"hook","ss":["p","q"],"t":"2026-02-02T00:00:00Z"}`),
		h.Ln("ok: and gives way", "hdef --s= --i=0 --b=false --ss z --f=0 --j null").Exits(0).Sends(`{"b":false,"e":"BLUE","f":0,"i":0,"j":null,"s":"","ss":["z"],"t":"2026-02-02T00:00:00Z"}`),
		h.Ln("ok: every field of --input-json is checked at every depth", "put --input-json").Each(
			bad(`'{"s":1}'`), bad(`'{"i":"x"}'`), bad(`'{"i":2147483648}'`), bad(`'{"e":1}'`), bad(`'{"e":"x"}'`), bad(`'{"ss":["a",null]}'`), bad(`'{"ii":[1,"x"]}'`),
			bad(`'{"grid":[[null]]}'`), bad(`'{"grid":[null]}'`), bad(`'{"grid":[[2147483648]]}'`), bad(`'{"egrid":[["x"]]}'`), bad(`'{"size":{}}'`), bad(`'{"size":{"w":"x"}}'`), bad(`'{"sizes":[{"w":1},{}]}'`),
			bad(`'{"sizes":[null]}'`), bad(`'{"next":{"next":{"i":"x"}}}'`), bad(`'{"next":{"size":{"h":2}}}'`), bad(`'{"S":1}'`), bad(`'{"i":3} {"i":4}'`), bad(`'{"i":3'`), bad("'[]'"), bad(`'""'`),
			ok(`'{}'`, `{"input":{}}`), h.V(`'{"b":"true"}'`).Exits(2).Sends().Says("input.b"), ok(`'{"b":true}'`, `{"input":{"b":true}}`), ok(`'{"slug":{}}'`, `{"input":{"slug":{}}}`), ok(`'{"s":null}'`, `{"input":{"s":null}}`), ok(`'{"ee":["red","BLUE"]}'`, `["RED","BLUE"]`), ok(`'{"egrid":[["red"]]}'`, `[["RED"]]`),
			ok(`'{"next":{"next":{"e":"red","size":{"w":2}}}}'`, `"e":"RED"`), ok(`'{"big":99999999999999999999}'`, `99999999999999999999`), ok(`'{"i":1}' --ss x`, `{"input":{"i":1,"ss":["x"]}}`), bad(`'{"i":1}' --i 2`),
			h.V("-").Input(`{"s":"stdin"}`).Exits(0).Sends(`{"input":{"s":"stdin"}}`),
		),
		h.Ln("ok: broken JSON names the byte, not the text", `put --input-json '{"s":"abcdef",x'`).Exits(2).Sends().Says("is not JSON").Never("abcdef"),
		h.Ln("ok: --input-json from a file, a flag beside it", "put --input-json @«tmp»/in.json --b").File("in.json", `{"s":"from file","i":3}`).Exits(0).Sends(`{"input":{"b":true,"i":3,"s":"from file"}}`),
		// Was exit 2 in the round; the mark is skipped on purpose since,
		// as editors write one before JSON.
		h.Ln("ok: a file with a byte order mark", "put --input-json @«tmp»/bom.json").File("bom.json", "\ufeff{\"s\":\"bom\"}").Exits(0).Sends(`{"input":{"s":"bom"}}`),
		h.Ln("ok: a required object", "put-req --input-json").Each(
			ok("'"+needs+"'", `"tags":["a"]`), bad("'{}'"), bad("'"+strings.Replace(needs, `"1"`, `""`, 1)+"'"), bad("'"+strings.Replace(needs, `"1"`, `"  "`, 1)+"'"),
			bad("'"+strings.Replace(needs, `"n",`, `null,`, 1)+"'"), ok("'"+strings.Replace(needs, `["a"]`, `[]`, 1)+"'", `"tags":[]`)),
		h.Ln("ok: a list of objects", "put-many").Each(
			ok(`--inputs '{"w":1}' --inputs '{"w":2}'`, `{"inputs":[{"w":1},{"w":2}]}`), ok(`--inputs '[{"w":1}]'`, `{"inputs":[{"w":1}]}`), bad("")),
		h.Ln("ok: a file argument", "text-file --body").File("f.txt", "file text\n").File("crlf", "a\r\n").File("empty", "").Each(
			ok("«tmp»/f.txt", `{"body":"file text\n"}`), ok("@«tmp»/f.txt", `{"body":"file text\n"}`), ok("«tmp»/crlf", `{"body":"a\r\n"}`), ok("«tmp»/empty", `{"body":""}`),
			bad("«tmp»/none"), bad("«tmp»"), h.V("-").Input("in\n").Exits(0).Sends(`{"body":"in\n"}`)),
		h.Ln("ok: a secret from stdin", "login --user u --phrase-stdin").Each(
			h.V("").Input("«phrase»\n").Exits(0).Sends(`"phrase":"«phrase»"`), h.V("").Input("«phrase»\r\n").Exits(0).Sends(`"phrase":"«phrase»"`),
			h.V("").Input(" «phrase» \n").Exits(0).Sends(`"phrase":" «phrase» "`), h.V("").Input("«phrase»\n\n").Exits(0).Sends(`"phrase":"«phrase»\n"`), h.V("").Input("\n").Exits(2).Sends(),
			h.V("--pin-stdin").Input("«phrase»").Exits(2).Sends(), h.V("x").Input("«phrase»").Exits(2).Sends(), h.V("--dry-run").Input("«phrase»").Exits(0).Sends().Shows("[redacted]")),
		h.Ln("ok: --var", "api graphql --query").Each(
			ok("'query($v: Int) { opt(i: $v) }' --var v=007", `{"v":7}`), bad("'query($v: Int) { opt(i: $v) }' --var v=x"), bad("'query($v: Int) { opt(i: $v) }' --var v=2147483648"), ok("'query($v: String) { opt(s: $v) }' --var v=a=b", `{"v":"a=b"}`),
			ok(`'query($v: [Color!]) { opt(ee: $v) }' --var 'v=["red"]'`, `{"v":["red"]}`), ok("'query($v: BigInt) { opt(big: $v) }' --var v=99999999999999999999", `{"v":99999999999999999999}`),
			bad("'query($a: Int){ opt(i:$a) }' --var a=1 --var a=2"), h.V("'query($v: ID!) { posId(ident: $v) }' --var w=1").Exits(2).Sends(), bad("'query($v: ID!) { posId(ident: $v) }' --var v"),
			h.V("'query($v: String!) { posStr(s: $v) }' --var-stdin v").Input("line\n").Exits(0).Sends(`{"v":"line"}`)),
		h.Ln("ok: an added command's flags", "echo-print").Each(h.V("--num 0x10").Exits(2), h.V("--dur 7d").Exits(0).Shows(`"dur":"168h0m0s"`), h.V("--str a --str b").Exits(2), h.V("--strs a --strs c").Exits(0), h.V("--dur x").Exits(2)),
		h.Ln("ok: Go values in Ctx.Call", "typed").Each(
			h.V("int").Sends(`{"i":5}`), h.V("strs").Sends(`{"ss":["a","b"]}`), h.V("ints").Sends(`{"ii":[1,2]}`), h.V("grid").Sends(`{"grid":[[1],[2]]}`),
			h.V("time").Sends(`{"t":"2026-01-02T03:04:05.000006+05:30"}`), h.V("raw").Sends(`{"j":{"a":1.10}}`), h.V("num").Sends(`{"big":123456789012345678901}`),
			h.V("id").Sends(`{"ident":"7"}`), h.V("nil").Sends("null")),
		h.Ln("ok: words", "pos-list").Each(ok("a b", `{"first":"a","rest":["b"]}`), ok("a b c,d", `"rest":["b","c,d"]`), bad("a"), ok("--first a --rest b --rest c", `"rest":["b","c"]`)),
		h.Ln("ok: a long word", "opt --s "+strings.Repeat("x", 120000)).Exits(0).Sends(`{"s":"xxx`),
		h.Ln("ok: 5 MB on stdin", "put --input-json -").Input(`{"s":"` + strings.Repeat("y", 5_000_000) + `"}`).Exits(0).Sends(`{"input":{"s":"yyy`),
		h.Ln("ok: JSON 200 levels deep", "opt --j '"+strings.Repeat(`{"a":`, 200)+"1"+strings.Repeat("}", 200)+"'").Exits(0).Sends(`{"j":{"a":{"a":`),
	}
}

// probePaging is the "Checked and right" list of paging.
func probePaging() []h.Step {
	var steps []h.Step
	for _, c := range []string{"relay", "relay-edges", "cur", "off", "off-obj", "off-in", "num", "num-more", "num-short", "num-str"} {
		steps = append(steps, h.Ln("ok: every page, and the first N", c+" --jq length").Each(
			h.V("--all").Exits(0).Prints("23\n"), h.V("--limit 3").Exits(0).Prints("3\n"), h.V("--limit 12").Exits(0).Prints("12\n"), h.V("--limit 23").Exits(0).Prints("23\n"),
			h.V("--limit 24").Exits(0).Prints("23\n"), h.V("--all --limit 7").Exits(0).Prints("7\n"), h.V("--limit 0").Exits(2).Sends(), h.V("--limit=-1").Exits(2).Sends()))
	}
	relayAll := func(note string, exit int, says string, answers ...string) h.Step {
		st := h.Ln(note, "relay --all").Answer(answers...).Exits(exit)
		if says != "" {
			st = st.Says(says)
		}
		return st
	}
	one, two, three := h.RowsJSON(1, 1), h.RowsJSON(2, 1), h.RowsJSON(3, 1)
	steps = append(steps,
		h.Ln("ok: start positions and page sizes", "relay --all --jq length").Each(h.V("--after c20").Exits(0).Prints("3\n"), h.V("--first 4").Exits(0).Prints("23\n")),
		h.Ln("ok: start positions", "off --all --jq length").Each(h.V("--offset 20").Exits(0).Prints("3\n"), h.V("--offset 99").Exits(0).Prints("0\n")),
		h.Ln("ok: numbered pages keep one size", "num --page 3 --limit 12 --per-page 5 --jq length").Exits(0).Prints("12\n").Sends(`"perPage":5`, `"perPage":5`, `"perPage":5`),
		h.Ln("ok: Max caps a page", "relay-edges --first 25 --all --jq length").Exits(0).Prints("23\n").Sends(`"first":20`, `"first":20`),
		h.Ln("ok: the dry run is the first request", "").Each(
			h.V("relay --all").AsDryRun(), h.V("relay --limit 3").AsDryRun(), h.V("cur --limit 7").AsDryRun(), h.V("off --all --offset 3").AsDryRun(), h.V("off-in --all").AsDryRun(),
			h.V("num --all --page 2").AsDryRun(), h.V("num-more --limit 3").AsDryRun(), h.V("relay-edges --limit 40").AsDryRun()),
		relayAll("ok: a repeated cursor", 11, "paging_loop", relay(one, "true", `"a"`), relay(two, "true", `"b"`), relay(three, "true", `"a"`)),
		relayAll("ok: no cursor", 11, "paging_cut", relay(one, "true", "null")),
		relayAll("ok: an empty page", 11, "paging_loop", relay(one, "true", `"a"`), relay("[]", "true", `"b"`)),
		h.Ln("ok: fewer pages than before", "num --all").Answer(h.Data("num", `{"rows":`+h.RowsJSON(1, 10)+`,"totalPages":3}`), h.Data("num", `{"rows":`+h.RowsJSON(11, 10)+`,"totalPages":1}`), h.Data("num", `{"rows":[],"totalPages":1}`)).Exits(11).Says("paging_cut"),
		h.Ln("ok: a null page where 3 were said", "num --all").Answer(h.Data("num", `{"rows":`+h.RowsJSON(1, 10)+`,"totalPages":3}`), h.Data("num", "null")).Exits(11).Says("paging_cut"),
		h.Ln("ok: the cap", "off --all --jq length").Answer(tens(6)...).Exits(11).Says("paging_capped").Prints("50\n"),
		h.Ln("ok: --limit above the cap", "off --limit 60 --jq length").Answer(h.Data("off", h.RowsJSON(1, 60))).Exits(0).Prints("60\n"),
		relayAll("ok: a partial page goes on", 11, "partial", relay(one, "true", `"a"`), strings.TrimSuffix(relay(two, "true", `"b"`), "}")+`,"errors":[{"message":"part"}]}`, relay(three, "false", "null")),
		relayAll("ok: items that are no list", 1, "api_error", relay(`{"a":1}`, "false", "null")),
		relayAll("ok: hasNextPage a text", 1, "api_error", relay(one, `"true"`, `"x"`)),
	)
	for _, mode := range []string{"err2", "http2"} {
		steps = append(steps, h.Ln("P5: a failing second page: every format prints the first", "relay --all").Mode(mode).Exits(11).Says("the list is a part").Each(
			h.V("").Shows(`"name":"Item 10"`).Never("Item 11"), h.V("--jq length").Prints("10\n"), h.V("-o table").Shows("Item 10").Never("Item 11"), h.V("--select id -o yaml").Shows("id: i10"), h.V("-o ids").Shows("i10\n")))
	}
	for _, f := range []string{"", " -o table", " -o yaml", " -o tpl", " --jq '.[]'", " -o gofmt"} {
		steps = append(steps, h.Ln("ok: a reader that goes away", "off --all"+f).CloseAfter(20).Exits(0))
	}
	return append(steps,
		h.Ln("ok: and a streaming run stops asking", "off --all").CloseAfter(1).Exits(0).Sends(`"offset":0`),
		h.Ln("ok: a full disk", "off --all").Full(20).Exits(12),
		h.Ln("ok: a full disk", "item 1").Full(1).Exits(12),
	)
}

// probeOutput is the "Checked and right" list of output.
func probeOutput() []h.Step {
	full := `{"id":"1","name":"N","price":1.10,"big":98765432109876543210,"at":"2026-12-20T10:00:00Z","day":"2026-12-20","tags":["a","b"],"dim":{"w":1,"h":2},"owner":{"id":"o1","name":"Ann"},"active":true,"meta":{"k":[1,null]},"color":"RED","owners":[{"id":"o1","name":"Ann"}]}`
	pairs := h.Data("items", `[{"id":"A","name":"it's $HOME \"x\""},{"id":"B","name":"two\nlines"},{"id":"C","name":"a=b #c"},{"id":"D","name":""}]`)
	wide := h.Data("items", `[{"id":"1","name":"東京 tower","at":"2026-12-23T11:00:00Z"},{"id":"22","name":"tab\there\r\nnew \u001b[31mline","at":null},{"id":"👩‍👩‍👧","name":"z"}]`)
	null := func(line, field string, exit int) h.Step { return h.V(line).Answer(h.Data(field, "null")).Exits(exit) }
	var formats []h.Step
	for _, f := range []string{"json", "yaml", "table"} {
		formats = append(formats, h.V("-o "+f).Shows("98765432109876543210", "1.1"))
	}
	return []h.Step{
		h.Ln("ok: null answers", "").Each(null("item 1", "item", 5), null("int", "int", 0), null("items", "items", 0), null("str", "str", 0), null("del-null --id 1", "delNull", 0)),
		h.Ln("ok: a body that is not GraphQL", "item 1").Answer("<html>").Exits(1).Says("api_error"),
		h.Ln("ok: big numbers keep their digits", "items").Answer(h.Data("items", "["+full+"]")).Exits(0).Each(append(formats, h.V("--jq '.[0].big'").Prints("98765432109876543210\n"), h.V("--jq '.[0].price'").Prints("1.10\n"))...),
		h.Ln("ok: key-value styles", "items").Answer(pairs).Each(
			h.V("-o kvsh").Exits(0), h.V("-o kvj").Exits(0).Prints(`{"A":"it's $HOME \"x\"","B":"two\nlines","C":"a=b #c","D":""}`+"\n"), h.V("-o kvy").Exits(0).YAML("A", `it's $HOME "x"`).YAML("B", "two\nlines").YAML("C", "a=b #c").YAML("D", ""),
			h.V("-o kvp").Exits(12)),
		h.Ln("ok: a table aligns and strips control characters", "items -o table").Answer(wide).Exits(0).Never("\x1b", "\t"),
		h.Ln("ok: --no-headers", "items -o table --no-headers").Answer(wide).Exits(0).Never("NAME"),
		h.Ln("ok: --select", "item 1").Answer(h.Data("item", full)).Each(
			h.V("--select 'id }'").Exits(2).Sends(), h.V("--select 'owner { id }' -o table").Exits(2).Sends()),
		h.Ln("ok: columns follow the selection", "item 1 --select 'n: name id' -o table").Answer(h.Data("item", `{"n":"N","id":"1"}`)).Exits(0).Prints("N  ID\nN  1\n"),
		h.Ln("ok: a selection only the server can judge", "item 1").Each(h.V("--select 'id @skip(if: $id)'").Exits(9), h.V("--select bogus").Exits(9)),
		h.Ln("ok: paging fields stay under --select", "relay --limit 12 --select id -o table").Exits(0).Sends("", ""),
		h.Ln("ok: -o yaml --json", "item 1 -o yaml --json").Exits(2).Sends(),
		h.Ln("ok: --jq that does not parse", "put --s x --jq '.['").Exits(2).Sends(),
		h.Ln("ok: data and errors of api graphql", "api graphql --query '{ int str }'").Answer(`{"data":{"int":1,"str":null},"errors":[{"message":"m"}]}`).Exits(11).Says("partial"),
	}
}

func probeFlat2() []h.Step {
	return []h.Step{
		h.Ln("ok: fields two levels down", "put").Each(
			h.V("--input-size-w 1").Exits(0).Sends(`{"input":{"size":{"w":1}}}`), h.V("--input-size-h 1").Exits(2).Sends(), h.V("--input-next-i x").Exits(2).Sends(),
			h.V(`--input-s x --input-size-w 2 --input-json '{"size":{"h":3},"i":1}'`).Exits(0).Sends(`{"input":{"i":1,"s":"x","size":{"h":3,"w":2}}}`),
			h.V(`--input-json '{"next":{"s":"a","i":1}}' --input-next-s b`).Exits(2).Sends().Says("--input-next-s")),
	}
}

func probeFlat0() []h.Step {
	return []h.Step{
		h.Ln("F56: null for a required object given by its flag", "pos-in --input-json null").Exits(2).Sends(),
		h.Ln("ok: an object by its flag", "pos-in --input-json").Each(
			h.V(`'{"w":1}'`).Exits(0).Sends(`{"input":{"w":1}}`), h.V(`'{"w":"x"}'`).Exits(2).Sends(), h.V(`'{"w":null}'`).Exits(2).Sends(), h.V("'{}'").Exits(2).Sends(), h.V(`'[{"w":1}]'`).Exits(2).Sends(), h.V(`'{"W":1}'`).Exits(2).Sends(),
			h.V("-").Input(`{"w":5}`).Exits(0).Sends(`{"input":{"w":5}}`)),
	}
}

func probeComma() []h.Step {
	return []h.Step{
		h.Ln("F57: inline JSON is not cut at its commas", `put-many --inputs '{"w":1,"h":2}'`).Exits(0).Sends(`{"inputs":[{"h":2,"w":1}]}`),
		h.Ln("F57: a list of JSON values", `opt --jj '[{"a":1,"b":2}]'`).Exits(0).Sends(`{"jj":[{"a":1,"b":2}]}`),
		h.Ln("F57: a list of lists", "opt --grid '[[1,2]]'").Exits(0).Sends(`{"grid":[[1,2]]}`),
		h.Ln("F57: a comma in a text of it", `opt --sgrid '[["a,b"]]'`).Exits(0).Sends(`{"sgrid":[["a,b"]]}`),
		h.Ln("ok: from a file", "put-many --inputs @«tmp»/sz.json").File("sz.json", `{"w":1,"h":2}`).Exits(0).Sends(`{"inputs":[{"h":2,"w":1}]}`),
		h.Ln("ok: other lists are cut", "opt").Each(h.V("--ss a,b").Exits(0).Sends(`{"ss":["a","b"]}`), h.V("--ii 1,2").Exits(0).Sends(`{"ii":[1,2]}`), h.V("--ee red,blue").Exits(0).Sends(`{"ee":["RED","BLUE"]}`)),
	}
}

// grid is a list of lists of objects.
var grid = h.Data("itemGrid", `[[{"id":"1","name":"a"}],[{"id":"2","name":"b"}]]`)
