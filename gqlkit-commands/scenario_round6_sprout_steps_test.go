package commands

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// round6Setting is one row of a settings answer.
func round6Setting(key, value string) string {
	b, _ := json.Marshal(obj{"key": key, "value": value, "secret": false})
	return string(b)
}

// round6Export is an answer of setting export with these rows.
func round6Export(rows ...string) string {
	return round5Data("exportSettings", "["+strings.Join(rows, ",")+"]")
}

// round6SproutFindings are H51 to H64, but those only a signal, a page or
// memory shows.
func round6SproutFindings() []step {
	const export = "setting export --house h"
	var steps []step
	add := func(more ...step) { steps = append(steps, more...) }

	// H51: every way to send, one status, then every status and body for
	// the change that never ran.
	notGraphQL := func(line string) step {
		return ln("H51: a sign-in page with status 202", line).mode("raw 202 <html>Sign in</html>").exits(1).prints("").says(`"code":"api_error"`, "the answer is not a GraphQL response")
	}
	for _, line := range []string{
		"plant delete p1 --yes", "plant get p1 --jq .id", "plant count", "plant list", "plant list --all", "plant list --all --jq length", "plant list --all -o table",
		export, "api graphql --query '{ plantCount }'",
	} {
		add(notGraphQL(line))
	}
	statuses := ln("H51: every 2xx status", "plant delete p1 --yes").exits(1).prints("").says(`"code":"api_error"`)
	for _, status := range []int{201, 202, 203, 204, 205, 206, 299} {
		statuses.over = append(statuses.over, v("").mode(fmt.Sprintf("raw %d <html>login</html>", status)))
	}
	bodies := ln("H51: every body that is no answer", "plant delete p1 --yes").exits(1).prints("").says(`"code":"api_error"`)
	for _, body := range []string{"", "{}", "null", "[]", `{"ok":true}`, `{"data":null}`} {
		for _, status := range []int{200, 202, 206} {
			bodies.over = append(bodies.over, v("").mode(fmt.Sprintf("raw %d %s", status, body)))
		}
	}
	add(statuses, bodies,
		ln("H51: an error in such an answer is still one", "plant delete p1 --yes").mode(`raw 202 {"errors":[{"message":"not now","extensions":{"code":"CONFLICT"}}]}`).exits(6).prints("").says("CONFLICT"),
		ln("H51: the second page", "plant list --all --jq length").mode("raw@2 202 <html>").exits(1).prints(""),
		ln("H51: an app's own sender with no answer", "plant delete p1 --yes").env("SEND", "empty").exits(1).prints(""),
	)

	add(
		ln("H53: an id with a line break is not two ids", "plant list --limit 9 -o ids").mode("odd").exits(12).prints("").says("line break"),
		ln("H53: with --all, as a script pipes it", "plant list --all -o ids").mode("odd").exits(12).never("bed\n"),
		ln("H53: the table keeps it on one line", "plant list --limit 9 -o table").mode("odd").exits(0).shows("p1 bed"),

		ln("H54: the server's code beside data", "plant count").mode("partial NOT_FOUND").exits(11).prints("7\n").says(`"code":"NOT_FOUND"`),
		ln("H54: on one row", "plant list --all --jq length").mode("partial FORBIDDEN").exits(11).says(`"code":"FORBIDDEN"`, `"path":["plants","items",1]`),
		ln("H54: partial where the server gave none", "plant count").mode("partial").exits(11).prints("7\n").says(`"code":"partial"`),

		// The report's 301 and 302 become a GET, which this server does
		// not answer: those are in the finding's own test.
		ln("H55: a redirect loop", "plant get p1").exits(8).never("not a URL").says("stopped after 10 redirects").each(
			v("").mode("redirect 307 /moved"), v("").mode("redirect 308 /moved"), v("").mode("redirect 307 http://HOST/moved")),

		ln("H57: a full disk with nothing sent", "plant delete p4 --yes --dry-run").full(1).exits(12).sends().says("no request was sent").never("api_error"),
		ln("H57: describe", "describe --json").full(1).exits(12).sends().never("api_error"),
		ln("H57: describe --llms", "describe --llms").full(1).exits(12).sends().never("api_error"),
		ln("H57: completion", "completion bash").full(1).exits(12).sends().never("api_error"),
		ln("H57: stdin that is a directory", "plant create --input-json -").env("STDIN", "directory").exits(2).sends().never("api_error"),
		ln("H57: a secret from it", "device pair --name x --phrase-stdin").env("STDIN", "directory").exits(2).sends().never("api_error"),
	)

	twice := round6Export(round6Setting("A", "1"), round6Setting("A", "2"))
	null := round6Export(`{"key":"N","value":null,"secret":false}`)
	noRow := round6Export(round6Setting("A", "x"), "null")
	add(
		ln("H58: a key that comes twice", export).answer(twice).each(
			v("-f json").exits(12).prints(""), v("-f yaml").exits(12).prints(""), v("-f dotenv").exits(0).prints("A=1\nA=2\n"), v("-f shell").exits(0), v("-f plain").exits(0).prints("A=1\nA=2\n")),
		ln("H58: a null value", export).answer(null).exits(0).each(
			v("-f json").prints(`{"N":null}`+"\n"), v("-f yaml").shows("null"), v("-f dotenv").says("a null value as empty text"), v("-f shell").says("a null value as empty text"), v("-f plain").says("a null value as empty text")),
		ln("H58: a null row", export).answer(noRow).exits(12).prints("").each(v("-f json"), v("-f yaml"), v("-f dotenv"), v("-f shell"), v("-f plain")),

		ln("H59: an export of partial data", export).mode("partial FORBIDDEN").reveal().exits(11).says("no access to one of them", "FORBIDDEN").never("empty key").each(
			v("").shows("DOOR="), v("-f json").shows(`{"DOOR":`), v("-f yaml").shows("DOOR: "), v("-f shell").shows("DOOR="), v("-f plain").shows("DOOR=")),

		ln("H60: an app that did not register its hook", "plant count").with("NO_HOOK").exits(1).sends().says(`"code":"internal"`, "declared but not registered: [hook trace]"),

		ln("H61: another --confirm where nothing asks", "bed empty b1 --confirm nope").exits(10).sends(),
		ln("H61: in a dry run", "bed empty b1 --confirm nope --dry-run").exits(10).sends(),
		ln("H61: where it asks", "bed empty b1 --hard --confirm nope").exits(10).sends(),
		ln("H61: the right one", "bed empty b1 --confirm b1").exits(0).prints("4\n").sends(`{"id":"b1"}`),
		ln("H61: and none, where nothing asks", "bed empty b1").exits(0).prints("4\n").sends(`{"id":"b1"}`),

		ln("H63: a time as a plain value", "plant get p1 --jq .plantedAt -o table").exits(0).prints("2026-03-01T10:00:00Z\n"),
		ln("H63: a tab", "plant list --limit 1 --jq '.[]|[.id,.name]|@tsv' -o table").exits(0).prints("p1\tBasil 1\n"),
		ln("H63: spaces at both ends", `plant get p1 --jq '"  x "' -o table`).exits(0).prints("  x \n"),
		ln("H63: into the next command, as the pages show", "plant get p1 --jq .id -o table").exits(0).prints("p1\n"),
	)
	return steps
}

// round6JSON expects stdout to be this JSON, digit for digit.
func (s step) json(want string) step {
	return s.expect(func(r result, _ []scenLogged, _ func(string) string) error {
		if !sameJSON(r.stdout, want) {
			return fmt.Errorf("stdout is %q, want the JSON %s", r.stdout, want)
		}
		return nil
	})
}

// shell expects stdout to be one export that a shell reads as name=value.
func (s step) shell(name, value string) step {
	return s.expect(func(r result, _ []scenLogged, _ func(string) string) error {
		words, err := shellWords(strings.TrimSuffix(r.stdout, "\n"))
		if err != nil {
			return fmt.Errorf("a shell cannot read %q: %w", r.stdout, err)
		}
		if !slices.Equal(words, []string{"export", name + "=" + value}) {
			return fmt.Errorf("a shell reads %q as %q, want %s=%q", r.stdout, words, name, value)
		}
		return nil
	})
}

// round6SproutValues are the round trips of "Checked and right": what goes
// in and out unchanged.
func round6SproutValues() []step {
	const export = "setting export --house h"
	var steps []step
	odd := []string{
		"it's", `say "hi"`, "$HOME `id` $(id)", "two\nlines", "a\r\nb", "\ufeffmark", "a\u2028b", "a\u0085b", "\x01\x1b[31m", "yes", "null", "1e3", "0x10", "2026-01-01", "~", "- a", "x: y", "#h", " pad ", `C:\data\`, "", "é漢🚚",
	}
	for _, value := range odd {
		body := round6Export(round6Setting("A", value))
		b, _ := json.Marshal(value)
		steps = append(steps, ln("ok: exported as it is: "+strconv.Quote(value), export).answer(body).exits(0).each(
			v("-f json").json(`{"A":`+string(b)+`}`), v("-f yaml").yaml("A", value), v("-f dotenv"), v("-f shell").shell("A", value)))
	}
	for _, key := range []string{"1", "a b", "#h", "", "a=b", "a\nb", "<<"} {
		steps = append(steps, ln("ok: a key no shell takes: "+strconv.Quote(key), export).answer(round6Export(round6Setting(key, "v"))).exits(12).prints("").each(v("-f shell"), v("-f dotenv")))
	}
	for _, key := range []string{"a.b", "A-B"} {
		steps = append(steps, ln("ok: a key only dotenv takes: "+key, export).answer(round6Export(round6Setting(key, "v"))).each(v("-f dotenv").exits(0).prints(key+"=v\n"), v("-f shell").exits(12).prints("")))
	}
	sent := func(words, vars string) step { return v(words).exits(0).sends(vars).asDryRun() }
	bad := func(words string) step { return v(words).exits(2).sends() }
	at := func(words, moment string) step { return sent(words, `"plantedAt":"`+moment+`"`) }
	day := func(words, date string) step { return sent(words, `"harvestOn":"`+date+`"`) }
	return append(steps,
		ln("ok: settings as YAML", "setting list --house h1 -o yaml").exits(0).shows("value: h.example.com"),
		ln("ok: each value its own document", "setting list --house h1 --jq '.[]|.key' -o yaml").exits(0).shows("HOST\n", "---\n", "DOOR\n"),
		ln("ok: JSON there and back, digit for digit", `plant create --name a --meta '{"a":1.10,"b":1e400,"c":12345678901234567890123,"d":[null,true,"\u00e9"]}' --jq .meta`).exits(0).
			json(`{"a":1.10,"b":1e400,"c":12345678901234567890123,"d":[null,true,"é"]}`),
		ln("ok: --planted-at", "plant create --name a").each(
			at("--planted-at 7d", "2026-12-16T12:00:00Z"), at("--planted-at=-7d", "2026-12-16T12:00:00Z"), at("--planted-at +2h", "2026-12-23T14:00:00Z"), at("--planted-at 2026-01-02", "2026-01-02T00:00:00Z"),
			at("--planted-at 2026-01-02T03:04:05+05:30", "2026-01-02T03:04:05+05:30"), at("--planted-at 2026-01-02T03:04:05.123Z", "2026-01-02T03:04:05.123Z"),
			bad("--planted-at 2026-13-01"), bad("--planted-at yesterday"), bad("--planted-at 1y"), bad("--planted-at ''"), bad("--planted-at 1700000000")),
		ln("ok: --harvest-on", "plant create --name a").each(
			day("--harvest-on 2026-01-02", "2026-01-02"), day("--harvest-on 1d", "2026-12-22"), day("--harvest-on +1w", "2026-12-30"), day("--harvest-on 2026-01-02T23:00:00-05:00", "2026-01-02"),
			bad("--harvest-on 2026-02-30"), bad("--harvest-on 02/01/2026"), bad("--harvest-on today")),
		ln("ok: --count", "plant create --name a").each(
			sent("--count 12345678901234567890", `"count":12345678901234567890`), sent("--count -5", `"count":-5`), sent("--count 007", `"count":7`), sent("--count ' 5 '", `"count":5`),
			bad("--count 1.5"), bad("--count 1e3"), bad("--count 0x10"), bad("--count 1_000"), bad("--count ''"), bad("--count x")),
		ln("ok: --height", "plant create --name a").each(
			sent("--height 1.10", `"height":1.10`), sent("--height -0", `"height":-0`), sent("--height 1e3", `"height":1e3`), sent("--height 5", `"height":5`),
			bad("--height NaN"), bad("--height Inf"), bad("--height 1,5"), bad("--height ''")),
		ln("ok: ids of one command are another's words", "plant move b2 p1 p2 p3").exits(0).prints("3\n").sends(`{"bedId":"b2","ids":["p1","p2","p3"]}`),
		ln("ok: no id is no request", "plant move b2").exits(2).sends(),
	)
}

// round6SproutRuns are the rest of "Checked and right": dry runs,
// confirmations, secrets, failures, streams and completion.
func round6SproutRuns() []step {
	return slices.Concat(round6SproutDry(), round6SproutConfirm(), round6SproutSecret(), round6SproutFailures(), round6SproutStreams())
}

func round6SproutDry() []step {
	st := ln("ok: the dry run is what is sent", "").exits(0)
	for _, line := range []string{
		"plant list", "plant list --all", "plant list --all --limit 2", "plant list --limit 5", "plant list --after c2 --all", "plant list --all --after= --status ready", "bed list --limit 2 --offset 1", "bed list --offset 3 --all",
		"bed", "plant --all --labels a,b", `plant create --name a --input-json '{"name":"b","height":1.10,"labels":[]}'`,
		`plant create --input-json '{"name":"b","status":"ready","plantedAt":"2026-01-02","harvestOn":"2026-01-02T23:00:00-05:00","meta":{"a":1e3}}'`,
		`plant create --name $'é\n\t"' --meta null`, "plant create --name a --price '' --bed-id b1", "reading list d1 --since 2026-01-01 --on 2026-01-01 --min -1.50", "bed empty b1 --hard --confirm b1", "bed empty --id b1",
		"plant move --bed-id b --ids p1 --ids p2,p3", "api graphql --query 'query($id:ID!){plant(id:$id){id}}' --var id=7", "plant get p1 --select 'id bed{id}'", "plant delete p1 --yes",
	} {
		one := v(line).asDryRun()
		if strings.Contains(line, "id=7") {
			one = one.prints(`{"plant":null}` + "\n")
		}
		st.over = append(st.over, one)
	}
	return []step{st,
		ln("ok: from stdin", "plant create --input-json -").input(`{"name":"z","count":12345678901234567890}`).exits(0).asDryRun(),
		ln("ok: a document from stdin", "api graphql --file -").input("{plantCount}").exits(0).asDryRun(),
	}
}

func round6SproutConfirm() []step {
	asked := ln("ok: these send nothing", "").sends()
	for _, l := range []struct {
		line string
		exit int
	}{
		{"plant delete p1", 10}, {"plant delete p1 --yes=false", 10}, {"plant delete p1 -y=0", 10}, {"plant delete p1 --yes false", 2}, {"plant delete p1 --yes --yes=false", 2}, {"plant delete -yp2", 2}, {"plant delete p1 --y", 2},
		{"bed empty b1 --hard", 10}, {"bed empty b1 --hard --yes", 10}, {"bed empty b1 --hard --confirm ' b1'", 10}, {"bed empty b1 --hard --confirm ''", 10}, {"bed empty b1 --hard --confirm b1 --confirm b1", 2},
		{"plant delete p1 --yes --json -o table", 2}, {"plant delete p1 --yes -o nope", 2}, {"plant delete p1 --yes --jq '.['", 2},
	} {
		asked.over = append(asked.over, v(l.line).exits(l.exit))
	}
	steps := []step{asked, ln("ok: a pipe of yes is no answer", "plant delete p1").input("y\ny\ny\n").exits(10).sends()}
	del := ln("ok: the answers of a terminal", "plant delete p1").term("in,out,err")
	for _, yes := range []string{"y\n", "yes\n", "Y\n", " y \n"} {
		del.over = append(del.over, v("").input(yes).exits(0).sends(`{"id":"p1"}`))
	}
	for _, no := range []string{"n\n", "\n", "yep\n"} {
		del.over = append(del.over, v("").input(no).exits(10).sends())
	}
	return append(steps, del,
		ln("ok: the end of input", "plant delete p1").term("in,out,err").exits(10).sends(),
		ln("ok: typed back", "bed empty b1 --hard").term("in,out,err").each(v("").input("b1\n").exits(0).sends(`{"hard":true,"id":"b1"}`), v("").input("b2\n").exits(10).sends(), v("").input("y\n").exits(10).sends()),
		ln("ok: --json never asks", "plant delete p1 --json").term("in,out,err").input("y\n").exits(10).sends(),
		ln("ok: nor does the mask mode", "plant delete p1").term("in,out,err").input("y\n").with("AGENT").exits(10).sends(),
	)
}

func round6SproutSecret() []step {
	pair := func(note, words string) step {
		return ln(note, "device pair --name x --phrase-stdin"+words).input("«heron»")
	}
	return []step{
		pair("ok: a trace hook sees no secret", "").with("SPROUT_TRACE").exits(0).says("[redacted]").sends(`"phrase":"«heron»"`),
		pair("ok: nor does a dry run show it", " --dry-run --show-secrets").exits(0).sends().shows("[redacted]"),
		ln("ok: a secret is no flag's value", "setting set A --house h --value «heron»").exits(2).sends(),
		ln("ok: masked in every format", "device list").exits(0).each(v("-o json"), v("-o yaml"), v("-o table"), v("--jq '.[0].pairingCode'")),
		ln("ok: masked under an alias", "device list --select 'x: pairingCode'").exits(0),
		ln("ok: masked in a document of the user's", "api graphql --query '{ devices { x: pairingCode } }'").exits(0),
		ln("ok: only the secret setting is", "setting list --house h").exits(0).shows("h.example.com"),
		ln("ok: shown on request", "device list --show-secrets").reveal().exits(0).shows("«pair»"),
		ln("ok: an export shows values", "setting export --house h").reveal().exits(0).shows("«door»"),
		ln("ok: but not in the mask mode", "setting export --house h").with("AGENT").exits(0).shows("h.example.com"),
		pair("ok: an error that repeats what was sent", "").mode("quote").exits(1).says("(not shown)"),
	}
}

func round6SproutFailures() []step {
	page := func(status int) string { return fmt.Sprintf("raw %d <html>no</html>", status) }
	http := ln("ok: an HTTP status is an exit code", "plant count").prints("")
	for _, s := range [][2]int{{400, 1}, {401, 3}, {403, 4}, {404, 5}, {409, 6}, {418, 1}, {422, 1}, {429, 7}, {500, 8}, {502, 8}, {503, 8}, {504, 8}} {
		http.over = append(http.over, v("").mode(page(s[0])).exits(s[1]))
	}
	second := ln("ok: a second page that fails: only a pipe has the first", "plant list --all")
	for _, f := range []struct {
		mode string
		exit int
	}{{"raw@2 429 <html>", 7}, {"raw@2 503 <html>", 8}, {"hangup@2", 8}} {
		second.over = append(second.over, v("").mode(f.mode).exits(f.exit).shows(`"id":"p3"`).never(`"id":"p4"`), v("--jq length").mode(f.mode).exits(f.exit).prints(""), v("-o table").mode(f.mode).exits(f.exit).prints(""))
	}
	const seven = `{"data":{"plantCount":7}}`
	return []step{http, second,
		ln("ok: a server that takes too long", "plant count").mode("slow").env("SPROUT_TIMEOUT", "1s").exits(8).says("timed out"),
		ln("ok: a server that hangs up", "plant count").mode("hangup").exits(8),
		ln("ok: a body cut short", "plant count").mode("cut").exits(8),
		ln("ok: nobody listens", "plant count").host("http://ADDR/graphql").exits(8),
		ln("ok: TLS where there is none", "plant count").with("TLS").exits(8).says("server gave HTTP response to HTTPS client"),
		ln("ok: a packed answer", "plant count").mode("gzip").exits(0).prints("7\n"),
		ln("ok: an answer that is not quite one", "plant count").exits(1).says("api_error").each(
			v("").answer("\ufeff"+seven), v("").answer(seven+"x"), v("").answer(`{"data":{},"errors":{}}`), v("").answer(`{"data":{}}`), v("").answer(`{"data":{"plantCount":{"a":1}}}`)),
		ln("ok: a plant that is not there", "plant get p99").exits(5),
		ln("ok: and one that cannot be removed", "plant delete p99 --yes").exits(5).says("NOT_FOUND"),
	}
}

func round6SproutStreams() []step {
	complete := func(words string, offers ...string) step { return v(words).exits(0).sends().shows(offers...) }
	return []step{
		ln("ok: a full disk after the request", "plant delete p1 --yes").full(1).exits(12).says("the request was answered"),
		ln("ok: head -1 ends the pages", "plant list --all").closeAfter(1).exits(0).sends(`"limit":3`),
		ln("ok: no input for a flag that reads it", "plant create --input-json -").exits(2).sends(),
		ln("ok: control characters in a table", "plant get p1 -o table").answer(round5Data("plant", `{"id":"p1","name":"a\u001b[31mb"}`)).exits(0).never("\x1b"),
		ln("ok: completion", "__complete").each(
			complete("''", "plant", "setting"), complete("pl", "plant"), complete("plant ''", "list", "move"), complete("plant list --status ''", "SEEDLING", "SOLD"), complete("plant list --status G", "GROWING"),
			complete("plant list -o ''", "ids", "yaml"), complete("setting export -f ''", "dotenv", "plain"), complete("bed empty --", "--confirm", "--hard")),
		ln("ok: the page for agents", "describe --llms").exits(0).sends().shows("sprout plant list", "--confirm"),
	}
}
