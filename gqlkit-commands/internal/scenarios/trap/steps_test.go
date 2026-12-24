package trap_test

import (
	"strconv"

	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// trapErrors are J64, J69, J70 and what the error maps were checked for.
func trapErrors() []h.Step {
	raw := func(status int, body string) h.Step { return h.V("").Mode("raw " + strconv.Itoa(status) + " " + body) }
	const (
		inside  = `{"errors":[{"message":"no such todo","extensions":{"code":"todo.gone"}}]}`
		plain   = `{"error":{"code":"todo.gone","message":"no such todo"}}`
		message = `"code":"todo.gone","message":"no such todo"`
	)
	coded := func(code string) h.Step {
		return raw(200, `{"errors":[{"message":"no","extensions":{"code":"`+code+`"}}]}`)
	}
	return []h.Step{
		h.Ln("ok: where it is by default", "items").Exits(5).Says(message).Each(raw(200, inside), raw(400, plain)),
		h.Ln("ok: the whole code, then a part, then its beginning, then the status", "items").Sends("null").Each(
			coded("todo.LIMIT.now").Exits(70), coded("todo.LIMIT").Exits(7), coded("todo.done").Exits(6), coded("auth.scope.x").Exits(4), coded("auth.x").Exits(3), coded("other").Exits(1),
			raw(409, `{"error":{"code":"other","message":"no"}}`).Exits(6), raw(429, `{"message":"no"}`).Exits(7), raw(503, "<html>no</html>").Exits(8), raw(418, `{"error":"no"}`).Exits(1), coded("GRAPHQL_VALIDATION_FAILED").Exits(9)),
		h.Ln("ok: data beside an error", "item --id 1").Mode(`raw 200 {"data":{"item":{"id":"1","name":"a"}},"errors":[{"message":"half","extensions":{"code":"todo.gone"}}]}`).Exits(11).Prints(`{"id":"1","name":"a"}` + "\n"),
		h.Ln("ok: nothing that reads as an answer", "items").Each(raw(200, "").Exits(1), raw(200, "<html>").Exits(1), raw(204, "").Exits(1), raw(502, "").Exits(8)),
		h.Ln("ok: a change that may have run", "rename --id 1 --name x").Each(raw(502, "").Exits(8), raw(200, "<html>").Exits(1).Says("may have run")), // noted difference: v1 said so of a 502 too
		h.Ln("ok: and one that was refused", "rename --id 1 --name x").Never("may have run", "had run").Each(coded("todo.gone").Exits(5), raw(403, `{"message":"no"}`).Exits(4)),
		h.Ln("ok: a secret the server repeats", "keep --id 1 --word-stdin").Input("«typed»\n").Mode(`raw 400 {"error":{"code":"todo.gone","message":"no ` + typed + ` here"}}`).Exits(5).Says("no [redacted] here").Sends(`"word":"«typed»"`),
		h.Ln("J23: a wrong pattern is not the answer's fault", `item --id 1 --jq '.name | test("(")'`).Exits(2).Sends().Says("invalid regular expression"),
		h.Ln("J69: and jq that works for some answer sends it", "rename --id 1 --name x --jq").Exits(0).Sends(`{"id":"1","name":"x"}`).Each(h.V("'.name | length'"), h.V("'[.id, .name] | @csv'"), h.V(`'.name + "a"'`)),
		h.Ln("ok: null where an item was due", "item --id 9").Mode(`raw 200 {"data":{"item":null}}`).Exits(5),
	}
}

// trapHandlers are J8, J17, J18, J48 and J65, and the custom commands of
// "Checked and right".
func trapHandlers() []h.Step {
	return []h.Step{
		h.Ln("J8: an error is never exit 0", "quit").Exits(1).Says(`"code":"odd"`, "it failed").Each(h.V("zero"), h.V("none")),
		h.Ln("J8: but for a silent end", "quit silent").Exits(0).Prints(""),
		h.Ln("ok: other ends", "quit").Each(h.V("own").Exits(70), h.V("big").Exits(1), h.V("words").Exits(1).Says("a plain error"), h.V("panic").Exits(1)),
		// The report saw each of the three in clear.
		h.Ln("J17: a question with three secrets", "ask --key-stdin").Input("«typed»\n").Term("in,out,err").Exits(10).Says("Replace [redacted] of s1 with [redacted] and [redacted]?").Sends(`{"id":"s1"}`),
		h.Ln("J18: a secret inside a text", "pass").Exits(0).Never("Bearer").Sends(`{"id":"s1"}`, `{"list":["x «answer» y","plain"],"obj":{"a":"Bearer «answer»"}}`),
		h.Ln("ok: a session under other names", "show").Mode(`data {"id":"s1","token":"` + token + `","speed":12500000}`).Exits(0).Prints(`{"keyed":{"••••••":3},"other":"••••••","rate":"••••••"}` + "\n").Sends(`{"id":"s1"}`),
		h.Ln("J48: a change behind a fragment is a change", "api graphql --dry-run --query").Exits(0).Sends().Shows(`"kind":"mutation"`).Each(
			h.V("'fragment F on Item { id } mutation { rename(id: \"1\", name: \"b\") { ...F } }'"), h.V("'mutation { rename(id: \"1\", name: \"b\") { ...F } } fragment F on Item { id }'")),
		h.Ln("J71: and with the number written another way", "show").Mode(`data {"id":"s1","token":"` + token + `","speed":1.25E7}`).Exits(0).Prints(`{"keyed":{"••••••":3},"other":"••••••","rate":"••••••"}` + "\n").Sends(`{"id":"s1"}`),
		// Badge.token is no secret; Sess.token is.
		h.Ln("J43: a public field named as a secret one", "badges").Exits(0).Shows(`"token":"token-1"`).Each(h.V(""), h.V("--select 'id token'")),
		h.Ln("J43: and the secret one still hides", "sess --id s1 --select 'id token'").Exits(0).Prints(`{"id":"s1","token":"••••••"}` + "\n").Mode(`data {"id":"s1","token":"` + token + `"}`),
		h.Ln("J38: a summary with an e.g.", "--help").Exits(0).Shows("Lists badges, e.g. of guests and No. 7.").Never("Two sentences"),
		h.Ln("J39: a heading in a description", "describe --llms").Exits(0).Shows("Removes the old data; run it first.").Never("\n### `trap zap`"),
		h.Ln("J65: a short flag given empty", "take").Exits(0).Each(h.V("-u=").Prints(`[[],"","",0,"0s",[]]`+"\n"), h.V("--user=").Shows(`[[],"",`), h.V("-u=x").Shows(`[[],"x",`), h.V("-ux").Shows(`[[],"x",`), h.V("-u ''").Shows(`[[],"",`)),
		h.Ln("ok: the five kinds of flag", "take").Exits(0).Each(
			h.V("a 'b c' --mode BLUE --n -3").Prints(`[["a","b c"],"","blue",-3,"0s",[]]`+"\n"), h.V("--since 7d --tag x --tag 'y z'").Prints(`[[],"","",0,"168h0m0s",["x","y z"]]`+"\n"), h.V("--since 1.5h").Shows(`"1h30m0s"`), h.V("--tag=-q").Shows(`["-q"]`)),
		h.Ln("ok: and what each refuses", "take").Exits(2).Prints("").Each(h.V("--n 1.5"), h.V("--n 0x10"), h.V("--n ''"), h.V("--since 5"), h.V("--since 1y"), h.V("--mode green"), h.V("--nope")),
	}
}
