package sprout_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// setting is one row of a settings answer.
func setting(key, value string) string {
	b, _ := json.Marshal(h.Obj{"key": key, "value": value, "secret": false})
	return string(b)
}

// exported is an answer of setting export with these rows.
func exported(rows ...string) string {
	return h.Data("exportSettings", "["+strings.Join(rows, ",")+"]")
}

// sproutFindings are H51 to H64, but those only a signal, a page or
// memory shows.
func sproutFindings() []h.Step {
	const export = "setting export --house h"
	var steps []h.Step
	add := func(more ...h.Step) { steps = append(steps, more...) }

	// H51: every way to send, one status, then every status and body for
	// the change that never ran.
	notGraphQL := func(line string) h.Step {
		return h.Ln("H51: a sign-in page with status 202", line).Mode("raw 202 <html>Sign in</html>").Exits(1).Prints("").Says(`"code":"api_error"`, "the answer is not a GraphQL response")
	}
	for _, line := range []string{
		"plant delete p1 --yes", "plant get p1 --jq .id", "plant count", "plant list", "plant list --all", "plant list --all --jq length", "plant list --all -o table",
		export, "api graphql --query '{ plantCount }'",
	} {
		add(notGraphQL(line))
	}
	statuses := h.Ln("H51: every 2xx status", "plant delete p1 --yes").Exits(1).Prints("").Says(`"code":"api_error"`)
	for _, status := range []int{201, 202, 203, 204, 205, 206, 299} {
		statuses = statuses.Also(h.V("").Mode(fmt.Sprintf("raw %d <html>login</html>", status)))
	}
	bodies := h.Ln("H51: every body that is no answer", "plant delete p1 --yes").Exits(1).Prints("").Says(`"code":"api_error"`)
	for _, body := range []string{"", "{}", "null", "[]", `{"ok":true}`, `{"data":null}`} {
		for _, status := range []int{200, 202, 206} {
			bodies = bodies.Also(h.V("").Mode(fmt.Sprintf("raw %d %s", status, body)))
		}
	}
	add(statuses, bodies,
		h.Ln("H51: an error in such an answer is still one", "plant delete p1 --yes").Mode(`raw 202 {"errors":[{"message":"not now","extensions":{"code":"CONFLICT"}}]}`).Exits(6).Prints("").Says("CONFLICT"),
		h.Ln("ok: a dry run of --all shows the first request of the run", "plant list --all --dry-run").Exits(0).Sends().Shows(`"variables":{"limit":3}`),
		h.Ln("H51: the second page", "plant list --all --jq length").Mode("raw@2 202 <html>").Exits(1).Prints(""),
		h.Ln("H51: an app's own sender with no answer", "plant delete p1 --yes").Env("SEND", "empty").Exits(1).Prints(""),
	)

	add(
		h.Ln("H53: the table keeps it on one line", "plant list --limit 9 -o table").Mode("odd").Exits(0).Shows("p1 bed"),

		h.Ln("H54: the server's code beside data", "plant count").Mode("partial NOT_FOUND").Exits(11).Prints("7\n").Says(`"code":"NOT_FOUND"`),
		h.Ln("H54: on one row", "plant list --all --jq length").Mode("partial FORBIDDEN").Exits(11).Says(`"code":"FORBIDDEN"`, `"path":["plants","items",1]`),
		h.Ln("H54: partial where the server gave none", "plant count").Mode("partial").Exits(11).Prints("7\n").Says(`"code":"partial"`),

		// The report's 301 and 302 become a GET, which this server does
		// not answer: those are in the finding's own test.
		h.Ln("H55: a redirect loop", "plant get p1").Exits(8).Never("not a URL").Says("stopped after 10 redirects").Each(
			h.V("").Mode("redirect 307 /moved"), h.V("").Mode("redirect 308 /moved"), h.V("").Mode("redirect 307 http://HOST/moved")),

		h.Ln("H57: a full disk with nothing sent", "plant delete p4 --yes --dry-run").Full(1).Exits(12).Sends().Says("no request was sent").Never("api_error"),
		h.Ln("H57: describe", "describe --json").Full(1).Exits(12).Sends().Never("api_error"),
		h.Ln("H57: describe --llms", "describe --llms").Full(1).Exits(12).Sends().Never("api_error"),
		h.Ln("H57: completion", "completion bash").Full(1).Exits(12).Sends().Never("api_error"),
		h.Ln("H57: stdin that is a directory", "plant create --input-json -").Env("STDIN", "directory").Exits(2).Sends().Never("api_error"),
		h.Ln("H57: a secret from it", "device pair --name x --phrase-stdin").Env("STDIN", "directory").Exits(2).Sends().Never("api_error"),
	)

	twice := exported(setting("A", "1"), setting("A", "2"))
	null := exported(`{"key":"N","value":null,"secret":false}`)
	noRow := exported(setting("A", "x"), "null")
	add(
		h.Ln("H58: a key that comes twice", export).Answer(twice).Each(
			h.V("-f json").Exits(12).Prints(""), h.V("-f yaml").Exits(12).Prints(""), h.V("-f dotenv").Exits(0).Prints("A=1\nA=2\n"), h.V("-f shell").Exits(0), h.V("-f plain").Exits(0).Prints("A=1\nA=2\n")),
		h.Ln("H58: a null value", export).Answer(null).Exits(0).Each(
			h.V("-f json").Prints(`{"N":null}`+"\n"), h.V("-f yaml").Shows("null"), h.V("-f dotenv").Says("null, written as empty text"), h.V("-f shell").Says("null, written as empty text"), h.V("-f plain").Says("null, written as empty text")),
		h.Ln("H58: a null row", export).Answer(noRow).Exits(1).Prints("").Says("data[1] is null").Each(h.V("-f json"), h.V("-f yaml"), h.V("-f dotenv"), h.V("-f shell"), h.V("-f plain")),

		h.Ln("H59: an export of partial data", export).Mode("partial FORBIDDEN").Reveal().Exits(11).Says("no access to one of them", "FORBIDDEN").Never("empty key").Each(
			h.V("").Shows("DOOR="), h.V("-f json").Shows(`{"DOOR":`), h.V("-f yaml").Shows("DOOR: "), h.V("-f shell").Shows("DOOR="), h.V("-f plain").Shows("DOOR=")),

		h.Ln("H61: and none, where nothing asks", "bed empty b1").Exits(0).Prints("4\n").Sends(`{"id":"b1"}`),

		h.Ln("H63: a time as a plain value", "plant get p1 --jq .plantedAt -o table").Exits(0).Prints("2026-03-01T10:00:00Z\n"),
		h.Ln("H63: a tab", "plant list --limit 1 --jq '.[]|[.id,.name]|@tsv' -o table").Exits(0).Prints("p1\tBasil 1\n"),
		h.Ln("H63: spaces at both ends", `plant get p1 --jq '"  x "' -o table`).Exits(0).Prints("  x \n"),
		h.Ln("H63: into the next command, as the pages show", "plant get p1 --jq .id -o table").Exits(0).Prints("p1\n"),
	)
	return steps
}

// sproutValues are the round trips of "Checked and right": what goes
// in and out unchanged.
func sproutValues() []h.Step {
	const export = "setting export --house h"
	var steps []h.Step
	odd := []string{
		"it's", `say "hi"`, "$HOME `id` $(id)", "two\nlines", "a\r\nb", "\ufeffmark", "a\u2028b", "a\u0085b", "\x01\x1b[31m", "yes", "null", "1e3", "0x10", "2026-01-01", "~", "- a", "x: y", "#h", " pad ", `C:\data\`, "", "é漢🚚",
	}
	for _, value := range odd {
		body := exported(setting("A", value))
		b, _ := json.Marshal(value)
		steps = append(steps, h.Ln("ok: exported as it is: "+strconv.Quote(value), export).Answer(body).Exits(0).Each(
			h.V("-f json").JSON(`{"A":`+string(b)+`}`), h.V("-f yaml").YAML("A", value), h.V("-f dotenv"), h.V("-f shell").Shell("A", value)))
	}
	for _, key := range []string{"1", "a b", "#h", "", "a=b", "a\nb", "<<"} {
		steps = append(steps, h.Ln("ok: a key no shell takes: "+strconv.Quote(key), export).Answer(exported(setting(key, "v"))).Exits(12).Prints("").Each(h.V("-f shell"), h.V("-f dotenv")))
	}
	for _, key := range []string{"a.b", "A-B"} {
		steps = append(steps, h.Ln("ok: a key only dotenv takes: "+key, export).Answer(exported(setting(key, "v"))).Each(h.V("-f dotenv").Exits(0).Prints(key+"=v\n"), h.V("-f shell").Exits(12).Prints("")))
	}
	sent := func(words, vars string) h.Step { return h.V(words).Exits(0).Sends(vars).AsDryRun() }
	bad := func(words string) h.Step { return h.V(words).Exits(2).Sends() }
	at := func(words, moment string) h.Step { return sent(words, `"plantedAt":"`+moment+`"`) }
	day := func(words, date string) h.Step { return sent(words, `"harvestOn":"`+date+`"`) }
	return append(steps,
		h.Ln("ok: settings as YAML", "setting list --house h1 -o yaml").Exits(0).Shows("value: h.example.com"),
		h.Ln("ok: each value its own document", "setting list --house h1 --jq '.[]|.key' -o yaml").Exits(0).Shows("HOST\n", "---\n", "DOOR\n"),
		h.Ln("ok: JSON there and back, digit for digit", `plant create --name a --meta '{"a":1.10,"b":1e400,"c":12345678901234567890123,"d":[null,true,"\u00e9"]}' --jq .meta`).Exits(0).
			JSON(`{"a":1.10,"b":1e400,"c":12345678901234567890123,"d":[null,true,"é"]}`),
		h.Ln("ok: --planted-at", "plant create --name a").Each(
			at("--planted-at 7d", "2026-12-16T12:00:00Z"), at("--planted-at=-7d", "2026-12-16T12:00:00Z"), at("--planted-at +2h", "2026-12-23T14:00:00Z"), at("--planted-at 2026-01-02", "2026-01-02T00:00:00Z"),
			at("--planted-at 2026-01-02T03:04:05+05:30", "2026-01-02T03:04:05+05:30"), at("--planted-at 2026-01-02T03:04:05.123Z", "2026-01-02T03:04:05.123Z"),
			bad("--planted-at 2026-13-01"), bad("--planted-at yesterday"), bad("--planted-at 1y"), bad("--planted-at ''"), bad("--planted-at 1700000000")),
		h.Ln("ok: --harvest-on", "plant create --name a").Each(
			day("--harvest-on 2026-01-02", "2026-01-02"), day("--harvest-on 1d", "2026-12-22"), day("--harvest-on +1w", "2026-12-30"), day("--harvest-on 2026-01-02T23:00:00-05:00", "2026-01-02"),
			bad("--harvest-on 2026-02-30"), bad("--harvest-on 02/01/2026"), bad("--harvest-on today")),
		h.Ln("ok: --count", "plant create --name a").Each(
			sent("--count 12345678901234567890", `"count":12345678901234567890`), sent("--count -5", `"count":-5`), sent("--count 007", `"count":7`), sent("--count ' 5 '", `"count":5`),
			bad("--count 1.5"), bad("--count 1e3"), bad("--count 0x10"), bad("--count 1_000"), bad("--count ''"), bad("--count x")),
		h.Ln("ok: --height", "plant create --name a").Each(
			sent("--height 1.10", `"height":1.10`), sent("--height -0", `"height":-0`), sent("--height 1e3", `"height":1e3`), sent("--height 5", `"height":5`),
			bad("--height NaN"), bad("--height Inf"), bad("--height 1,5"), bad("--height ''")),
		h.Ln("ok: ids of one command are another's words", "plant move b2 p1 p2 p3").Exits(0).Prints("3\n").Sends(`{"bedId":"b2","ids":["p1","p2","p3"]}`),
		h.Ln("ok: no id is no request", "plant move b2").Exits(2).Sends(),
	)
}

// sproutRuns are the rest of "Checked and right": dry runs,
// confirmations, secrets, failures, streams and completion.
func sproutRuns() []h.Step {
	return slices.Concat(sproutDry(), sproutConfirm(), sproutSecret(), sproutFailures(), sproutStreams())
}

func sproutDry() []h.Step {
	st := h.Ln("ok: the dry run is what is sent", "").Exits(0)
	for _, line := range []string{
		"plant list", "plant list --all", "plant list --all --limit 2", "plant list --limit 5", "plant list --after c2 --all", "plant list --all --after= --status ready", "bed list --limit 2 --offset 1", "bed list --offset 3 --all",
		"bed", "plant --all --labels a,b", `plant create --price 1.10 --input-json '{"name":"b","height":1.10,"labels":[]}'`,
		`plant create --input-json '{"name":"b","status":"ready","plantedAt":"2026-01-02","harvestOn":"2026-01-02T23:00:00-05:00","meta":{"a":1e3}}'`,
		`plant create --name $'é\n\t"' --meta null`, "plant create --name a --price '' --bed-id b1", "reading list d1 --since 2026-01-01 --on 2026-01-01 --min -1.50", "bed empty b1 --hard --yes", "bed empty --id b1",
		"plant move --bed-id b --ids p1 --ids p2,p3", "api graphql --query 'query($id:ID!){plant(id:$id){id}}' --var id=7", "plant get p1 --select 'id bed{id}'", "plant delete p1 --yes",
	} {
		one := h.V(line).AsDryRun()
		if strings.Contains(line, "id=7") {
			one = one.Prints(`{"plant":null}` + "\n")
		}
		st = st.Also(one)
	}
	return []h.Step{st,
		h.Ln("ok: from stdin", "plant create --input-json -").Input(`{"name":"z","count":12345678901234567890}`).Exits(0).AsDryRun(),
		h.Ln("ok: a document from stdin", "api graphql --file -").Input("{plantCount}").Exits(0).AsDryRun(),
	}
}

func sproutConfirm() []h.Step {
	asked := h.Ln("ok: these send nothing", "").Sends()
	for _, l := range []struct {
		line string
		exit int
	}{
		{"plant delete p1", 10}, {"plant delete p1 --yes=false", 10}, {"plant delete p1 -y=0", 10}, {"plant delete p1 --yes false", 2}, {"plant delete p1 --yes --yes=false", 2}, {"plant delete -yp2", 2}, {"plant delete p1 --y", 2},
		{"bed empty b1 --hard", 10}, {"bed empty b1 --hard --yes=false", 10},
		{"plant delete p1 --yes --json -o table", 2}, {"plant delete p1 --yes -o nope", 2}, {"plant delete p1 --yes --jq '.['", 2},
	} {
		asked = asked.Also(h.V(l.line).Exits(l.exit))
	}
	steps := []h.Step{asked, h.Ln("ok: a pipe of yes is no answer", "plant delete p1").Input("y\ny\ny\n").Exits(10).Sends()}
	del := h.Ln("ok: the answers of a terminal", "plant delete p1").Term("in,out,err")
	for _, yes := range []string{"y\n", "yes\n", "Y\n", " y \n"} {
		del = del.Also(h.V("").Input(yes).Exits(0).Sends(`{"id":"p1"}`))
	}
	for _, no := range []string{"n\n", "\n", "yep\n"} {
		del = del.Also(h.V("").Input(no).Exits(10).Sends())
	}
	return append(steps, del,
		h.Ln("ok: the end of input", "plant delete p1").Term("in,out,err").Exits(10).Sends(),
		h.Ln("ok: --json never asks", "plant delete p1 --json").Term("in,out,err").Input("y\n").Exits(10).Sends(),
		h.Ln("ok: nor does the mask mode", "plant delete p1").Term("in,out,err").Input("y\n").With("AGENT").Exits(10).Sends(),
	)
}

func sproutSecret() []h.Step {
	pair := func(note, words string) h.Step {
		return h.Ln(note, "device pair --name x --phrase-stdin"+words).Input("«heron»")
	}
	return []h.Step{
		pair("ok: nor does a dry run show it", " --dry-run --show-secrets").Exits(0).Sends().Shows("[redacted]"),
		h.Ln("ok: a secret is no flag's value", "setting set A --house h --value «heron»").Exits(2).Sends(),
		h.Ln("ok: masked in every format", "device list").Exits(0).Each(h.V("-o json"), h.V("-o yaml"), h.V("-o table"), h.V("--jq '.[0].pairingCode'")),
		h.Ln("ok: masked under an alias", "device list --select 'x: pairingCode'").Exits(0),
		h.Ln("ok: masked in a document of the user's", "api graphql --query '{ devices { x: pairingCode } }'").Exits(0),
		h.Ln("ok: only the secret setting is", "setting list --house h").Exits(0).Shows("h.example.com"),
		h.Ln("ok: shown on request", "device list --show-secrets").Reveal().Exits(0).Shows("«pair»"),
		h.Ln("ok: an export shows values", "setting export --house h").Reveal().Exits(0).Shows("«door»"),
		h.Ln("ok: but not in the mask mode", "setting export --house h").With("AGENT").Exits(0).Shows("h.example.com"),
		pair("ok: an error that repeats what was sent", "").Mode("quote").Exits(1).Says("[redacted]"),
	}
}

func sproutFailures() []h.Step {
	page := func(status int) string { return fmt.Sprintf("raw %d <html>no</html>", status) }
	byStatus := h.Ln("ok: an HTTP status is an exit code", "plant count").Prints("")
	for _, s := range [][2]int{{400, 1}, {401, 3}, {403, 4}, {404, 5}, {409, 6}, {418, 1}, {422, 1}, {429, 7}, {500, 8}, {502, 8}, {503, 8}, {504, 8}} {
		byStatus = byStatus.Also(h.V("").Mode(page(s[0])).Exits(s[1]))
	}
	second := h.Ln("ok: a second page that fails: only a pipe has the first", "plant list --all")
	for _, f := range []struct {
		mode string
		exit int
	}{{"raw@2 429 <html>", 7}, {"raw@2 503 <html>", 8}, {"hangup@2", 8}} {
		second = second.Also(h.V("").Mode(f.mode).Exits(f.exit).Shows(`"id":"p3"`).Never(`"id":"p4"`), h.V("--jq length").Mode(f.mode).Exits(f.exit).Prints(""), h.V("-o table").Mode(f.mode).Exits(f.exit).Prints(""))
	}
	const seven = `{"data":{"plantCount":7}}`
	return []h.Step{byStatus, second,
		h.Ln("ok: a server that takes too long", "plant count").Mode("slow").Env("SPROUT_TIMEOUT", "1s").Exits(8).Says("did not answer in time"),
		h.Ln("ok: a server that hangs up", "plant count").Mode("hangup").Exits(8),
		h.Ln("ok: a body cut short", "plant count").Mode("cut").Exits(8),
		h.Ln("ok: nobody listens", "plant count").Host("http://ADDR/graphql").Exits(8),
		h.Ln("ok: TLS where there is none", "plant count").With("TLS").Exits(8).Says("server gave HTTP response to HTTPS client"),
		h.Ln("ok: a packed answer", "plant count").Mode("gzip").Exits(0).Prints("7\n"),
		h.Ln("ok: an answer that is not quite one", "plant count").Exits(1).Says("api_error").Each(
			h.V("").Answer("\ufeff"+seven), h.V("").Answer(seven+"x"), h.V("").Answer(`{"data":{},"errors":{}}`), h.V("").Answer(`{"data":{}}`), h.V("").Answer(`{"data":{"plantCount":{"a":1}}}`)),
		h.Ln("ok: a plant that is not there", "plant get p99").Exits(5),
		h.Ln("ok: and one that cannot be removed", "plant delete p99 --yes").Exits(5).Says("NOT_FOUND"),
	}
}

func sproutStreams() []h.Step {
	complete := func(words string, offers ...string) h.Step { return h.V(words).Exits(0).Sends().Shows(offers...) }
	return []h.Step{
		h.Ln("ok: a full disk after the request", "plant delete p1 --yes").Full(1).Exits(12).Says("the change had run"),
		h.Ln("ok: head -1 ends the pages", "plant list --all").CloseAfter(1).Exits(0).Sends(`"limit":3`),
		h.Ln("ok: no input for a flag that reads it", "plant create --input-json -").Exits(2).Sends(),
		h.Ln("ok: control characters in a table", "plant get p1 --select 'id name' -o table").Answer(h.Data("plant", `{"id":"p1","name":"a\u001b[31mb"}`)).Exits(0).Never("\x1b"),
		h.Ln("ok: completion", "__complete").Each(
			complete("''", "plant", "setting"), complete("pl", "plant"), complete("plant ''", "list", "move"), complete("plant list --status ''", "SEEDLING", "SOLD"), complete("plant list --status G", "GROWING"),
			complete("plant list -o ''", "ids", "yaml"), complete("setting export -f ''", "dotenv", "plain"), complete("bed empty --", "--yes", "--hard")),
		h.Ln("ok: the page for agents", "describe --llms").Exits(0).Sends().Shows("sprout plant list", "--yes"),
	}
}
