package commands

import (
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// round6HarborSteps are the runs of the whole desk from "Checked and
// right", and the corrected settings of the findings about generation.
func round6HarborSteps() []step {
	const loose = "vessel delete v1"
	return []step{
		ln("ok: one vessel by its word", "vessel get v1").exits(0).sends(`{"id":"v1"}`).shows(`"id":"v1"`),
		ln("ok: through the group's other name", "v get v1").exits(0).sends(`{"id":"v1"}`),
		ln("H13: a second name of one word runs", "vessel show v1 --query .id").exits(0).prints(`"v1"` + "\n").sends(`{"id":"v1"}`),
		ln("H13: and is described as it runs", "describe --json vessel get").exits(0).shows(`"aliases":["show"]`),
		ln("ok: the app's formats", "vessel get v1").exits(0).each(v("-o ids").prints("v1\n"), v("-o shout").shows("!!{", "••••••")),
		// The report lists card as exit 0 here too; card ranges over its
		// rows, and one object has none (output.md), so only a list fills it.
		ln("ok: a template over rows", "vessel list --limit 2 -o card").exits(0).prints("<v1>\n<v2>\n"),
		ln("ok: and over one object", "vessel get v1 -o card").exits(2).sends().says("card", "one object, not a list"),
		ln("ok: the app's own command", "whoami --yes").exits(0).prints("me\n").sends(),

		ln("ok: every page of two", "vessel list --all --query length").exits(0).prints("6\n").sends(`"first":2`, `"first":2`, `"first":2`),
		ln("ok: a repeated cursor", "vessel list --all --query length").mode("loop").exits(11).prints("6\n").says("paging_loop"),
		ln("ok: the cap", "berth list --harbor h --all --query length").edited(func(l *commandspec.List) { l.Paging.MaxItems = 2 }).each(
			v("").exits(11).prints("2\n").says("paging_capped"), v("--limit 5").exits(0).prints("5\n")),
		ln("ok: a size below 1", "vessel list").exits(2).sends().each(v("--limit 0"), v("--limit=-1"), v("--first 0")),
		ln("ok: --limit with --all", "vessel list --all --limit 1 --query length").exits(0).prints("1\n").sends(`"first":1`),
		ln("H27: pages whose items are a list", "crew list --harbor h --all --query length").exits(0).prints("5\n"),
		ln("ok: numbered pages", "manifest list --all --page-size 2 --query length").exits(0).prints("5\n").sends(`"pageNo":1`, `"pageNo":2`, `"pageNo":3`),
		ln("H4: the columns a list has", "vessel scrap v1 v2 --yes -o table").exits(0).shows("ID  NAME    TAGS", "v1  Möwe 1  **"),

		ln("ok: no question without --force", loose).exits(0).prints("true\n").sends(`{"id":"v1"}`),
		ln("ok: the typed-back question", loose+" --force").exits(10).sends().each(v(""), v("--confirm v2"), v("--yes").says("--yes does not skip this confirmation")),
		ln("ok: its answer", loose+" --force --confirm v1").exits(0).prints("true\n").sends(`{"force":true,"id":"v1"}`),
		ln("ok: a dry run shows the question", loose+" --force -n").exits(0).sends().shows(`"confirm"`),
		ln("ok: on a terminal", loose+" --force").term("in,out,err").each(v("").input("v1\n").exits(0).sends(`"id":"v1"`), v("").input("y\n").exits(10).sends(), v("--json").input("v1\n").exits(10).sends()),

		ln("H16: a lookup fills the argument", "vessel move v1 --slug north --query .id").exits(0).prints(`"v1"`+"\n").sends(`{"slug":"north"}`, `{"berthId":"b3","vesselId":"v1"}`),
		ln("H16: nothing found names what was asked", "vessel move v1 --slug south").exits(5).says("no berth ").sends(`{"slug":"south"}`),
		ln("H18: the argument has a hidden flag beside it", "vessel move v1 --berth-id b9").exits(0).sends(`{"berthId":"b9","vesselId":"v1"}`),
		ln("ok: the dry run lists the lookup", "vessel move v1 --slug north -n").exits(0).sends().shows("harborBySlug"),
		ln("H20: a value fills every harborId", "berth get --id b1 --harbor h").exits(0).sends(`{"harborId":"h","id":"b1"}`),
		ln("ok: a value its lookup gives fills it too", "berth get --id b1").exits(0).sends("", `{"harborId":"m1","id":"b1"}`),
		ln("H17: switches that send what the type takes", "setting set DOOR -H h --value-stdin").input("«heron»").exits(0).each(
			v("--replace").sends(`"mode":"replace"`), v("--replace=false").sends(`"mode":"merge"`), v("--preview").sends(`"apply":false`)),
		ln("ok: settings as a file", "setting list -H h").exits(0).each(v("").shows("HOST=h.example.com\n", "DOOR='••••••'"), v("-f sh").shows("export HOST='h.example.com'"), v("-f json")),
		ln("ok: a file argument", "manifest import -H h «tmp»/m.csv").file("m.csv", "a,b\n").exits(0).sends(`{"csv":"a,b\n","harborId":"h"}`),
		ln("ok: a login prints its pass", "login --user u --knock-stdin").input("«heron»").reveal().exits(0).shows("«pass»"),
		ln("ok: but not in the mask mode", "login --user u --knock-stdin").input("«heron»").with("AGENT").exits(0),

		ln("ok: a replaced command calls the generated one", "voyage get --id 1 --query .to").exits(0).prints(`"Oslo"` + "\n"),
		ln("ok: an added command", "vessel board v1 more --count 3 --every 2d --tier GOLD --names a --names b").exits(0).shows(`"args":["v1","more"]`, `"every":"48h0m0s"`, `"tier":"gold"`, `"harbor":"m1"`),
		ln("ok: and what it refuses", "vessel board").exits(2).sends().each(v("v1"), v("v1 --count 1 --tier tin"), v("v1 --count x")),
		ln("ok: hooks see no secret", "vessel get v1").with("AUDIT").exits(0).says("audit vessel get", "stamp vessel get", "[redacted:1]"),
		ln("ok: a command the hook leaves out", "me get").with("AUDIT").exits(0).never("audit"),
		ln("ok: arguments named like the runner's flags", "report get --output x --json --yes=false --select s").exits(0).sends(`{"json":true,"output":"x","select":"s","yes":false}`),
		ln("ok: the server's codes", "vessel get v1").each(
			v("").mode("refuse vessel.gone").exits(5), v("").mode("refuse KEY_EXPIRED").exits(70).says("Sign in again (the harbor says no)"), v("").mode("refuse db.CONFLICT.x").exits(6),
			v("").mode("refuse auth.none").exits(3), v("").mode("refuse auth.role.low").exits(4), v("").mode("refuse OTHER").exits(1)),
	}
}
