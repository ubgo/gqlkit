package commands

import (
	"strconv"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// round8TrapErrors are J64, J69, J70 and what the error maps were checked for.
func round8TrapErrors() []step {
	codeAt := func(path string) func(l *commandspec.List) {
		return func(l *commandspec.List) { l.Errors.CodePath = path }
	}
	raw := func(status int, body string) step { return v("").mode("raw " + strconv.Itoa(status) + " " + body) }
	const (
		beside  = `{"errors":[{"message":"no such todo","code":"todo.gone"}]}`
		inside  = `{"errors":[{"message":"no such todo","extensions":{"code":"todo.gone"}}]}`
		reason  = `{"errors":[{"message":"no such todo","extensions":{"reason":"todo.gone"}}]}`
		plain   = `{"error":{"code":"todo.gone","message":"no such todo"}}`
		message = `"code":"todo.gone","message":"It is gone: no such todo"`
	)
	coded := func(code string) step {
		return raw(200, `{"errors":[{"message":"no","extensions":{"code":"`+code+`"}}]}`)
	}
	gone := func(note, path string, variants ...step) step {
		return ln(note, "items").edited(codeAt(path)).exits(5).sends("null").says(message).each(variants...)
	}
	return []step{
		gone("J64: a code beside the message", ".code", raw(200, beside), raw(400, beside), raw(400, plain)),
		gone("J64: or in one of two places", ".code // .extensions.code", raw(200, beside), raw(200, inside), raw(400, plain)),
		gone("J64: under another name", ".extensions.reason", raw(200, reason), raw(400, plain), raw(404, plain)),
		ln("ok: where it is by default", "items").exits(5).says(message).each(raw(200, inside), raw(400, plain)),
		ln("ok: the whole code, then a part, then its beginning, then the status", "items").sends("null").each(
			coded("todo.LIMIT.now").exits(70), coded("todo.LIMIT").exits(7), coded("todo.done").exits(6), coded("auth.scope.x").exits(4), coded("auth.x").exits(3), coded("other").exits(1),
			raw(409, `{"error":{"code":"other","message":"no"}}`).exits(6), raw(429, `{"message":"no"}`).exits(7), raw(503, "<html>no</html>").exits(8), raw(418, `{"error":"no"}`).exits(1), coded("GRAPHQL_VALIDATION_FAILED").exits(9)),
		ln("ok: data beside an error", "item --id 1").mode(`raw 200 {"data":{"item":{"id":"1","name":"a"}},"errors":[{"message":"half","extensions":{"code":"todo.gone"}}]}`).exits(11).prints(`{"id":"1","name":"a"}` + "\n"),
		ln("ok: nothing that reads as an answer", "items").each(raw(200, "").exits(1), raw(200, "<html>").exits(1), raw(204, "").exits(1), raw(502, "").exits(8)),
		ln("ok: a change that may have run", "rename --id 1 --name x").says("may have run").each(raw(502, "").exits(8), raw(200, "<html>").exits(1)),
		ln("ok: and one that was refused", "rename --id 1 --name x").never("may have run", "had run").each(coded("todo.gone").exits(5), raw(403, `{"message":"no"}`).exits(4)),
		ln("ok: a secret the server repeats", "keep --id 1 --word-stdin").input("«typed»\n").mode(`raw 400 {"error":{"code":"todo.gone","message":"no `+round8Typed+` here"}}`).exits(5).says("It is gone: no ", "(not shown)").sends(`"word":"«typed»"`),
		ln("ok: jq that fails over every answer keeps a change from running", "rename --id 1 --name x --jq").exits(2).sends().each(v("'.name | keys'"), v(`'range("a")'`), v("'getpath(1)'"), v("'nofn'")),
		ln("J69: in every way it can fail", "rename --id 1 --name x --jq").exits(2).sends().says("--jq").each(
			v("'.name | @tvs'"), v("'. | @csv'"), v("'.name | @tsv'"), v(`'.name - "a"'`), v("'-.name'"), v("'1/0'"), v("'.name | todate'")),
		ln("J69: and jq that works for some answer sends it", "rename --id 1 --name x --jq").exits(0).sends(`{"id":"1","name":"x"}`).each(v("'.name | length'"), v("'[.id, .name] | @csv'"), v(`'.name + "a"'`)),
		ln("J70: a wrong argument is named", "rename --id 1 --name x --jq").exits(2).sends().each(
			v("'.name | splits(1)'").says("the pattern of splits is a number, not text"), v("'.name | ltrimstr(1)'").says("ltrimstr does not take its argument (a number)"), v(`'del("name")'`).says("del takes a path, such as .name, not a value")),
		ln("ok: null where an item was due", "item --id 9").mode(`raw 200 {"data":{"item":null}}`).exits(5),
	}
}

// round8TrapHandlers are J8, J17, J18, J48 and J65, and the custom commands of
// "Checked and right".
func round8TrapHandlers() []step {
	return []step{
		ln("J8: an error is never exit 0", "quit").exits(1).says(`"code":"odd"`, "it failed").each(v("zero"), v("none")),
		ln("J8: but for a silent end", "quit silent").exits(0).prints(""),
		ln("ok: other ends", "quit").each(v("own").exits(70), v("big").exits(1), v("words").exits(1).says("a plain error"), v("panic").exits(1)),
		// The report saw each of the three in clear.
		ln("J17: a question with three secrets", "ask --key-stdin").input("«typed»\n").term("in,out,err").exits(10).says("Replace [redacted] of s1 with [redacted] and [redacted]?").sends(`{"id":"s1"}`),
		ln("J18: a secret inside a text", "pass").with("AUDIT").exits(0).says(`audit: put {"list":["[redacted]","plain"],"obj":{"a":"[redacted:2]"}}`).never("Bearer").sends(`{"id":"s1"}`, `{"list":["x «answer» y","plain"],"obj":{"a":"Bearer «answer»"}}`),
		ln("ok: a session under other names", "show").mode(`data {"id":"s1","token":"` + round8Token + `","speed":12500000}`).exits(0).prints(`{"keyed":{"••••••":3},"other":"••••••","rate":"••••••"}` + "\n").sends(`{"id":"s1"}`),
		ln("J48: a change behind a fragment is a change", "api graphql --dry-run --query").exits(0).sends().shows(`"kind":"mutation"`).each(
			v("'fragment F on Item { id } mutation { rename(id: \"1\", name: \"b\") { ...F } }'"), v("'mutation { rename(id: \"1\", name: \"b\") { ...F } } fragment F on Item { id }'")),
		ln("J71: and with the number written another way", "show").mode(`data {"id":"s1","token":"` + round8Token + `","speed":1.25E7}`).exits(0).prints(`{"keyed":{"••••••":3},"other":"••••••","rate":"••••••"}` + "\n").sends(`{"id":"s1"}`),
		// Badge.token is no secret; Sess.token is.
		ln("J43: a public field named as a secret one", "badges").exits(0).shows(`"token":"token-1"`).each(v(""), v("--select 'id token'")),
		ln("J43: and the secret one still hides", "sess --id s1 --select 'id token'").exits(0).prints(`{"id":"s1","token":"••••••"}` + "\n").mode(`data {"id":"s1","token":"` + round8Token + `"}`),
		ln("J38: a summary with an e.g.", "--help").exits(0).shows("Lists badges, e.g. of guests and No. 7.").never("Two sentences"),
		ln("J39: a heading in a description", "describe --llms").exits(0).shows("Removes the old data; run it first.").never("\n### `trap zap`"),
		ln("J65: a short flag given empty", "take").exits(0).each(v("-u=").prints(`[[],"","",0,"0s",[]]`+"\n"), v("--user=").shows(`[[],"",`), v("-u=x").shows(`[[],"x",`), v("-ux").shows(`[[],"x",`), v("-u ''").shows(`[[],"",`)),
		ln("ok: the five kinds of flag", "take").exits(0).each(
			v("a 'b c' --mode BLUE --n -3").prints(`[["a","b c"],"","blue",-3,"0s",[]]`+"\n"), v("--since 7d --tag x --tag 'y z'").prints(`[[],"","",0,"168h0m0s",["x","y z"]]`+"\n"), v("--since 1.5h").shows(`"1h30m0s"`), v("--tag=-q").shows(`["-q"]`)),
		ln("ok: and what each refuses", "take").exits(2).prints("").each(v("--n 1.5"), v("--n 0x10"), v("--n ''"), v("--since 5"), v("--since 1y"), v("--mode green"), v("--nope")),
	}
}
