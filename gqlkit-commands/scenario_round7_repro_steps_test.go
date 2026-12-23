package commands

import (
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// round7ReproProbes are settings generation refuses, and the message says
// why, or takes. A default that is not UTF-8 (I7) has no line: it is still
// taken, and sent as another text.
func round7ReproProbes() []scenProbe {
	def := func(field, arg string, value any) []commandgen.Option {
		return []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error { m.Field(field).Arg(arg).Default = value; return nil })}
	}
	hook := func(f func(m *commandgen.Model) error) []commandgen.Option {
		return []commandgen.Option{commandgen.Hook(f)}
	}
	return []scenProbe{
		{note: "I7: a default that is broken JSON", opts: def("label", "labels", `{"by":`), fails: "labels"},
		{note: "I22: a default that could be two enum values", opts: def("set", "level", "Low"), fails: "not one of its choices"},
		{note: "I9: a format no answer of the app has", opts: hook(func(m *commandgen.Model) error {
			m.Field("logout").Output = &commandspec.CommandOutput{Define: map[string]*commandspec.Format{"names": {Kind: commandspec.FormatLines, Path: ".name // .id"}}}
			return nil
		}), fails: "names"},
		{note: "I15: m.Select on a page whose items are jq", opts: hook(func(m *commandgen.Model) error { return m.Select(m.Field("orders"), "number") }), builds: true},
		{note: "I16: a list of objects in a question", opts: hook(func(m *commandgen.Model) error {
			m.Field("ports").Confirm = &commandspec.Confirm{Message: "Open {p.n}?"}
			return nil
		}), fails: "p.n"},
		{note: "I19: a default a required ID refuses", opts: hook(func(m *commandgen.Model) error {
			m.Values["project"].Default = commandspec.Ptr("")
			return nil
		}), fails: "project"},
		{note: "I31: a command named completion", opts: hook(func(m *commandgen.Model) error { return m.Rename("thing", "completion") }), fails: "completion"},
	}
}

// round7ReproInputs are the findings about how a value reaches a request.
func round7ReproInputs() []step {
	const enum, own, inside = `api graphql --query 'query($e: Color) { paint(e: $e) }'`, `api graphql --query 'query($s: Dt, $n: Big) { log(since: $s, n: $n) }'`, `api graphql --query 'query($i: Entry) { log(in: $i) }'`
	const week = "2026-12-16T12:00:00Z"
	return []step{
		// A default sends the object on every run, so its other field is needed.
		ln("I41: a field every run needs", "save").each(v("--help").exits(0).shows("(required)").never("required when"), v("").exits(2).sends(), v("--title t").exits(0).sends(`{"input":{"size":5,"title":"t"}}`)),
		ln("I41: in describe", "describe --json save").exits(0).shows(`"required":true`).never("requiredWhen"),
		ln("I42: a list given by its words", "").exits(0).each(
			v("by 1").sends(`{"ids":[1]}`), v("by 1 2").sends(`{"ids":[1,2]}`), v("by --ids 1").sends(`{"ids":[1]}`),
			v("docs [1,2]").sends(`{"items":[[1,2]]}`), v("docs --items [1,2]").sends(`{"items":[[1,2]]}`), v("matrix [1,2]").sends(`{"rows":[[1,2]]}`), v("matrix --rows [1,2]").sends(`{"rows":[[1,2]]}`)),
		ln("I43: an enum by its flag", "paint --e").each(v("red").exits(0).sends(`{"e":"RED"}`), v("nope").exits(2).sends()),
		ln("I43: and in a document of one's own", enum+" --var").each(v("e=red").exits(0).sends(`{"e":"RED"}`), v("e=nope").exits(2).sends(), v("e=5").exits(2).sends()),
		ln("I43: scalars with a kind", "").exits(0).each(
			v("log --since 7d --n 007").sends(`{"n":7,"since":"`+week+`"}`), v(own+" --var s=7d --var n=007").sends(`{"n":7,"s":"`+week+`"}`), v(inside+` --var 'i={"v":"7d"}'`).sends(`{"i":{"v":"`+week+`"}}`)),
		ln("I45: one answer's bytes as the next call's list", "tidy").answer(`{"data":{"old":[11,12]}}`, `{"data":{"archive":1}}`, `{"data":{"tag":1}}`).exits(0).sends("null", `{"ids":[11,12]}`, `{"ids":["11","12"]}`),
		ln("I46: a Go SDK's types in a call", "go-types").exits(0).each(
			v("named").sends(`{"role":"ADMIN"}`), v("pointer").sends(`{"n":5}`), v("struct").sends(`{"in":{"title":"a"}}`), v("map-of-text").sends(`{"in":{"title":"a"}}`), v("named-text").sends(`{"text":"ADMIN"}`)),
		ln("I46: what is still refused", "go-types").exits(2).sends().each(v("wrong"), v("bytes")),
		ln("I48: flags before the command's words", "").exits(0).each(
			v("--json widget list").sends("null"), v("-o table widget list").sends("null").shows("ID\nid-1\n"), v("--jq . widget list").sends("null"), v("--dry-run widget get --id 1").sends().shows(`"operation":"widget"`),
			v("widget --json get --id 1").sends(`{"id":"1"}`)),
		ln("I48: one no command has", "").exits(2).sends().says("unknown flag: --nope").each(v("--nope widget list"), v("widget --nope get --id 1"), v("widget list --nope")),
	}
}

func round7ReproSteps() []step {
	hooked := func(before bool, name string) func(l *commandspec.List) {
		return func(l *commandspec.List) {
			ref := commandspec.HookRef{Hook: name, Commands: []string{"rows"}}
			if l.Paging.PageSize = 2; before {
				l.Hooks.Before = append(l.Hooks.Before, ref)
				return
			}
			l.Hooks.After = append(l.Hooks.After, ref)
		}
	}
	const page = `{"data":{"orders":{"edges":[{"node":{"id":"1","number":1},"cursor":"a"}],"pageInfo":{"hasNextPage":false,"endCursor":"a"}}}}`
	// The same secret in each Go type: nothing shows it, and the server gets it.
	var dry, sent []step
	for _, way := range []string{"map", "struct", "pointer", "map-of-text", "raw", "text", "text-ptr", "named", "call-struct"} {
		dry = append(dry, v(way+" --dry-run").sends().exits(0).shows("[redacted]"))
		sent = append(sent, v(way).mode("quote").exits(1).sends("«pin»").says("audit: ", "[redacted]", "(not shown)"))
	}
	return []step{
		ln("I1: a field with a default is not required", "insert --email e --constraint pk").exits(0).sends(`{"email":"e","on_conflict":{"constraint":"pk"}}`),
		ln("I1: in help", "insert --help").exits(0).never("one of email|name; required"),
		ln("I2: any result that is true", "set-roles --login l").edited(round7Asks("set-roles", commandspec.Confirm{When: `.roles[] == "owner"`})).each(
			v("--roles owner").exits(10).sends(), v("--roles owner --roles member").exits(10).sends(), v("--roles member --roles owner").exits(10).sends(), v("--roles member").exits(0).sends(`{"login":"l","roles":["member"]}`)),
		ln("I3: a default two objects deep", "create").edited(round7Asks("create", commandspec.Confirm{When: `.input.price.currency == "USD"`})).each(
			v(`--input-json '{"price":{"amount":"1"}}'`).exits(10).sends(), v(`--input-json '{"price":{"amount":"1","currency":"USD"}}'`).exits(10).sends(), v(`--input-json '{"price":{"amount":"1","currency":"EUR"}}'`).exits(0).sends(`"currency":"EUR"`)),
		ln("I3: in a list's item", "ports").edited(round7Asks("ports", commandspec.Confirm{When: `any(.p[]; .proto == "tcp")`})).each(
			v(`--p '{"n":80}'`).exits(10).sends(), v(`--p '{"n":80,"proto":"udp"}'`).exits(0).sends(`{"p":[{"n":80,"proto":"udp"}]}`)),
		ln("I3: an argument whose default is []", "purge").edited(round7Asks("purge", commandspec.Confirm{When: `.ids == []`})).each(v("").exits(10).sends(), v("--ids a").exits(0).sends(`{"ids":["a"]}`)),
		// The server sends 3, not 3.0: the field is a Float all the same.
		ln("I4: a whole number in a Float field", "probes -o line").answer(`{"data":{"probes":[{"id":"a","cpu":3},{"id":"b","cpu":0.5}]}}`).exits(0).prints("a 3.00 busy\nb 0.50\n"),
		ln("I6: what is wrong is found before the lookup", "scale --env DEV").each(v("--replicas x").exits(2).sends(), v("").exits(2).sends()),
		ln("I6: also a wrong enum", "scale --env nope --replicas 1").exits(2).sends(),
		ln("I6: a right call looks up", "scale --env DEV --replicas 2").exits(0).sends("null", `{"env":"DEV","projectId":"id-1","replicas":2}`),
		// The hook runs for the lookup too, since its globs name it.
		ln("I34: a hook that names the lookups", "scale --env DEV --replicas 2").exits(0).says("trace: lookup", "trace: scale"),
		ln("I34: and one that keeps off them", "scale --env DEV --replicas 2").edited(func(l *commandspec.List) { l.Hooks.Before[1].Commands = []string{"*", "!lookup"} }).exits(0).says("trace: scale"),
		ln("I7: a hook's default is what the flag reads", "label").each(
			v("").exits(0).sends(`{"h":["OK","DOWN"],"labels":{"by":"cli"},"m":[[1,2]]}`), v(`--m '[[1,2]]'`).exits(2).sends(), v(`--labels '{"by":"cli"}' --m '[1,2]' --h OK,DOWN`).exits(0).sends(`{"h":["OK","DOWN"],"labels":{"by":"cli"},"m":[[1,2]]}`)),
		ln("I10: a key that is jq", "settings -o env").answer(`{"data":{"settings":[{"env":"dev","key":"A"}]}}`).exits(0).prints("P_A=dev\n"),
		ln("I15: --select on a page whose items are jq", "orders").answer(page).exits(0).each(
			v("--all").prints(`{"id":"1","number":1}`+"\n"), v("--all --select number").prints(`{"number":1}`+"\n"), v("--select number").shows(`"number":1`)),
		ln("I17: a question over the schema's default", "deploy").each(
			v("--dry-run").exits(0).sends().shows(`"confirm":"Deploy to PROD?"`), v("").exits(10).sends(), v("--confirm PROD").exits(0).sends("null"), v("--env PROD --confirm PROD").exits(0).sends(`{"env":"PROD"}`), v("--env dev").exits(0).sends(`{"env":"dev"}`)),
		ln("I37: an enum typed back as it was given", "release --env prod").each(
			v("--confirm prod").exits(0).sends(`{"env":"PROD"}`), v("--confirm PROD").exits(0).sends(`{"env":"PROD"}`), v("--confirm dev").exits(10).sends()),
		ln("I20: an answer with no field to ask for", "admin").answer(`{"data":{"admin":{"__typename":"Admin"}}}`).exits(0).shows("Admin"),
		ln("I21: a list of lists of an enum", "grid").each(v("--help").exits(0).shows("each value one of LOW|HIGH"), v(`--cells '["NOPE"]'`).exits(2).sends(), v(`--cells '["high"]'`).exits(0).sends(`{"cells":[["HIGH"]]}`)),
		ln("I21: as describe says it", "describe --json grid").exits(0).shows(`"LOW","HIGH"`),
		ln("I22: two values that differ in case", "set").exits(0).each(
			v("--level LOW").sends(`{"level":"LOW"}`), v("--level low").sends(`{"level":"low"}`), v(`--level low --i-json '{"level":"LOW"}'`).sends(`{"i":{"level":"LOW"},"level":"low"}`)),
		ln("I22: one that is neither", "set --level Low").exits(2).sends(),
		ln("I23: a page starts where it starts", "usage --page 3").answer(`{"data":{"usage":{"rows":[1,2,3,4,5],"pages":3}}}`).exits(0).each(v("--limit 5").sends(`{"page":3}`), v("--all").sends(`{"page":3}`)),
		ln("I24: JSON the app wants indented", "thing").edited(func(l *commandspec.List) { l.Output.Pretty = commandspec.PrettyAlways }).exits(0).each(
			v("").prints("{\n  \"id\": \"id-1\"\n}\n"), v("--json").prints(`{"id":"id-1"}`+"\n"), v("-o json --json").prints(`{"id":"id-1"}`+"\n")),
		ln("I25: a word in backquotes is no flag's value", "find --help").exits(0).never("--old archived", "--query status"),
		ln("I26: a selection with its braces", "thing --select").each(v("'{ id }'").exits(2).sends().says("leave out the outer braces"), v("id").exits(0).prints(`{"id":"id-1"}`+"\n")),
		ln("I27: a bare group's values", "").exits(0).each(v("describe --json service").shows(`"values":[{"name":"project"`), v("service --help").shows("--project")),
		ln("I19: a value's default in describe", "describe --json services").exits(0).shows(`"default":"web"`),
		ln("I28: a variable the hook takes out", "drop --id 1 --force").exits(0).each(v("").sends(`{"id":"1"}`), v(`--title a --input-json '{"force":true}'`).sends(`{"id":"1","input":{"title":"a"}}`)),
		round7ReproFlags("I29: a wrap's flags are checked", "sweep"), round7ReproFlags("I29: as a replaced command's are", "clear"),
		ln("I30: a list as long as MaxItems is whole", "rows").edited(func(l *commandspec.List) { l.Paging.PageSize, l.Paging.MaxItems = 2, 4 }).each(
			v("--all --jq length").mode("rows 4").exits(0).prints("4\n"), v("--all --jq length").mode("rows 5").exits(11).prints("4\n").says("paging_capped")),
		ln("I32: an after hook that drops a row ends nothing", "rows --all --jq 'map(.id)'").edited(hooked(false, "visible")).registered(round7Visible).exits(0).each(v("").prints("[0,2,3,4,5,6]\n"), v("--limit 5").prints("[0,2,3,4,5]\n")),
		ln("I32: nor a before hook that asks for less", "rows --all --jq 'map(.id)'").edited(hooked(true, "small")).registered(round7Small).exits(0).prints("[0,1,2,3,4,5,6]\n"),
		ln("I33: an empty page that leads on", "lines --all --jq 'map(.id)'").exits(0).prints(`["1","3"]`+"\n").answer(
			`{"data":{"lines":{"items":[{"id":"1"}],"next":"b"}}}`, `{"data":{"lines":{"items":[],"next":"c"}}}`, `{"data":{"lines":{"items":[{"id":"3"}],"next":null}}}`),
		ln("I38: a key that is no plain name", "report").exits(0).each(
			v("cpu -o table").prints("CPU  OK\n7    2\n"), v("cpu-usage -o table").shows("CPU", "7"), v("app/name -o table").shows("7"), v("p.95 -o table").shows("7"), v("a.b -o table").shows("7"), v("cpu-usage").prints(`[{"cpu-usage":7,"ok":2}]`+"\n")),
		ln("I39: a secret as an object's key", "uses").exits(0).prints(`{"last":"••••••"}` + "\n" + `{"other":1,"••••••":3}` + "\n"),
		ln("I39: in the mask mode, as YAML", "uses -o yaml").with("AGENT").exits(0).shows("••••••: 3"),
		ln("I47: a secret in any Go type, in a dry run", "keep-pin").each(dry...),
		ln("I47: in a hook and in an error that quotes it", "keep-pin").each(sent...),
		ln("I74: a secret field a hook copies into another", "store --in-pin-stdin").input("«pin»").with("COPY").exits(0).sends(`{"in":{"pin":"«pin»","title":"«pin»"}}`).says("[redacted]"),
		ln("I74: in what a handler builds", "keep-pin struct").with("COPY").exits(0).sends(`"title":"«pin»"`),
		ln("I40: a nil slice is an empty list", "late").exits(0).prints("[]\n" + `{"late":[]}` + "\n[]\n"),
		ln("I49: the app's own flag rules", "sign-in").each(
			v("").exits(2).says("team", `"usage"`), v("--team t --web --code").exits(2).says(`"usage"`, "web", "code"), v("--team t --web").exits(0)),
		ln("I49: a flag every command needs", "thing").rooted(round7ReproOrg).each(v("").exits(2).sends().says("org"), v("--org a").exits(0).sends("null")),
	}
}
