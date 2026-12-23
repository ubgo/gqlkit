package commands

import (
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

func round7HandSteps() []step {
	return slices.Concat(round7HandFindings(), round7HandRuns(), round7HandAnswers())
}

// round7HandFindings are the findings that show in the hosting app.
func round7HandFindings() []step {
	const web = `{"project":"web"}`
	const first = `{"project":"web","cpuHours":`
	log := func(items, next string) string {
		return `{"data":{"logs":{"lines":` + items + `,"next":` + next + `}}}`
	}
	return []step{
		ln("I2: any role that asks", "user roles ada").edited(round7Asks("user roles", commandspec.Confirm{When: `.roles[] == "owner"`})).each(
			v("owner").exits(10).sends(), v("owner member").exits(10).sends(), v("member owner").exits(10).sends(), v("member guest").exits(0).sends(`{"login":"ada","roles":["member","guest"]}`)),
		ln("I3: a default inside a list's item", "port set --service s").edited(round7Asks("port set", commandspec.Confirm{When: `any(.ports[]; .protocol == "tcp")`})).each(
			v(`--ports '{"container":80}'`).exits(10).sends(), v(`--ports '{"container":80,"protocol":"tcp"}'`).exits(10).sends(), v(`--ports '{"container":80,"protocol":"udp"}'`).exits(0).sends(`"protocol":"udp"`)),
		ln("I6: a wrong number is found before the lookup", "service scale api two").exits(2).sends().says("REPLICAS"),
		ln("I6: so is one that is missing", "service scale api").exits(2).sends(),
		ln("I6: a right call looks up", "service scale api 2").exits(0).sends(web, `{"projectId":"id-1","replicas":2,"service":"api"}`),
		ln("I9: a format that cannot print the answer", "logout -o names").exits(2).sends().says("-o json"),
		ln("I9: one that may", "user get ada -o names").exits(0).prints("name-1\n").sends(`{"login":"ada"}`),
		ln("I19: help shows a value's default", "service list --help").exits(0).shows("(default web)"),
		// Page 3 starts at row 101 whatever else the line asks for.
		ln("I23: a page starts where it starts", "usage --from 2026-12-01 --page 3 --jq '(.rows? // .)[0].cpuHours'").exits(0).each(
			v("").prints("101\n").sends(`{"filter":{"from":"2026-12-01"},"page":3}`), v("--all").prints("101\n"), v("--limit 5").prints("101\n"), v("--per-page 10 --all").prints("21\n")),
		ln("I23: and gives what was asked", "usage --from 2026-12-01 --page 3 --limit 2 --select 'project cpuHours'").exits(0).prints(first + "101}\n" + first + "102}\n"),
		ln("I27: a bare group's values", "describe --json service").exits(0).shows(`"values":[{"name":"project"`, `"runs":"service list"`),
		ln("I33: an empty page that leads on", "log list api --all --jq 'map(.line)'").answer(`{"data":{"projectBySlug":{"id":"p"}}}`,
			log(`[{"line":"a"}]`, `"b"`), log("[]", `"c"`), log(`[{"line":"z"}]`, "null")).exits(0).prints(`["a","z"]`+"\n").sends(web, `"limit":100`, `"after":"b"`, `"after":"c"`),
		ln("ok: no --confirm where nothing is typed back", "deploy rollback d1 --confirm x").exits(2).sends(),
		ln("I79: a change whose answer has no such field", "service restart api --jq .zork").exits(2).sends(),
		ln("I80: a change whose answer was lost", "service restart api").answer(`{"data":{"projectBySlug":{"id":"p"}}}`, "<html>").exits(1).sends(web, `"services":["api"]`).says("(the change was sent and may have run)"),
	}
}

// round7HandRuns are command lines of "Checked and right".
func round7HandRuns() []step {
	const vars = `set-variables --variables '{"key":"A","value":"b"}'`
	const week = `{"limit":5,"projectId":"id-1","since":"2026-12-16T12:00:00Z"}`
	const created = "service create --name api --env dev --image i"
	return []step{
		ln("ok: a value and its lookup", "service list").exits(0).each(
			v("").sends(`{"project":"web"}`, `{"projectId":"id-1"}`), v("-p shop").sends(`{"project":"shop"}`, `{"projectId":"id-1"}`), v("--project-id p9").sends(`{"projectId":"p9"}`)),
		ln("ok: a bare group runs its list", "service -p shop -o names").exits(0).prints("name-1\nname-2\n"),
		ln("ok: nothing found", "service list -p nowhere").exits(5).prints("").sends(`{"project":"nowhere"}`).says("no project "),
		ln("ok: a dry run shows the lookup", "service list --dry-run").exits(0).sends().shows(`"lookups"`, "projectBySlug"),
		ln("ok: columns with conditions", "service list -o table").exits(0).shows("NAME    ENV   UP   CPU  PORTS\nname-1  DEV   yes  1.5  1,2\nname-2  STAG  no   3    1,2\n"),
		ln("ok: defaults a hook sets", "deploy list").exits(0).each(v("").sends("", week), v("--since 2026-12-01 --limit 2").sends("", `{"limit":2,"projectId":"id-1","since":"2026-12-01T00:00:00Z"}`)),
		ln("ok: no word where there is only a flag", "invite ada").exits(2).sends(),
		ln("ok: by its flag, with the default a hook sets", "invite --login ada").exits(0).each(v("").sends(`{"login":"ada","role":"guest"}`), v("--role ADMIN").sends(`{"login":"ada","role":"admin"}`)),

		ln("ok: a question over a default", "project delete p1").each(
			v("").exits(0).sends(`{"id":"p1"}`), v("--keep-backups-days 3").exits(10).sends(), v("--purge").exits(10).sends(), v("--purge --yes").exits(10).sends(),
			v("--purge --confirm p2").exits(10).sends(), v("--purge --confirm p1").exits(0).sends(`{"id":"p1","purge":true}`)),
		ln("ok: its question tells the default", "project delete p1 --purge --dry-run").exits(0).sends().shows(`"confirm":"Delete p1, keep backups 7 days?"`),
		ln("ok: on a terminal", "project delete p1 --purge").term("in,out,err").each(
			v("").input("p1\n").exits(0).sends(`"id":"p1"`), v("").input("p2\n").exits(10).sends(), v("").input("\n").exits(10).sends(), v("--yes").input("p1\n").exits(0).sends(`"id":"p1"`)),
		ln("ok: a plain question on a terminal", "deploy rollback d1").term("in,out,err").each(
			v("").input("y\n").exits(0).sends(`{"deployId":"d1"}`), v("").input("yes\n").exits(0).sends(`{"deployId":"d1"}`), v("").input("n\n").exits(10).sends(), v("").input("\n").exits(10).sends(), v("--json").input("y\n").exits(10).sends()),
		ln("ok: a switch that sends a word", vars).each(
			v("").exits(0).sends("", `"variables":[{"key":"A","value":"b"}]`), v("--replace").exits(10), v("--replace --yes").exits(0).sends("", `"mode":"replace"`), v("--replace=false").exits(0).sends("", `"mode":"merge"`)),
		ln("ok: a switch the other way round", "archive-project p1").exits(0).each(v("").sends(`{"id":"p1"}`), v("--restore").sends(`{"archived":false,"id":"p1"}`)),

		ln("ok: a file and a secret in one object", "certificate set --cert «tmp»/cert.txt --key-stdin").file("cert.txt", "one\ntwo\n").input("«phrase»").exits(0).
			sends("", `"tls":{"cert":"one\ntwo\n","key":"«phrase»"}`),
		ln("ok: the certificate's key", "certificate set --cert «tmp»/cert.txt").file("cert.txt", "one\n").each(
			v("").exits(2).sends().says("--key-stdin"), v("--key-stdin").input("\n").exits(2).sends(), v("--key «phrase»").echoes().exits(2).sends()),
		ln("ok: at the prompt", "certificate set --cert «tmp»/cert.txt").file("cert.txt", "one\n").term("in,out,err").input("«phrase»\n").exits(0).sends("", `"key":"«phrase»"`),
		ln("ok: a file", "config upload --path a.conf -f «tmp»/a.conf").file("a.conf", "x = 1\n").exits(0).sends("", `"content":"x = 1\n"`),
		ln("ok: that is not there", "config upload --path a.conf -f «tmp»/none").exits(2).sends(),
		ln("ok: a session's token", "whoami --jq .token").exits(0).prints(`"••••••"` + "\n"),
		ln("ok: variables as a file, where only the table masks", "variable list").reveal().each(
			v("-F dotenv").exits(0).prints("HOST=h.example.com\nDOOR=«variable»\n"), v("-F shell").exits(0).prints("export HOST='h.example.com'\nexport DOOR='«variable»'\n"), v("-F table").exits(0).shows("KEY   VALUE\nHOST  h.example.com\nDOOR  ••••••\n"), v("-F yaml").exits(2).sends()),
		ln("ok: in the mask mode", "variable list -F dotenv").with("AGENT").exits(0).prints("HOST=h.example.com\nDOOR='••••••'\n"),
		ln("ok: one variable", "variable get DOOR --jq .value").exits(0).prints(`"••••••"` + "\n"),
		ln("ok: a condition --select leaves out", "variable list --select 'key value' -F json").exits(0).with("AGENT").never("h.example.com"),

		ln("ok: a nested object by its flags", created+" --path /up --cert c --matrix '[1,2]' --cpu 0.5").exits(2).sends(),
		ln("ok: and what sends it", created+" --path /up --matrix '[1,2]' --cpu 0.5 --spec-json '{\"ports\":[{\"container\":80}]}'").exits(0).
			sends("", `"spec":{"cpu":0.5,"env":"DEV","healthCheck":{"path":"/up"},"image":"i","matrix":[[1,2]],"name":"api","ports":[{"container":80}]}`),
		ln("ok: a matrix", "health").exits(0).prints(`[["OK","DEGRADED"],["OK","DEGRADED"]]` + "\n"),
		ln("ok: unions", "").exits(0).each(v("project result --slug web --jq .__typename"), v("find x --jq 'map(.__typename)'").prints(`["Service","Project"]`+"\n"), v("activity --jq 'map(.__typename)'").prints(`["Deploy","Alert"]`+"\n")),
		ln("ok: an added command", "service top cpu --n 3 -e 90m --kind RAM --kind cpu").exits(0).prints(`{"args":["cpu"],"every":"1h30m0s","kind":["ram","cpu"],"n":3,"project":"web"}` + "\n"),
		ln("ok: what it refuses", "service top").exits(2).sends().each(v("cpu"), v("cpu --n x"), v("cpu --n 1 --kind disk"), v("cpu --n 1 -e soon"), v("cpu ram --n 1")),
		ln("ok: a hidden command runs", "counters reset").exits(0).prints("true\n"),
		ln("ok: and is not listed", "--help").exits(0).never("counters"),
		ln("ok: a minus is a flag, unless -- says so", "").each(v("find -3").exits(2).sends(), v("find -- -3").exits(0).sends(`{"text":"-3"}`)),
	}
}

// round7HandAnswers are the server's codes and the answers that are none.
func round7HandAnswers() []step {
	var status, codes, bodies []step
	for _, s := range []struct {
		status string
		exit   int
	}{{"400", 1}, {"401", 3}, {"403", 4}, {"404", 5}, {"409", 6}, {"413", 1}, {"429", 7}, {"500", 8}, {"502", 8}, {"504", 8}} {
		status = append(status, v("").mode("raw "+s.status+" nope").exits(s.exit))
	}
	for _, s := range []struct {
		code string
		exit int
	}{
		{"UNAUTHENTICATED", 3}, {"FORBIDDEN", 4}, {"NOT_FOUND", 5}, {"CONFLICT", 6}, {"RATE_LIMITED", 7}, {"GRAPHQL_VALIDATION_FAILED", 9}, {"INTERNAL_SERVER_ERROR", 8}, {"BAD_USER_INPUT", 1},
	} {
		codes = append(codes, v("").answer(`{"data":null,"errors":[{"message":"boom","extensions":{"code":"`+s.code+`"}}]}`).exits(s.exit).says(s.code, "boom"))
	}
	for _, body := range []string{
		`{"data":{}}`, `{"data":null}`, `{"data":{"version":null}}`, `{"errors":[]}`, `{"data":5}`, "", "<html>", "[1]", `{"errors":"text"}`, `{"errors":["str"]}`,
	} {
		bodies = append(bodies, v("").answer(body).exits(1).prints(""))
	}
	return []step{
		ln("ok: an HTTP status", "version").each(status...),
		ln("ok: a code of the API", "version").each(codes...),
		ln("ok: an answer that is none", "version").each(bodies...),
		ln("ok: no errors in a list of errors", "version").exits(0).prints(`"v1"`+"\n").each(v("").answer(`{"data":{"version":"v1"},"errors":[]}`), v("").answer(`{"data":{"version":"v1"},"errors":null}`)),
		ln("ok: data with errors", "version").answer(`{"data":{"version":"v1"},"errors":[{"message":"warn","extensions":{"code":"W"}}]}`).exits(11).prints(`"v1"`+"\n").says("warn", "W"),
		ln("I76: an error without a message", "version").answer(`{"errors":[{"message":""}]}`).exits(1).says("the server gave an error without a message"),
		ln("ok: an object that is not there", "project get p1").exits(5).each(v("").answer(`{"data":{"project":null}}`), v("").answer(`{"data":{"project":null},"errors":[{"message":"gone","extensions":{"code":"NOT_FOUND"}}]}`)),
		ln("ok: control characters of an answer", "service list -o table").term("in,out,err").answer(`{"data":{"projectBySlug":{"id":"p"}}}`,
			`{"data":{"services":[{"name":"a\u001b[31mred\u0007","env":"DEV","health":"OK","cpu":null,"ports":null},{"name":"tab\tand\nline","env":"DEV","health":"DOWN","cpu":0.5,"ports":[]},{"name":"日本語","env":"PROD","health":"OK","cpu":2,"ports":[8]}]}}`).
			exits(0).never("\x1b", "\x07").shows("tab and line", "日本語"),
		ln("ok: a long name", "service list -o names").answer(`{"data":{"projectBySlug":{"id":"p"}}}`, `{"data":{"services":[{"name":"`+strings.Repeat("x", 300)+`"},{"name":""}]}}`).exits(0),
	}
}
