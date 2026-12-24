package harbor_test

import (
	"slices"
	"strings"

	"github.com/spf13/cobra"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// benchFindings are tester A's findings that a run shows.
func benchFindings() []h.Step {
	const week = `"at":"2026-12-16T12:00:00Z"`
	mask := `"••••••"`
	return []h.Step{
		h.Ln("H1: the condition reads its argument", "vessel delete --id 1 --force").Exits(10).Sends(),
		h.Ln("H1: and lets the rest go", "vessel delete --id 1").Exits(0).Sends(`{"id":"1"}`),

		h.Ln("H2: the app's default is read as the flag is", "vessel move --vessel-id 1 --berth-id 2").Exits(0).Sends(week),
		h.Ln("H2: the same by the flag", "vessel move --vessel-id 1 --berth-id 2 --at 7d").Exits(0).Sends(week),
		h.Ln("H2: an enum's default", "vessel list --jq length").Exits(0).Each(h.V("").Sends(`"state":"MOORED"`), h.V("--state moored").Sends(`"state":"MOORED"`)),
		h.Ln("H2: what the flag refuses", "vessel list --state ZORK").Exits(2).Sends(),

		h.Ln("H3: choices of a text", "func get --range 2").Each(
			h.V("--map east").Exits(2).Sends().Says("north", "south"), h.V("--map south").Exits(0).Sends(`{"map":"south","range":2}`)),
		h.Ln("H4: the columns print", "vessel list -o table").Exits(0).Shows("ID  LABEL\nv1  Möwe 1\n"),

		h.Ln("H5: a secret list on a terminal", "old-search list").Term("in,out,err").Exits(0).Shows("••••••"),
		h.Ln("H5: as a table, in a pipe", "old-search list -o table").Exits(0).Shows("••••••\n••••••\n"),
		h.Ln("H5: as JSON", "old-search list").Exits(0).Prints("[" + mask + "," + mask + "]\n"),
		h.Ln("H5: a query", "boarding-pass list -o yaml").Exits(0).Shows("••••••"),

		h.Ln("H6: 40 calls that need one lookup", "x 'at once call'").Exits(0).Sends(append([]string{"null"}, slices.Repeat([]string{`{"harborId":"m1"}`}, 40)...)...),
		h.Ln("H6: one value", "x 'at once value'").Exits(0).Sends("null"),
		h.Ln("H6: queries", "x 'at once query'").Exits(0).Sends(slices.Repeat([]string{"null"}, 40)...),
		h.Ln("H6: prints", "x 'at once print'").Exits(0).Prints(strings.Repeat("\"line\"\n", 40)).Sends(),

		h.Ln("H7: no content is no answer", "vessel delete --id 1").Mode("raw 204 ").Exits(1).Prints("").Says("api_error"),
		h.Ln("H7: of a list", "scrap-vessels --ids 1").Mode("raw 204 ").Exits(1).Prints("").Says("api_error"),
		h.Ln("H7: null for a Boolean!", "vessel delete --id 1").Answer(h.Data("deleteVessel", "null")).Exits(1).Prints("").Says("api_error"),
		h.Ln("H7: a sender that forgot the data", "vessel delete --id 1").Exits(1).Prints("").Says("api_error").Each(
			h.V("").Answer(`{"data":null}`), h.V("").Answer("{}"), h.V("").Answer(`{"data":{}}`)),
		h.Ln("H7: an empty Response", "vessel delete --id 1").Env("SEND", "empty").Exits(1).Prints("").Says("api_error"),
		h.Ln("H7: null data", "vessel delete --id 1").Env("SEND", "null").Exits(1).Prints("").Says("api_error"),
		h.Ln("H7: null for the field", "vessel delete --id 1").Env("SEND", "null field").Exits(1).Prints("").Says("api_error"),

		h.Ln("H8: a wrapper's own result prints", "vessel get --id 1").Env("WRAP", "own").Exits(0).Prints(`{"id":"mine","pin":` + mask + "}\n").Sends(),
		h.Ln("H8: through --jq", "vessel get --id 1 --jq .id").Env("WRAP", "own").Exits(0).Prints(`"mine"` + "\n"),
		h.Ln("H8: a handler's", "x 'own result'").Exits(0).Prints(`{"id":"1","pin":` + mask + "}\n"),

		h.Ln("H9: a value that fills a list, cut at commas", "scrap-vessels --ids c,d").Exits(0).Sends(`{"ids":["c","d"]}`),
		h.Ln("H9: and given twice", "scrap-vessels --ids c --ids d").Exits(0).Sends(`{"ids":["c","d"]}`),

		h.Ln("H12: an added command asks", "nuke").Exits(10).Prints("").Sends(),
		h.Ln("H12: and runs once it is answered", "nuke --yes").Exits(0).Prints("handler ran\n"),
		h.Ln("H12: on a terminal", "nuke").Term("in,out,err").Each(h.V("").Input("y\n").Exits(0).Shows("handler ran"), h.V("").Input("n\n").Exits(10).Never("handler ran")),
		h.Ln("H12: as describe says", "describe --json nuke").Exits(0).Shows(`{"key":"yes","flag":"yes","short":"y"`, `"runnerFlags":["yes"]`),

		h.Ln("H14: an app command that takes a group's name", "vessel get --id 1").On(rooted(func(root *cobra.Command) {
			root.AddCommand(&cobra.Command{Use: "boat", Aliases: []string{"vessel"}, Run: func(*cobra.Command, []string) {}})
		})).Exits(-1).Sends().Says("boat", "vessel"),

		h.Ln("H22: a nil handler", "x anything").Env("NIL", "handler").Exits(-1).Sends().Says("Code lacks XCommand"),
		h.Ln("H22: a nil renderer, before the change is sent", "vessel delete --id 1").Env("NIL", "format").Exits(-1).Sends().Says("Code lacks G"),
		h.Ln("H22: a nil *Error is no error", "x 'nil error'").Exits(0).Sends(),
		h.Ln("H22: joined with none", "x 'nil error after a print'").Exits(0).Prints(`"printed"` + "\n"),

		h.Ln("H28: a value nothing gives", "asset get").Exits(2).Sends().Says("the asset").Never("give it with \""),
	}
}

// benchRuns are the runs of "Checked and right" that need the bench.
func benchRuns() []h.Step {
	del, forced := "vessel delete --id 1", "vessel delete --id 1 --force"
	send := func(name string, exit int, says ...string) h.Step {
		return h.Ln("ok: a sender's answer: "+name, del).Env("SEND", name).Exits(exit).Says(says...)
	}
	value := func(name string, exit int, says ...string) h.Step {
		return h.Ln("ok: a value's source: "+name, "setting list").Env("VALUE", name).Exits(exit).Says(says...)
	}
	terminal := h.Ln("ok: the answers of a terminal", forced).Term("in,out,err").Each(
		h.V("").Input("y\n").Exits(0).Sends(`{"force":true,"id":"1"}`), h.V("").Input("yes\n").Exits(0).Sends(`{"force":true,"id":"1"}`), h.V("").Input("Y").Exits(0).Sends(`{"force":true,"id":"1"}`),
		h.V("").Input("n\n").Exits(10).Sends(), h.V("").Input("\n").Exits(10).Sends())
	return []h.Step{
		terminal,
		h.Ln("ok: the end of input", forced).Term("in,out,err").Exits(10).Sends(),
		h.Ln("ok: a condition over an argument left out", "scrap-vessels --ids 1").Each(h.V("").Exits(0).Sends(`{"ids":["1"]}`), h.V("--reason long1").Exits(10).Sends()),
		h.Ln("ok: ReadSecret without a terminal", "x ask").Exits(2).Sends().Says("PIN"),
		h.Ln("ok: from stdin, and never in an error", "x ask --pw-stdin").Input("«heron»").Exits(1).Sends(`{"personId":"1","pin":"«heron»"}`).Says("could not use [redacted]"),
		h.Ln("ok: nor in the dry run", "x ask --pw-stdin --dry-run").Input("«heron»").Sends(),
		h.Ln("ok: a secret with JSON output is never asked for", "pin set --person-id 1 --json").Term("in,out,err").Input("«heron»\n").Exits(2).Sends().Says("--pin-stdin"),
		h.Ln("ok: on a terminal it is", "pin set --person-id 1").Term("in,out,err").Input("«heron»\n").Exits(0).Sends(`{"personId":"1","pin":"«heron»"}`),
		h.Ln("ok: a handler's error that quotes an answer's secret", "x 'own words'").Exits(1).Says("bad pin [redacted]"),

		h.Ln("ok: a handler's panic", "x panic").Exits(1).Sends().Says("internal"),

		send("nothing", 1), send("401", 3, "req-7"), send("500", 8), send("timeout", 8), send("another field", 1), send("panic", 1, "internal"),
		send("partial", 11, "half").Prints("true\n"),

		value("error", 1, "the config is broken").Sends(), value("exit", 4, "log in").Sends(), value("panic", 1, "internal").Sends(),
		value("spaces", 2).Sends(), value("query", 0).Sends("null", `{"harborId":"m1"}`),
		h.Ln("ok: a value's source that asks the server, in a dry run", "setting list --dry-run").Exits(0).Sends().Shows("$lookup:harborId"),
		h.Ln("ok: a value given needs no source", "setting list --harbor h").Env("VALUE", "error").Exits(0).Sends(`{"harborId":"h"}`),
	}
}

// benchMounts are the mistakes Mount refuses, each naming the fix.
func benchMounts() []h.Step {
	const line = "me get"
	var steps []h.Step
	for _, m := range [][2]string{{"no sender", "Send"}} {
		steps = append(steps, h.Ln("ok: Mount refuses: "+m[0], line).Env("MOUNT", m[0]).Exits(-1).Sends().Says(m[1]))
	}
	for _, name := range []string{"vessel", "describe"} {
		steps = append(steps, h.Ln("ok: Mount refuses an app command named "+name, line).On(rooted(func(root *cobra.Command) {
			root.AddCommand(&cobra.Command{Use: name, Run: func(*cobra.Command, []string) {}})
		})).Exits(-1).Sends().Says(name))
	}
	return append(steps,
		h.Ln("ok: Mount refuses an app flag --id", line).On(rooted(func(root *cobra.Command) { root.PersistentFlags().String("id", "", "") })).Exits(-1).Sends().Says("id"),
		h.Ln("ok: Mount refuses an app flag -o", line).On(rooted(func(root *cobra.Command) { root.PersistentFlags().StringP("other", "o", "", "") })).Exits(-1).Sends().Says("-o"),
	)
}

// harborSteps are the runs of the whole desk from "Checked and
// right", and the corrected settings of the findings about generation.
func harborSteps() []h.Step {
	const loose = "vessel delete v1"
	return []h.Step{
		h.Ln("ok: one vessel by its word", "vessel get v1").Exits(0).Sends(`{"id":"v1"}`).Shows(`"id":"v1"`),
		h.Ln("ok: through the group's other name", "v get v1").Exits(0).Sends(`{"id":"v1"}`),
		h.Ln("H13: a second name of one word runs", "vessel show v1 --query .id").Exits(0).Prints(`"v1"` + "\n").Sends(`{"id":"v1"}`),
		h.Ln("H13: and is described as it runs", "describe --json vessel get").Exits(0).Shows(`"aliases":["show"]`),
		h.Ln("ok: the app's formats", "vessel get v1").Exits(0).Each(h.V("-o ids").Prints("v1\n"), h.V("-o shout").Shows("!!{", "[redacted]")),
		// The report lists card as exit 0 here too; card ranges over its
		// rows, and one object has none (output.md), so only a list fills it.
		h.Ln("ok: a template over rows", "vessel list --limit 2 -o card").Exits(0).Prints("<v1>\n<v2>\n"),
		h.Ln("ok: and over one object", "vessel get v1 -o card").Exits(2).Sends().Says("card"),
		h.Ln("ok: the app's own command", "whoami --yes").Exits(0).Prints("me\n").Sends(),

		h.Ln("ok: every page of two", "vessel list --all --query length").Exits(0).Prints("6\n").Sends(`"first":2`, `"first":2`, `"first":2`),
		h.Ln("ok: a repeated cursor", "vessel list --all --query length").Mode("loop").Exits(11).Prints("6\n").Says("paging_loop"),
		h.Ln("ok: the cap", "berth list --harbor h --all --jq length").On(mountBench).Each(
			h.V("").Exits(11).Prints("2\n").Says("paging_capped"), h.V("--limit 5").Exits(0).Prints("5\n")),
		h.Ln("ok: a size below 1", "vessel list").Exits(2).Sends().Each(h.V("--limit 0"), h.V("--limit=-1"), h.V("--first 0")),
		h.Ln("ok: --limit with --all", "vessel list --all --limit 1 --query length").Exits(0).Prints("1\n").Sends(`"first":1`),
		h.Ln("H27: pages whose items are a list", "crew list --harbor h --all --query length").Exits(0).Prints("5\n"),
		h.Ln("ok: numbered pages", "manifest list --all --page-size 2 --query length").Exits(0).Prints("5\n").Sends(`"pageNo":1`, `"pageNo":2`, `"pageNo":3`),
		h.Ln("H4: the columns a list has", "vessel scrap v1 v2 --yes -o table").Exits(0).Shows("ID  NAME    TAGS", "v1  Möwe 1  **"),

		h.Ln("ok: no question without --force", loose).Exits(0).Prints("true\n").Sends(`{"id":"v1"}`),
		h.Ln("ok: the question", loose+" --force").Each(h.V("").Exits(10).Sends(), h.V("--yes").Exits(0).Sends(`"id":"v1"`)),
		h.Ln("ok: a dry run shows the question", loose+" --force -n").Exits(0).Sends().Shows(`"confirm"`),
		h.Ln("ok: on a terminal", loose+" --force").Term("in,out,err").Each(h.V("").Input("y\n").Exits(0).Sends(`"id":"v1"`), h.V("").Input("v1\n").Exits(10).Sends(), h.V("--json").Input("y\n").Exits(10).Sends()),

		h.Ln("H16: a lookup fills the argument", "vessel move v1 --slug north --query .id").Exits(0).Prints(`"v1"`+"\n").Sends(`{"slug":"north"}`, `{"berthId":"b3","vesselId":"v1"}`),
		h.Ln("H16: nothing found names what was asked", "vessel move v1 --slug south").Exits(5).Says("no berth south").Sends(`{"slug":"south"}`),
		h.Ln("H18: the argument has a hidden flag beside it", "vessel move v1 --berth-id b9").Exits(0).Sends(`{"berthId":"b9","vesselId":"v1"}`),
		h.Ln("ok: the dry run lists the lookup", "vessel move v1 --slug north -n").Exits(0).Sends().Shows("harborBySlug"),
		h.Ln("H20: a value fills every harborId", "berth get --id b1 --harbor h").Exits(0).Sends(`{"harborId":"h","id":"b1"}`),
		h.Ln("ok: a value its lookup gives fills it too", "berth get --id b1").Exits(0).Sends("", `{"harborId":"m1","id":"b1"}`),
		h.Ln("H17: switches that send what the type takes", "setting set DOOR -H h --value-stdin").Input("«heron»").Exits(0).Each(
			h.V("--replace").Sends(`"mode":"replace"`), h.V("--replace=false").Sends(`"mode":"merge"`), h.V("--preview").Sends(`"apply":false`)),
		h.Ln("ok: settings as a file", "setting list -H h").Exits(0).Each(h.V("").Shows("HOST=h.example.com\n", "DOOR='••••••'"), h.V("-f sh").Shows("export HOST='h.example.com'"), h.V("-f json")),
		h.Ln("ok: a file argument", "manifest import -H h «tmp»/m.csv").File("m.csv", "a,b\n").Exits(0).Sends(`{"csv":"a,b\n","harborId":"h"}`),
		h.Ln("ok: a login prints its pass", "login --user u --knock-stdin").Input("«heron»").Reveal().Exits(0).Shows("«pass»"),
		h.Ln("ok: but not in the mask mode", "login --user u --knock-stdin").Input("«heron»").With("AGENT").Exits(0),

		h.Ln("ok: a replaced command calls the generated one", "voyage get --id 1 --query .to").Exits(0).Prints(`"Oslo"` + "\n"),
		h.Ln("ok: an added command", "vessel board v1 more --count 3 --every 2d --tier GOLD --names a --names b").Exits(0).Shows(`"args":["v1","more"]`, `"every":"48h0m0s"`, `"tier":"gold"`, `"harbor":"m1"`),
		h.Ln("ok: and what it refuses", "vessel board").Exits(2).Sends().Each(h.V("v1"), h.V("v1 --count 1 --tier tin"), h.V("v1 --count x")),
		h.Ln("ok: arguments named like the runner's flags", "report get --output x --json --yes=false --select s").Exits(0).Sends(`{"json":true,"output":"x","select":"s","yes":false}`),
		h.Ln("ok: the server's codes", "vessel get v1").Each(
			h.V("").Mode("refuse vessel.gone").Exits(5), h.V("").Mode("refuse KEY_EXPIRED").Exits(70).Says("the harbor says no"), h.V("").Mode("refuse db.CONFLICT.x").Exits(6),
			h.V("").Mode("refuse auth.none").Exits(3), h.V("").Mode("refuse auth.role.low").Exits(4), h.V("").Mode("refuse OTHER").Exits(1)),
	}
}
