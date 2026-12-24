package kinds_test

import (
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// kindsLists are K51: a list of lists is checked over its type.
func kindsLists() []h.Step {
	return []h.Step{
		h.Ln("K51: a wrong kind inside a list of lists", `set-grid --f '[["x"]]'`).Exits(2).Sends().Says("f[0][0] must be a whole number"),
		h.Ln("K51: no list at all", "").Exits(2).Sends().Each(h.V("set-grid --f '{}'"), h.V("set-grid --f null"), h.V("set-any --f null"), h.V("set-any --f '[null]'")),
		h.Ln("K51: an enum's spelling", "").Exits(0).Sends(`{"f":[["RED"]]}`).Each(h.V(`set-shades --f '[["red"]]'`), h.V(`set-shades --f '[["RED"]]'`)),
		h.Ln("K51: and one the enum has not", `set-shades --f '[["green"]]'`).Exits(2).Sends(),
		h.Ln("ok: a list of lists of objects", "set-cells-by --f").Each(h.V(`'[[{"b":1}]]'`).Exits(2).Sends().Says("[0][0]"), h.V(`'[[{"a":1,"c":"red"}]]'`).Exits(0).Sends(`{"f":[[{"a":1,"c":"RED"}]]}`)),
	}
}

// kindsJSON are K52 and K55: a variable is read as the argument's flag reads it.
func kindsJSON() []h.Step {
	const (
		doc = `api graphql --query 'mutation($f: JSON!) { setJson(f: $f) }' --var `
		on  = `api graphql --query 'mutation($f: Boolean) { setOn(f: $f) }' --var `
	)
	return []h.Step{
		h.Ln("K52: broken JSON for a scalar of kind json", "").Exits(2).Sends().Says("not JSON").Each(
			h.V(`set-json --f '{"a":1'`), h.V(doc+`'f={"a":1'`), h.V(doc+`'f={"a":1,}'`), h.V(doc+`'f=[1,2'`), h.V(doc+`'f={a:1}'`)),
		h.Ln("K52: and good JSON", "").Exits(0).Each(h.V(doc+`'f={"a":1}'`).Sends(`{"f":{"a":1}}`), h.V(doc+`f=2025`).Sends(`{"f":2025}`), h.V(doc+`'f="abc"'`).Sends(`{"f":"abc"}`)),
		h.Ln("K55: a Boolean as its flag reads it", "").Exits(0).Each(
			h.V("set-on --f=1").Sends(`{"f":true}`), h.V(on+"f=1").Sends(`{"f":true}`), h.V("set-on --f=0").Sends(`{"f":false}`), h.V(on+"f=0").Sends(`{"f":false}`), h.V(on+"f=T").Sends(`{"f":true}`)),
		h.Ln("K55: and what neither takes", "").Exits(2).Sends().Each(h.V("set-on --f=yes"), h.V(on+"f=yes")),
	}
}

// kindsNumbers are K53 and what the reports checked of numbers, ids
// and texts.
func kindsNumbers() []h.Step {
	const big = `{"f":9007199254740993}`
	return []h.Step{
		h.Ln("K53: a hook's default keeps its digits", "").Exits(0).Each(h.V("set-rate").Sends(big), h.V("set-rate --f 9007199254740993").Sends(big), h.V("set-rates").Sends(`{"f":[[9007199254740993,0.1000000000000000055511]]}`)),
		h.Ln("ok: a whole number of any length", "set-long --f 123456789012345678901").Exits(0).Sends(`{"f":123456789012345678901}`),
		h.Ln("ok: ids as they are typed", "widget get").Exits(0).Each(h.V("--id -5").Sends(`{"id":"-5"}`), h.V("--id 007").Sends(`{"id":"007"}`), h.V("--id 1e3").Sends(`{"id":"1e3"}`)),
		h.Ln("ok: after a --", "widget delete --yes -- -5").Exits(0).Sends(`{"id":"-5"}`),
		h.Ln("ok: what is refused before it is sent", "").Exits(2).Sends().Each(
			h.V("widget delete '' -y"), h.V("widget delete 1 --id 2 -y"), h.V("widget list --color="), h.V("widget list --order red,"), h.V("widget list --first 1e2"), h.V("widget list --first 1 --first 2"), h.V("widget list --on false"),
			h.V("widget list --name a --name b"), h.V("widget list --json -o yaml"), h.V("widget list -o json -o yaml")),
		h.Ln("ok: a field's flag beside the object's", `widget list --name a --filter-json '{"n":1}'`).Exits(0).Sends(`{"filter":{"n":1,"name":"a"}}`),
	}
}

// kindsLines are K54: where a flag stands before the command's name,
// whatever other commands have of its name.
func kindsLines() []h.Step {
	return []h.Step{
		h.Ln("K54: a switch before the name, that another command gives a value", "").Exits(0).Sends(`{"archived":true,"color":"RED"}`).Each(
			h.V("crate create --archived --color RED"), h.V("crate create --color RED --archived=true")),
		h.Ln("K54: the runner's own", "").Exits(0).Sends(`{"state":"x"}`).Each(h.V("user list --state x --json"), h.V("user --json list --state x")),
		// Noted difference: v1 took any flag of a command before its words.
		h.Ln("K54: noted difference: a command's own flag before its words", "").Exits(2).Sends().Says("unknown command").Each(h.V("--color RED --archived crate create"), h.V("--json --state x user list"), h.V("--json user list --state x")),
		h.Ln("K54: with its value before them", "--archived old crate list").Exits(0).Sends(`{"archived":"old"}`),
		h.Ln("K54: and where it takes a word", "crate list --archived old").Exits(0).Sends(`{"archived":"old"}`),
	}
}

// kindsRuns are K68 and lines of "Checked and right".
func kindsRuns() []h.Step {
	return []h.Step{
		h.Ln("K68: the forms of a time", "find").Exits(2).Sends().Says("7d (a week ago)", "+2h (in two hours)").Never("7d ago", "+7d ahead").Each(h.V("--at '7d ago'"), h.V("--at '+7d ahead'"), h.V("--day '7d ago'")),
		h.Ln("ok: one time in many forms", "find").Exits(0).Each(
			h.V("--at 7d").Sends(`{"at":"2026-12-16T12:00:00Z"}`), h.V("--at 168h").Sends(`{"at":"2026-12-16T12:00:00Z"}`), h.V("--at 1w").Sends(`{"at":"2026-12-16T12:00:00Z"}`), h.V("--at 2026-01-02").Sends(`{"at":"2026-01-02T00:00:00Z"}`)),
		h.Ln("ok: and one day", "find").Exits(0).Each(
			h.V("--day 1d").Sends(`{"day":"2026-12-22"}`), h.V("--day 24h").Sends(`{"day":"2026-12-22"}`), h.V("--days 1d --days 24h").Sends(`{"days":["2026-12-22","2026-12-22"]}`)),
		h.Ln("ok: a day nobody has", "find").Exits(2).Sends().Each(h.V("--at 2026-02-30"), h.V("--day 2026-13-01"), h.V("--at '2026-01-02 10:00'")),
		h.Ln("ok: text from the app's settings names no file", "").Env("APP_v", "@go.mod").Each(h.V("set-word-by").Exits(0).Sends(`{"f":"@go.mod"}`)),
		h.Ln("ok: nor stdin", "set-word-by").Env("APP_v", "-").Input("x").Exits(0).Sends(`{"f":"-"}`),
		// Each would be read back as something else without its quotes.
		h.Ln("ok: odd texts in YAML", "look -o yaml").Answer(`{"data":{"look":["no","1e3","","0x10",": x","2026-01-02","null","~"]}}`).Exits(0).Never("- no\n", "- 1e3\n", "- \n", "- 0x10\n", "- : x\n", "- 2026-01-02\n", "- null\n", "- ~\n").Shows("no", "1e3", "0x10", ": x"),
	}
}
