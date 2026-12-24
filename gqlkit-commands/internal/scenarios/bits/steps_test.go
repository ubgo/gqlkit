package bits_test

import (
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// bitsInputs are the findings about how a value reaches a request.
func bitsInputs() []h.Step {
	const noon = "2026-12-23T12:00:00Z"
	return []h.Step{
		// Noted difference: the texts give its type, and not each value's.
		h.Ln("J51: what a list of lists holds", "").Exits(0).Each(
			h.V("paint --help").Shows("--cells json", "the whole list as JSON", "--sizes json"),
			h.V("describe --llms").Shows("the whole list as JSON"), h.V("describe --json paint").Shows(`"type":"[[Level]]"`, `"type":"[[Int!]!]"`)),
		h.Ln("J51: and each is read so", "paint").Each(h.V("--tones '[[\"low\"]]' --sizes '[[1,2]]'").Exits(0).Sends(`{"grid":{"sizes":[[1,2]],"tones":[["LOW"]]}}`), h.V("--sizes '[[\"a\"]]'").Exits(2).Sends()),
		// A script's variable that was not set, or a comma too many.
		h.Ln("J36, J52: an empty item of a list", "").Exits(2).Sends().Each(
			h.V("items --levels="), h.V("items --levels ''"), h.V("items --levels LOW,,HIGH"), h.V("items --levels LOW,"), h.V("items --levels ,"), h.V("purge --levels ''"), h.V("echo --kinds ''"), h.V("echo --ns ''"), h.V("echo --times ''"), h.V("items --x=")),
		h.Ln("J36, J52: an empty list, written", "purge --levels '[]'").Exits(0).Sends(`{"levels":[]}`),
		h.Ln("J36: a list of text keeps it", "echo --tags ''").Exits(0).Sends(`{"tags":[""]}`),
		h.Ln("J36: but where it splits at commas", "echo --tags ''").On(atCommas).Exits(2).Sends(),
		h.Ln("J53: a scalar that is text", "").Exits(0).Each(
			h.V("shops --zip 12345").Sends(`{"zip":"12345"}`), h.V(`shops --place-json '{"zip":"12345"}'`).Sends(`{"place":{"zip":"12345"}}`),
			h.V(`shops --place-json '{"loose":{"a":[1]}}'`).Sends(`{"place":{"loose":{"a":[1]}}}`), h.V("describe --json shops").Shows(`"Zip (string)"`, `"Loose (any JSON)"`)),
		h.Ln("J53: and nothing else", "shops").Exits(2).Sends().Each(h.V(`--place-json '{"zip":12345}'`).Says("place.zip must be a text"), h.V(`--place-json '{"zip":{"a":[1]}}'`).Says("place.zip must be a text"), h.V(`--place-json '{"note":5}'`).Says("place.note must be a text")),
		h.Ln("J55: a null says where it came from", "").Exits(2).Sends().Never("give it in").Each(h.V("need --place-json null").Says("--place-json"), h.V("places --places null").Says("--places")),
		h.Ln("J40: a list of objects as one JSON list", "places --places").Exits(0).Each(
			h.V(`'[{"zip":"1"},{"zip":"2"}]'`).Sends(`{"places":[{"zip":"1"},{"zip":"2"}]}`), h.V("-").Input(`[{"zip":"1"},{"zip":"2"}]`).Sends(`{"places":[{"zip":"1"},{"zip":"2"}]}`), h.V(`'{"zip":"1"}' --places '{"zip":"2"}'`).Sends(`{"places":[{"zip":"1"},{"zip":"2"}]}`)),
		h.Ln("J40: and help says so", "places --help").Exits(0).Shows("a Place or a list of them"),
		h.Ln("J46: stdin given twice to one list", "places --places - --places -").Input(`{"zip":"1"}`).Exits(2).Sends(),
		h.Ln("J5: a choice in any case", "echo --mode").Each(h.V("merge").Exits(0).Sends(`{"mode":"Merge"}`), h.V("REPLACE").Exits(0).Sends(`{"mode":"replace"}`), h.V("wipe").Exits(2).Sends(), h.V("''").Exits(2).Sends()),
		h.Ln("J7: no age without a unit, or below a second", "echo --at").Exits(2).Sends().Each(h.V("0"), h.V("500ms"), h.V("7")),
		h.Ln("J7: now", "echo --at").Exits(0).Each(h.V("0s").Sends(`{"at":"`+noon+`"}`), h.V("0d").Sends(`{"at":"`+noon+`"}`)),
		h.Ln("J3: a word whose flag the runner has", "sheet w1 csv").Exits(0).Each(h.V("--cli-output yaml").Sends(`{"id":"w1","output":"csv"}`).Prints("sheet-1\n"), h.V("-o json").Sends(`{"id":"w1","output":"csv"}`)),
		h.Ln("J41, J57: a flag of one letter", "__complete items").Exits(0).Each(h.V("--x ''").Shows("LOW\nHIGH\n:4\n"), h.V("--o ''").Shows("LOW\nHIGH\n:4\n"), h.V("--x=").Shows("LOW\nHIGH\n"), h.V("--levels ''").Shows("LOW\nHIGH\n:4\n"), h.V("-o ''").Shows("json", "table")),
		h.Ln("J25: no runner flag among a command's own", "describe --json sheep").Exits(0).Shows(`"runnerFlags":["cli-output"`).Never(`"runner":`),
	}
}

// bitsQuestions are the findings about defaults and questions.
func bitsQuestions() []h.Step {
	const gone = `{"id":"u1"}`
	return []h.Step{
		h.Ln("J19: the default a run uses", "").Exits(0).Each(
			h.V("wipe --help").Shows("default 0, or 30 once another field of opts is given", "which any field flag replaces"), h.V("describe --llms").Shows("default 0, or 30 once another field of opts is given"), h.V("describe --json wipe").Shows(`"default":0,"defaultWhen"`), h.V("ordered --help").Shows("default HIGH, or LOW once another field of by is given")),
		h.Ln("J19: which the question knows", "wipe --dry-run").Exits(0).Sends().Each(h.V("").Shows(`"confirm":"Wipe days=0 force=true?"`), h.V("--force").Shows(`"confirm":"Wipe days=30 force=true?"`), h.V("--days 0").Shows(`"confirm":"Wipe days=0 force=false?"`)),
		h.Ln("J66: the argument a question names", "delete-user --id u1").Exits(0).Sends().Each(
			h.V("--dry-run").Shows(`"confirm":"Delete user u1? ((none))"`), h.V("--ticket-id T-77 --dry-run").Shows(`"confirm":"Delete user u1?`, `"ticket":{"id":"T-77"}`), h.V(`--ticket-json '{"id":null}' --dry-run`).Shows("Delete user u1?")),
		h.Ln("J66: on a terminal", "delete-user --id u1 --ticket-id T-77").Term("in,out,err").Input("n\n").Exits(10).Sends().Says("Delete user u1?"),
		h.Ln("J67: a null in a question", `delete-user --id u1 --ticket-json '{"note":null}'`).Term("in,out,err").Input("y\n").Exits(0).Sends(`"note":null`).Says("Delete user u1? (null)").Never("<nil>"),
		h.Ln("ok: a question answered", "delete-user --id u1").Term("in,out,err").Each(h.V("").Input("YES\n").Exits(0).Sends(gone), h.V("").Input("yep\n").Exits(10).Sends(), h.V("").Input("\n").Exits(10).Sends(), h.V("--yes").Exits(0).Sends(gone)),
		h.Ln("ok: a condition over a default", "act").Each(h.V("").Exits(10).Sends(), h.V("--n 5").Exits(10).Sends(), h.V("--n 6").Exits(0).Sends(`{"n":6}`), h.V("--n 5 --yes").Exits(0).Sends(`{"n":5}`)),
		h.Ln("J32: an ID as text", "act-on").Each(h.V("--id 5").Exits(10).Sends(), h.V("--id 6").Exits(0).Sends(`{"id":"6"}`), h.V("").Exits(0).Sends("null")),
	}
}

// bitsOutput are the findings about --jq, --select and tables.
func bitsOutput() []h.Step {
	const blobs, jobs = `{"data":{"blobs":[{"a":1},5]}}`, `{"data":{"runJobs":[{"a":1},"queued"]}}`
	return []h.Step{
		h.Ln("J10: a result of counts as a table", "items -o table --jq").Exits(0).Each(
			h.V("'map({(.name): .size}) | add'"), h.V("'map({name, twice: (.size * 2)})'").Shows("NAME   TWICE\nnorth  6\n"), h.V("'map({id, name, size})'").Shows("ID  NAME   SIZE\n1   north  3\n"), h.V("length").Prints("4\n")),
		h.Ln("J11: an empty flag is an unset variable", "").Exits(2).Sends().Says("is empty").Each(h.V("items --select ''"), h.V("items --jq ''"), h.V("items -o ''"), h.V("api graphql --query ''"), h.V("api graphql --file ''")),
		h.Ln("J23: and a right one", `items --jq 'map(select(.name | test("^N"; "i")).id)'`).Exits(0).Prints(`["1","3"]` + "\n"),
		h.Ln("J54: objects beside plain values", "blobs").Term("in,out,err").Answer(blobs).Each(h.V("").Exits(0).Shows(`"a": 1`, "5"), h.V("-o table").Exits(12).Says("-o json").Never("jq")),
		h.Ln("J54: of a change", "run-jobs").Term("in,out,err").Answer(jobs).Exits(0).Sends("null").Shows("queued"),
		h.Ln("ok: plain values and lists print too", "blobs").Term("in,out,err").Exits(0).Each(h.V("").Answer(`{"data":{"blobs":[1,"b"]}}`), h.V("").Answer(`{"data":{"blobs":[[1],5]}}`), h.V("").Answer(`{"data":{"blobs":[]}}`)),
	}
}

// bitsRuns are lines of "Checked and right".
func bitsRuns() []h.Step {
	return []h.Step{
		h.Ln("ok: numbers", "echo").Each(
			h.V("--n 007").Exits(0).Sends(`{"n":7}`), h.V("--n 0x10").Exits(2).Sends(), h.V("--n 1_000").Exits(2).Sends(), h.V("--n 4294967296").Exits(2).Sends(), h.V("--price .5").Exits(0).Sends(`{"price":0.5}`), h.V("--price NaN").Exits(2).Sends(),
			h.V("--price 123456789012345678901234567890.123").Exits(0).Sends(`{"price":123456789012345678901234567890.123}`)),
		h.Ln("ok: an enum whose values differ by case", "echo --kind").Each(h.V("big").Exits(0).Sends(`{"kind":"BIG"}`), h.V("Small").Exits(0).Sends(`{"kind":"Small"}`), h.V("small").Exits(0).Sends(`{"kind":"small"}`), h.V("SMALL").Exits(2).Sends()),
		h.Ln("ok: dates", "echo --on").Each(h.V("2026-12-01").Exits(0).Sends(`{"on":"2026-12-01"}`), h.V("7d").Exits(0).Sends(`{"on":"2026-12-16"}`), h.V("soon").Exits(2).Sends()),
		h.Ln("ok: a selection that leaves its place", "items --select").Exits(2).Sends().Each(h.V("'id } x: item(id: 1) { id'"), h.V("'id # name'")),
		h.Ln("ok: a field the server knows nothing of", "items --select nope").Exits(9),
		h.Ln("ok: jq that reads no more than the answer", "items --jq").Each(h.V("env").Exits(2).Sends().Says("env are not allowed"), h.V("'.[]|select(.id==$ENV.ID)'").Exits(2).Sends(), h.V("input").Exits(2).Sends(), h.V("'\"m\"|modulemeta'").Exits(2).Sends()),
		h.Ln("J48: a document with two operations", "api graphql --query").Exits(2).Sends().Says("2 operations (A, B)").Each(
			h.V("'query A { blobs } query B { blobs }'"), h.V("'query A { blobs } mutation B { runJobs }' --dry-run")),
		h.Ln("ok: a document of one's own", "api graphql").Each(
			h.V("--query '{ item(id: \"1\") { id } } '").Exits(0).Prints(`{"item":{"id":"id-1"}}`+"\n"), h.V("--query '{ nope }'").Exits(9)),
	}
}
