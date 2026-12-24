package commands

import "strconv"

const (
	round9Network = `"network":"net1"`
	// round9Slow is an error that stands beside an answer.
	round9Slow = `"errors":[{"message":"slow replica"}]`
)

// round9AirFindings are the findings tester A shows with air itself: K7, K9,
// K10 and K12.
func round9AirFindings() []step {
	const (
		station = `{"data":{"stationBySlug":{"id":"st_9"}},` + round9Slow + `}`
		missing = `(the lookup of station failed; only lookups were sent)`
		coded   = `{"data":{"stationBySlug":{"id":"st_9"}},"errors":[{"message":"not you","extensions":{"code":"AUTH_ROLE"}}]}`
	)
	return []step{
		// 11 would tell a caller that the change ran and its data was printed.
		ln("K7: a lookup answered with data and an error stops the change", "station mute -s north -w net1").answer(station).exits(1).sends(`"station":"north"`).prints("").says(`"code":"api_error"`, "slow replica", "only lookups were sent"),
		ln("K7: with the exit of the error's code", "station mute -s north -w net1").answer(coded).exits(4).sends(`"station":"north"`).prints("").says("only lookups were sent"),
		ln("K7: a fallback too", "show delete sh1 --yes").answer(`{"data":{"currentNetwork":{"id":"net1"}},`+round9Slow+`}`).exits(1).sends("null").prints("").says(`"code":"api_error"`, "only lookups were sent"),
		ln("K7: beside the change's own answer it is partial", "station mute --station-id st_9").answer(`{"data":{"setMuted":true},` + round9Slow + `}`).exits(11).sends(`"stationId":"st_9"`).prints("true\n").says(`"code":"partial"`, "(the change had run)").never(missing),
		ln("K9: an age is shown as it is typed", "").exits(2).sends().says("7d (a week ago), +7d (a week ahead)").never("7d ago", "+7d ahead").each(
			v(`show list --since "7d ago"`), v(`episode schedule -s north --show-id s --day "+7d ahead" --start 20:00`), v("station mute -s south --until soon")),
		ln("K9: in help and describe", "").exits(0).shows("7d (a week ago)", "+7d (a week ahead)").never("7d ago", "+7d ahead").each(v("episode schedule --help"), v("show list --help"), v("describe --json episode schedule")),
		ln("K9, K10: in llms.txt", "describe --llms").exits(0).shows("7d (a week ago)", "`--tags` list of string, repeat the flag\n", "`--genres` list of enum, one of NEWS|JAZZ|ROCK|TALK, repeat the flag, or separate with commas").never("7d ago", "+7d ahead"),
		ln("K9: and so it runs", "").exits(0).each(
			v("show list -w net1 --since 7d --jq '.totalCount'").sends(`"since":"2026-12-16T12:00:00Z"`), v("episode schedule --station-id st_1 --show-id s --day +7d --start 20:00").sends(`"day":"2026-12-30"`)),
		ln("K10: how a list is given", "").exits(0).shows("repeat the flag").each(v("station stats --help"), v("describe --json station stats")),
		ln("K10: which flags split at commas", "station stats --station-id x").exits(0).each(
			v("--tags a,b --genres jazz,rock --ids 1,2").sends(`{"genres":["JAZZ","ROCK"],"ids":["1,2"],"stationId":"x","tags":["a,b"]}`), v("--tags a --tags b --ids 1 --ids 2").sends(`{"ids":["1","2"],"stationId":"x","tags":["a","b"]}`), v("--help").shows("or separate with commas")),
		// It was sent as the one ID ["ep1","ep2"].
		ln("K10: a JSON list as one ID", "episode prioritize").exits(2).sends().each(v(`--ids '["ep1","ep2"]' --priority low`), v(`'["ep1","ep2"]' --priority low`)),
		ln("K12: a dry run lists what the run sends", "show create -s south --title x").exits(0).each(
			v("--dry-run").sends().shows(`"fallback":"network"`, `"resolve":"stationId"`, `"minutes":60`), v("").sends("null", `{"network":"net1","station":"south"}`, `{"input":{"minutes":60,"stationId":"st_south","title":"x"},"networkId":"net1"}`)),
	}
}

// round9AirJobs are the 16 jobs tester A did from llms.txt and describe
// alone, one line for each step that sends something new.
func round9AirJobs() []step {
	return []step{
		ln("ok: the first jazz show of a station, by length", "show list -s north -w net1 --genre JAZZ --all --jq 'map(select(.minutes>40))|.[0].id'").exits(0).sends(`{"network":"net1","station":"north"}`, `"genre":"JAZZ"`).says(""),
		ln("ok: its host is the signed-in user", "show host sh2").exits(0).sends("null", "null", `{"hostId":"u7","id":"sh2","networkId":"net1"}`).shows(`"name":"Dana"`),
		ln("ok: an enum of lower-case values", "show update sh26 --minutes 45 --end DROP -w net1").exits(0).sends(`{"id":"sh26","networkId":"net1","patch":{"end":"drop","minutes":45}}`),
		ln("ok: a deletion asks", "show delete sh26 -w net1").each(v("").exits(10).sends(), v("--yes").exits(0).sends(`{"id":"sh26","networkId":"net1"}`).prints("true\n")),
		ln("ok: a show that is not there", "show get sh99 -w net1").exits(5),
		ln("ok: a day ahead, and a title with a comma", `episode schedule --station-id st_1 --show-id s --day +1d --start 20:00 --title "One, two" --tags a,b --tags c`).exits(0).sends(`{"input":{"showId":"s","slot":{"day":"2026-12-24","start":"20:00"},"tags":["a,b","c"],"title":"One, two"},"stationId":"st_1"}`),
		ln("ok: a password from stdin", "network link -w net1").input("«typed»\n").each(
			v("--user dana --password-stdin").exits(0).sends(`{"login":{"password":"«typed»","user":"dana"},"networkId":"net1"}`), v("--user d").exits(2).sends()),
		ln("ok: inside the whole object, from stdin only", "network link -w net1 --login-json").each(
			v("-").input(`{"user":"d","password":"«typed»"}`).exits(0).sends(`"password":"«typed»"`), v(`'{"user":"d","password":"typed-in-clear"}'`).exits(2).sends().never("typed-in-clear")),
		ln("ok: shows counted by genre", "show list --all -w net1 --jq 'group_by(.genre)|map({(.[0].genre):length})|add'").exits(0).prints(`{"JAZZ":7,"NEWS":6,"ROCK":6,"TALK":6}` + "\n"),
		ln("ok: a stream key is dots", "show get sh1 -w net1 --jq .streamKey").exits(0).prints(`"••••••"` + "\n"),
		ln("ok: and shown when asked for", "show get sh1 -w net1 --show-secrets --jq .streamKey").exits(0).reveal().shows("«stream»"),
		ln("ok: a key from stdin", "station set-key -s north -w net1 --key-stdin").input("«typed»\n").exits(0).sends(`"station":"north"`, `{"key":"«typed»","stationId":"st_north"}`),
		ln("ok: one show, two stations", "show copy sh2").each(v("--from-station-id a --to-station-id b").exits(0).sends(`{"fromStationId":"a","id":"sh2","toStationId":"b"}`), v("-s north").exits(2).sends()),
		ln("ok: a season's default, the app's and one typed", "network quota -w net1").exits(0).each(v("").sends(`{"networkId":"net1","season":"2026"}`), v("--season 2025").sends(`"season":"2025"`)),
		ln("ok: the app's before the default", "network quota -w net1").env("AIR_season", "2024").exits(0).sends(`"season":"2024"`),
		ln("ok: words as ids", "episode prioritize ep1 ep2 --priority high").exits(0).sends(`{"ids":["ep1","ep2"],"priority":"HIGH"}`).shows("ep2"),
		ln("ok: a file and options", "station import -s north -w net1").file("list.txt", "a\nb").file("opt.json", `{"min":31}`).each(
			v("--data «tmp»/list.txt --options @«tmp»/opt.json").exits(0).sends(`"station"`, `{"data":"a\nb","options":{"min":31},"stationId":"st_north"}`), v("--data - --options '{\"a\":1}'").input("x").exits(0).sends(`"station"`, `"data":"x"`), v("--data nofile.txt").exits(2).sends()),
		ln("ok: a purge asks below a week", "episode purge -s north -w net1").each(
			v("--days 3 --dry-run").exits(0).sends().shows(`"confirm":"Purge episodes older than 3 days of north?"`), v("--days 3").exits(10).sends(`"station"`), v("--days 3 --yes").exits(0).sends(`"station"`, `"opts":{"days":3}`), v("--days 90").exits(0).sends(`"station"`, `"days":90`), v("").exits(10).sends(`"station"`)),
		ln("ok: muted for two hours", "station mute -s south -w net1").each(v("--until +2h").exits(0).sends(`"station":"south"`, `"until":"2026-12-23T14:00:00Z"`), v("--muted=false").exits(0).sends(`"station"`, `"muted":false`), v("--muted false").exits(2).sends()),
		ln("ok: no station at all", "station mute").exits(2).sends().says("--station"),
		ln("ok: a document of one's own", "api graphql").each(
			v(`--query 'query($id: ID!) { a: show(networkId: "net1", id: $id) { title streamKey } }' --var id=1`).exits(0).sends(`{"id":"1"}`).prints(`{"a":{"title":"Show 1","streamKey":"••••••"}}`+"\n"),
			v(`--query 'query($n: Int) { stations(limit: $n) { id } }' --var n=2`).exits(0).sends(`{"n":2}`)),
		ln("ok: a secret in a document of one's own", `api graphql --query 'mutation($p: String!) { linkPartner(networkId: "net1", login: {user: "u", password: $p}) }' --var-stdin p`).input("«typed»").exits(0).sends(`{"p":"«typed»"}`),
	}
}

// round9AirRuns are lines of "Checked and right".
func round9AirRuns() []step {
	failed := func(status int, body string) step { return v("").mode("raw " + strconv.Itoa(status) + " " + body) }
	coded := func(code string) step { return failed(200, `{"errors":[{"message":"no","extensions":{"code":"`+code+`"}}]}`) }
	return []step{
		ln("ok: where each value came from", "whereami").exits(0).each(
			v("").shows(`"network":["net1","fallback"]`, `"season":["2026","default"]`), v("-s north --season 2020").shows(`"station":["north","flag"]`, `"season":["2020","flag"]`)),
		ln("ok: a call from Go is as the command", "call").exits(0).each(
			v(`"show list" '{"first":2}' --jq '.nodes|map(.id)'`).sends("null", `{"first":2,"networkId":"net1"}`).prints(`["sh1","sh2"]`+"\n"), v(`"show list" '{"genre":"jazz"}' --every --jq length`).sends("null", `"genre":"JAZZ"`).prints("7\n"),
			v(`"station mute" '{}' -s south`).sends("null", `"station":"south"`, `"stationId":"st_south"`)),
		ln("ok: but never asks: the handler does", "call").exits(0).each(v(`"show delete" '{"id":"sh9"}'`).sends("null", `"id":"sh9"`), v(`"episode purge" '{"opts":{"days":1}}' -s north`).sends("null", `"station"`, `"days":1`)),
		ln("ok: stations in pages", "station list").exits(0).each(
			v("--limit 5 --offset 10 -w net1 --jq 'map(.id)'").prints(`["st10","st11"]`+"\n"), v("--all -w net1 --jq length").prints("12\n"), v("--city Oslo --all -w net1 --jq length").sends(`"city":"Oslo"`).prints("12\n")),
		ln("ok: shows by cursor", "show list -w net1").exits(0).each(
			v("--limit 3 --select 'id title host { name }' --jq 'map(.id)'").sends(`"first":3`).prints(`["sh1","sh2","sh3"]`+"\n"), v("--after c20 --all --jq length").prints("5\n"), v("--first 3 --jq '.pageInfo.endCursor'").prints(`"c3"`+"\n")),
		ln("ok: episodes by page", "episode get --station-id st_1 --all --jq 'map(.number)|add'").exits(0).prints("91\n"),
		ln("ok: a group alone is its list", "show -w net1 --first 2 --jq '.nodes|map(.id)'").exits(0).sends(`"first":2`).prints(`["sh1","sh2"]` + "\n"),
		ln("ok: flags before the command's name", "").exits(0).each(v("-w net2 network quota").sends(`"networkId":"net2"`), v("--json show get sh1 -w n2").sends(`"networkId":"n2"`)),
		ln("ok: the error map", "me").sends("null").each(
			coded("SHOW_LOCKED").exits(6).says("the show is locked: no"), coded("KEY_EXPIRED").exits(70).says("sign in again"), coded("show.NOT_FOUND").exits(5), coded("AUTH_ROLE_X").exits(4), coded("AUTH_X").exits(3), coded("LIMIT.DAY").exits(7),
			failed(200, `{"errors":[{"message":"no","extensions":{"code":42}}]}`).exits(6), failed(502, "<html>").exits(8), failed(429, "{}").exits(7), failed(200, "{}").exits(1)),
	}
}
