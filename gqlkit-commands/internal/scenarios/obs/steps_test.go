package obs_test

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// ids are the lines of the items from a to b.
func ids(letter string, a, b int, line string) string {
	var out strings.Builder
	for i := a; i <= b; i++ {
		fmt.Fprintf(&out, line+"\n", fmt.Sprint(letter, i))
	}
	return out.String()
}

func steps() []h.Step {
	return slices.Concat(obsFindings(), obsReads(), obsLists(), obsWrites(), obsRest())
}

// obsFindings are the findings the upgrade showed. J1, what the first
// regeneration says, has its test in the generator.
func obsFindings() []h.Step {
	return []h.Step{
		h.Ln("J2: every run starts where it is told", "log list").Exits(0).Each(
			h.V("--help").Shows("--offset int", "(default 0)"), h.V("--offset 2").Sends(`{"offset":2}`).Shows("line 3"), h.V("--offset 2 --limit 3").Sends(`{"limit":3,"offset":2}`).Prints("\"line 3\"\n\"line 4\"\n\"line 5\"\n"),
			h.V("--offset 2 --all").Sends(`"offset":2`, `"offset":12`, `"offset":17`).Prints(ids("line ", 3, 17, `"%s"`)), h.V("--offset 0 --limit 1").Sends(`{"limit":1,"offset":0}`).Prints("\"line 1\"\n"), h.V("--all --offset 15").Prints("\"line 16\"\n\"line 17\"\n")),
		h.Ln("J3: a flag of the app's of a word's name", "target delete g1").On(withID).Exits(-1).Sends().Says("target delete: --id clashes with a flag of the app"),
		h.Ln("J3: with none, the word's flag is a second way", "telescope get").Exits(0).Each(h.V("t1").Sends("null", `{"id":"t1","siteId":"site_main"}`), h.V("--id t1").Sends("null", `{"id":"t1","siteId":"site_main"}`)),
	}
}

func obsReads() []h.Step {
	const (
		mine = `{"siteId":"site_main"}`
		mask = "••••••"
	)
	return []h.Step{
		h.Ln("ok: a list", "telescope list").Exits(0).Sends("null", mine).Each(
			h.V("").Shows(`"accessKey":"`+mask+`"`).Never("serial"), h.V("-o table").Prints("ID  NAME     OWNER  INSTALLED ON  DOME\nt1  Big Eye  Ada    2020-03-04    North (12.5 m)\nt2  Dish                          South (9 m)\n"),
			h.V("-o ids").Prints("t1\nt2\n"), h.V("-o card").Prints("[t1] Big Eye\n[t2] Dish\n"), h.V("-o line").Prints("t1=Big Eye\nt2=Dish\n"), h.V("--jq '.[].name'").Prints("\"Big Eye\"\n\"Dish\"\n"), h.V("-o table --jq '.[0].name'").Prints("Big Eye\n")),
		h.Ln("ok: a wrong line sends nothing", "telescope list").Exits(2).Sends().Each(h.V("--json -o yaml"), h.V("-o nope"), h.V("--jq '.['"), h.V("--bogus")),
		h.Ln("ok: a group's other names", "").Exits(0).Each(h.V("telescope ls -o ids").Prints("t1\nt2\n"), h.V("scope get t1 --jq .id").Prints("\"t1\"\n"), h.V("t -o ids").Prints("t1\nt2\n"), h.V("telescope -o ids").Prints("t1\nt2\n")),
		h.Ln("ok: names nobody has", "").Exits(2).Sends().Each(h.V("telescope bogus"), h.V("bogus"), h.V("help bogus"), h.V("people list")),
		h.Ln("ok: nobody of that id", "t get t9").Exits(5).Sends("null", `"id":"t9"`),
		h.Ln("ok: an enum in any case", "telescope list --band radio -o ids").Exits(0).Sends("null", `"band":"RADIO"`).Prints("t2\n"),
		h.Ln("ok: a secret under any name", "telescope get t1 --select 'id accessKey k: accessKey'").Exits(0).Prints(`{"id":"t1","accessKey":"` + mask + `","k":"` + mask + `"}` + "\n"),
		h.Ln("ok: a secret asked for", "telescope get t1 --show-secrets --jq .accessKey").Reveal().Exits(0).Prints(`"«scope»"` + "\n"),
		h.Ln("ok: a dome by its name", "telescope move t1").Each(
			h.V("--dome South").Exits(0).Sends("null", `{"dome":"South","site":"site_main"}`, `{"domeId":"d2","id":"t1","siteId":"site_main"}`), h.V("--dome Nope").Exits(5).Sends("null", `"dome":"Nope"`).Says("no dome "),
			h.V("--dome South --dry-run").Exits(0).Sends().Shows(`"domeId":"$lookup:domeId"`, "currentSite"), h.V("--dome-id d1 -n").Exits(0).Sends().Shows(`"domeId":"d1"`).Never("domeByName"), h.V("").Exits(2).Sends("null").Says("--dome")),
		h.Ln("ok: nights", "night").Exits(0).Each(
			h.V("list --state open --since 7d --dry-run").Sends().Shows(`"filter":{"since":"2026-12-16T12:00:00Z","state":"OPEN"}`), h.V("list --limit 3 -n").Sends().Shows(`"filter":{"limit":3}`), h.V("get n1 --jq .state").Sends(`{"id":"n1"}`).Prints("\"CLOSED\"\n"),
			h.V("close n1 --reason wind --jq .id").Sends(`{"id":"n1","reason":"wind"}`).Prints("\"n1\"\n").Says("closing"), h.V("open n1 --at 2026-12-01 -n").Sends().Shows(`"at":"2026-12-01T00:00:00Z"`)),
		h.Ln("ok: a night's words", "night").Exits(2).Sends().Each(h.V("get"), h.V("get n1 n2"), h.V("close n1")),
		h.Ln("ok: no such night", "night open n9").Exits(5).Sends(`{"id":"n9"}`).Says("record.NOT_FOUND"),
		h.Ln("ok: settings", "setting list").Exits(0).Sends("null", mine).Each(
			h.V("").Prints("SITE_URL=https://obs.example.com\nDOOR='"+mask+"'\nEMPTY=''\n"), h.V("-f json").Shows(`"DOOR":"`+mask+`"`, `"EMPTY":null`), h.V("-o json").Shows(`"SITE_URL":"https://obs.example.com"`), h.V("-f table").Shows("KEY       VALUE"), h.V("--format json --json").Shows(`"DOOR":"`+mask+`"`)),
		h.Ln("ok: settings shown", "setting list --show-secrets").Reveal().Exits(0).Shows("DOOR=«setting»\n"),
		h.Ln("ok: one row or value as a table", "").Exits(0).Each(h.V("whoami --jq .name -o table").Prints("Ada\n"), h.V("report usage --from 2026-12-01 -o table").Shows("BAND     NIGHTS  HOURS\nRADIO    3       20.5\n")),
		h.Ln("ok: no --limit where nothing is paged", "person list --limit 1").Exits(2).Sends(),
		h.Ln("ok: a selection that names nothing", "whoami --select 'id name { }'").Exits(2).Sends(),
		h.Ln("ok: a hidden command runs", "dome find --name South").Exits(0).Sends("null", `{"name":"South","siteId":"site_main"}`),
		h.Ln("ok: a list of lists is one flag", "seeing get").Each(h.V("--grid '[[1,2],[3]]'").Exits(0).Sends(`{"grid":[[1,2],[3]]}`), h.V("--grid '[1,2]' --grid '[3]'").Exits(2).Sends()),
		h.Ln("ok: the site from the API, or a flag", "weather").Exits(0).Each(h.V("").Sends("null", mine).Prints("\"clear over site_main\"\n"), h.V("-s a").Sends(`{"siteId":"a"}`), h.V("-o table").Prints("clear over site_main\n")),
		h.Ln("ok: a flag given empty or twice", "weather").Exits(2).Sends().Each(h.V("--site ''"), h.V("-s a -s b")),
		h.Ln("ok: from the app", "weather").Env("SITE", "site_b").Exits(0).Sends(`{"siteId":"site_b"}`),
		h.Ln("ok: which knows it empty", "weather").Env("SITE", "").Exits(0).Sends("null", mine),
	}
}

// obsLists are the paged lists: ten a page, forty a run.
func obsLists() []h.Step {
	const capped = "paging_capped"
	return []h.Step{
		h.Ln("ok: a Relay list", "target list").Each(
			h.V("--first 3 --jq '.edges | length'").Exits(0).Sends(`{"first":3}`).Prints("3\n"), h.V("--limit 3 -o ids").Exits(0).Sends(`{"first":3}`).Prints("g1\ng2\ng3\n"), h.V("--all --limit 2 -o ids").Exits(0).Sends(`{"first":2}`).Prints("g1\ng2\n"),
			h.V("--all --json").Exits(11).Sends(`"first":10`, `"after":"g10"`, `"after":"g20"`, `"after":"g30"`).Shows(`"id":"g40"`).Says(capped), h.V("--all --jq length").Exits(11).Prints("40\n").Says(capped), h.V("--limit 45 --jq length").Exits(0).Prints("45\n")),
		h.Ln("ok: a cursor list", "frame list").Exits(0).Each(h.V("--limit 2 -o ids").Sends(`{"limit":2}`).Prints("f1\nf2\n"), h.V("--all -o ids").Sends(`{"limit":10}`, `"after":"f10"`, `"after":"f20"`).Prints(ids("f", 1, 23, "%s"))),
		h.Ln("ok: a numbered list", "proposal list").Exits(0).Each(h.V("--all --jq length").Sends(`{"page":1,"perPage":10}`, `{"page":2,"perPage":10}`).Prints("12\n"), h.V("--page 2 --all --jq '.[0].id'").Prints("\"pr6\"\n"), h.V("-o ids").Prints(ids("pr", 1, 5, "%s"))),
	}
}

func obsWrites() []h.Step {
	const target = `'{"name":"M31","coords":{"ra":"1","dec":"2"}}'`
	return []h.Step{
		h.Ln("ok: a target", "target create").Each(
			h.V("--input-json "+target+" --magnitude 3.4").Exits(0).Sends(`{"input":{"coords":{"dec":"2","ra":"1"},"magnitude":3.4,"name":"M31"}}`), h.V("--input-json "+target+" --name M32").Exits(2).Sends().Says("--name"),
			h.V("--name M31").Exits(2).Sends().Says("coords", "--input-json"), h.V(`--input-json '{"name":"x"}'`).Exits(2).Sends().Says("coords")),
		h.Ln("ok: lists split at commas", "target update g1 --tags a,b --tags c").Exits(0).Sends(`{"id":"g1","tags":["a","b","c"]}`),
		h.Ln("ok: a question of the app's code", "target delete").Each(h.V("g1").Exits(0).Sends(`{"id":"g1"}`), h.V("g1 --force").Exits(10).Sends(), h.V("g1 --force --yes").Exits(0).Sends(`{"force":true,"id":"g1"}`), h.V("''").Exits(2).Sends()),
		h.Ln("ok: its words on a terminal", "target delete g1 --force").Term("in,out,err").Each(h.V("").Input("y\n").Exits(0).Sends(`"id":"g1"`).Says("Delete target g1 for good?"), h.V("").Input("n\n").Exits(10).Sends()),
		h.Ln("ok: one with a list in it", "setting delete A,B C").Each(h.V("").Exits(10).Sends("null"), h.V("--yes").Exits(0).Sends("null", `{"keys":["A","B","C"],"siteId":"site_main"}`).Prints("3\n"), h.V("-n").Exits(0).Sends().Shows(`"confirm":"Delete [\"A\"`)),
		h.Ln("ok: one with a condition", "credential revoke").Each(h.V("c1").Exits(0).Sends(`{"ids":["c1"]}`), h.V("c1 c2").Exits(10).Sends(), h.V("c1,c2 -y").Exits(0).Sends(`{"ids":["c1","c2"]}`)),
		h.Ln("ok: a secret from stdin", "setting set DOOR").Input("«typed»\n").Each(h.V("--value-stdin").Exits(0).Sends("null", `"value":"«typed»"`), h.V("--value x").Exits(2).Sends(), h.V("").Exits(2).Sends().Says("--value-stdin")),
		h.Ln("ok: a handler's secret", "credential rotate c1 --key-stdin").Input("«typed»\n").Sends().Each(h.V("-y").Exits(0).Shows(`"len":14`), h.V("").Exits(10)),
		h.Ln("ok: a login", "login --user bot --pin-stdin").Input("«typed»\n").Exits(0).Sends(`{"input":{"pin":"«typed»","user":"bot"}}`),
		h.Ln("ok: no secret in inline JSON", `login --input-json '{"user":"b","pin":"p"}'`).Exits(2).Sends().Says("can hold a secret (pin)"),
		h.Ln("ok: proposals", "proposal").Each(
			h.V(`submit --input-json '{"title":"T","hours":4,"budget":{"currency":"EUR"}}'`).Exits(2).Sends().Says("input.budget.amount"), h.V("approve pr1 --commit --note hi --jq .approved").Exits(0).Sends(`{"dryRun":false,"id":"pr1","note":"hi"}`).Prints("true\n"), h.V("approve pr1").Exits(0).Sends(`{"id":"pr1"}`)),
		h.Ln("ok: a file", "catalog import --content").File("cat.csv", "a\nb\n").Each(h.V("«tmp»/cat.csv --replace").Exits(0).Sends(`{"content":"a\nb\n","mode":"replace"}`).Prints("2\n"), h.V("«tmp»/none.csv").Exits(2).Sends()),
		h.Ln("ok: JSON", `frame tag f1 --meta '{"a":1}' --jq .meta`).Exits(0).Sends(`{"id":"f1","meta":{"a":1}}`).Prints("{\"a\":1}\n"),
		h.Ln("ok: a credential shown once", "credential create robot").Reveal().Exits(0).Each(h.V("").Shows(`"token":"«fresh»"`), h.V("-o table").Never("«fresh»"), h.V("--expires-at 30d -n").Sends().Shows(`"expiresAt":"2026-11-23T12:00:00Z"`)),
		h.Ln("ok: and masked in the agent's mode", "credential create robot").With("AGENT").Exits(0).Never("«fresh»"),
	}
}

func obsRest() []h.Step {
	return []h.Step{
		h.Ln("ok: credentials", "").Exits(0).Each(h.V("credential list").Shows(`"label":"robot"`), h.V("credential list -o table").Shows("52d ago"), h.V("raw").Shows(`"id":"c1"`), h.V("api graphql --query '{ credentials { token } }'")),
		h.Ln("ok: the API's codes", "fail get --code").Each(
			h.V("dome.closed --message rain").Exits(70).Says("rain", "dome.closed"), h.V("x.NOT_FOUND --message m").Exits(5), h.V("auth.expired --message m").Exits(3), h.V("other --message 'value of dome.closed'").Exits(1).Never("the dome is closed")),
		h.Ln("ok: a target", "target get").Each(h.V("g404").Exits(5).Says("record.NOT_FOUND"), h.V("g5 -o yaml").Exits(0).Shows("id: g5\nname: Target 5\nmagnitude: 2.5\n", `dec: "+2"`)),
		h.Ln("ok: a handler's flags", "stats").Each(
			h.V("--min 3 --only a,b").Exits(0).Sends("null", "null").Prints(`{"min":3,"only":["a","b"],"site":"site_main","targets":20}`+"\n"), h.V("extra words").Exits(2).Sends(), h.V("-n").Exits(0).Sends().Shows("currentSite")),
		h.Ln("ok: documents of one's own", "api graphql").Each(
			h.V("--query '{ me { id name } }'").Exits(0).Prints(`{"me":{"id":"p1","name":"Ada"}}`+"\n"), h.V(`--query 'mutation { deleteTarget(id: "g1") }' --yes`).Exits(2).Sends(), h.V(`--query 'query($id: ID!) { target(id: $id) { id } }' --var id=g4`).Exits(0).Sends(`{"id":"g4"}`)),
		h.Ln("ok: a server that is not there", "telescope list").Host("http://ADDR/query").Exits(8),
		h.Ln("ok: two pages of describe", "describe --json --llms").Exits(2).Sends(),
	}
}

// withID is an app with an --id of its own on every command.
func withID(root *cobra.Command, o commands.Options, r *h.Run) (h.Executor, error) {
	root.PersistentFlags().String("id", "", "the caller's id")
	return mount(root, o, r)
}
