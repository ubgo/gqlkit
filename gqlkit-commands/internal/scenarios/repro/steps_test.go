package repro_test

import (
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// reproInputs are the findings about how a value reaches a request.
func reproInputs() []h.Step {
	const enum = `api graphql --query 'query($e: Color) { paint(e: $e) }'`
	const week = "2026-12-16T12:00:00Z"
	return []h.Step{
		h.Ln("I42: a list given by its words", "").Exits(0).Each(
			h.V("by 1").Sends(`{"ids":[1]}`), h.V("by 1 2").Sends(`{"ids":[1,2]}`), h.V("by --ids 1").Sends(`{"ids":[1]}`),
			h.V("docs --items [[1,2],[3]]").Sends(`{"items":[[1,2],[3]]}`), h.V("docs --items [[1,2]]").Sends(`{"items":[[1,2]]}`), h.V("matrix --rows [[1,2],[3]]").Sends(`{"rows":[[1,2],[3]]}`), h.V("matrix --rows [[1,2]]").Sends(`{"rows":[[1,2]]}`)),
		h.Ln("I43: an enum by its flag", "paint --e").Each(h.V("red").Exits(0).Sends(`{"e":"RED"}`), h.V("nope").Exits(2).Sends()),
		h.Ln("I43: and in a document of one's own", enum+" --var").Each(h.V("e=RED").Exits(0).Sends(`{"e":"RED"}`), h.V("e=red").Exits(0).Sends(`{"e":"RED"}`), h.V("e=nope").Exits(2).Sends()),
		h.Ln("I43: scalars with a kind", "").Exits(0).Each(
			h.V("log --since 7d --n 007").Sends(`{"n":7,"since":"` + week + `"}`)),
		h.Ln("I46: a Go SDK's types in a call", "go-types").Exits(0).Each(
			h.V("enum").Sends(`{"role":"ADMIN"}`), h.V("pointer").Sends(`{"n":5}`), h.V("struct").Sends(`{"in":{"title":"a"}}`), h.V("named-text").Sends(`{"text":"ADMIN"}`)),
		h.Ln("I48: flags before the command's words", "").Exits(0).Each(
			h.V("-o table widget list").Sends("null").Shows("ID\nid-1\n"), h.V("--jq . widget list").Sends("null"), h.V("widget --json get --id 1").Sends(`{"id":"1"}`)),
		h.Ln("I48: noted difference: a switch of the runner before the first word", "").Exits(2).Sends().Each(h.V("--json widget list"), h.V("--dry-run widget get --id 1")),
		h.Ln("I48: one no command has", "").Exits(2).Sends().Each(h.V("--nope widget list").Says("unknown command"), h.V("widget --nope get --id 1").Says("unknown flag: --nope"), h.V("widget list --nope").Says("unknown flag: --nope")),
	}
}

func reproSteps() []h.Step {
	const page = `{"data":{"orders":{"edges":[{"node":{"id":"1","number":1},"cursor":"a"}],"pageInfo":{"hasNextPage":false,"endCursor":"a"}}}}`
	// The same secret in each Go type: nothing shows it, and the server gets it.
	var dry, sent []h.Step
	for _, way := range []string{"struct", "text", "title", "json"} {
		dry = append(dry, h.V(way+" --dry-run").Sends().Exits(0).Shows("[redacted]"))
		sent = append(sent, h.V(way).Mode("quote").Exits(1).Sends("«pin»").Says("[redacted]"))
	}
	return []h.Step{
		h.Ln("I1: a field with a default is not required", "insert --email e --constraint pk").Exits(0).Sends(`{"email":"e","on_conflict":{"constraint":"pk"}}`),
		h.Ln("I1: in help", "insert --help").Exits(0).Never("one of email|name; required"),
		h.Ln("I2: any result that is true", "set-roles --login l").Each(
			asked(h.V("--roles member").Exits(0).Sends(`{"login":"l","roles":["member"]}`), "--roles owner", "--roles owner --roles member", "--roles member --roles owner")...),
		h.Ln("I3: a default two objects deep", "create").Each(
			asked(h.V(`--input-json '{"price":{"amount":"1","currency":"EUR"}}'`).Exits(0).Sends(`"currency":"EUR"`), `--input-json '{"price":{"amount":"1"}}'`, `--input-json '{"price":{"amount":"1","currency":"USD"}}'`)...),
		h.Ln("I3: in a list's item", "ports").Each(
			asked(h.V(`--p '{"n":80,"proto":"udp"}'`).Exits(0).Sends(`{"p":[{"n":80,"proto":"udp"}]}`), `--p '{"n":80}'`)...),
		h.Ln("I3: an argument whose default is []", "purge").Each(h.V("").Exits(10).Sends(), h.V("--ids a").Exits(0).Sends(`{"ids":["a"]}`)),
		// The server sends 3, not 3.0: the field is a Float all the same.
		h.Ln("I4: a whole number in a Float field", "probes -o line").Answer(`{"data":{"probes":[{"id":"a","cpu":3},{"id":"b","cpu":0.5}]}}`).Exits(0).Prints("a 3.00 busy\nb 0.50\n"),
		h.Ln("I6: what is wrong is found before the lookup", "scale --env DEV").Each(h.V("--replicas x").Exits(2).Sends(), h.V("").Exits(2).Sends()),
		h.Ln("I6: also a wrong enum", "scale --env nope --replicas 1").Exits(2).Sends(),
		h.Ln("I6: a right call looks up", "scale --env DEV --replicas 2").Exits(0).Sends("null", `{"env":"DEV","projectId":"id-1","replicas":2}`),
		// The hook runs for the lookup too, since its globs name it.
		h.Ln("I7: a hook's default is what the flag reads", "label").Each(
			h.V("").Exits(0).Sends(`{"h":["OK","DOWN"],"labels":{"by":"cli"},"m":[[1,2]]}`), h.V(`--m '[1,2]'`).Exits(0).Sends(`"m":[[1],[2]]`), h.V(`--labels '{"by":"cli"}' --m '[[1,2]]' --h OK,DOWN`).Exits(0).Sends(`{"h":["OK","DOWN"],"labels":{"by":"cli"},"m":[[1,2]]}`)),
		h.Ln("I15: --select on a page whose items are jq", "orders").Answer(page).Exits(0).Each(
			h.V("--all").Prints(`{"id":"1","number":1}`+"\n"), h.V("--all --select number").Prints(`{"number":1}`+"\n"), h.V("--select number").Shows(`"number":1`)),
		h.Ln("I17: a question over the schema's default", "deploy").Each(
			h.V("--dry-run").Exits(0).Sends().Shows(`"confirm":"Deploy to PROD?"`), h.V("").Exits(10).Sends(), h.V("--yes").Exits(0).Sends("null"), h.V("--env PROD --yes").Exits(0).Sends(`{"env":"PROD"}`), h.V("--env dev").Exits(0).Sends(`{"env":"dev"}`)),
		h.Ln("I20: an answer with no field to ask for", "admin").Answer(`{"data":{"admin":{"__typename":"Admin"}}}`).Exits(0).Shows("Admin"),
		h.Ln("I21: a list of lists of an enum", "grid").Each(h.V("--help").Exits(0).Shows("the whole list as JSON"), h.V(`--cells '[["NOPE"]]'`).Exits(2).Sends(), h.V(`--cells '[["high"]]'`).Exits(0).Sends(`{"cells":[["HIGH"]]}`)),
		h.Ln("I21: as describe says it", "describe --json grid").Exits(0).Shows(`"LOW","HIGH"`),
		h.Ln("I22: two values that differ in case", "set").Exits(0).Each(
			h.V("--level LOW").Sends(`{"level":"LOW"}`), h.V("--level low").Sends(`{"level":"low"}`), h.V(`--level low --i-json '{"level":"LOW"}'`).Sends(`{"i":{"level":"LOW"},"level":"low"}`)),
		h.Ln("I22: one that is neither", "set --level Low").Exits(2).Sends(),
		h.Ln("I23: a page starts where it starts", "usage --page 3").Answer(`{"data":{"usage":{"rows":[1,2,3,4,5],"pages":3}}}`).Exits(0).Each(h.V("--limit 5").Sends(`{"page":3}`), h.V("--all").Sends(`{"page":3}`)),
		h.Ln("I25: a word in backquotes is no flag's value", "find --help").Exits(0).Never("--old archived", "--query status"),
		h.Ln("I26: a selection with its braces", "thing --select").Each(h.V("'{ id }'").Exits(2).Sends().Says("without outer braces"), h.V("id").Exits(0).Prints(`{"id":"id-1"}`+"\n")),
		h.Ln("I27: a bare group's values", "").Exits(0).Each(h.V("describe --json service").Shows(`"appFlags":[{"flag":"project"`), h.V("service --help").Shows("--project")),
		reproFlags("I29: the flags of a command in Go are checked", "sweep"),
		h.Ln("I30: a list as long as MaxItems is whole", "rows").On(atMostFour).Each(
			h.V("--all --jq length").Mode("rows 4").Exits(0).Prints("4\n"), h.V("--all --jq length").Mode("rows 5").Exits(11).Prints("4\n").Says("paging_capped")),
		h.Ln("I33: an empty page that leads on", "lines --all --jq 'map(.id)'").Exits(0).Prints(`["1","3"]`+"\n").Answer(
			`{"data":{"lines":{"items":[{"id":"1"}],"next":"b"}}}`, `{"data":{"lines":{"items":[],"next":"c"}}}`, `{"data":{"lines":{"items":[{"id":"3"}],"next":null}}}`),
		h.Ln("I38: a key that is no plain name", "report").Exits(0).Each(
			h.V("cpu -o table").Prints("CPU  OK\n7    2\n"), h.V("cpu-usage -o table").Shows("CPU", "7"), h.V("app/name -o table").Shows("7"), h.V("p.95 -o table").Shows("7"), h.V("a.b -o table").Shows("7"), h.V("cpu-usage").Prints(`[{"cpu-usage":7,"ok":2}]`+"\n")),
		h.Ln("I39: a secret as an object's key", "uses").Exits(0).Prints(`{"last":"••••••"}` + "\n" + `{"••••••":3}` + "\n"),
		h.Ln("I39: in the mask mode, as YAML", "uses -o yaml").With("AGENT").Exits(0).Shows("••••••: 3"),
		h.Ln("I47: a secret in any Go type, in a dry run", "keep-pin").Each(dry...),
		h.Ln("I47: in an error that quotes it", "keep-pin").Each(sent...),
		h.Ln("I40: a nil slice is an empty list", "late").Exits(0).Prints("[]\n" + `{"late":[]}` + "\n[]\n"),
		h.Ln("I49: the app's own flag rules", "sign-in").Each(
			h.V("").Exits(2).Says("team", `"usage"`), h.V("--team t --web --code").Exits(2).Says(`"usage"`, "web", "code"), h.V("--team t --web").Exits(0)),
		h.Ln("I49: a flag every command needs", "thing").On(inOrg).Each(h.V("").Exits(2).Sends().Says("org"), h.V("--org a").Exits(0).Sends("null")),
	}
}

// reproFlags are the runs of a command with a handler's flags: what
// they break ends before the handler and before anything is sent.
func reproFlags(note, name string) h.Step {
	return h.Ln(note, name+" --id 1").Each(
		h.V("").Exits(2).Sends().Never("reason="), h.V("--reason r --scope nope").Exits(2).Sends().Never("reason="), h.V("--reason r --keep abc").Exits(2).Sends(), h.V("--reason r --age 5x").Exits(2).Sends(),
		h.V("--reason r --scope CACHE --keep 3 --age 5m").Exits(0).Sends(`{"id":"1"}`).Says(`reason="r" keep=3 age=5m0s scope="cache"`))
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
