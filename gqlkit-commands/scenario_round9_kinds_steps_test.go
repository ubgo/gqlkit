package commands

import (
	"context"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// round9EnvValue answers a value from the run's environment, as
// APP_<name>.
func round9EnvValue(r *scenRun) func(context.Context, *cobra.Command, string) (string, bool, error) {
	return func(_ context.Context, _ *cobra.Command, name string) (string, bool, error) {
		v, ok := r.env["APP_"+name]
		return v, ok, nil
	}
}

// round9KindsLists are K51: a list a value fills is checked over its type,
// as its own flag's is.
func round9KindsLists() []step {
	return []step{
		ln("K51: a wrong kind inside a list of lists", "").exits(2).sends().says("[0][0] takes a whole number").each(v(`set-grid --f '["x"]'`), v(`set-grid-by --v '[["x"]]'`)),
		ln("K51: from the app's settings", "set-grid-by").env("APP_v", `[["x"]]`).exits(2).sends(),
		ln("K51: no list at all", "").exits(2).sends().each(v("set-grid-by --v '{}'"), v("set-grid-by --v null"), v("set-any-by --v null"), v("set-any-by --v '[null]'"), v("set-any --f null")),
		ln("K51: an enum's spelling", "").exits(0).sends(`{"f":[["RED"]]}`).each(v(`set-shades --f '["red"]'`), v(`set-shades-by --v '[["red"]]'`), v(`set-shades-by --v '[["RED"]]'`)),
		ln("K51: from the app's settings too", "set-shades-by").env("APP_v", `[["red"]]`).exits(0).sends(`{"f":[["RED"]]}`),
		ln("K51: and one the enum has not", "").exits(2).sends().each(v(`set-shades --f '["green"]'`), v(`set-shades-by --v '[["green"]]'`)),
		ln("K51: what fits is sent", "").exits(0).each(v("set-grid-by --v '[[1,2],[3]]'").sends(`{"f":[[1,2],[3]]}`), v(`set-any-by --v '[1,"a",{"b":2}]'`).sends(`{"f":[1,"a",{"b":2}]}`)),
		ln("ok: a list of lists of objects", "set-cells-by --v").each(v(`'[[{"b":1}]]'`).exits(2).sends().says("[0][0]"), v(`'[[{"a":1,"c":"red"}]]'`).exits(0).sends(`{"f":[[{"a":1,"c":"RED"}]]}`)),
	}
}

// round9KindsJSON are K52, K55 and K66: a variable, and what a lookup finds,
// are read as the argument's flag reads them.
func round9KindsJSON() []step {
	const (
		doc  = `api graphql --query 'mutation($f: JSON!) { setJson(f: $f) }' --var `
		on   = `api graphql --query 'mutation($f: Boolean) { setOn(f: $f) }' --var `
		sent = `{"data":{"setJsonFound":1,"setJsonFell":1}}`
	)
	found := func(line, look string) step { return v(line).answer(`{"data":{"look":`+look+`}}`, sent) }
	both := func(note, look string) step {
		return ln(note, "").each(found("set-json-found", look), found("set-json-fell", look))
	}
	return []step{
		ln("K52: broken JSON for a scalar of kind json", "").exits(2).sends().says("is not JSON").each(
			v(`set-json --f '{"a":1'`), v(doc+`'f={"a":1'`), v(doc+`'f={"a":1,}'`), v(doc+`'f=[1,2'`), v(doc+`'f={a:1}'`), v(doc+`f=abc`)),
		ln("K52: and good JSON", "").exits(0).each(v(doc+`'f={"a":1}'`).sends(`{"f":{"a":1}}`), v(doc+`f=2025`).sends(`{"f":2025}`), v(doc+`'f="abc"'`).sends(`{"f":"abc"}`)),
		ln("K55: a Boolean as its flag reads it", "").exits(0).each(
			v("set-on --f=1").sends(`{"f":true}`), v(on+"f=1").sends(`{"f":true}`), v("set-on --f=0").sends(`{"f":false}`), v(on+"f=0").sends(`{"f":false}`), v(on+"f=T").sends(`{"f":true}`)),
		ln("K55: and what neither takes", "").exits(2).sends().each(v("set-on --f=yes"), v(on+"f=yes")),
		both("K66: a number kept as text", `"5"`).exits(0).sends("null", `{"f":5}`),
		both("K66: an object kept as text", `"{\"a\":1}"`).exits(0).sends("null", `{"f":{"a":1}}`),
		ln("K66: an object", "").each(
			found("set-json-found", `{"a":1}`).exits(0).sends("null", `{"f":{"a":1}}`),
			// values.md: a fallback's object leaves the value unset.
			found("set-json-fell", `{"a":1}`).exits(2).sends("null")),
		both("K66: text that is no JSON", `"x y"`).exits(2).sends("null").says("is not JSON"),
	}
}

// round9KindsNumbers are K53 and what the reports checked of numbers, ids
// and texts.
func round9KindsNumbers() []step {
	const big = `{"f":9007199254740993}`
	return []step{
		ln("K53: a hook's default keeps its digits", "").exits(0).each(v("set-rate").sends(big), v("set-rate --f 9007199254740993").sends(big), v("set-rates").sends(`{"f":[[9007199254740993,0.1000000000000000055511]]}`)).edited(round9Digits),
		ln("K53: as does what a lookup finds", "set-rate-found").answer(`{"data":{"look":9007199254740993}}`, `{"data":{"setRateFound":1}}`).exits(0).sends("null", big),
		ln("ok: a whole number of any length", "set-long --f 123456789012345678901").exits(0).sends(`{"f":123456789012345678901}`),
		ln("ok: ids as they are typed", "widget get").exits(0).each(v("--id -5").sends(`{"id":"-5"}`), v("--id 007").sends(`{"id":"007"}`), v("--id 1e3").sends(`{"id":"1e3"}`)),
		ln("ok: after a --", "widget delete --yes -- -5").exits(0).sends(`{"id":"-5"}`),
		ln("ok: what is refused before it is sent", "").exits(2).sends().each(
			v("widget delete '' -y"), v("widget delete 1 --id 2 -y"), v("widget list --color="), v("widget list --order red,"), v("widget list --first 1e2"), v("widget list --first 1 --first 2"), v("widget list --on false"),
			v("widget list --name a --name b"), v("widget list --json -o yaml"), v("widget list -o json -o yaml")),
		ln("ok: a field's flag over the object's", `widget list --name a --filter-json '{"name":"b","n":1}'`).exits(0).sends(`{"filter":{"n":1,"name":"a"}}`),
	}
}

// round9KindsLines are K54: where a flag stands before the command's name,
// whatever other commands have of its name.
func round9KindsLines() []step {
	return []step{
		ln("K54: a switch before the name, that another command gives a value", "").exits(0).sends(`{"archived":true,"color":"RED"}`).each(
			v("crate create --archived --color RED"), v("--color RED --archived crate create"), v("--archived --color RED crate create"), v("--archived=true --color RED crate create"), v("--color RED crate --archived create")),
		ln("K54: the runner's own", "").exits(0).sends(`{"state":"x"}`).each(v("--json --state x user list"), v("--json --state=x user list"), v("user list --state x --json")),
		ln("K54: and where it takes a word", "--archived old crate list").exits(0).sends(`{"archived":"old"}`),
	}
}

// round9KindsRuns are K68 and lines of "Checked and right".
func round9KindsRuns() []step {
	return []step{
		ln("K68: the forms of a time", "find").exits(2).sends().says("7d (a week ago), +7d (a week ahead)").never("7d ago", "+7d ahead").each(v("--at '7d ago'"), v("--at '+7d ahead'"), v("--day '7d ago'")),
		ln("ok: one time in many forms", "find").exits(0).each(
			v("--at 7d").sends(`{"at":"2026-12-16T12:00:00Z"}`), v("--at 168h").sends(`{"at":"2026-12-16T12:00:00Z"}`), v("--at 1w").sends(`{"at":"2026-12-16T12:00:00Z"}`), v("--at 2026-01-02").sends(`{"at":"2026-01-02T00:00:00Z"}`)),
		ln("ok: and one day", "find").exits(0).each(
			v("--day 1d").sends(`{"day":"2026-12-22"}`), v("--day 24h").sends(`{"day":"2026-12-22"}`), v("--days 1d --days 24h").sends(`{"days":["2026-12-22","2026-12-22"]}`)),
		ln("ok: a day nobody has", "find").exits(2).sends().each(v("--at 2026-02-30"), v("--day 2026-13-01"), v("--at '2026-01-02 10:00'")),
		ln("ok: text from the app's settings names no file", "").env("APP_v", "@go.mod").each(v("set-word-by").exits(0).sends(`{"f":"@go.mod"}`), v("set-json-by").exits(2).sends()),
		ln("ok: nor stdin", "set-word-by").env("APP_v", "-").input("x").exits(0).sends(`{"f":"-"}`),
		// Each would be read back as something else without its quotes.
		ln("ok: odd texts in YAML", "look -o yaml").answer(`{"data":{"look":["no","1e3","","0x10",": x","2026-01-02","null","~"]}}`).exits(0).never("- no\n", "- 1e3\n", "- \n", "- 0x10\n", "- : x\n", "- 2026-01-02\n", "- null\n", "- ~\n").shows("no", "1e3", "0x10", ": x"),
	}
}

// round9Digits writes the hook's defaults as the generated file holds them
// (TestADefaultKeepsItsDigitsInTheFile): a list read back from JSON, as a
// scenario mounts it, has them as float64.
func round9Digits(l *commandspec.List) {
	const whole, part = commandspec.Number("9007199254740993"), commandspec.Number("0.1000000000000000055511")
	l.Command("set-rate").Arg("f").Default = whole
	l.Command("set-rates").Arg("f").Default = []any{[]any{whole, part}}
}
