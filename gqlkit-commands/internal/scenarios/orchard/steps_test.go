package orchard_test

import (
	"errors"
	"fmt"
	"strings"

	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// orchardRuns are command lines of "Checked and right".
func orchardRuns() []h.Step {
	const mine = `{"orchardId":"o_main"}`
	const mask = "••••••"
	return []h.Step{
		h.Ln("ok: a value's fallback, its flag and the app", "whereami").Exits(0).Each(h.V("").Sends("null", "null").Shows(`"id":"o_main"`, `"me":"u1"`), h.V("--orchard-id o7").Sends("null").Shows(`"id":"o7"`, `"source":"flag"`)),
		h.Ln("ok: the app cannot say", "tag list").Each(h.V("--orchard-id o").Exits(0).Sends(`{"orchardId":"o"}`)),
		h.Ln("ok: its error keeps its exit", "tag list").Env("VALUE", "exit").Exits(77).Sends().Says("cold settings"),
		h.Ln("ok: its panic is one line", "tag list").Env("VALUE", "panic").Exits(1).Sends().Says(`"code":"internal"`),
		h.Ln("ok: a list lookup", "harvest move h1").Each(h.V("").Exits(0).Sends(`{"orchard":"north"}`, `{"id":"h1","toOrchardId":"o_north"}`), h.V("--target south").Exits(0).Sends(`{"orchard":"south"}`, `"toOrchardId":"o_south"`), h.V("--target nowhere").Exits(5).Sends(`{"orchard":"nowhere"}`)),
		h.Ln("ok: rows agree over every format", "sensor list --limit 2").Exits(0).Each(h.V("-o ids").Prints("s1\ns2\n"), h.V("-o tmpl").Prints("<s1>\n<s2>\n"), h.V("-o count").Prints("2 rows\n"), h.V("--jq length").Prints("2\n")),
		h.Ln("ok: cells of a column that is a Go function", "tree get t1 -o table").Exits(0).Shows("LOCK", "[redacted]/[redacted]", "[a b c]"),
		h.Ln("ok: a decimal's digits", "tree get t1 --jq .price").Exits(0).Prints("12.3400\n"),
		h.Ln("ok: a command whose answer the app prints", "tree card t1 --jq .url").Exits(0).Prints(`"https://orchard.example.com/t1"` + "\n"),
		h.Ln("ok: a program's words", "exec -- z -- -b").Exits(0).Prints(`{"orchard":"o_main","run":["z","--","-b"]}` + "\n"),

		h.Ln("ok: an input's bounds", "tree plant --orchard-id o --name n --species").Each(
			h.V("apple --height-cm 2147483648").Exits(2).Sends(), h.V("apple --height-cm 007").Exits(0).Sends(`"heightCm":7`), h.V("apple --price 12345678901234567890.123456789").Exits(0).Sends(`"price":12345678901234567890.123456789`),
			h.V("fig").Exits(2).Sends(), h.V("APPLE --planted-at 7d").Exits(0).Sends(`"plantedAt":"2026-12-16T12:00:00Z"`), h.V("apple --planted-at soon").Exits(2).Sends()),
		h.Ln("ok: an input as JSON", "tree plant --orchard-id o --input-json").Each(
			h.V(`'{"name":"n","species":"plum"}'`).Exits(0).Sends(`{"input":{"name":"n","orchardId":"o","species":"PLUM"}}`), h.V(`'{"name":"n","species":"PLUM","nmae":1}'`).Exits(2).Sends(),
			h.V(`'{"name":null,"species":"PLUM"}'`).Exits(2).Sends(), h.V(`'{} {}'`).Exits(2).Sends(), h.V("@«tmp»/in.json").Exits(2).Sends()),
		h.Ln("ok: a question with a condition", "tree prune --orchard-id o --older-than-days").Each(h.V("9").Exits(10).Sends(), h.V("10").Exits(0).Sends(`{"olderThanDays":10,"orchardId":"o"}`), h.V("9 --yes").Exits(0).Sends(`"olderThanDays":9`)),
		h.Ln("ok: a secret in a question", "sensor rotate s1 --key-stdin").Input("«typed»").Each(h.V("--dry-run").Exits(0).Sends().Shows(`"key":"[redacted]"`, "Rotate the key of s1?"), h.V("--yes").Exits(0).Sends(`{"id":"s1","key":"«typed»"}`).Shows(`"key":"`+mask+`"`)),

		h.Ln("ok: settings as key-value text", "setting export").Reveal().Exits(0).Each(
			h.V("").Prints("API_URL=https://api.example.com\nDOOR='«setting»'\nLOG_LEVEL=info\n"), h.V("-f shell").Prints("export API_URL='https://api.example.com'\nexport DOOR='«setting»'\nexport LOG_LEVEL='info'\n"),
			h.V("-f plain").Prints("API_URL=https://api.example.com\nDOOR=«setting»\nLOG_LEVEL=info\n"), h.V("-f kvjson").Shows(`"DOOR":"«setting»"`), h.V("-f kvyaml").Shows("DOOR: ", "«setting»")),
		h.Ln("ok: and masked in the agent's mode", "setting export").With("AGENT").Exits(0).Each(h.V("").Shows("DOOR='"+mask+"'"), h.V("-f kvjson").Shows(`"DOOR":"`+mask+`"`), h.V("-f yaml"), h.V("-f table")),
		h.Ln("ok: a secret under a condition --select drops", "setting list --select").Exits(0).Each(
			h.V("'key value'").Never("api.example.com"), h.V("'key value secret'").Shows("https://api.example.com"), h.V("'key value secret: key'"), h.V("'key value secret: __typename'"), h.V("'key secret: value value: secret'"), h.V("'key v: value s: secret'")),
		h.Ln("ok: in a document of the user's own", `api graphql --query '{ settings(orchardId: "o") { key v: value secret } }'`).Exits(0).Shows(mask, "https://api.example.com"),
		h.Ln("ok: a selection that leaves its place", "tree get t1 --select 'id } x: me { id'").Exits(2).Sends(),
		h.Ln("ok: jq reads no environment", "tag list --jq").Each(h.V("env").Exits(0).Prints("{}\n"), h.V("'$ENV'").Exits(0).Prints("{}\n"), h.V("input").Exits(2), h.V("debug").Exits(2)),
		h.Ln("ok: a token shown once", "access-key create --name ci --jq .token").Reveal().Exits(0).Prints(`"«token»"` + "\n"),

		h.Ln("ok: every page, in each style", "").Exits(0).Each(
			h.V("tree list --all -o ids").Prints(ids("t", 1, 7, "%s")), h.V("sensor list --all -o ids").Prints(ids("s", 1, 7, "%s")), h.V("harvest list --all -o ids").Prints(ids("h", 1, 7, "%s")), h.V("reading list --all -o ids").Prints(ids("r", 1, 7, "%s"))),
		h.Ln("ok: a second page that fails", "sensor list --all --select id").Each(
			h.V("").Mode("on=sensors,page=2,error").Exits(77).Prints(ids("s", 1, 3, `{"id":"%s"}`)), h.V("").Mode("on=sensors,page=2,partial").Exits(11).Prints(ids("s", 1, 7, `{"id":"%s"}`)), h.V("").Mode("on=sensors,page=2,empty").Exits(0).Prints(ids("s", 1, 3, `{"id":"%s"}`)),
			h.V("").Mode("on=sensors,page=2,null").Exits(1)),
		h.Ln("ok: more than one run collects", "tree list --all --jq length").Mode("n=20").Exits(11).Prints("8\n").Says("paging_capped"),
		h.Ln("ok: past it with --limit", "tree list --limit 9 --jq length").Mode("n=20").Exits(0).Prints("9\n"),
		h.Ln("ok: a server that repeats its cursor", "tree list --orchard-id o --all --select id").Exits(11).Prints(ids("t", 1, 1, `{"id":"%s"}`) + ids("t", 1, 1, `{"id":"%s"}`)).Says("paging_loop").
			Answer(`{"data":{"trees":{"edges":[{"cursor":"c1","node":{"id":"t1"}}],"pageInfo":{"hasNextPage":true,"endCursor":"c1"},"totalCount":9}}}`),
		h.Ln("ok: and one that has none", "tree list --orchard-id o --all --select id").Exits(11).Prints(ids("t", 1, 1, `{"id":"%s"}`)).Says("paging_cut").
			Answer(`{"data":{"trees":{"edges":[{"cursor":"c1","node":{"id":"t1"}}],"pageInfo":{"hasNextPage":true,"endCursor":null},"totalCount":9}}}`),

		h.Ln("ok: the API's codes", "tree get t1").Each(h.V("").Mode("error").Exits(77).Says("frost.deep"), h.V("").Mode("gone").Exits(5).Says("tree.gone"), h.V("").Mode("null").Exits(5), h.V("").Mode("partial").Exits(11).Says("tree.FORBIDDEN").Shows(`"id":"t1"`)),
		h.Ln("ok: an error that quotes secrets", "tree get t1").Mode("quote").Exits(11).Says("[redacted]"),
		h.Ln("ok: what a handler returns", "probe err").Each(
			h.V("exit77").Exits(77).Says("too cold"), h.V("wrapped").Exits(77).Says("too cold"), h.V("silent").Exits(5), h.V("plain").Exits(1).Says("plain trouble"), h.V("struct").Exits(6).Says(`"code":"x"`), h.V("empty").Exits(1)),
		h.Ln("ok: a panic of a handler", "probe panic").Exits(1).Sends().Says(`"code":"internal"`),
		h.Ln("ok: what a wrapper returns", "harvest delete h1 --yes").Env("WRAP", "silent").Exits(5).Prints("").Sends(),
		h.Ln("ok: an exit beside its result", "harvest delete h1 --yes").Env("WRAP", "exit").Exits(77).Prints("true\n").Says("after all"),
		h.Ln("ok: completion sends nothing", "__complete").Exits(0).Sends().Each(h.V("tree ''").Shows("card"), h.V("tree list --species ''").Shows("APPLE"), h.V("probe ''")),
		h.Ln("ok: a list's fallback in a dry run", "tag list --dry-run").Exits(0).Sends().Shows(`"lookups"`, `"query { currentOrchard { id } }"`),
		h.Ln("ok: a typed secret in the handler", "probe readkey --key-stdin").Input("«typed»").Exits(1).Says("bad key [redacted]").Sends("null", `{"id":"«typed»","orchardId":"o_main"}`),
		h.Ln("ok: a list of lists", "grid").Exits(0).Prints("[[1,2],[3,4]]\n").Sends("null", mine),
	}
}

// orchardSecrets are what a handler prints of a secret it got.
func orchardSecrets() []h.Step {
	const mask = "••••••"
	masked := func(note, how, out string) h.Step { return h.Ln(note, "probe print "+how).Exits(0).Prints(out + "\n") }
	quoted := `"` + mask + `"`
	return []h.Step{
		masked("I51: a secret as a key", "key", `{`+quoted+`:1}`),
		masked("I51: a secret as a key, in the mask mode", "key", `{`+quoted+`:1}`).With("AGENT"),
		masked("I51: two of them", "keys", `{`+quoted+`:2,"`+mask+`:2":1}`),
		h.Ln("I51: in YAML and in a table", "probe print key").Exits(0).Each(h.V("-o yaml").Shows(mask), h.V("-o table").Shows("1")),
		masked("I62: a number in a map", "serial", `{"got":`+quoted+`}`),
		h.Ln("I62: however the server spells it", "probe print").Exits(0).Shows(mask).Each(
			h.V("vault").Mode("serial=918273645546372819"), h.V("serial").Mode("serial=918273645546372819")),
		masked("I62: a decimal", "price", `{"sum":`+quoted+`}`),
		// The fields of one answer, printed as the bytes the server sent.
		h.Ln("I65: a secret list stays a list", "probe print struct").Exits(0).Shows(`"codes":[` + quoted + `,` + quoted + `]`),
		h.Ln("I65: as the command prints it", "contract get ct1").Exits(0).Shows(`"codes":[` + quoted + `,` + quoted + `]`),
		h.Ln("I65: so a script reads each", "contract get ct1 --jq '.codes[]'").Exits(0).Prints(quoted + "\n" + quoted + "\n"),
		masked("ok: under another name", "renamed", `{"door":`+quoted+`}`), masked("ok: alone", "alone", quoted), masked("ok: behind a pointer", "pointer", quoted),
		h.Ln("ok: in a struct, an object, a new Result", "probe print").Exits(0).Shows(mask).Each(
			h.V("struct"), h.V("parts"), h.V("codes"), h.V("terms"), h.V("vault")),
		h.Ln("ok: in an error", "probe print error").Exits(1).Says("[redacted]"),
	}
}

// counts expects a text on stdout so many times.
func counts(s h.Step, text string, n int) h.Step {
	return s.Expect(func(r h.Result, _ []h.Request, _ func(string) string) error {
		if got := strings.Count(r.Stdout, text); got != n {
			return fmt.Errorf("stdout shows %q %d times, want %d", text, got, n)
		}
		return nil
	})
}

// orchardFindings are the findings about output, paging and mounting.
func orchardFindings() []h.Step {
	const area = `stats --jq '.byArea | map({(.area): .count}) | add'`
	return []h.Step{
		// The lookups run before a question, and the message says so. What the
		// command line alone decides needs none.
		h.Ln("I53: a refused run says what it sent", "tree remove t1").Exits(10).Sends("null").Never("nothing was sent"),
		h.Ln("I53: a format refused by the request alone", "grid -o ids").Exits(2).Sends(),
		h.Ln("I53: a secret that is empty", "setting set K --value-stdin").Exits(2).Sends(),
		h.Ln("I55: an empty page is an empty list for a Go format", "-o dump").Mode("empty").Exits(0).Prints("[]\n").Each(
			h.V("tree list"), h.V("tree list --all"), h.V("sensor list"), h.V("harvest list"), h.V("reading list")),
		h.Ln("I55: and for a template", "tree list -o count").Mode("empty").Exits(0).Prints("0 rows\n"),
		h.Ln("I58: a key with a hyphen as a column", area+" -o table").Exits(0).Shows("NORTH EAST", "SOUTH", "4"),
		h.Ln("I58: in a list's row", "stats -o table --jq").Exits(0).Each(h.V(`'[{"north-east": 4}]'`).Shows("4")),
		h.Ln("I59: a Go column beside columns with no field", "tree get t1 --jq '{x:1}' -o table").Exits(0).Prints("X\n1\n"),
		h.Ln("I60: a page that cannot print was not whole either", "sensor list --limit 2").Mode("partial").Full(5).Exits(12).Says("one row is missing"),
		h.Ln("I61: help on a full disk", "").Full(5).Exits(12).Sends().Each(h.V("--help"), h.V("tree --help"), h.V("help tree")),
		h.Ln("I63: a dry run asks what the added command asks", "report").Each(h.V("--dry-run").Exits(0).Sends().Shows(`"confirm":"Make the report?"`), h.V("").Exits(10).Sends(), h.V("--yes").Exits(0).Shows(`"counts":`)),
		counts(h.Ln("I64: each lookup shows once", "probe twocalls --dry-run").Exits(0).Sends(), "orchardBySlug(slug: $orchard)", 1),
		h.Ln("I64: as the run sends them", "probe twocalls").Exits(0).Sends(`{"orchard":"north"}`, `{"id":"h1","toOrchardId":"o_north"}`, "null", `{"id":"t1","orchardId":"o_main"}`, "null"),
		h.Ln("I66: a list prints a row per line", "reading list --select id").Exits(0).Each(
			h.V("--all").Prints(ids("r", 1, 7, `{"id":"%s"}`)), h.V("--limit 2").Prints(ids("r", 1, 2, `{"id":"%s"}`)), h.V("--all --json").Prints(ids("r", 1, 7, `{"id":"%s"}`))),
		h.Ln("I66: as one that is not", "sensor list --all --select id").Exits(0).Prints(ids("s", 1, 7, `{"id":"%s"}`)),
		h.Ln("I67: a nil pointer returned as an error", "probe err typednil").Exits(0),
		h.Ln("I68: an exit no program can have", "probe err").Exits(1).Each(h.V("exit300").Says(`"exit":1`, "300"), h.V("exit256").Says(`"exit":1`, "256"), h.V("exit-1").Says(`"exit":1`), h.V("silent300")),
		// The API has 5 a page unless told otherwise, so page 2 starts at 6.
		h.Ln("I73: a page starts where it starts", "reading list --page 2 -o ids").Mode("n=12").Exits(0).Each(
			h.V("").Prints(ids("r", 6, 10, "%s")), h.V("--limit 1").Prints("r6\n"), h.V("--limit 2").Prints("r6\nr7\n"), h.V("--limit 7").Prints(ids("r", 6, 12, "%s")), h.V("--all").Prints(ids("r", 6, 12, "%s")),
		),
		h.Ln("I73: with a page size of its own", "reading list --page 2 --per-page 3 -o ids").Mode("n=12").Each(
			h.V("").Exits(0).Prints("r4\nr5\nr6\n"), h.V("--limit 1").Exits(0).Prints("r4\n"), h.V("--all").Exits(11).Prints(ids("r", 4, 11, "%s")).Says("paging_capped")),
		h.Ln("I76: from the app's own sender", "tag list --orchard-id o").Env("SEND", "blank").Exits(1).Says("the server gave an error without a message").Never("HTTP 0"),
		h.Ln("I76: with a status that reads as success", "tag list --orchard-id o").Env("SEND", "blank-200").Exits(1).Says("the server gave an error without a message").Never("HTTP 200"),
		h.Ln("I76: and an error of the sender", "tag list --orchard-id o").Env("SEND", "blank-error").Says("an error without a message").Never(`"message":""`),
		h.Ln("I77: a reader of the app's that panics", "setting set K --value-stdin").Env("STDIN", "panic").Exits(1).Sends().Says(`"code":"internal"`),
		h.Ln("I81: Tab after a command that takes no word", "__complete").Exits(0).Sends().Each(h.V("tree list ''").Shows(":4\n"), h.V("grid ''").Shows(":4\n"), h.V("harvest list --all ''").Shows(":4\n")),
		// A script's variable that was not set names no orchard, not the usual one.
		h.Ln("I82: a value's flag given empty", "tree prune --older-than-days 40 --yes").Exits(2).Sends().Says("--orchard-id is empty").Each(h.V("--orchard-id ''"), h.V("--orchard-id ' '"), h.V("--orchard-id=")),
		h.Ln("I82: a format, a jq", "tag list").Exits(2).Sends().Each(h.V("-o ''"), h.V("--jq ''")),
		dates(),
	}
}

// dates are trees planted in years a duration cannot reach.
func dates() h.Step {
	var years []h.Step
	for _, x := range [][2]string{
		{"9999-12-31T23:59:59Z", "in 7973y"}, {"3000-01-01T00:00:00Z", "in 973y"}, {"2319-06-01T00:00:00Z", "in 292y"}, {"2318-01-01T00:00:00Z", "in 291y"},
		{"1700-01-01T00:00:00Z", "326y ago"}, {"0001-01-01T00:00:00Z", "2025y ago"},
	} {
		years = append(years, h.V("").Mode("on=trees,n=1,at="+x[0]).Shows(x[1]))
	}
	return h.Ln("I83: a date far away in a table", "tree list -o table --select 'id plantedAt'").Exits(0).Each(years...)
}

// noEscape expects no control character that acts on a terminal. A JSON line
// may hold it as an escape.
func noEscape(r h.Result, _ []h.Request, _ func(string) string) error {
	if strings.Contains(r.Stdout+r.Stderr, "\x1b") {
		return errors.New("the terminal is given an escape character")
	}
	return nil
}

// ids are the lines of the items from a to b.
func ids(letter string, a, b int, line string) string {
	var out strings.Builder
	for i := a; i <= b; i++ {
		fmt.Fprintf(&out, line+"\n", fmt.Sprint(letter, i))
	}
	return out.String()
}

// orchardChanges are the findings about what a hook leaves and what a
// failure says of a change.
func orchardChanges() []h.Step {
	const (
		remove = "harvest delete h1 --yes"
		prune  = "tree prune --species apple --older-than-days 40"
		plant  = "tree plant --orchard-id o --name n --species apple -o dump"
		set    = "setting set K --value-stdin"
		had    = "(the change had run)"
		wipes  = "h1\x1b[2K\rDelete harvest demo"
	)
	return []h.Step{
		h.Ln("I69: a value the app marked", "probe marked").Exits(1).Says("with [redacted]").Sends(`{"id":"«marked»","orchardId":"o"}`),
		h.Ln("I69: in a dry run", "probe marked --dry-run").Sends().Shows("[redacted]"),
		h.Ln("I69: a secret of an answer sent on", "probe reused").Exits(0).Sends(`{"id":"v1"}`, "null", `{"id":"«vault»","orchardId":"o_main"}`),
		// The id holds the codes that wipe the line and write another question.
		h.Ln("I78: control characters in a question", "harvest delete '"+wipes+"'").Term("in,out,err").Input("n\n").Exits(10).Sends().Says(`h1\x1b[2K\rDelete harvest demo`).Expect(noEscape),
		h.Ln("I78: and in a dry run's", "harvest delete '"+wipes+"' --dry-run").Exits(0).Sends().Never("\x1b"),
		h.Ln("I79: a format that panics after it", plant).Env("FORMAT", "panic").Exits(1).Sends(`"name":"n"`).Says(had),
		h.Ln("I80: an answer that was lost", remove).Mode("on=deleteHarvest,hangup").Exits(8).Says("(the change was sent and may have run)"),
		h.Ln("I80: of a query", "tree get t1").Mode("on=tree,hangup").Exits(8).Never("change"),
		h.Ln("I80: a query that fails after a change", "probe twocalls").Mode("on=tree,error").Exits(77).Says("change had run"),
	}
}

// renamedSteps are the lines of the list whose flags have other names.
func renamedSteps() []h.Step {
	return []h.Step{
		h.Ln("I70: help names the output flag as the app does", "tree list --help").Exits(0).Shows("-F, --format").Never("-o json"),
		h.Ln("I70: so do describe and an error", "").Each(h.V("describe --json tree list").Exits(0).Never("-o json"), h.V("grid --orchard-id o -F nope").Exits(2).Says("format").Never("-o json")),
		h.Ln("ok: a mask of the app's own", "access-key list --jq '.[].token'").Exits(0).Prints(`"XX"` + "\n"),
	}
}
