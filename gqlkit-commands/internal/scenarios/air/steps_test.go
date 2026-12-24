package air_test

import (
	"strconv"

	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// airFindings are the findings tester A shows with air itself: K7, K9,
// K10 and K12.
func airFindings() []h.Step {
	const (
		station = `{"data":{"stationBySlug":{"id":"st_9"}},` + slow + `}`
		missing = `(the lookup`
		coded   = `{"data":{"stationBySlug":{"id":"st_9"}},"errors":[{"message":"not you","extensions":{"code":"AUTH_ROLE"}}]}`
	)
	return []h.Step{
		// 11 would tell a caller that the change ran and its data was printed.
		h.Ln("K7: a lookup answered with data and an error stops the change", "station mute -s north -w net1").Answer(station).Exits(1).Sends(`"station":"north"`).Prints("").Says(`"code":"api_error"`, "slow replica", "(the lookup FindStation failed) (only lookups were sent)"),
		h.Ln("K7: with the exit of the error's code", "station mute -s north -w net1").Answer(coded).Exits(4).Sends(`"station":"north"`).Prints("").Says("(the lookup FindStation failed) (only lookups were sent)"),
		h.Ln("K7: a fallback too", "show delete sh1 --yes").Answer(`{"data":{"currentNetwork":{"id":"net1"}},`+slow+`}`).Exits(1).Sends("null").Prints("").Says(`"code":"api_error"`, "(the lookup KeyNetwork failed) (only lookups were sent)"),
		h.Ln("K7: beside the change's own answer it is partial", "station mute --station-id st_9").Answer(`{"data":{"setMuted":true},`+slow+`}`).Exits(11).Sends(`"stationId":"st_9"`).Prints("true\n").Says(`"code":"partial"`, "(the change had run)").Never(missing),
		h.Ln("K9: an age is shown as it is typed", "").Exits(2).Sends().Says("7d (a week ago)", "+2h (in two hours)").Never("7d ago", "+7d ahead").Each(
			h.V(`show list --since "7d ago"`), h.V(`episode schedule -s north --show-id s --day "+7d ahead" --start 20:00`), h.V("station mute -s south --until soon")),
		h.Ln("K9: in help and describe", "").Exits(0).Shows("7d (a week ago)", "+7d (a week ahead)").Never("7d ago", "+7d ahead").Each(h.V("episode schedule --help"), h.V("show list --help"), h.V("describe --json episode schedule")),
		h.Ln("K9, K10: in llms.txt", "describe --llms").Exits(0).Shows("7d (a week ago)", "`--tags` string, a list: (repeat it)\n", "of NEWS|JAZZ|ROCK|TALK (repeat it, or split at commas)").Never("7d ago", "+7d ahead"),
		h.Ln("K9: and so it runs", "").Exits(0).Each(
			h.V("show list -w net1 --since 7d --jq '.totalCount'").Sends(`"since":"2026-12-16T12:00:00Z"`), h.V("episode schedule --station-id st_1 --show-id s --day +7d --start 20:00").Sends(`"day":"2026-12-30"`)),
		// Noted difference: describe says "repeat", not how in words.
		h.Ln("K10: how a list is given", "").Exits(0).Each(h.V("station stats --help").Shows("(repeat it)"), h.V("describe --json station stats").Shows(`"repeat":true`)),
		h.Ln("K10: which flags split at commas", "station stats --station-id x").Exits(0).Each(
			h.V("--tags a,b --genres jazz,rock --ids 1,2").Sends(`{"genres":["JAZZ","ROCK"],"ids":["1,2"],"stationId":"x","tags":["a,b"]}`), h.V("--tags a --tags b --ids 1 --ids 2").Sends(`{"ids":["1","2"],"stationId":"x","tags":["a","b"]}`), h.V("--help").Shows("or split at commas")),
		// It was sent as the one ID ["ep1","ep2"].
		h.Ln("K10: a JSON list as one ID", "episode prioritize").Exits(2).Sends().Each(h.V(`--ids '["ep1","ep2"]' --priority low`), h.V(`'["ep1","ep2"]' --priority low`)),
		h.Ln("K12: a dry run lists what the run sends", "show create -s south --title x").Exits(0).Each(
			h.V("--dry-run").Sends().Shows(`"stationId":"$lookup:input.stationId"`, `"minutes":60`), h.V("").Sends("null", `{"network":"net1","station":"south"}`, `{"input":{"genre":"TALK","minutes":60,"stationId":"st_south","title":"x"},"networkId":"net1"}`)),
	}
}

// airJobs are the 16 jobs tester A did from llms.txt and describe
// alone, one line for each step that sends something new.
func airJobs() []h.Step {
	return []h.Step{
		h.Ln("ok: the first jazz show of a station, by length", "show list -s north -w net1 --genre JAZZ --all --jq 'map(select(.minutes>40))|.[0].id'").Exits(0).Sends(`{"network":"net1","station":"north"}`, `"genre":"JAZZ"`).Says(""),
		h.Ln("ok: its host is the signed-in user", "show host sh2").Exits(0).Sends("null", "null", `{"hostId":"u7","id":"sh2","networkId":"net1"}`).Shows(`"name":"Dana"`),
		h.Ln("ok: an enum of lower-case values", "show update sh26 --minutes 45 --end DROP -w net1").Exits(0).Sends(`{"id":"sh26","networkId":"net1","patch":{"end":"drop","minutes":45}}`),
		h.Ln("ok: a deletion asks", "show delete sh26 -w net1").Each(h.V("").Exits(10).Sends(), h.V("--yes").Exits(0).Sends(`{"id":"sh26","networkId":"net1"}`).Prints("true\n")),
		h.Ln("ok: a show that is not there", "show get sh99 -w net1").Exits(5),
		h.Ln("ok: a day ahead, and a title with a comma", `episode schedule --station-id st_1 --show-id s --day +1d --start 20:00 --title "One, two" --tags a,b --tags c`).Exits(0).Sends(`{"input":{"showId":"s","slot":{"day":"2026-12-24","start":"20:00"},"tags":["a,b","c"],"title":"One, two"},"stationId":"st_1"}`),
		h.Ln("ok: a phrase from stdin", "network link -w net1").Input("«typed»\n").Each(
			h.V("--user dana --phrase-stdin").Exits(0).Sends(`{"login":{"phrase":"«typed»","user":"dana"},"networkId":"net1"}`), h.V("--user d").Exits(2).Sends()),
		h.Ln("ok: inside the whole object, from stdin only", "network link -w net1 --login-json").Each(
			h.V("-").Input(`{"user":"d","phrase":"«typed»"}`).Exits(0).Sends(`"phrase":"«typed»"`), h.V(`'{"user":"d","phrase":"typed-in-clear"}'`).Exits(2).Sends().Never("typed-in-clear")),
		h.Ln("ok: shows counted by genre", "show list --all -w net1 --jq 'group_by(.genre)|map({(.[0].genre):length})|add'").Exits(0).Prints(`{"JAZZ":7,"NEWS":6,"ROCK":6,"TALK":6}` + "\n"),
		h.Ln("ok: a stream key is dots", "show get sh1 -w net1 --jq .streamKey").Exits(0).Prints(`"••••••"` + "\n"),
		h.Ln("ok: and shown when asked for", "show get sh1 -w net1 --show-secrets --jq .streamKey").Exits(0).Reveal().Shows("«stream»"),
		h.Ln("ok: a key from stdin", "station set-key -s north -w net1 --key-stdin").Input("«typed»\n").Exits(0).Sends(`"station":"north"`, `{"key":"«typed»","stationId":"st_north"}`),
		h.Ln("ok: one show, two stations", "show copy sh2").Each(h.V("--from-station-id a --to-station-id b").Exits(0).Sends(`{"fromStationId":"a","id":"sh2","toStationId":"b"}`), h.V("-s north").Exits(2).Sends()),
		h.Ln("ok: a season's default, the app's and one typed", "network quota -w net1").Exits(0).Each(h.V("").Sends(`{"networkId":"net1","season":"2026"}`), h.V("--season 2025").Sends(`"season":"2025"`)),
		h.Ln("ok: the app's before the default", "network quota -w net1").Env("AIR_season", "2024").Exits(0).Sends(`"season":"2024"`),
		h.Ln("ok: words as ids", "episode prioritize ep1 ep2 --priority high").Exits(0).Sends(`{"ids":["ep1","ep2"],"priority":"HIGH"}`).Shows("ep2"),
		h.Ln("ok: a file and options", "station import -s north -w net1").File("list.txt", "a\nb").File("opt.json", `{"min":31}`).Each(
			h.V("--data «tmp»/list.txt --options @«tmp»/opt.json").Exits(0).Sends(`"station"`, `{"data":"a\nb","options":{"min":31},"stationId":"st_north"}`), h.V("--data - --options '{\"a\":1}'").Input("x").Exits(0).Sends(`"station"`, `"data":"x"`), h.V("--data nofile.txt").Exits(2).Sends()),
		h.Ln("ok: a purge asks below a week", "episode purge -s north -w net1").Each(
			h.V("--days 3 --dry-run").Exits(0).Sends().Shows(`"confirm":"Purge episodes older than 3 days of north?"`), h.V("--days 3").Exits(10).Sends(`"station"`), h.V("--days 3 --yes").Exits(0).Sends(`"station"`, `"opts":{"days":3}`), h.V("--days 90").Exits(0).Sends(`"station"`, `"days":90`), h.V("").Exits(10).Sends(`"station"`)),
		h.Ln("ok: muted for two hours", "station mute -s south -w net1").Each(h.V("--until +2h").Exits(0).Sends(`"station":"south"`, `"until":"2026-12-23T14:00:00Z"`), h.V("--muted=false").Exits(0).Sends(`"station"`, `"muted":false`), h.V("--muted false").Exits(2).Sends()),
		h.Ln("ok: no station at all", "station mute").Exits(2).Sends().Says("--station"),
		h.Ln("ok: a document of one's own", "api graphql").Each(
			h.V(`--query 'query($id: ID!) { a: show(networkId: "net1", id: $id) { title streamKey } }' --var id=1`).Exits(0).Sends(`{"id":"1"}`).Prints(`{"a":{"title":"Show 1","streamKey":"••••••"}}`+"\n"),
			h.V(`--query 'query($n: Int) { stations(limit: $n) { id } }' --var n=2`).Exits(0).Sends(`{"n":2}`)),
		h.Ln("ok: a secret in a document of one's own", `api graphql --query 'mutation($p: String!) { linkPartner(networkId: "net1", login: {user: "u", phrase: $p}) }' --var-stdin p`).Input("«typed»").Exits(0).Sends(`{"p":"«typed»"}`),
	}
}

// airRuns are lines of "Checked and right".
func airRuns() []h.Step {
	failed := func(status int, body string) h.Step { return h.V("").Mode("raw " + strconv.Itoa(status) + " " + body) }
	coded := func(code string) h.Step {
		return failed(200, `{"errors":[{"message":"no","extensions":{"code":"`+code+`"}}]}`)
	}
	return []h.Step{
		h.Ln("ok: the network and the station", "whereami").Exits(0).Each(
			h.V("").Shows(`"network":"net1"`), h.V("-s north -w net2").Shows(`"station":"north"`, `"network":"net2"`)),
		h.Ln("ok: stations in pages", "station list").Exits(0).Each(
			h.V("--limit 5 --offset 10 -w net1 --jq 'map(.id)'").Prints(`["st10","st11"]`+"\n"), h.V("--all -w net1 --jq length").Prints("12\n"), h.V("--city Oslo --all -w net1 --jq length").Sends(`"city":"Oslo"`, `"city":"Oslo"`).Prints("12\n")),
		h.Ln("ok: shows by cursor", "show list -w net1").Exits(0).Each(
			h.V("--limit 3 --select 'id title host { name }' --jq 'map(.id)'").Sends(`"first":3`).Prints(`["sh1","sh2","sh3"]`+"\n"), h.V("--after c20 --all --jq length").Prints("5\n"), h.V("--first 3 --jq '.pageInfo.endCursor'").Prints(`"c3"`+"\n")),
		h.Ln("ok: episodes by page", "episode list --station-id st_1 --all --jq 'map(.number)|add'").Exits(0).Prints("91\n"),
		h.Ln("ok: a group alone is its list", "show -w net1 --first 2 --jq '.nodes|map(.id)'").Exits(0).Sends(`"first":2`).Prints(`["sh1","sh2"]` + "\n"),
		h.Ln("ok: flags before the command's name", "").Exits(0).Each(h.V("-w net2 network quota").Sends(`"networkId":"net2"`)),
		h.Ln("ok: noted difference: a runner flag before the command's name", "--json show get sh1 -w n2").Exits(2).Sends(),
		h.Ln("ok: the error map", "me").Sends("null").Each(
			coded("SHOW_LOCKED").Exits(6).Says("SHOW_LOCKED"), coded("KEY_EXPIRED").Exits(70).Says("KEY_EXPIRED"), coded("show.NOT_FOUND").Exits(5), coded("AUTH_ROLE_X").Exits(4), coded("AUTH_X").Exits(3), coded("LIMIT.DAY").Exits(7),
			failed(200, `{"errors":[{"message":"no","extensions":{"code":42}}]}`).Exits(6), failed(502, "<html>").Exits(8), failed(429, "{}").Exits(7), failed(200, "{}").Exits(1)),
	}
}
