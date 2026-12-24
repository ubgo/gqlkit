package commands

import (
	"slices"

	"github.com/spf13/cobra"
)

func round8ObsSteps() []step {
	return slices.Concat(round8ObsFindings(), round8ObsReads(), round8ObsLists(), round8ObsWrites(), round8ObsRest())
}

// round8ObsFindings are the findings the upgrade showed. J1, what the first
// regeneration says, has its test in the generator.
func round8ObsFindings() []step {
	return []step{
		ln("J2: every run starts at the default help shows", "log list").exits(0).each(
			v("--help").shows("--offset int", "(default 2)"), v("").sends(`{"offset":2}`).shows("line 3"), v("--limit 3").sends(`{"limit":3,"offset":2}`).prints("\"line 3\"\n\"line 4\"\n\"line 5\"\n"),
			v("--all").sends(`"offset":2`, `"offset":12`).prints(round7IDs("line ", 3, 17, `"%s"`)), v("--offset 0 --limit 1").sends(`{"limit":1,"offset":0}`).prints("\"line 1\"\n"), v("--all --offset 15").prints("\"line 16\"\n\"line 17\"\n")),
		ln("J3: a flag of the app's of a word's name", "target delete g1").rooted(func(root *cobra.Command) { root.PersistentFlags().String("id", "", "the caller's id") }).exits(0).sends(`{"id":"g1"}`).each(v(""), v("--id caller")),
		ln("J3: with none, the word's flag is a second way", "telescope get").exits(0).each(v("t1").sends("null", `{"id":"t1","siteId":"site_main"}`), v("--id t1").sends("null", `{"id":"t1","siteId":"site_main"}`)),
	}
}

func round8ObsReads() []step {
	const (
		mine = `{"siteId":"site_main"}`
		mask = "••••••"
	)
	return []step{
		ln("ok: a list", "telescope list").exits(0).sends("null", mine).each(
			v("").shows(`"accessKey":"`+mask+`"`).never("serial"), v("-o table").prints("ID  NAME     OWNER  INSTALLED ON  DOME\nt1  Big Eye  Ada    2020-03-04    North (12.5 m)\nt2  Dish                          South (9 m)\n"),
			v("-o ids").prints("t1\nt2\n"), v("-o card").prints("[t1] Big Eye\n[t2] Dish\n"), v("-o line").prints("t1=Big Eye\nt2=Dish\n"), v("--jq '.[].name'").prints("\"Big Eye\"\n\"Dish\"\n"), v("-o table --jq '.[0].name'").prints("Big Eye\n")),
		ln("ok: a wrong line sends nothing", "telescope list").exits(2).sends().each(v("--json -o yaml"), v("-o nope"), v("--jq '.['"), v("--bogus")),
		ln("ok: a group's other names", "").exits(0).each(v("telescope ls -o ids").prints("t1\nt2\n"), v("scope get t1 --jq .id").prints("\"t1\"\n"), v("t -o ids").prints("t1\nt2\n"), v("telescope -o ids").prints("t1\nt2\n")),
		ln("ok: names nobody has", "").exits(2).sends().each(v("telescope bogus"), v("bogus"), v("help bogus"), v("people list")),
		ln("ok: nobody of that id", "t get t9").exits(5).sends("null", `"id":"t9"`),
		ln("ok: an enum in any case", "telescope list --band radio -o ids").exits(0).sends("null", `"band":"RADIO"`).prints("t2\n"),
		ln("ok: a secret under any name", "telescope get t1 --select 'id accessKey k: accessKey'").exits(0).prints(`{"id":"t1","accessKey":"` + mask + `","k":"` + mask + `"}` + "\n"),
		ln("ok: a secret asked for", "telescope get t1 --show-secrets --jq .accessKey").reveal().exits(0).prints(`"«scope»"` + "\n"),
		ln("ok: a dome by its name", "telescope move t1").each(
			v("--dome South").exits(0).sends("null", `{"dome":"South","site":"site_main"}`, `{"domeId":"d2","id":"t1","siteId":"site_main"}`), v("--dome Nope").exits(5).sends("null", `"dome":"Nope"`).says("no dome "),
			v("--dome South --dry-run").exits(0).sends().shows(`"resolve":"domeId"`, `"site":"$fallback:site"`), v("--dome-id d1 -n").exits(0).sends().shows(`"domeId":"d1"`).never(`"resolve"`), v("").exits(2).sends().says("--dome")),
		ln("ok: nights", "night").exits(0).each(
			v("list --state open --since 7d --dry-run").sends().shows(`"filter":{"since":"2026-12-16T12:00:00Z","state":"OPEN"}`), v("list --limit 3 -n").sends().shows(`"filter":{"limit":3}`), v("get n1 --jq .state").sends(`{"id":"n1"}`).prints("\"CLOSED\"\n"),
			v("close n1 --reason wind --jq .id").sends(`{"id":"n1","reason":"wind"}`).prints("\"n1\"\n").says("closing"), v("open n1 --at 2026-12-01 -n").sends().shows(`"at":"2026-12-01T00:00:00Z"`)),
		ln("ok: a night's words", "night").exits(2).sends().each(v("get"), v("get n1 n2"), v("close n1")),
		ln("ok: no such night", "night open n9").exits(5).sends(`{"id":"n9"}`).says("record.NOT_FOUND"),
		ln("ok: settings", "setting list").exits(0).sends("null", mine).each(
			v("").prints("SITE_URL=https://obs.example.com\nDOOR='"+mask+"'\nEMPTY=''\n"), v("-f json").shows(`"DOOR":"`+mask+`"`, `"EMPTY":null`), v("-o json").shows(`"SITE_URL":"https://obs.example.com"`), v("-f table").shows("KEY       VALUE"), v("--format json --json").shows(`"DOOR":"`+mask+`"`)),
		ln("ok: settings shown", "setting list --show-secrets").reveal().exits(0).shows("DOOR=«setting»\n"),
		ln("ok: one row or value as a table", "").exits(0).each(v("whoami --jq .name -o table").prints("Ada\n"), v("report usage --from 2026-12-01 -o table").shows("BAND     NIGHTS  HOURS\nRADIO    3       20.5\n")),
		ln("ok: no --limit where nothing is paged", "person list --limit 1").exits(2).sends(),
		ln("ok: a selection that names nothing", "whoami --select 'id name { }'").exits(2).sends(),
		ln("ok: a hidden command runs", "dome find --name South").exits(0).sends("null", `{"name":"South","siteId":"site_main"}`),
		ln("ok: a list of lists takes one list a flag", "seeing get").each(v("--grid '[1,2]' --grid '[3]'").exits(0).sends(`{"grid":[[1,2],[3]]}`), v("--grid '[[1,2],[3]]'").exits(2).sends()),
		ln("ok: the site from the API, or a flag", "weather").exits(0).each(v("").sends("null", mine).prints("\"clear over site_main\"\n"), v("-s a").sends(`{"siteId":"a"}`), v("-o table").prints("clear over site_main\n")),
		ln("ok: a flag given empty or twice", "weather").exits(2).sends().each(v("--site ''"), v("-s a -s b")),
		ln("ok: from the app", "weather").env("SITE", "site_b").exits(0).sends(`{"siteId":"site_b"}`),
		ln("ok: which knows it empty", "weather").env("SITE", "").exits(0).sends("null", mine),
	}
}

// round8ObsLists are the paged lists: ten a page, forty a run.
func round8ObsLists() []step {
	const capped = "paging_capped"
	return []step{
		ln("ok: a Relay list", "target list").each(
			v("--first 3 --jq '.edges | length'").exits(0).sends(`{"first":3}`).prints("3\n"), v("--limit 3 -o ids").exits(0).sends(`{"first":3}`).prints("g1\ng2\ng3\n"), v("--all --limit 2 -o ids").exits(0).sends(`{"first":2}`).prints("g1\ng2\n"),
			v("--all --json").exits(11).sends(`"first":10`, `"after":"g10"`, `"after":"g20"`, `"after":"g30"`).shows(`"id":"g40"`).says(capped), v("--all --jq length").exits(11).prints("40\n").says(capped), v("--limit 45 --jq length").exits(0).prints("45\n")),
		ln("ok: a cursor list", "frame list").exits(0).each(v("--limit 2 -o ids").sends(`{"limit":2}`).prints("f1\nf2\n"), v("--all -o ids").sends(`{"limit":10}`, `"after":"f10"`, `"after":"f20"`).prints(round7IDs("f", 1, 23, "%s"))),
		ln("ok: a numbered list", "proposal get").exits(0).each(v("--all --jq length").sends(`{"page":1,"perPage":10}`, `{"page":2,"perPage":10}`).prints("12\n"), v("--page 2 --all --jq '.[0].id'").prints("\"pr6\"\n"), v("-o ids").prints(round7IDs("pr", 1, 5, "%s"))),
	}
}

func round8ObsWrites() []step {
	const target = `'{"name":"M31","coords":{"ra":"1","dec":"2"}}'`
	return []step{
		ln("ok: a target", "target create").each(
			v("--input-json "+target+" --magnitude 3.4").exits(0).sends(`{"input":{"coords":{"dec":"2","ra":"1"},"magnitude":3.4,"name":"M31"}}`), v("--input-json "+target+" --name M32").exits(0).sends(`"name":"M32"`),
			v("--name M31").exits(2).sends().says("input.coords", "--input-json"), v(`--name M31 --input-json '{"name":"x"}'`).exits(2).sends().says("input.coords")),
		ln("ok: lists split at commas", "target update g1 --tags a,b --tags c").exits(0).sends(`{"id":"g1","tags":["a","b","c"]}`),
		ln("ok: a question of the app's code", "target delete").each(v("g1").exits(0).sends(`{"id":"g1"}`), v("g1 --force").exits(10).sends(), v("g1 --force --yes").exits(0).sends(`{"force":true,"id":"g1"}`), v("''").exits(2).sends()),
		ln("ok: its words on a terminal", "target delete g1 --force").term("in,out,err").each(v("").input("y\n").exits(0).sends(`"id":"g1"`).says("Delete target g1 for good?"), v("").input("n\n").exits(10).sends()),
		ln("ok: one with a list in it", "setting delete A,B C").each(v("").exits(10).sends("null"), v("--yes").exits(0).sends("null", `{"keys":["A","B","C"],"siteId":"site_main"}`).prints("3\n"), v("-n").exits(0).sends().shows(`"confirm":"Delete [\"A\"`)),
		ln("ok: one with a condition", "credential revoke").each(v("c1").exits(0).sends(`{"ids":["c1"]}`), v("c1 c2").exits(10).sends(), v("c1,c2 -y").exits(0).sends(`{"ids":["c1","c2"]}`)),
		ln("ok: a secret from stdin", "setting set DOOR").input("«typed»\n").each(v("--value-stdin").exits(0).sends("null", `"value":"«typed»"`), v("--value x").exits(2).sends(), v("").exits(2).sends().says("--value-stdin")),
		ln("ok: a handler's secret", "credential rotate c1 --key-stdin").input("«typed»\n").sends().each(v("-y").exits(0).shows(`"len":14`), v("").exits(10)),
		ln("ok: a login, hidden from a hook", "login --user bot --pin-stdin").input("«typed»\n").with("AUDIT").exits(0).sends(`{"input":{"pin":"«typed»","user":"bot"}}`).says(`audit: login {"input":{"pin":"[redacted]","user":"bot"}}`),
		ln("ok: no secret in inline JSON", `login --input-json '{"user":"b","pin":"p"}'`).exits(2).sends().says("--pin-stdin"),
		ln("ok: proposals", "proposal").each(
			v(`submit --input-json '{"title":"T","hours":4,"budget":{"currency":"EUR"}}'`).exits(2).sends().says("input.budget.amount"), v("approve pr1 --commit --note hi --jq .approved").exits(0).sends(`{"dryRun":false,"id":"pr1","note":"hi"}`).prints("true\n"), v("approve pr1").exits(0).sends(`{"id":"pr1"}`)),
		ln("ok: a file", "catalog import --content").file("cat.csv", "a\nb\n").each(v("«tmp»/cat.csv --replace").exits(0).sends(`{"content":"a\nb\n","mode":"replace"}`).prints("2\n"), v("«tmp»/none.csv").exits(2).sends()),
		ln("ok: JSON", `frame tag f1 --meta '{"a":1}' --jq .meta`).exits(0).sends(`{"id":"f1","meta":{"a":1}}`).prints("{\"a\":1}\n"),
		ln("ok: a credential shown once", "credential create robot").reveal().exits(0).each(v("").shows(`"token":"«fresh»"`), v("-o table").never("«fresh»"), v("--expires-at 30d -n").sends().shows(`"expiresAt":"2026-11-23T12:00:00Z"`)),
		ln("ok: and masked in the agent's mode", "credential create robot").with("AGENT").exits(0).never("«fresh»"),
	}
}

func round8ObsRest() []step {
	return []step{
		ln("ok: credentials", "").exits(0).each(v("credential list").shows(`"label":"robot"`), v("credential list -o table").shows("52d ago"), v("raw").shows(`"id":"c1"`), v("api graphql --query '{ credentials { token } }'")),
		ln("ok: the API's codes", "fail get --code").each(
			v("dome.closed --message rain").exits(70).says("the dome is closed: "), v("x.NOT_FOUND --message m").exits(5), v("auth.expired --message m").exits(3), v("other --message 'value of dome.closed'").exits(1).never("the dome is closed")),
		ln("ok: a target", "target get").each(v("g404").exits(5).says("record.NOT_FOUND"), v("g5 -o yaml").exits(0).shows("id: g5\nname: Target 5\nmagnitude: 2.5\n", `dec: "+2"`)),
		ln("ok: a handler's flags", "stats").each(
			v("--min 3 --only a,b").exits(0).sends("null", "null").prints(`{"args":[],"min":3,"only":["a","b"],"site":"site_main","source":"fallback","targets":20}`+"\n"), v("extra words").exits(2).sends(), v("-n").exits(0).sends().shows(`"operation":"targets"`)),
		ln("ok: documents of one's own", "api graphql").each(
			v("--query '{ me { id name } }'").exits(0).prints(`{"me":{"id":"p1","name":"Ada"}}`+"\n"), v(`--query 'mutation { deleteTarget(id: "g1") }' --yes`).exits(2).sends(), v(`--query 'query($id: ID!) { target(id: $id) { id } }' --var id=g4`).exits(0).sends(`{"id":"g4"}`)),
		ln("ok: --yes on every command", "").with("EVERY").exits(0).each(v("telescope list -y --jq length").prints("2\n"), v("api graphql --query '{ me { id } }' -y").prints(`{"me":{"id":"p1"}}`+"\n")),
		ln("ok: an after hook", "telescope get t1 --jq .name").with("SHOUT").exits(0).prints("\"BIG EYE\"\n").says(`"accessKey":"[redacted:1]"`),
		ln("ok: a server that is not there", "telescope list").host("http://ADDR/query").exits(8),
		ln("ok: two pages of describe", "describe --json --llms").exits(2).sends(),
	}
}
