package hand_test

import (
	"slices"
	"strings"

	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

func steps() []h.Step {
	return slices.Concat(handFindings(), handRuns(), handAnswers())
}

// handFindings are the findings that show in the hosting app.
func handFindings() []h.Step {
	const web = `{"project":"web"}`
	const first = `{"project":"web","cpuHours":`
	log := func(items, next string) string {
		return `{"data":{"logs":{"lines":` + items + `,"next":` + next + `}}}`
	}
	return []h.Step{
		h.Ln("I21: the shell offers the choices of a word", "__complete user roles").Exits(0).Sends().Each(h.V("''").Shows(":4\n").Never("owner"),
			h.V("ada ''").Shows("owner\nadmin\nmember\nguest\n:4\n"), h.V("ada owner ''").Shows("guest\n:4\n"), h.V("--login ada ''")),
		h.Ln("I2: any role that asks", "user roles ada").Each(
			asked(h.V("member guest").Exits(0).Sends(`{"login":"ada","roles":["member","guest"]}`), "owner", "owner member", "member owner")...),
		h.Ln("I3: a default inside a list's item", "port set --service s").Each(
			asked(h.V(`--ports '{"container":80,"protocol":"udp"}'`).Exits(0).Sends(`"protocol":"udp"`), `--ports '{"container":80}'`, `--ports '{"container":80,"protocol":"tcp"}'`)...),
		h.Ln("I6: a wrong number is found before the lookup", "service scale api two").Exits(2).Sends().Says("REPLICAS"),
		h.Ln("I6: so is one that is missing", "service scale api").Exits(2).Sends(),
		h.Ln("I6: a right call looks up", "service scale api 2").Exits(0).Sends(web, `{"projectId":"id-1","replicas":2,"service":"api"}`),
		h.Ln("I9: a format that cannot print the answer", "logout -o names").Exits(2).Sends().Says(`no format "names"`, "json, table, yaml"),
		h.Ln("I9: one that may", "user get ada -o names").Exits(0).Prints("name-1\n").Sends(`{"login":"ada"}`),
		h.Ln("I19: help shows a value's default", "service list --help").Exits(0).Shows(`(default "web")`),
		// Page 3 starts at row 101 whatever else the line asks for.
		h.Ln("I23: a page starts where it starts", "usage --from 2026-12-01 --page 3 --jq '(.rows? // .)[0].cpuHours'").Exits(0).Each(
			h.V("").Prints("101\n").Sends(`{"filter":{"from":"2026-12-01"},"page":3}`), h.V("--all").Prints("101\n"), h.V("--limit 5").Prints("101\n"), h.V("--per-page 10 --all").Prints("21\n")),
		h.Ln("I23: and gives what was asked", "usage --from 2026-12-01 --page 3 --limit 2 --select 'project cpuHours'").Exits(0).Prints(first + "101}\n" + first + "102}\n"),
		h.Ln("I27: a bare group's values", "describe --json service").Exits(0).Shows(`"appFlags":[{"flag":"project","short":"p"`, `"runs":"service list"`),
		h.Ln("I33: an empty page that leads on", "log list api --all --select line --jq 'map(.line)'").Answer(`{"data":{"projectBySlug":{"id":"p"}}}`,
			log(`[{"line":"a"}]`, `"b"`), log("[]", `"c"`), log(`[{"line":"z"}]`, "null")).Exits(0).Prints(`["a","z"]`+"\n").Sends(web, `"limit":100`, `"after":"b"`, `"after":"c"`),
		h.Ln("I80: a change whose answer was lost", "service restart api").Answer(`{"data":{"projectBySlug":{"id":"p"}}}`, "<html>").Exits(1).Sends(web, `"services":["api"]`).Says("(the change was sent and may have run)"),
	}
}

// handRuns are command lines of "Checked and right".
func handRuns() []h.Step {
	const vars = `set-variables --variables '{"key":"A","value":"b"}'`
	const week = `{"limit":5,"projectId":"id-1","since":"2026-12-16T12:00:00Z"}`
	const created = "service create --name api --env dev --image i"
	return []h.Step{
		h.Ln("ok: a value and its lookup", "service list").Exits(0).Each(
			h.V("").Sends(`{"project":"web"}`, `{"projectId":"id-1"}`), h.V("-p shop").Sends(`{"project":"shop"}`, `{"projectId":"id-1"}`), h.V("--project-id p9").Sends(`{"projectId":"p9"}`)),
		h.Ln("ok: a bare group runs its list", "service -p shop -o names").Exits(0).Prints("name-1\nname-2\n"),
		h.Ln("ok: nothing found", "service list -p nowhere").Exits(5).Prints("").Sends(`{"project":"nowhere"}`).Says("no project "),
		h.Ln("ok: a dry run shows the lookup", "service list --dry-run").Exits(0).Sends().Shows(`"lookups"`, "projectBySlug"),
		h.Ln("ok: columns with conditions", "service list -o table").Exits(0).Shows("NAME    ENV   UP   CPU  PORTS\nname-1  DEV   yes  1.5  1,2\nname-2  STAG  no   3    1,2\n"),
		h.Ln("ok: defaults a hook sets", "deploy list").Exits(0).Each(h.V("").Sends("", week), h.V("--since 2026-12-01 --limit 2").Sends("", `{"limit":2,"projectId":"id-1","since":"2026-12-01T00:00:00Z"}`)),
		h.Ln("ok: no word where there is only a flag", "invite ada").Exits(2).Sends(),
		h.Ln("ok: by its flag, with the default a hook sets", "invite --login ada").Exits(0).Each(h.V("").Sends(`{"login":"ada","role":"guest"}`), h.V("--role ADMIN").Sends(`{"login":"ada","role":"admin"}`)),

		h.Ln("ok: a question over a default", "project delete p1").Each(
			h.V("").Exits(0).Sends(`{"id":"p1"}`), h.V("--keep-backups-days 3").Exits(10).Sends(), h.V("--purge").Exits(10).Sends(), h.V("--purge --yes=false").Exits(10).Sends(),
			h.V("--purge --yes").Exits(0).Sends(`{"id":"p1","purge":true}`)),
		h.Ln("ok: its question tells the default", "project delete p1 --purge --dry-run").Exits(0).Sends().Shows(`"confirm":"Delete p1, keep backups 7 days?"`),
		h.Ln("ok: on a terminal", "project delete p1 --purge").Term("in,out,err").Each(
			h.V("").Input("y\n").Exits(0).Sends(`"id":"p1"`), h.V("").Input("p1\n").Exits(10).Sends(), h.V("").Input("\n").Exits(10).Sends(), h.V("--yes").Input("").Exits(0).Sends(`"id":"p1"`)),
		h.Ln("ok: a plain question on a terminal", "deploy rollback d1").Term("in,out,err").Each(
			h.V("").Input("y\n").Exits(0).Sends(`{"deployId":"d1"}`), h.V("").Input("yes\n").Exits(0).Sends(`{"deployId":"d1"}`), h.V("").Input("n\n").Exits(10).Sends(), h.V("").Input("\n").Exits(10).Sends(), h.V("--json").Input("y\n").Exits(10).Sends()),
		h.Ln("ok: a switch that sends a word", vars).Each(
			h.V("").Exits(0).Sends("", `"variables":[{"key":"A","value":"b"}]`), h.V("--replace").Exits(10), h.V("--replace --yes").Exits(0).Sends("", `"mode":"replace"`), h.V("--replace=false").Exits(0).Sends("", `"mode":"merge"`)),
		h.Ln("ok: a switch the other way round", "archive-project p1").Exits(0).Each(h.V("").Sends(`{"id":"p1"}`), h.V("--restore").Sends(`{"archived":false,"id":"p1"}`)),

		h.Ln("ok: a file and a secret in one object", "certificate set --cert «tmp»/cert.txt --key-stdin").File("cert.txt", "one\ntwo\n").Input("«phrase»").Exits(0).
			Sends("", `"tls":{"cert":"one\ntwo\n","key":"«phrase»"}`),
		h.Ln("ok: the certificate's key", "certificate set --cert «tmp»/cert.txt").File("cert.txt", "one\n").Each(
			h.V("").Exits(2).Sends().Says("--key-stdin"), h.V("--key-stdin").Input("\n").Exits(2).Sends(), h.V("--key «phrase»").Echoes().Exits(2).Sends()),
		h.Ln("ok: at the prompt", "certificate set --cert «tmp»/cert.txt").File("cert.txt", "one\n").Term("in,out,err").Input("«phrase»\n").Exits(0).Sends("", `"key":"«phrase»"`),
		h.Ln("ok: a file", "config upload --path a.conf -f «tmp»/a.conf").File("a.conf", "x = 1\n").Exits(0).Sends("", `"content":"x = 1\n"`),
		h.Ln("ok: that is not there", "config upload --path a.conf -f «tmp»/none").Exits(2).Sends(),
		h.Ln("ok: a session's token", "whoami --jq .token").Exits(0).Prints(`"••••••"` + "\n"),
		h.Ln("ok: variables as a file, where only the table masks", "variable list").Reveal().Each(
			h.V("-F dotenv").Exits(0).Prints("HOST=h.example.com\nDOOR=«variable»\n"), h.V("-F shell").Exits(0).Prints("export HOST='h.example.com'\nexport DOOR='«variable»'\n"), h.V("-F table").Exits(0).Shows("KEY   VALUE\nHOST  h.example.com\nDOOR  ••••••\n"), h.V("-F yaml").Exits(2).Sends()),
		h.Ln("ok: in the mask mode", "variable list -F dotenv").With("AGENT").Exits(0).Prints("HOST=h.example.com\nDOOR='••••••'\n"),
		h.Ln("ok: one variable", "variable get DOOR --jq .value").Exits(0).Prints(`"••••••"` + "\n"),
		h.Ln("ok: a condition --select leaves out", "variable list --select 'key value' -F json").Exits(0).With("AGENT").Never("h.example.com"),

		h.Ln("ok: a nested object by its flags", created+" --path /up --cert c --matrix '[[1,2]]' --cpu 0.5").Exits(2).Sends(),
		h.Ln("ok: and what sends it", created+" --path /up --matrix '[[1,2]]' --cpu 0.5 --spec-json @«tmp»/spec.json").File("spec.json", `{"ports":[{"container":80}]}`).Exits(0).
			Sends("", `"spec":{"cpu":0.5,"env":"DEV","healthCheck":{"path":"/up"},"image":"i","matrix":[[1,2]],"name":"api","ports":[{"container":80}]}`),
		h.Ln("ok: a matrix", "health").Exits(0).Prints(`[["OK","DEGRADED"],["OK","DEGRADED"]]` + "\n"),
		h.Ln("ok: unions", "").Exits(0).Each(h.V("project result --slug web --jq .__typename"), h.V("find x --jq 'map(.__typename)'").Prints(`["Service","Project"]`+"\n"), h.V("activity --jq 'map(.__typename)'").Prints(`["Deploy","Alert"]`+"\n")),
		h.Ln("ok: an added command", "service top cpu --n 3 -e 90m --kind RAM --kind cpu").Exits(0).Prints(`{"args":["cpu"],"every":"1h30m0s","kind":["ram","cpu"],"n":3,"project":"web"}` + "\n"),
		h.Ln("ok: what it refuses", "service top").Exits(2).Sends().Each(h.V("cpu"), h.V("cpu --n x"), h.V("cpu --n 1 --kind disk"), h.V("cpu --n 1 -e soon"), h.V("cpu ram --n 1")),
		h.Ln("ok: a hidden command runs", "counters reset").Exits(0).Prints("true\n"),
		h.Ln("ok: and is not listed", "--help").Exits(0).Never("counters"),
		h.Ln("ok: a minus is a flag, unless -- says so", "").Each(h.V("find -3").Exits(2).Sends(), h.V("find -- -3").Exits(0).Sends(`{"text":"-3"}`)),
	}
}

// handAnswers are the server's codes and the answers that are none.
func handAnswers() []h.Step {
	var status, codes, bodies []h.Step
	for _, s := range []struct {
		status string
		exit   int
	}{{"400", 1}, {"401", 3}, {"403", 4}, {"404", 5}, {"409", 6}, {"413", 1}, {"429", 7}, {"500", 8}, {"502", 8}, {"504", 8}} {
		status = append(status, h.V("").Mode("raw "+s.status+" nope").Exits(s.exit))
	}
	for _, s := range []struct {
		code string
		exit int
	}{
		{"UNAUTHENTICATED", 3}, {"FORBIDDEN", 4}, {"NOT_FOUND", 5}, {"CONFLICT", 6}, {"RATE_LIMITED", 7}, {"GRAPHQL_VALIDATION_FAILED", 9}, {"INTERNAL_SERVER_ERROR", 8}, {"BAD_USER_INPUT", 1},
	} {
		codes = append(codes, h.V("").Answer(`{"data":null,"errors":[{"message":"boom","extensions":{"code":"`+s.code+`"}}]}`).Exits(s.exit).Says(s.code, "boom"))
	}
	for _, body := range []string{
		`{"data":{}}`, `{"data":null}`, `{"data":{"version":null}}`, `{"errors":[]}`, `{"data":5}`, "", "<html>", "[1]", `{"errors":"text"}`, `{"errors":["str"]}`,
	} {
		bodies = append(bodies, h.V("").Answer(body).Exits(1).Prints(""))
	}
	return []h.Step{
		h.Ln("ok: an HTTP status", "version").Each(status...),
		h.Ln("ok: a code of the API", "version").Each(codes...),
		h.Ln("ok: an answer that is none", "version").Each(bodies...),
		h.Ln("ok: no errors in a list of errors", "version").Exits(0).Prints(`"v1"`+"\n").Each(h.V("").Answer(`{"data":{"version":"v1"},"errors":[]}`), h.V("").Answer(`{"data":{"version":"v1"},"errors":null}`)),
		h.Ln("ok: data with errors", "version").Answer(`{"data":{"version":"v1"},"errors":[{"message":"warn","extensions":{"code":"W"}}]}`).Exits(11).Prints(`"v1"`+"\n").Says("warn", "W"),
		h.Ln("I76: an error without a message", "version").Answer(`{"errors":[{"message":""}]}`).Exits(1).Says("the server gave an error without a message"),
		h.Ln("ok: an object that is not there", "project get p1").Exits(5).Each(h.V("").Answer(`{"data":{"project":null}}`), h.V("").Answer(`{"data":{"project":null},"errors":[{"message":"gone","extensions":{"code":"NOT_FOUND"}}]}`)),
		h.Ln("ok: control characters of an answer", "service list --select 'name env' -o table").Term("in,out,err").Answer(`{"data":{"projectBySlug":{"id":"p"}}}`,
			`{"data":{"services":[{"name":"a\u001b[31mred\u0007","env":"DEV","health":"OK","cpu":null,"ports":null},{"name":"tab\tand\nline","env":"DEV","health":"DOWN","cpu":0.5,"ports":[]},{"name":"日本語","env":"PROD","health":"OK","cpu":2,"ports":[8]}]}}`).
			Exits(0).Never("\x1b", "\x07").Shows("tab and line", "日本語"),
		h.Ln("ok: a long name", "service list -o names").Answer(`{"data":{"projectBySlug":{"id":"p"}}}`, `{"data":{"services":[`+service(strings.Repeat("x", 300))+`,`+service("")+`]}}`).Exits(0),
	}
}

// service is a row with every field a service must have.
func service(name string) string {
	return `{"id":"s","name":"` + name + `","env":"DEV","image":"i","replicas":1,"health":"OK","ports":[],"project":{"id":"p","slug":"web","name":"Web","team":{"slug":"t","title":"T"},"envs":[],"labels":null,"archived":false,"createdAt":"2026-12-01T10:00:00Z"}}`
}

// asked are lines that ask and send nothing, then one that does not
// ask.
func asked(runs h.Step, asked ...string) []h.Step {
	var steps []h.Step
	for _, line := range asked {
		steps = append(steps, h.V(line).Exits(10).Sends())
	}
	return append(steps, runs)
}
