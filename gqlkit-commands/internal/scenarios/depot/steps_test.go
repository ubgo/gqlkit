package depot_test

import (
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

const (
	// find is the lookup of the key's workspace, in what it finds.
	find = "null"
	in   = `"workspaceId":"ws1"`
)

// lists reads every list: as the server gives it, some, and all of it.
func lists() []h.Step {
	all := func(name string, rows string, pages ...string) h.Step {
		sent := []string{find}
		for _, p := range pages {
			sent = append(sent, `"list":`+p)
		}
		return h.V(name + " list --all --jq 'map(.id) | join(\",\")'").Sends(sent...).Prints(`"` + rows + `"` + "\n")
	}
	const first, second, third = `{"limit":4,"offset":0}`, `{"limit":4,"offset":4}`, `{"limit":4,"offset":8}`
	return []h.Step{
		h.Ln("every row of every list", "").Exits(0).Each(
			all("widget", "w1,w2,w3,w4,w5,w6,w7,w8,w9", first, second, third), all("bin", "b1,b2,b3", first), all("shelf", "s1,s2", first), all("supplier", "u1,u2,u3,u4,u5", first, second),
			all("order", "o1,o2,o3,o4,o5,o6", first, second), all("shipment", "h1,h2,h3,h4", first), all("return", "r1", first), all("carrier", "c1,c2", first),
			all("label", "l1,l2,l3", first), all("operator", "p1", first), all("movement", "m1,m2,m3,m4,m5,m6,m7", first, second)),
		h.Ln("more than one run reads", "alert list --all --jq length").Exits(11).Prints("20\n").Says("paging_capped"),
		h.Ln("but for as many as are asked for", "alert list --limit 22 --jq length").Exits(0).Prints("22\n"),
		h.Ln("one page, with its total", "bin list --select id").Exits(0).Sends(find, `{`+in+`}`).JSON(`{"rows":[{"id":"b1"},{"id":"b2"},{"id":"b3"}],"page":{"total":3}}`),
		h.Ln("some rows from a place", "widget list --select id").Exits(0).Each(
			h.V("--limit 2").Sends(find, `{"list":{"limit":2,"offset":0},`+in+`}`).Prints(`{"id":"w1"}`+"\n"+`{"id":"w2"}`+"\n"),
			h.V("--limit 6 --offset 2 --sort name --jq 'map(.id) | join(\"\")'").Sends(find, `{"limit":4,"offset":2,"sort":"NAME"}`, `{"limit":2,"offset":6,"sort":"NAME"}`).Prints(`"w3w4w5w6w7w8"`+"\n"),
			h.V("--offset 8 --jq '.rows | length'").Sends(find, `"list":{"offset":8}`).Prints("1\n")),
		h.Ln("a server that gives less than it is asked for", "widget list --limit 9 --jq length --list-json '{\"sort\":\"OLDEST\"}'").Exits(0).Prints("9\n"),
		h.Ln("filters", "widget list --color red --bin-id b1 --low-stock").Exits(0).Sends(find, `{"filter":{"binId":"b1","color":"RED","lowStock":true},`+in+`}`),
		h.Ln("filters of alerts", "alert list --seen=false --level urgent").Exits(0).Sends(find, `{"filter":{"level":"URGENT","seen":false},`+in+`}`),
		h.Ln("a group alone, and by its other name", "").Exits(0).Each(h.V("order --limit 1 --jq '.[0].number'").Prints("1001\n"), h.V("w --limit 1 --jq length").Prints("1\n"), h.V("sup list --limit 1 --jq '.[0].name'").Prints(`"Acme 1"`+"\n")),
		h.Ln("workspaces", "workspace list").Exits(0).Sends("null").JSON(`[{"id":"ws1","name":"North"}]`),
	}
}

// singles reads one of each kind.
func singles() []h.Step {
	one := func(name, id, jq, out string) h.Step {
		return h.V(name+" get "+id+" --jq "+jq).Sends(find, `{"id":"`+id+`",`+in+`}`).Prints(out + "\n")
	}
	return []h.Step{
		h.Ln("one of each", "").Exits(0).Each(
			one("widget", "w1", ".bin.code", `"B-1"`), one("bin", "b1", ".full", "false"), one("shelf", "s1", ".rows", "4"), one("supplier", "u1", ".country", `"NL"`), one("order", "o1", ".number", "1001"),
			one("shipment", "h1", ".status", `"MOVING"`), one("return", "r1", ".reason", `"too red"`), one("carrier", "c1", ".phone", "null"), one("label", "l1", ".copies", "1"),
			one("alert", "a1", ".level", `"WARNING"`), one("operator", "p1", ".role", `"PACKER"`), one("movement", "m1", ".quantity", "1")),
		h.Ln("none there", "").Exits(5).Prints("").Each(h.V("widget get none"), h.V("return get none"), h.V("movement get none")),
		h.Ln("a blank id", "widget get ''").Exits(2).Sends(),
		h.Ln("a list of texts", "shipment track h1").Exits(0).Sends(find, `"id":"h1"`).JSON(`["left North","at sea"]`),
	}
}

func changes() []h.Step {
	made := func(line, input string) h.Step { return h.V(line).Sends(find, `{"input":{`+input+`}}`) }
	gone := func(name, id string) h.Step {
		return h.V(name+" delete "+id+" -y").Exits(0).Sends(find, `{"id":"`+id+`",`+in+`}`).Prints("true\n")
	}
	return []h.Step{
		h.Ln("new ones", "").Exits(0).Each(
			made("widget create --sku A --name Cog --grams 5 --tags x --tags y", `"grams":5,"name":"Cog","sku":"A","tags":["x","y"],`+in), made("bin create --code B --shelf-id s1", `"code":"B","shelfId":"s1",`+in),
			made("shelf create --code S", `"code":"S",`+in), made("supplier create --name Acme --country NL --input-json '{\"email\":null}'", `"country":"NL","email":null,"name":"Acme",`+in),
			made(`order create --supplier-id u1 --lines '{"sku":"A","quantity":2}' --lines '{"sku":"B"}'`, `"lines":[{"quantity":2,"sku":"A"},{"sku":"B"}],"supplierId":"u1",`+in),
			made("shipment create --order-id o1 --due-at 2026-12-31", `"dueAt":"2026-12-31T00:00:00Z","orderId":"o1",`+in), made("return create --widget-id w1 --reason 'too red'", `"reason":"too red","widgetId":"w1",`+in),
			made("carrier create --name Fast", `"name":"Fast",`+in), made("label create --text Hi", `"copies":2,"text":"Hi",`+in), made("label create --text Hi --copies 1", `"copies":1,"text":"Hi",`+in)),
		h.Ln("one that lacks something", "").Exits(2).Sends().Each(h.V("widget create --sku A --name Cog").Says("--grams"), h.V("order create --supplier-id u1").Says("--lines"), h.V("shelf create --rows 0.5 --code S").Says("--rows")),
		h.Ln("the workspace is not the person's to give", `carrier create --name Fast --input-json '{"workspaceId":"other"}'`).Exits(2).Sends().Says("input.workspaceId"),
		h.Ln("gone", "").Each(gone("widget", "w1"), gone("bin", "b1"), gone("shelf", "s1"), gone("supplier", "u1"), gone("carrier", "c1"), gone("label", "l1")),
		h.Ln("asked first", "").Exits(10).Sends(find).Each(
			h.V("widget delete w1").Says("Delete widget w1?"), h.V("order cancel o1 --reason late").Says("Cancel order o1 (late)?"), h.V("order cancel o1").Says("Cancel order o1 ((none))?"),
			h.V("bin tidy --older-than-days 3").Says("Empty every bin older than 3 days?")),
		h.Ln("an operator goes, with the workspace's name", "operator remove p1").Each(
			h.V("").Exits(10).Sends(find).Says("Remove operator p1 from North?"), h.V("-w ws9").Exits(10).Sends(find).Says("from ws9?"), h.V("-y").Exits(0).Sends(find, `{"id":"p1",`+in+`}`)),
		h.Ln("bins are tidied", "bin tidy").Exits(0).Prints("2\n").Each(h.V("").Sends(find, `{`+in+`}`), h.V("--older-than-days 7").Sends(find, `{"olderThanDays":7,`+in+`}`), h.V("--older-than-days 6 -y").Sends(find, `"olderThanDays":6`)),
		h.Ln("a widget moves", "widget move w1 b2").Exits(0).Each(h.V("--jq .quantity").Sends(find, `{"id":"w1","toBinId":"b2",`+in+`}`).Prints("1\n"), h.V("--quantity 3").Sends(find, `"quantity":3`)),
		h.Ln("and has tags", "widget tag w1").Each(h.V("a 'b c' --jq .tags").Exits(0).Sends(find, `{"id":"w1","tags":["a","b c"],`+in+`}`).Prints(`["a","b c"]`+"\n"), h.V("").Exits(2).Sends()),
		h.Ln("an order ends", "order").Exits(0).Each(h.V("close o1 --jq .status").Sends(find, `{"id":"o1",`+in+`}`).Prints(`"CLOSED"`+"\n"), h.V("cancel o1 --reason late -y --jq .status").Sends(find, `"reason":"late"`).Prints(`"CANCELLED"`+"\n")),
		h.Ln("a shipment", "shipment").Exits(0).Each(h.V("receive h1 --at 1d --jq .id").Sends(find, `{"at":"2026-12-22T12:00:00Z","id":"h1",`+in+`}`).Prints(`"h1"`+"\n"), h.V("assign h1 c1").Sends(find, `{"carrierId":"c1","id":"h1",`+in+`}`)),
		h.Ln("a return", "return approve r1 --jq .approved").Exits(0).Each(h.V("").Sends(find, `{"id":"r1",`+in+`}`).Prints("true\n"), h.V("--reject").Sends(find, `"approved":false`).Prints("false\n")),
		h.Ln("a label", "label print l1 --copies 3").Exits(0).Sends(find, `{"copies":3,"id":"l1",`+in+`}`),
		h.Ln("alerts are seen", "alert ack a1 a2").Exits(0).Sends(find, `{"ids":["a1","a2"],`+in+`}`).Prints("2\n"),
		h.Ln("operators", "operator").Exits(0).Each(
			h.V("invite bob@example.com --role manager --jq .role").Sends(find, `{"email":"bob@example.com","role":"MANAGER",`+in+`}`).Prints(`"MANAGER"`+"\n"), h.V("role p2 viewer --jq .role").Sends(find, `{"id":"p2","role":"VIEWER",`+in+`}`).Prints(`"VIEWER"`+"\n")),
		h.Ln("no such role", "operator role p2 king").Exits(2).Sends(),
		h.Ln("--yes where nothing is asked", "").Exits(0).Each(h.V("widget list -y --limit 1 --jq length").Prints("1\n"), h.V("whoami --yes --jq .name").Prints(`"Alice"`+"\n"), h.V("workspace list -y --jq length").Prints("1\n"), h.V("stock count -y --jq .counted").Prints("42\n")),
	}
}

func outputs() []h.Step {
	return []h.Step{
		h.Ln("columns by path and by jq", "-o table").Exits(0).Each(
			h.V("widget list --limit 2").Prints("ID  SKU    NAME      BIN  KG    TAGS\nw1  SKU-1  Widget 1  B-1  0.25  new,GREEN\nw2  SKU-2  Widget 2  B-2  0.5   new,BLUE\n"),
			h.V("order list --limit 2").Prints("NUMBER  STATUS  NAME    EUR   ITEMS\n1001    OPEN    Acme 1  12.5  2\n1002    OPEN    Acme 1  25    3\n"),
			h.V("shipment list --limit 1").Prints("ID  NUMBER  CARRIER  STATUS\nh1  1001             MOVING\n"),
			h.V("movement list --limit 1").Prints("AT       SKU    WAY      QUANTITY\n22d ago  SKU-1  - > B-1  1\n")),
		h.Ln("rows that jq makes", "stock summary").Exits(0).Each(
			h.V("-o table").Sends(find, `{`+in+`}`).Prints("BIN  WIDGETS  PERCENT\nB-1  3        100\nB-2  1        100\nB-3  0        0\n"), h.V("--jq .byColor").Prints(`{"BLUE":1,"RED":3}`+"\n"), h.V("--jq '.byBin | map(.widgets) | add'").Prints("4\n")),
		h.Ln("ids for the next command", "-o ids").Exits(0).Each(h.V("widget list --limit 3").Prints("w1\nw2\nw3\n"), h.V("order list").Prints("o1\no2\no3\n"), h.V("shipment list --all").Prints("h1\nh2\nh3\nh4\n")),
	}
}

// faults are the codes of the API, by the rule that finds each.
func faults() []h.Step {
	says := func(code string, exit int) h.Step { return h.V("").Mode("code " + code).Exits(exit).Says(code) }
	return []h.Step{
		h.Ln("codes", "widget get w1").Prints("").Each(
			says("DEPOT_SHUT", 71), says("DEPOT_SHUT.now", 1), says("stock.none", 6), says("stock.low", 73), says("stock.", 73), says("widget.NOT_FOUND", 5), says("NOT_FOUND.widget", 5), says("NOT_FOUNDED", 1),
			says("stock.NOT_FOUND", 5), says("plan.QUOTA.day", 72), says("other", 1)),
		h.Ln("a status without a code", "widget get w1").Each(h.V("").Mode("raw 429 slow down").Exits(7), h.V("").Mode("raw 401 who").Exits(3), h.V("").Mode("raw 502 bad").Exits(8)),
		h.Ln("a list's second page that fails", "widget list --all --select id").Mode("raw@3 503 busy").Exits(11).Says("HTTP 503 (the list is a part: the run ended after 8 items)").Each(
			h.V("--jq length").Prints("8\n"), h.V("-o table --no-headers").Shows("w1", "w8")).Also(h.V("").Prints("{\"id\":\"w1\"}\n{\"id\":\"w2\"}\n{\"id\":\"w3\"}\n{\"id\":\"w4\"}\n{\"id\":\"w5\"}\n{\"id\":\"w6\"}\n{\"id\":\"w7\"}\n{\"id\":\"w8\"}\n")),
		h.Ln("a wrapper with an exit of its own", "whoami").Each(
			h.V("--jq .email").Exits(0).Sends("null").Prints(`"alice@example.com"`+"\n"), h.V("").Mode("nobody").Exits(70).Prints("").Says("no_operator", "this key belongs to no operator"),
			h.V("").Mode("code x.NOT_FOUND").Exits(70), h.V("").Mode("code DEPOT_SHUT").Exits(71), h.V("--dry-run").Exits(0).Sends().Shows(`"operation":"me"`)),
	}
}

// counting waits for a job.
func counting() []h.Step {
	const job = `{"id":"count1"}`
	return []h.Step{
		h.Ln("a count, looked at until it is done", "stock count").Each(
			h.V("").Exits(0).Sends(find, `{`+in+`}`, job, job, job, job).JSON(`{"counted":42,"missing":["SKU-7"],"looks":3}`),
			h.V("--bin b1 --every 5s -o table").Exits(0).Sends(find, `{"binId":"b1",`+in+`}`, job, job, job, job).Shows("COUNTED", "42"),
			h.V("").Mode("fails").Exits(73).Sends(find, `{`+in+`}`, job).Says("the count failed"), h.V("--every soon").Exits(2).Sends()),
		h.Ln("a dry run shows all three requests", "stock count -w ws1 --bin b1 --dry-run").Exits(0).Sends().
			ShowsTimes(`"document"`, 3).Shows(`{"binId":"b1","workspaceId":"ws1"}`, "startCount(", "countStatus(", "countResult(").ShowsTimes("<id of the count>", 2),
	}
}

func scopes() []h.Step {
	return []h.Step{
		h.Ln("the workspace somebody names", "bin list --jq .page.total").Exits(0).Prints("3\n").Each(h.V("-w ws2").Sends(`{"workspaceId":"ws2"}`), h.V("--workspace ws2").Env(envWorkspace, "ws3").Sends(`{"workspaceId":"ws2"}`)),
		h.Ln("or the environment", "bin list").Env(envWorkspace, "ws3").Exits(0).Sends(`{"workspaceId":"ws3"}`),
		h.Ln("a key with two", "bin list").Mode("two").Exits(2).Sends("null").Says("--workspace: the key has several"),
		h.Ln("no use for it", "").Exits(2).Says("--workspace").Each(h.V("workspace list -w ws1").Sends(), h.V("whoami -w ws1").Sends(), h.V("bin list -w ''").Sends()),
		h.Ln("a dry run", "widget delete w1 --dry-run").Exits(0).Sends().Shows(`"confirm":"Delete widget w1?"`, `"workspaceId":"$lookup:workspaceId"`, `"lookups":[{"document":"query { workspaces { id name } }"`),
	}
}
