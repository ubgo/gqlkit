package clinic_test

import (
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

func clinicSteps() []h.Step {
	doses := "visit doses --visit-id v1 --doses "
	steps := []h.Step{
		h.Ln("F5: a switch that sends one of two texts, in describe", "describe --json pet tag").Exits(0).
			Shows(`"flag":"replace"`, `"kind":"bool"`, "merge", "--replace=false").Never(`"flag":"replace","arg":"replace","type":"String","kind":"string"`),
		h.Ln("F5: in help", "pet tag --help").Exits(0).Shows("merge", "--replace=false"),
		h.Ln("F5: a word after the switch is not its value", "pet tag vip p1 --replace merge").Exits(2).NotSent("tagPets"),
		h.Ln("F5: nor is false", "pet tag vip p1 --replace false").Exits(2).NotSent("tagPets"),
		h.Ln("F5: the other text", "pet tag vip p1 --replace=false").Exits(0).Sends("", `"petIds":["p1"],"replace":"merge"`),
		h.Ln("F5: the switch", "pet tag vip p1 p2 --replace").Exits(0).Sends("", `"petIds":["p1","p2"],"replace":"replace"`),
		h.Ln("F5: not given", "pet tag vip p1").Exits(2).NotSent("tagPets"),

		h.Ln("F9: an inverted switch in describe", "describe --json visit purge").Exits(0).
			Shows(`"flag":"really"`, `"default":false`).Never(`"default":true`),
		h.Ln("F9: another", "describe --json visit cancel").Exits(0).Shows(`"flag":"quiet"`, `"default":false`).Never(`"default":true`),
		h.Ln("F9: help says what it sends", "visit purge --help").Exits(0).Shows("--really", "dryRun"),
		h.Ln("F9: without it the server's dry run", "visit purge --before 365d --yes").Exits(0).Sends("", `"before":"2025-12-23T12:00:00Z"`).Never("dryRun"),
		h.Ln("F9: with it", "visit purge --before 365d --really --yes").Exits(0).Sends("", `"dryRun":false`),

		h.Ln("F10: a condition in code: two ids do not ask", "visit cancel v1 v2").Exits(0).Sends("", `"ids":["v1","v2"]`),
		h.Ln("F10: three do", "visit cancel v1 v2 v3").Exits(10).NotSent("cancelVisits"),
		h.Ln("F10: describe says there is a condition", "describe --json visit cancel").Exits(0).Shows(`"asks":"sometimes"`),
		h.Ln("F10: a jq condition", "visit purge --before 365d --really").Exits(10).NotSent("purgeVisits"),
		h.Ln("F10: the page says may ask", "describe --llms").Exits(0).Shows("May ask before it runs").Never("Asks before it runs"),

		h.Ln("F11: a list item without its required fields", doses+"'{}'").Exits(2).NotSent("recordDoses").Says("drug"),
		h.Ln("F11: one missing", doses+`'{"drug":"x"}'`).Exits(2).NotSent("recordDoses").Says("mg"),
		h.Ln("F11: one null", doses+`'{"drug":null,"mg":1}'`).Exits(2).NotSent("recordDoses").Says("drug"),
		h.Ln("F11: help names them", "visit doses --help").Exits(0).Shows("drug", "mg"),
		h.Ln("F11: describe names them", "describe --json visit doses").Exits(0).Shows("drug", "mg"),
		h.Ln("F11: an unknown field", doses+`'{"name":"x","mg":1}'`).Exits(2).NotSent("recordDoses").Says("drug, mg, times"),
		h.Ln("F11: right items", doses+`'{"drug":"x","mg":2}' --doses '{"drug":"y","mg":1.5}'`).Exits(0).Sends("", `"doses":[{"drug":"x","mg":2},{"drug":"y","mg":1.5}]`),

		h.Ln("F13: optional objects in the page's list of needs", "pet create --help").Exits(0).Shows("--insurance-policy string", "required with another field of insurance"),
		h.Ln("F13: without insurance", "pet create --name Tom").Exits(0).Sends("", `"input":{"name":"Tom"}`),

		h.Ln("F15: a secret that is not UTF-8", "owner reset-phrase o1 --phrase-stdin").Input("«latin»").Exits(2).NotSent("resetPortalPhrase").Says("UTF-8"),
		h.Ln("F15: a file", "visit letter v1 --text «tmp»/latin.txt").File("latin.txt", "caf\xe9 \xff end").Exits(2).NotSent("attachLetter").Says("UTF-8"),
		h.Ln("F15: a file from stdin", "visit letter v1 --text -").Input("caf\xe9").Exits(2).NotSent("attachLetter").Says("UTF-8"),
		h.Ln("F15: a word", `pet create --name $'caf\xe9'`).Exits(2).NotSent("createPet").Says("UTF-8"),

		h.Ln("F16: a field's schema default in help", "pet create --help").Exits(0).Shows("dog"),
		h.Ln("F16: an argument's", "visit list --help").Exits(0).Shows("NEWEST", "default 25"),
		h.Ln("F16: in the page", "describe --llms").Exits(0).Shows("NEWEST", "dog"),
	}
	return append(steps, []h.Step{
		h.Ln("task: a required field of an optional object", "pet create --name T --insurance-company ACME").Exits(2).NotSent("createPet").Says("input.insurance.policy is missing"),
		h.Ln("task: with its secret", "pet create --name T --insurance-company ACME --insurance-policy P1 --insurance-pin-stdin").Input("«phrase»").Exits(0).Sends("", `"insurance":{"company":"ACME","pin":"«phrase»","policy":"P1"}`),
		h.Ln("task: cancel three quietly", "visit cancel v1 v2 v3 --yes --quiet --reason snow").Exits(0).Sends("", `"ids":["v1","v2","v3"],"notify":false,"reason":"snow"`),
		h.Ln("task: a report since a time", "report --from 30d --json").Exits(0).Sends("", `"from":"2026-11-23T12:00:00Z"`).Prints(`{"visits":5,"revenueCents":1500}` + "\n"),
		h.Ln("task: a report, its own default format", "report --from 30d").Exits(0).Prints("visits: 5\nrevenueCents: 1500\n"),
		h.Ln("task: the clinic's own exit", "visit get closed").Exits(71),
		h.Ln("task: not found", "visit get v9").Exits(5),
		h.Ln("task: get, masked", "visit get v1").Exits(0),
		h.Ln("task: visits of a state since a time", "visit list --since 7d --state done,no_show --jq '.items|length'").Exits(0),
		h.Ln("task: count every visit", "visit list --all --jq length").Exits(0).Prints("5\n"),
		h.Ln("task: three visits", "visit list --limit 3 --select 'id at'").Exits(0),
		h.Ln("task: an alias", "v ls --limit 1 --select id").Exits(0),
		h.Ln("task: plan a visit", "visit plan --pet-id p1 --at +2d --notes limp").Exits(0).Sends("", `"at":"2026-12-25T12:00:00Z"`),
		h.Ln("task: a letter from a file", "visit letter v1 --text «tmp»/letter.txt").File("letter.txt", "Dear Bob\n").Exits(0).Sends("", `"text":"Dear Bob\n"`),
		h.Ln("task: a letter that is not there", "visit letter v1 --text 'Dear Bob'").Exits(2).NotSent("attachLetter"),
		h.Ln("task: reset a phrase", "owner reset-phrase o1 --phrase-stdin").Input("«phrase»").Exits(0).Sends("", `"phrase":"«phrase»"`),
		h.Ln("task: a pet with its tags", "pet create --name Tom --species cat --weight-kg 4.2 --tags a --tags b,c").Exits(0),
		h.Ln("task: every pet", "pet list --all").Exits(0),
		h.Ln("task: the clinic given", "pet list --limit 1 -c cl9").Exits(0).Sends(`"clinicId":"cl9"`),
		h.Ln("task: whoami in the mask mode", "whoami").With("AGENT").Exits(0),
	}...)
}
