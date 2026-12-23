package commands

import (
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// round7OrchardRuns are command lines of "Checked and right".
func round7OrchardRuns() []step {
	const mine = `{"orchardId":"o_main"}`
	const mask = "••••••"
	return []step{
		ln("ok: a value's fallback, its flag and the app", "whereami").exits(0).each(v("").sends("null", "null").shows(`"id":"o_main"`, `"me":"u1"`), v("--orchard-id o7").sends("null").shows(`"id":"o7"`, `"source":"flag"`)),
		ln("ok: the app cannot say", "tag list").each(v("--orchard-id o").exits(0).sends(`{"orchardId":"o"}`)),
		ln("ok: its error keeps its exit", "tag list").env("VALUE", "exit").exits(77).sends().says("cold settings"),
		ln("ok: its panic is one line", "tag list").env("VALUE", "panic").exits(1).sends().says(`"code":"internal"`),
		ln("ok: a list lookup", "harvest move h1").each(v("").exits(0).sends(`{"orchard":"north"}`, `{"id":"h1","toOrchardId":"o_north"}`), v("--to south").exits(0).sends(`{"orchard":"south"}`, `"toOrchardId":"o_south"`), v("--to nowhere").exits(5).sends(`{"orchard":"nowhere"}`)),
		ln("ok: rows agree over every format", "sensor list --limit 2").exits(0).each(v("-o ids").prints("s1\ns2\n"), v("-o tmpl").prints("<s1>\n<s2>\n"), v("-o count").prints("2 rows\n"), v("--jq length").prints("2\n")),
		ln("ok: cells of a column that is a Go function", "tree get t1 -o table").exits(0).shows("LOCK", mask+"/"+mask, "[a b c]"),
		ln("ok: a decimal's digits", "tree get t1 --jq .price").exits(0).prints("12.3400\n"),
		ln("ok: a replaced command", "tree card t1 --jq .url").exits(0).prints(`"https://orchard.example.com/t1"` + "\n"),
		ln("ok: a program's words", "exec -- z -- -b").exits(0).prints(`{"orchard":"o_main","run":["z","--","-b"]}` + "\n"),

		ln("ok: an input's bounds", "tree plant --orchard-id o --name n --species").each(
			v("apple --height-cm 2147483648").exits(2).sends(), v("apple --height-cm 007").exits(0).sends(`"heightCm":7`), v("apple --price 12345678901234567890.123456789").exits(0).sends(`"price":12345678901234567890.123456789`),
			v("fig").exits(2).sends(), v("APPLE --planted-at 7d").exits(0).sends(`"plantedAt":"2026-12-16T12:00:00Z"`), v("apple --planted-at soon").exits(2).sends()),
		ln("ok: an input as JSON", "tree plant --orchard-id o --input-json").each(
			v(`'{"name":"n","species":"plum"}'`).exits(0).sends(`{"input":{"name":"n","orchardId":"o","species":"PLUM"}}`), v(`'{"name":"n","species":"PLUM","nmae":1}'`).exits(2).sends(),
			v(`'{"name":null,"species":"PLUM"}'`).exits(2).sends(), v(`'{} {}'`).exits(2).sends(), v("@«tmp»/in.json").exits(2).sends()),
		ln("ok: a question with a condition", "tree prune --orchard-id o --older-than-days").each(v("9").exits(10).sends(), v("10").exits(0).sends(`{"olderThanDays":10,"orchardId":"o"}`), v("9 --yes").exits(0).sends(`"olderThanDays":9`)),
		ln("ok: the id typed back", "tree remove t1").term("in,out,err").each(v("").input("t1\n").exits(0).sends("null", `{"id":"t1","orchardId":"o_main"}`), v("").input("t2\n").exits(10).sends("null"), v("").input("y\n").exits(10).sends("null")),
		ln("ok: a secret in a question", "sensor rotate s1 --key-stdin").input("«typed»").each(v("--dry-run").exits(0).sends().shows(`"key":"[redacted]"`, "Rotate the key of s1 to "), v("--yes").exits(0).sends(`{"id":"s1","key":"«typed»"}`).shows(`"key":"`+mask+`"`)),

		ln("ok: settings as key-value text", "setting export").reveal().exits(0).each(
			v("").prints("API_URL=https://api.example.com\nDOOR='«setting»'\nLOG_LEVEL=info\n"), v("-f shell").prints("export API_URL='https://api.example.com'\nexport DOOR='«setting»'\nexport LOG_LEVEL='info'\n"),
			v("-f plain").prints("API_URL=https://api.example.com\nDOOR=«setting»\nLOG_LEVEL=info\n"), v("-f kvjson").shows(`"DOOR":"«setting»"`), v("-f kvyaml").shows("DOOR: ", "«setting»")),
		ln("ok: and masked in the agent's mode", "setting export").with("AGENT").exits(0).each(v("").shows("DOOR='"+mask+"'"), v("-f kvjson").shows(`"DOOR":"`+mask+`"`), v("-f yaml"), v("-f table")),
		ln("ok: a secret under a condition --select drops", "setting list --select").exits(0).each(
			v("'key value'").never("api.example.com"), v("'key value secret'").shows("https://api.example.com"), v("'key value secret: key'"), v("'key value secret: __typename'"), v("'key secret: value value: secret'"), v("'key v: value s: secret'")),
		ln("ok: in a document of the user's own", `api graphql --query '{ settings(orchardId: "o") { key v: value secret } }'`).exits(0).shows(mask, "https://api.example.com"),
		ln("ok: a selection that leaves its place", "tree get t1 --select 'id } x: me { id'").exits(2).sends(),
		ln("ok: jq reads no environment", "tag list --jq").each(v("env").exits(0).prints("{}\n"), v("'$ENV'").exits(0).prints("{}\n"), v("input").exits(2), v("debug").exits(2)),
		ln("ok: a mask of the app's own", "access-key list --jq '.[].token'").edited(func(l *commandspec.List) { l.Secrets.Mask = "XX" }).exits(0).prints(`"XX"` + "\n"),
		ln("ok: a token shown once", "access-key create --name ci --jq .token").reveal().exits(0).prints(`"«token»"` + "\n"),

		ln("ok: every page, in each style", "").exits(0).each(
			v("tree list --all -o ids").prints(round7IDs("t", 1, 7, "%s")), v("sensor list --all -o ids").prints(round7IDs("s", 1, 7, "%s")), v("harvest list --all -o ids").prints(round7IDs("h", 1, 7, "%s")), v("reading list --all -o ids").prints(round7IDs("r", 1, 7, "%s"))),
		ln("ok: a second page that fails", "sensor list --all --select id").each(
			v("").mode("on=sensors,page=2,error").exits(77).prints(round7IDs("s", 1, 3, `{"id":"%s"}`)), v("").mode("on=sensors,page=2,partial").exits(11).prints(round7IDs("s", 1, 7, `{"id":"%s"}`)), v("").mode("on=sensors,page=2,empty").exits(0).prints(round7IDs("s", 1, 3, `{"id":"%s"}`)),
			v("").mode("on=sensors,page=2,null").exits(1)),
		ln("ok: more than one run collects", "tree list --all --jq length").mode("n=20").exits(11).prints("8\n").says("paging_capped"),
		ln("ok: past it with --limit", "tree list --limit 9 --jq length").mode("n=20").exits(0).prints("9\n"),
		ln("ok: a server that repeats its cursor", "tree list --orchard-id o --all -o ids").exits(11).prints("t1\nt1\n").says("paging_loop").
			answer(`{"data":{"trees":{"edges":[{"cursor":"c1","node":{"id":"t1"}}],"pageInfo":{"hasNextPage":true,"endCursor":"c1"},"totalCount":9}}}`),
		ln("ok: and one that has none", "tree list --orchard-id o --all -o ids").exits(11).prints("t1\n").says("paging_cut").
			answer(`{"data":{"trees":{"edges":[{"cursor":"c1","node":{"id":"t1"}}],"pageInfo":{"hasNextPage":true,"endCursor":null},"totalCount":9}}}`),

		ln("ok: the API's codes", "tree get t1").each(v("").mode("error").exits(77).says("frost.deep"), v("").mode("gone").exits(5).says("tree.gone"), v("").mode("null").exits(5), v("").mode("partial").exits(11).says("tree.FORBIDDEN").shows(`"id":"t1"`)),
		ln("ok: an error that quotes secrets", "tree get t1").mode("quote").exits(11).says("(not shown)"),
		ln("ok: what a handler returns", "probe err").each(
			v("exit77").exits(77).says("too cold"), v("wrapped").exits(77).says("too cold"), v("silent").exits(5), v("plain").exits(1).says("plain trouble"), v("struct").exits(6).says(`"code":"x"`), v("empty").exits(1)),
		ln("ok: a panic of a handler", "probe panic").exits(1).sends().says(`"code":"internal"`),
		ln("ok: of a hook", "tree get t1").env("HOOK", "panic").exits(1).sends().says(`"code":"internal"`),
		ln("ok: a hook's own exit", "tree get t1 --orchard-id o").env("HOOK", "exit").exits(77).sends().says("too cold"),
		ln("ok: what a wrapper returns", "reading list --orchard-id o").env("WRAP", "silent").exits(5).prints("").sends("o"),
		ln("ok: an exit beside its result", "reading list --orchard-id o -o ids").env("WRAP", "exit").exits(77).says("after all"),
		ln("ok: one that prints itself", "reading list --orchard-id o -o ids").env("WRAP", "print").exits(0).prints(round7IDs("r", 1, 5, "%s")),
		ln("ok: completion sends nothing", "__complete").exits(0).sends().each(v("tree ''").shows("card"), v("tree list --species ''").shows("APPLE"), v("probe ''")),
		ln("ok: a list's fallback in a dry run", "tag list --dry-run").exits(0).sends().shows(`"lookups"`, `"query { currentOrchard { id } }"`),
		ln("ok: a typed secret in the handler", "probe readkey --key-stdin").input("«typed»").env("HOOK", "log").exits(1).says("[redacted]", "bad key (not shown)").sends("null", `{"id":"«typed»","orchardId":"o_main"}`),
		ln("ok: a list of lists", "grid").exits(0).prints("[[1,2],[3,4]]\n").sends("null", mine),
	}
}

// round7OrchardSecrets are what a handler prints of a secret it got.
func round7OrchardSecrets() []step {
	const mask = "••••••"
	masked := func(note, how, out string) step { return ln(note, "probe print "+how).exits(0).prints(out + "\n") }
	quoted := `"` + mask + `"`
	agent := func(s step) step { s.note += ", in the mask mode"; return s.with("AGENT") }
	return []step{
		masked("I51: a secret as a key", "key", `{`+quoted+`:1}`),
		agent(masked("I51: a secret as a key", "key", `{`+quoted+`:1}`)),
		masked("I51: two of them", "keys", `{`+quoted+`:2,"`+mask+`:2":1,"other":3}`),
		ln("I51: in YAML and in a table", "probe print key").exits(0).each(v("-o yaml").shows(mask), v("-o table").shows("1")),
		masked("I62: a number in a map", "serial", `{"got":`+quoted+`}`),
		ln("I62: however the server spells it", "probe print").exits(0).shows(mask).each(
			v("vault").mode("serial=918273645546372819"), v("vault-in").mode("serial=918273645546372819"), v("serial").mode("serial=918273645546372819"), v("float").mode("serial=918273645.0"),
			v("float").mode("serial=9.18273645e8"), v("float32").mode("serial=918273645.0"), v("float-alone").mode("serial=918273645.0"), v("vault").mode("serial=918273645.0")),
		masked("I62: a decimal", "price", `{"sum":`+quoted+`}`), masked("I62: alone", "price-alone", quoted),
		// The fields of one answer, printed as the bytes the server sent.
		ln("I65: a secret list stays a list", "probe print raw-contract").exits(0).shows(`"codes":[` + quoted + `,` + quoted + `]`),
		ln("I65: as the command prints it", "contract get ct1").exits(0).shows(`"codes":[` + quoted + `,` + quoted + `]`),
		ln("I65: so a script reads each", "contract get ct1 --jq '.codes[]'").exits(0).prints(quoted + "\n" + quoted + "\n"),
		masked("ok: under another name", "renamed", `{"door":`+quoted+`}`), masked("ok: alone", "alone", quoted), masked("ok: behind a pointer", "pointer", quoted),
		masked("ok: in a list", "list", `["a",`+quoted+`]`), masked("ok: deep inside", "deep", `{"b":[{"c":`+quoted+`}]}`), masked("ok: as JSON of the handler's own", "text", quoted),
		masked("ok: a whole number", "number", `{"n":`+quoted+`}`),
		ln("ok: in a struct, an object, a new Result", "probe print").exits(0).shows(mask).each(
			v("struct"), v("raw-vault"), v("new-result"), v("parts"), v("codes"), v("terms"), v("vault"), v("vault-in")),
		ln("ok: with --show-secrets", "probe print renamed --show-secrets").reveal().exits(0).prints(`{"door":"«pin»"}` + "\n"),
		ln("ok: which the mask mode overrides", "probe print renamed --show-secrets").with("AGENT").exits(0).prints(`{"door":` + quoted + "}\n"),
		ln("ok: in an error", "probe print error").exits(1).says("(not shown)"),
	}
}
