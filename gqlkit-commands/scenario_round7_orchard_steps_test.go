package commands

import (
	"fmt"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// counts expects a text on stdout so many times.
func round7Counts(s step, text string, n int) step {
	return s.expect(func(r result, _ []scenLogged, _ func(string) string) error {
		if got := strings.Count(r.stdout, text); got != n {
			return fmt.Errorf("stdout shows %q %d times, want %d", text, got, n)
		}
		return nil
	})
}

// round7OrchardFindings are the findings about output, paging and mounting.
func round7OrchardFindings() []step {
	const area = `stats --jq '.byArea | map({(.area): .count}) | add'`
	return []step{
		// The lookups run before a question, and the message says so. What the
		// command line alone decides needs none.
		ln("I53: a refused run says what it sent", "tree remove t1 --confirm t9").exits(10).sends("null").says("only lookups were sent").never("nothing was sent"),
		ln("I53: a format refused by the request alone", "grid -o table").exits(2).sends(),
		ln("I53: a secret that is empty", "setting set K --value-stdin").exits(2).sends(),
		ln("I54: --json is one line, whatever else says JSON", "").term("in,out,err").reveal().exits(0).each(
			v("tag list --json").prints(`["red","two words","東京"]`+"\n"), v("tag list -o json --json").prints(`["red","two words","東京"]`+"\n"), v("tag list --json -o json").prints(`["red","two words","東京"]`+"\n"),
			v("setting export --format json --json").shows(`[{"key":"API_URL",`)),
		ln("I54: and where the app wants it indented", "tag list").edited(func(l *commandspec.List) { l.Output.Pretty = commandspec.PrettyAlways }).exits(0).each(
			v("-o json --json").prints(`["red","two words","東京"]`+"\n"), v("-o json").shows("[\n")),
		ln("I55: an empty page is an empty list for a Go format", "-o dump").mode("empty").exits(0).prints("[]\n").each(
			v("tree list"), v("tree list --all"), v("sensor list"), v("harvest list"), v("reading list")),
		ln("I55: and for a template", "tree list -o count").mode("empty").exits(0).prints("0 rows\n"),
		ln("I58: a key with a hyphen as a column", area+" -o table").exits(0).shows("NORTH EAST", "SOUTH", "4"),
		ln("I58: in a list's row, and in a row per key", "stats -o table --jq").exits(0).each(v(`'[{"north-east": 4}]'`).shows("4"), v(`'{"north-east": {"n-m": 1}}'`).shows("north-east", "1")),
		ln("I59: a Go column beside columns with no field", "tree get t1 --jq '{x:1}' -o table").exits(0).prints("X\n1\n"),
		ln("I60: a page that cannot print was not whole either", "sensor list --limit 2").mode("partial").full(5).exits(12).says("one row is missing"),
		ln("I61: help on a full disk", "").full(5).exits(12).sends().each(v("--help"), v("tree --help"), v("help tree")),
		ln("I63: a dry run asks what the added command asks", "report").each(v("--dry-run").exits(0).sends().shows(`"confirm":"Make the report?"`), v("").exits(10).sends(), v("--yes").exits(0).shows(`"counts":`)),
		round7Counts(ln("I64: each lookup shows once", "probe twocalls --dry-run").exits(0).sends(), "query { currentOrchard { id } }", 1),
		ln("I64: as the run sends them", "probe twocalls").exits(0).sends(`{"orchard":"north"}`, `{"id":"h1","toOrchardId":"o_north"}`, "null", `{"id":"t1","orchardId":"o_main"}`, "null"),
		ln("I66: a wrapped list prints a row per line", "reading list --select id").exits(0).each(
			v("--all").prints(round7IDs("r", 1, 7, `{"id":"%s"}`)), v("--limit 2").prints(round7IDs("r", 1, 2, `{"id":"%s"}`)), v("--all --json").prints(round7IDs("r", 1, 7, `{"id":"%s"}`))),
		ln("I66: as one that is not", "sensor list --all --select id").exits(0).prints(round7IDs("s", 1, 7, `{"id":"%s"}`)),
		ln("I67: a nil pointer returned as an error", "probe err typednil").exits(0),
		ln("I68: an exit no program can have", "probe err").exits(1).each(v("exit300").says(`"exit":1`, "300"), v("exit256").says(`"exit":1`, "256"), v("exit-1").says(`"exit":1`), v("silent300")),
		ln("I70: help names the output flag as the app does", "tree list --help").env("FLAGS", "renamed").exits(0).shows("-F json").never("-o json"),
		ln("I70: so do describe and an error", "").env("FLAGS", "renamed").each(v("describe --json tree list").exits(0).never("-o json"), v("grid -F table").exits(2).says("-F json").never("-o json")),
		// The API has 5 a page unless told otherwise, so page 2 starts at 6.
		ln("I73: a page starts where it starts", "reading list --page 2 -o ids").mode("n=12").exits(0).each(
			v("").prints(round7IDs("r", 6, 10, "%s")), v("--limit 1").prints("r6\n"), v("--limit 2").prints("r6\nr7\n"), v("--limit 7").prints(round7IDs("r", 6, 12, "%s")), v("--all").prints(round7IDs("r", 6, 12, "%s")),
		),
		ln("I73: with a page size of its own", "reading list --page 2 --per-page 3 -o ids").mode("n=12").each(
			v("").exits(0).prints("r4\nr5\nr6\n"), v("--limit 1").exits(0).prints("r4\n"), v("--all").exits(11).prints(round7IDs("r", 4, 11, "%s")).says("paging_capped")),
		ln("I76: from the app's own sender", "tag list --orchard-id o").env("SEND", "blank").exits(1).says("the server gave an error without a message").never("HTTP 0"),
		ln("I76: with a status that reads as success", "tag list --orchard-id o").env("SEND", "blank-200").exits(1).says("the server gave an error without a message").never("HTTP 200"),
		ln("I76: and an error of the sender", "tag list --orchard-id o").env("SEND", "blank-error").says("an error without a message").never(`"message":""`),
		ln("I77: a reader of the app's that panics", "setting set K --value-stdin").env("STDIN", "panic").exits(1).sends().says(`"code":"internal"`),
		ln("I81: Tab after a command that takes no word", "__complete").exits(0).sends().each(v("tree list ''").shows(":4\n"), v("grid ''").shows(":4\n"), v("harvest list --all ''").shows(":4\n")),
		// A script's variable that was not set names no orchard, not the usual one.
		ln("I82: a value's flag given empty", "tree prune --older-than-days 40 --yes").exits(2).sends().says("--orchard-id is empty").each(v("--orchard-id ''"), v("--orchard-id ' '"), v("--orchard-id=")),
		ln("I82: a format, a jq", "tag list").exits(2).sends().each(v("-o ''"), v("--jq ''")),
		round7Dates(),
		ln("I84: a command without a name", "tag list").edited(func(l *commandspec.List) { l.Commands = append(l.Commands, &commandspec.Command{}) }).exits(-1).says("mount: ").never("PANIC"),
		ln("I84: a nil field of an input", "tag list").edited(func(l *commandspec.List) {
			l.Inputs["AddressInput"].Fields = append(l.Inputs["AddressInput"].Fields, nil)
		}).exits(-1).says("mount: ").never("PANIC"),
	}
}

// round7Dates are trees planted in years a duration cannot reach.
func round7Dates() step {
	var years []step
	for _, x := range [][2]string{
		{"9999-12-31T23:59:59Z", "in 7973y"}, {"3000-01-01T00:00:00Z", "in 973y"}, {"2319-06-01T00:00:00Z", "in 292y"}, {"2318-01-01T00:00:00Z", "in 291y"},
		{"1700-01-01T00:00:00Z", "326y ago"}, {"0001-01-01T00:00:00Z", "2025y ago"},
	} {
		years = append(years, v("").mode("on=trees,n=1,at="+x[0]).shows(x[1]))
	}
	return ln("I83: a date far away in a table", "tree list -o table --select 'id plantedAt'").exits(0).each(years...)
}

// round7IDs are the lines of the items from a to b.
func round7IDs(letter string, a, b int, line string) string {
	var out strings.Builder
	for i := a; i <= b; i++ {
		fmt.Fprintf(&out, line+"\n", fmt.Sprint(letter, i))
	}
	return out.String()
}

// round7OrchardChanges are the findings about what a hook leaves and what a
// failure says of a change.
func round7OrchardChanges() []step {
	const (
		remove = "harvest delete h1 --yes"
		prune  = "tree prune --species apple --older-than-days 40"
		plant  = "tree plant --orchard-id o --name n --species apple -o dump"
		set    = "setting set K --value-stdin"
		had    = "(the change had run)"
		wipes  = "h1\x1b[2K\rDelete harvest demo"
	)
	hook := func(note, line, h string) step { return ln(note, line).env("HOOK", h) }
	return []step{
		hook("I75: a variable the hook takes out", prune, "nospecies").exits(0).sends("null", `{"olderThanDays":40,"orchardId":"o_main"}`),
		hook("I75: all of them", "tree list --species apple --orchard-id o", "novars").sends("null"),
		hook("I75: a secret it writes over", set, "write").input("«typed»").exits(1).sends("null").says("hook_failed", "NeedsSecrets"),
		hook("I74: a secret it copies", set, "copy").input("«typed»").echoes().exits(0).sends("null", `{"key":"«typed»","orchardId":"o_main","value":"«typed»"}`),
		hook("I74: a secret it moves, writing over its place", set, "move").input("«typed»").exits(1).sends("null").says("hook_failed", "NeedsSecrets"),
		hook("I74: into a longer text", set, "longer").input("«typed»").echoes().exits(0).sends("null", `{"key":"Bearer «typed»","orchardId":"o_main","value":"«typed»"}`),
		hook("I74: a mark no secret stands for", set, "stale").input("«typed»").exits(1).sends("null").says("hook_failed", "NeedsSecrets"),
		hook("I69: a value the app marked", "probe marked", "log").exits(1).says("[redacted]", "with (not shown)").sends("null", `{"id":"«marked»","orchardId":"o_main"}`),
		ln("I69: in a dry run", "probe marked --dry-run").sends().shows("[redacted]"),
		hook("I69: a secret of an answer sent on", "probe reused", "log").exits(0).says(`"id":"[redacted]"`).sends(`{"id":"v1"}`, "null", `{"id":"«vault»","orchardId":"o_main"}`),
		hook("I69: a secret the app looks up", "tree get t1", "log").env("VALUE", "vault").exits(0).says(`"orchardId":"[redacted]"`),
		hook("I69: a marked one it looks up", "tree get t1", "log").env("VALUE", "marked").exits(0).says(`"orchardId":"[redacted]"`).sends(`{"id":"t1","orchardId":"«marked»"}`),
		// The id holds the codes that wipe the line and write another question.
		ln("I78: control characters in a question", "harvest delete '"+wipes+"'").term("in,out,err").input("n\n").exits(10).sends().says(`h1\x1b[2K\rDelete harvest demo`).never("\x1b"),
		ln("I78: and in a dry run's", "harvest delete '"+wipes+"' --dry-run").exits(0).sends().never("\x1b"),
		ln("I78: one to type back", "tree remove '"+wipes+"' --orchard-id o").term("in,out,err").input("h1\n").exits(10).sends().says("cannot be typed").never("\x1b"),
		hook("I79: the hook failed before", remove, "fail").exits(1).sends().says("hook says no").never("change"),
		hook("I79: and after the change", remove, "failafter").exits(1).sends(`{"id":"h1"}`).says("after says no", had),
		hook("I79: it left no JSON", remove, "garbage").exits(1).sends(`{"id":"h1"}`).says(had),
		ln("I79: a format that panics after it", plant).env("FORMAT", "panic").exits(1).sends(`"name":"n"`).says(had),
		hook("I79: the API's own refusal stays", "tree get t1 --orchard-id o", "failafter").mode("error").exits(77).says("frost.deep", "after says no"),
		ln("I80: an answer that was lost", remove).mode("on=deleteHarvest,hangup").exits(8).says("(the change was sent and may have run)"),
		ln("I80: of a query", "tree get t1").mode("on=tree,hangup").exits(8).never("change"),
		ln("I80: a query that fails after a change", "probe twocalls").mode("on=tree,error").exits(77).says("change had run"),
	}
}
