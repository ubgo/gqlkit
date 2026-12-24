package commands

import (
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// round8BitsProbes are settings generation refuses: each passed, and no run
// with it could work, or it did not do what it says.
func round8BitsProbes() []scenProbe {
	arg := func(note, field, name, fails string, set func(a *commandspec.Arg)) scenProbe {
		return scenProbe{note: note, fails: fails, opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error { set(m.Field(field).Arg(name)); return nil })}}
	}
	when := func(note, expr, fails string) scenProbe {
		return scenProbe{note: note, fails: fails, builds: fails == "", opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error {
			m.Field("act").Confirm = &commandspec.Confirm{When: expr}
			return nil
		})}}
	}
	document := func(note, text, fails string) scenProbe {
		return scenProbe{note: note, fails: fails, opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error { m.Field("echo").Document = text; return nil })}}
	}
	kind := func(k string) func(a *commandspec.Arg) { return func(a *commandspec.Arg) { a.Kind = k } }
	return []scenProbe{
		arg("J4: a secret that is a file", "sheep", "output", "Secret", func(a *commandspec.Arg) { a.Secret, a.File = true, true }),
		arg("J7: a default that is no age", "echo", "at", "at", func(a *commandspec.Arg) { a.Default = "0" }),
		arg("J33: an object for a text", "echo", "mode", "mode", kind(commandspec.ArgObject)),
		arg("J33: a decimal for an Int", "echo", "n", "echo: argument n", kind(commandspec.ArgFloat)),
		arg("J33: an enum with no choices", "sheep", "output", "output", kind(commandspec.ArgEnum)),
		arg("J34: a switch on a list", "echo", "tags", "tags", func(a *commandspec.Arg) { a.Bool = &commandspec.BoolMap{Flag: "rep", True: "a", False: "b"} }),
		arg("J34: a switch that sends no choice", "echo", "mode", "wipe", func(a *commandspec.Arg) {
			a.Bool = &commandspec.BoolMap{Flag: "rep", True: "Merge", False: "wipe"}
		}),
		when("J32: an ID and a number", ".id == 5", ".id"), when("J32: a time and a number", ".at == 5", ".at"), when("J32: an ID and a text", `.id == "5"`, ""),
		when("ok: an enum value nobody has", `.level == "MID"`, "MID"), when("ok: an argument nobody has", ".idd", "idd"),
		document("J35: two operations", `query A { echo } query B { echo }`, "operation"),
		document("J35: a variable the command calls optional", `query($n: Int!) { echo(n: $n) }`, "$n"),
		{note: "J8: a failure mapped to 0", fails: "0", opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error { m.Errors.Exact = map[string]int{"a": 0}; return nil })}},
		{note: "J66: a placeholder that may be two things", fails: "note", opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error {
			m.Values["note"] = &commandspec.Value{Default: commandspec.Ptr("n")}
			m.Field("deleteUser").Values = []string{"note"}
			m.Field("deleteUser").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap} // whose code may read it
			m.Field("deleteUser").Confirm.Message = "Delete {note}?"
			return nil
		})}},
	}
}

// round8BitsInputs are the findings about how a value reaches a request.
func round8BitsInputs() []step {
	const noon = "2026-12-23T12:00:00Z"
	return []step{
		ln("J51: what a list of lists holds", "").exits(0).each(
			v("paint --help").shows("--cells stringArray   (each value one of LOW|HIGH;", "--tones stringArray   (each value one of LOW|HIGH;", "--sizes stringArray   (each value int;"),
			v("describe --llms").shows("- `--tones` list of json, each value one of LOW|HIGH", "- `--sizes` list of json, each value int"), v("describe --json paint").shows(`"items":{"type":"Level","kind":"enum","choices":["LOW","HIGH"]}`, `"items":{"type":"Int","kind":"int"}`)),
		ln("J51: and each is read so", "paint").each(v("--tones '[\"low\"]' --sizes '[1,2]'").exits(0).sends(`{"grid":{"sizes":[[1,2]],"tones":[["LOW"]]}}`), v("--sizes '[\"a\"]'").exits(2).sends()),
		// A script's variable that was not set, or a comma too many.
		ln("J36, J52: an empty item of a list", "").exits(2).sends().each(
			v("items --levels="), v("items --levels ''"), v("items --levels LOW,,HIGH"), v("items --levels LOW,"), v("items --levels ,"), v("purge --levels ''"), v("echo --kinds ''"), v("echo --ns ''"), v("echo --times ''"), v("items --x=")),
		ln("J36, J52: an empty list, written", "purge --levels '[]'").exits(0).sends(`{"levels":[]}`),
		ln("J36: a list of text keeps it", "echo --tags ''").exits(0).sends(`{"tags":[""]}`),
		ln("J36: but where it splits at commas", "echo --tags ''").edited(func(l *commandspec.List) { l.Flags.Lists.Comma = "all" }).exits(2).sends(),
		ln("J53: a scalar that is text", "").exits(0).each(
			v("shops --zip 12345").sends(`{"zip":"12345"}`), v(`shops --place-json '{"zip":"12345"}'`).sends(`{"place":{"zip":"12345"}}`), v("api graphql --query 'query($z: Zip) { shops(zip: $z) }' --var z=12345").sends(`{"z":"12345"}`),
			v(`shops --place-json '{"loose":{"a":[1]}}'`).sends(`{"place":{"loose":{"a":[1]}}}`), v("describe --json shops").shows(`"Zip (string)"`, `"Loose (any JSON)"`)),
		ln("J53: and nothing else", "shops").exits(2).sends().each(v(`--place-json '{"zip":12345}'`).says("place.zip takes text"), v(`--place-json '{"zip":{"a":[1]}}'`).says("place.zip takes text"), v(`--place-json '{"note":5}'`).says("place.note takes text")),
		ln("J55: a null says where it came from", "").exits(2).sends().never("give it in").each(v("need --place-json null").says("--place-json"), v("places --places null").says("--places")),
		ln("J40: a list of objects as one JSON list", "places --places").exits(0).each(
			v(`'[{"zip":"1"},{"zip":"2"}]'`).sends(`{"places":[{"zip":"1"},{"zip":"2"}]}`), v("-").input(`[{"zip":"1"},{"zip":"2"}]`).sends(`{"places":[{"zip":"1"},{"zip":"2"}]}`), v(`'{"zip":"1"}' --places '{"zip":"2"}'`).sends(`{"places":[{"zip":"1"},{"zip":"2"}]}`)),
		ln("J40: and help says so", "places --help").exits(0).shows("an object or a list of them"),
		ln("J46: stdin given twice to one list", "places --places - --places -").input(`{"zip":"1"}`).exits(2).sends(),
		ln("J5: a choice in any case", "echo --mode").each(v("merge").exits(0).sends(`{"mode":"Merge"}`), v("REPLACE").exits(0).sends(`{"mode":"replace"}`), v("wipe").exits(2).sends(), v("''").exits(2).sends()),
		ln("J5: unless the app turned it off", "echo --mode merge").edited(func(l *commandspec.List) { l.Flags.Enums.CaseInsensitive = commandspec.Ptr(false) }).exits(2).sends(),
		ln("J7: no age without a unit, or below a second", "echo --at").exits(2).sends().each(v("0"), v("500ms"), v("7")),
		ln("J7: now", "echo --at").exits(0).each(v("0s").sends(`{"at":"`+noon+`"}`), v("0d").sends(`{"at":"`+noon+`"}`)),
		ln("J3: a word whose flag the runner has", "sheet w1 csv").exits(0).each(v("--output yaml").sends(`{"id":"w1","output":"csv"}`).prints("sheet-1\n"), v("-o json").sends(`{"id":"w1","output":"csv"}`)),
		ln("J41, J57: a flag of one letter", "__complete items").exits(0).each(v("--x ''").shows("LOW\nHIGH\n:4\n"), v("--o ''").shows("LOW\nHIGH\n:4\n"), v("--x=").shows("LOW\nHIGH\n"), v("--levels ''").shows("LOW\nHIGH\n:4\n"), v("-o ''").shows("json", "table")),
		ln("J25: no runner flag among a command's own", "describe --json sheep").exits(0).shows(`"flag":"cli-output"`).never(`"runner":`),
	}
}

// round8BitsQuestions are the findings about defaults and questions.
func round8BitsQuestions() []step {
	const gone = `{"id":"u1"}`
	return []step{
		ln("J19: the default a run uses", "").exits(0).each(
			v("wipe --help").shows("default 0, or 30 once another field of opts is given", "which any field flag replaces"), v("describe --llms").shows("default 0, or 30 once another field of opts is given"), v("describe --json wipe").shows(`"default":0,"defaultWhen"`), v("ordered --help").shows("default HIGH, or LOW once another field of by is given")),
		ln("J19: which the question knows", "wipe --dry-run").exits(0).sends().each(v("").shows(`"confirm":"Wipe days=0 force=true?"`), v("--force").shows(`"confirm":"Wipe days=30 force=true?"`), v("--days 0").shows(`"confirm":"Wipe days=0 force=false?"`)),
		ln("J66: the argument a question names", "delete-user --id u1").exits(0).sends().each(
			v("--dry-run").shows(`"confirm":"Delete user u1? ((none))"`), v("--ticket-id T-77 --dry-run").shows(`"confirm":"Delete user u1?`, `"ticket":{"id":"T-77"}`), v(`--ticket-json '{"id":null}' --dry-run`).shows("Delete user u1?")),
		ln("J66: on a terminal", "delete-user --id u1 --ticket-id T-77").term("in,out,err").input("n\n").exits(10).sends().says("Delete user u1?"),
		ln("J67: a null in a question", `delete-user --id u1 --ticket-json '{"note":null}'`).term("in,out,err").input("y\n").exits(0).sends(`"note":null`).says("Delete user u1? ((none))").never("<nil>"),
		ln("ok: a question answered", "delete-user --id u1").term("in,out,err").each(v("").input("YES\n").exits(0).sends(gone), v("").input("yep\n").exits(10).sends(), v("").input("\n").exits(10).sends(), v("--yes").exits(0).sends(gone)),
		ln("ok: a condition over a default", "act").edited(round7AsksWhen("act", ".n == 5")).each(v("").exits(10).sends(), v("--n 5").exits(10).sends(), v("--n 6").exits(0).sends(`{"n":6}`), v("--n 5 --yes").exits(0).sends(`{"n":5}`)),
		ln("J32: an ID as text", "act").edited(round7AsksWhen("act", `.id == "5"`)).each(v("--id 5").exits(10).sends(), v("--id 6").exits(0).sends(`{"id":"6"}`), v("").exits(0).sends("null")),
		ln("ok: a value typed back", "act --level high").edited(round7Asks("act", commandspec.Confirm{Match: "level"})).each(v("--confirm high").exits(0).sends(`{"level":"HIGH"}`), v("--confirm low").exits(10).sends(), v("--yes").exits(10).sends()),
	}
}

// round8BitsOutput are the findings about --jq, --select and tables.
func round8BitsOutput() []step {
	const blobs, jobs = `{"data":{"blobs":[{"a":1},5]}}`, `{"data":{"runJobs":[{"a":1},"queued"]}}`
	return []step{
		ln("J10: a result of counts as a table", "items -o table --jq").exits(0).each(
			v("'map({(.name): .size}) | add'"), v("'group_by(.name) | map({(.[0].name): {n: length}}) | add'"), v("'map({name, twice: (.size * 2)})'").shows("NAME   TWICE\nnorth  6\n"), v("'map({id, name, size})'").shows("ID  NAME   SIZE\n1   north  3\n"), v("length").prints("4\n")),
		ln("J11: an empty flag is an unset variable", "").exits(2).sends().says("is empty").each(v("items --select ''"), v("items --jq ''"), v("items -o ''"), v("api graphql --query ''"), v("api graphql --file ''")),
		ln("J23: a wrong pattern", "items --jq").exits(2).sends().never("does not take text", "does not take a plain value").each(
			v(`'"abc" | test("(")'`).says("the pattern of test is not a regular expression"), v(`'.[0].name | test("(")'`).says("the pattern of test"), v(`'.[0].name | sub("["; "x")'`).says("the pattern of sub"), v(`'.[0].name | test("1"; "z")'`).says("the flags of test")),
		ln("J23: and a right one", `items --jq 'map(select(.name | test("^N"; "i")).id)'`).exits(0).prints(`["1","3"]` + "\n"),
		ln("J54: objects beside plain values", "blobs").term("in,out,err").answer(blobs).each(v("").exits(0).shows(`"a": 1`, "5"), v("-o table").exits(12).says("-o json").never("jq")),
		ln("J54: of a change", "run-jobs").term("in,out,err").answer(jobs).exits(0).sends("null").shows("queued"),
		ln("ok: plain values and lists print too", "blobs").term("in,out,err").exits(0).each(v("").answer(`{"data":{"blobs":[1,"b"]}}`), v("").answer(`{"data":{"blobs":[[1],5]}}`), v("").answer(`{"data":{"blobs":[]}}`)),
	}
}

// round8BitsRuns are lines of "Checked and right".
func round8BitsRuns() []step {
	return []step{
		ln("ok: numbers", "echo").each(
			v("--n 007").exits(0).sends(`{"n":7}`), v("--n 0x10").exits(2).sends(), v("--n 1_000").exits(2).sends(), v("--n 4294967296").exits(2).sends(), v("--price .5").exits(0).sends(`{"price":0.5}`), v("--price NaN").exits(2).sends(),
			v("--price 123456789012345678901234567890.123").exits(0).sends(`{"price":123456789012345678901234567890.123}`)),
		ln("ok: an enum whose values differ by case", "echo --kind").each(v("big").exits(0).sends(`{"kind":"BIG"}`), v("Small").exits(0).sends(`{"kind":"Small"}`), v("small").exits(0).sends(`{"kind":"small"}`), v("SMALL").exits(2).sends()),
		ln("ok: dates", "echo --on").each(v("2026-12-01").exits(0).sends(`{"on":"2026-12-01"}`), v("7d").exits(0).sends(`{"on":"2026-12-16"}`), v("soon").exits(2).sends()),
		ln("ok: a selection that leaves its place", "items --select").exits(2).sends().each(v("'id } x: item(id: 1) { id'"), v("'id # name'")),
		ln("ok: a field the server knows nothing of", "items --select nope").exits(9),
		ln("ok: jq that reads no more than the answer", "items --jq").each(v("env").exits(0).prints("{}\n"), v("input").exits(2).sends()),
		ln("J48: a document with two operations", "api graphql --query").exits(2).sends().says("2 operations (A, B)").each(
			v("'query A { blobs } query B { blobs }'"), v("'query A { blobs } mutation B { runJobs }' --dry-run")),
		ln("ok: a document of one's own", "api graphql").each(
			v("--query '{ item(id: \"1\") { id } } '").exits(0).prints(`{"item":{"id":"id-1"}}`+"\n"), v("--query '{ nope }'").exits(9)),
	}
}
