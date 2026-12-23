package commands

import (
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// round6BenchFindings are tester A's findings that a run shows.
func round6BenchFindings() []step {
	const week = `"at":"2026-12-16T12:00:00Z"`
	mask := `"••••••"`
	return []step{
		ln("H1: the condition reads its argument", "vessel delete --id 1 --force").exits(10).sends(),
		ln("H1: and lets the rest go", "vessel delete --id 1").exits(0).sends(`{"id":"1"}`),

		ln("H2: the app's default is read as the flag is", "vessel move --vessel-id 1 --berth-id 2").exits(0).sends(week),
		ln("H2: the same by the flag", "vessel move --vessel-id 1 --berth-id 2 --at 7d").exits(0).sends(week),
		ln("H2: an enum's default", "vessel list --jq .totalCount").exits(0).each(v("").sends(`{"state":"MOORED"}`), v("--state moored").sends(`{"state":"MOORED"}`)),
		ln("H2: what the flag refuses", "vessel list --state ZORK").exits(2).sends(),

		ln("H3: choices of a whole number", "func get").each(
			v("--range 9").exits(2).sends().says("1", "2"), v("--range 2").exits(0).sends(`{"range":2}`), v("--range 02").exits(0).sends(`{"range":2}`)),
		ln("H3: of a time", "weather get").each(v("--at 2026-01-02").exits(2).sends(), v("--at 2026-01-01").exits(0).sends(`{"at":"2026-01-01T00:00:00Z"}`)),
		ln("H3: from a handler", `x call 'func get' '{"range":9}'`).exits(2).sends(),

		ln("H4: the columns print", "vessel list -o table").exits(0).shows("ID  LABEL\nv1  Möwe 1\n"),
		ln("H4: a column the answer lacks is no blank", "vessel list -o table").edited(func(l *commandspec.List) {
			c := l.Command("vessel list")
			c.Output.Columns = append(c.Output.Columns, commandspec.Columns("zork")...)
		}).exits(2).sends().says("it reads .zork"),

		ln("H5: a secret list on a terminal", "scrap-vessels --ids 1").term("in,out,err").exits(0).sends(`{"ids":["1"]}`).shows("••••••"),
		ln("H5: as a table, in a pipe", "scrap-vessels --ids 1 --ids 2 -o table").exits(0).shows("••••••\n••••••\n"),
		ln("H5: as JSON", "scrap-vessels --ids 1").exits(0).prints("[" + mask + "]\n"),
		ln("H5: a query", "boarding-pass list -o table").exits(0).shows("••••••"),

		ln("H6: 40 calls that need one lookup", "x 'at once call'").exits(0).sends(append([]string{"null"}, slices.Repeat([]string{`{"harborId":"m1"}`}, 40)...)...),
		ln("H6: one value", "x 'at once value'").exits(0).sends("null"),
		ln("H6: queries", "x 'at once query'").exits(0).sends(slices.Repeat([]string{"null"}, 40)...),
		ln("H6: prints", "x 'at once print'").exits(0).prints(strings.Repeat("\"line\"\n", 40)).sends(),

		ln("H7: no content is no answer", "vessel delete --id 1").mode("raw 204 ").exits(1).prints("").says("api_error"),
		ln("H7: of a list", "scrap-vessels --ids 1").mode("raw 204 ").exits(1).prints("").says("api_error"),
		ln("H7: null for a Boolean!", "vessel delete --id 1").answer(round5Data("deleteVessel", "null")).exits(1).prints("").says("api_error"),
		ln("H7: a sender that forgot the data", "vessel delete --id 1").exits(1).prints("").says("api_error").each(
			v("").answer(`{"data":null}`), v("").answer("{}"), v("").answer(`{"data":{}}`)),
		ln("H7: an empty Response", "vessel delete --id 1").env("SEND", "empty").exits(1).prints("").says("api_error"),
		ln("H7: null data", "vessel delete --id 1").env("SEND", "null").exits(1).prints("").says("api_error"),
		ln("H7: null for the field", "vessel delete --id 1").env("SEND", "null field").exits(1).prints("").says("api_error"),

		ln("H8: a wrapper's own result prints", "vessel get --id 1").env("WRAP", "own").exits(0).prints(`{"id":"mine","pin":` + mask + "}\n").sends(),
		ln("H8: one it changed too", "vessel get --id 1").env("WRAP", "changed").exits(0).prints(`{"id":"mine","pin":` + mask + "}\n"),
		ln("H8: through --jq", "vessel get --id 1 --jq .id").env("WRAP", "changed").exits(0).prints(`"mine"` + "\n"),
		ln("H8: an empty one is a mistake", "vessel get --id 1").env("WRAP", "empty").exits(1).prints("").says("internal"),
		ln("H8: a handler's", "x 'own result'").exits(0).prints(`{"pin":` + mask + `,"a":1}` + "\n"),

		ln("H9: a value that fills a list, cut at commas", "scrap-vessels --ids c,d").exits(0).sends(`{"ids":["c","d"]}`),
		ln("H9: and given twice", "scrap-vessels --ids c --ids d").exits(0).sends(`{"ids":["c","d"]}`),

		ln("H12: an added command asks", "nuke").exits(10).prints("").sends(),
		ln("H12: and runs once it is answered", "nuke --yes").exits(0).prints("handler ran\n"),
		ln("H12: on a terminal", "nuke").term("in,out,err").each(v("").input("y\n").exits(0).shows("handler ran"), v("").input("n\n").exits(10).never("handler ran")),
		ln("H12: as describe says", "describe --json nuke").exits(0).shows(`"asks":"always"`),

		ln("H14: an app command that takes a group's name", "vessel get --id 1").rooted(func(root *cobra.Command) {
			root.AddCommand(&cobra.Command{Use: "boat", Aliases: []string{"vessel"}, Run: func(*cobra.Command, []string) {}})
		}).exits(-1).sends().says("boat", "vessel"),

		ln("H22: a nil handler", "x anything").env("NIL", "handler").exits(1).sends().says("registered as nil", "x"),
		ln("H22: a nil renderer, before the change is sent", "vessel delete --id 1 -o g").env("NIL", "format").exits(1).sends().says("registered as nil", "format g"),
		ln("H22: a nil *Error is no error", "x 'nil error'").exits(0).sends(),
		ln("H22: joined with none", "x 'nil error after a print'").exits(0).prints(`"printed"` + "\n"),

		ln("H28: a value nothing gives", "asset get").exits(2).sends().says("bare is not set").never("give it with \""),
	}
}

// round6BenchRuns are the runs of "Checked and right" that need the bench.
func round6BenchRuns() []step {
	del := "vessel delete --id 1"
	call := func(name, vars string) step { return v("'" + name + "' '" + vars + "'") }
	plain := func(l *commandspec.List) {
		l.Command("vessel delete").Confirm = &commandspec.Confirm{Message: "Delete {id}?"}
	}
	when := func(jq string) func(l *commandspec.List) {
		return func(l *commandspec.List) { l.Command("scrap-vessels").Confirm = &commandspec.Confirm{When: jq} }
	}
	send := func(name string, exit int, says ...string) step {
		return ln("ok: a sender's answer: "+name, del).env("SEND", name).exits(exit).says(says...)
	}
	value := func(name string, exit int, says ...string) step {
		return ln("ok: a value's source: "+name, "setting list").env("VALUE", name).exits(exit).says(says...)
	}
	terminal := ln("ok: the answers of a terminal", del).edited(plain).term("in,out,err")
	for _, yes := range []string{"y\n", "yes\n", "Y"} {
		terminal.over = append(terminal.over, v("").input(yes).exits(0).sends(`{"id":"1"}`))
	}
	terminal.over = append(terminal.over, v("").input("n\n").exits(10).sends(), v("").input("\n").exits(10).sends())
	return []step{
		terminal,
		ln("ok: the end of input", del).edited(plain).term("in,out,err").exits(10).sends(),
		ln("ok: without --yes the way out is a terminal", del).edited(func(l *commandspec.List) {
			plain(l)
			l.Command("vessel delete").NoFlags = []string{commandspec.FlagYes}
		}).exits(10).sends().says("run it on a terminal"),
		ln("ok: a condition over an argument left out", "scrap-vessels --ids 1").edited(when(".reason | length > 3")).each(v("").exits(0).sends(`{"ids":["1"]}`), v("--reason long1").exits(10).sends()),
		ln("ok: a condition that fails", "scrap-vessels --ids 1").edited(when(`error("x")`)).exits(1).sends().says("internal"),

		ln("ok: Ctx.Call of what is not there", "x call").exits(1).sends().says("internal").each(call("zork", "{}"), call("vessel get", `{"idd":1}`)),
		ln("ok: Ctx.Call with a wrong value", "x call").exits(2).sends().each(call("vessel get", "{}"), call("vessel get", `{"id":null}`), call("func get", `{"range":1.5}`), call("func get", `{"range":"1.5"}`)),
		ln("ok: Ctx.Call reads as a flag does", "x call").exits(0).each(
			call("func get", `{"range":"02"}`).sends(`{"range":2}`), call("case get", `{"case":"CLOSED"}`).sends(`{"case":"closed"}`),
			call("count get", `{"min":12345678901234567890}`).sends(`{"min":12345678901234567890}`).prints("12345678901234567890\n"), call("meta set", `{"id":1,"meta":{"a":1.10}}`).sends(`{"id":"1","meta":{"a":1.10}}`).prints(`{"a":1.10}`+"\n")),
		ln("ok: a Go float that is whole", "x float").exits(0).sends(`{"range":1}`),
		ln("ok: Go times", "x times").exits(0).sends(`{"at":"2026-01-01T00:00:00Z","days":["2026-01-02"]}`),

		ln("ok: ReadSecret without a terminal", "x ask").exits(2).sends().says("--pw-stdin"),
		ln("ok: from stdin, and never in an error", "x ask --pw-stdin").input("«heron»").exits(1).sends(`{"personId":"1","pin":"«heron»"}`).says("could not use (not shown)"),
		ln("ok: nor in the dry run", "x ask --pw-stdin --dry-run").input("«heron»").sends(),
		ln("ok: a secret with JSON output is never asked for", "pin set --person-id 1 --json").term("in,out,err").input("«heron»\n").exits(2).sends().says("--pin-stdin"),
		ln("ok: on a terminal it is", "pin set --person-id 1").term("in,out,err").input("«heron»\n").exits(0).sends(`{"personId":"1","pin":"«heron»"}`),
		ln("ok: a handler's error that quotes an answer's secret", "x 'own words'").exits(1).says("bad pin (not shown)"),

		ln("ok: a before hook's error", del).env("HOOK", "error").exits(1).sends().says("hook_failed"),
		ln("ok: its own exit", del).env("HOOK", "exit").exits(77).sends().says("blocked"),
		ln("ok: its panic", del).env("HOOK", "panic").exits(1).sends().says("internal"),
		ln("ok: an after hook's error", del).env("HOOK", "after error").exits(1).sends(`{"id":"1"}`).says("hook_failed"),
		ln("ok: an after hook's broken data", "me get").env("HOOK", "after broken").exits(1).prints("").says("JSON"),
		ln("ok: a field it adds under a secret's name", "me get --jq .pin").env("HOOK", "after pin").exits(0).prints(`"••••••"` + "\n"),
		ln("ok: a redacted secret written over is refused", "pin set --person-id 1 --pin-stdin").env("HOOK", "pin").input("«heron»").exits(1).sends().says("hook_failed", "NeedsSecrets"),
		ln("ok: with NeedsSecrets it changes", "pin set --person-id 1 --pin-stdin").env("FULL", "pin").input("«heron»").exits(0).sends(`"pin":"new-pin"`),
		ln("ok: a handler's panic", "x panic").exits(1).sends().says("internal"),

		send("nothing", 1), send("401", 3, "req-7"), send("500", 8), send("timeout", 8), send("another field", 1), send("panic", 1, "internal"),
		send("partial", 11, "half").prints("true\n"),

		value("error", 1, "the config is broken").sends(), value("exit", 4, "log in").sends(), value("panic", 1, "internal").sends(),
		value("empty", 0).sends("null", `{"harborId":"m1"}`), value("spaces", 2).sends(), value("query", 0).sends("null", `{"harborId":"from-a-query"}`),
		ln("ok: a value's source that asks the server, in a dry run", "setting list --dry-run").env("VALUE", "query").exits(0).sends().shows("a-dry-run"),
		ln("ok: a value given needs no source", "setting list --harbor h").env("VALUE", "error").exits(0).sends(`{"harborId":"h"}`),
	}
}

// round6BenchMounts are the mistakes Mount refuses, each naming the fix.
func round6BenchMounts() []step {
	const line = "me get"
	var steps []step
	for _, m := range [][2]string{{"no sender", "Send"}, {"unknown flag", "zz"}, {"bad flag name", "j q"}, {"one name twice", "output"}, {"bad prefix", "ClashPrefix"}} {
		steps = append(steps, ln("ok: Mount refuses: "+m[0], line).env("MOUNT", m[0]).exits(-1).sends().says(m[1]))
	}
	for _, name := range []string{"vessel", "describe"} {
		steps = append(steps, ln("ok: Mount refuses an app command named "+name, line).rooted(func(root *cobra.Command) {
			root.AddCommand(&cobra.Command{Use: name, Run: func(*cobra.Command, []string) {}})
		}).exits(-1).sends().says(name))
	}
	return append(steps,
		ln("ok: Mount refuses an app flag --id", line).rooted(func(root *cobra.Command) { root.PersistentFlags().String("id", "", "") }).exits(-1).sends().says("id"),
		ln("ok: Mount refuses an app flag -o", line).rooted(func(root *cobra.Command) { root.PersistentFlags().StringP("other", "o", "", "") }).exits(-1).sends().says("-o"),
	)
}
