package relay_test

import (
	"strings"

	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// order is a row with every field an order has.
func order(id string) string {
	return `{"id":"` + id + `","number":1,"status":"OPEN","total":{"amount":"5.00","currency":"EUR"},"customer":null,"lineItems":[],"note":null,"createdAt":"2026-12-22T12:00:00Z","closedOn":null}`
}

// steps are the findings that show in the shop, then the runs of
// "Checked and right".
func steps() []h.Step {
	const (
		product = `product create --title t --price-amount 1`
		payload = `"userErrors":[{"message":"message-1"`
		merge   = "customer merge c1 c2"
		cancel  = "order cancel o1 --reason late"
		orders  = `{"data":{"orders":{"edges":[],"pageInfo":{"hasNextPage":false,"hasPreviousPage":false,"startCursor":null,"endCursor":null},"totalCount":0}}}`
	)
	page := func(id, more, end string) string {
		return `{"data":{"orders":{"edges":[{"cursor":"` + end + `","node":` + order(id) + `}],"pageInfo":{"hasNextPage":` + more + `,"hasPreviousPage":false,"startCursor":null,"endCursor":"` + end + `"},"totalCount":3}}}`
	}
	sent := "the change was sent and may have run"
	return []h.Step{
		// The hook reads what the server will use: a nested default (I3), each
		// result of a condition (I2), a default that is an empty list (I3).
		h.Ln("I3: a nested field's default asks", product).Each(
			h.V("").Exits(10).Sends(), h.V("--price-currency USD").Exits(10).Sends(), h.V("--price-currency EUR").Exits(0).Sends(`"currency":"EUR"`)),
		h.Ln("I3: a default []", product).Each(
			h.V("").Exits(10).Sends(), h.V("--tags a").Exits(0).Sends(`"tags":["a"]`)),
		h.Ln("I3: a default of a list's items", "order create --line-items '{\"sku\":\"s\"}'").Each(
			h.V("").Exits(10).Sends(), h.V("--yes").Exits(0).Sends(`{"lineItems":[{"sku":"s"}]}`)),
		h.Ln("I2: any true result asks", "tag rm c1").Each(
			h.V("vip").Exits(10).Sends(), h.V("vip old").Exits(10).Sends(), h.V("old vip").Exits(10).Sends(), h.V("vip vip").Exits(10).Sends(), h.V("old").Exits(0).Sends(`{"id":"c1","tags":["old"]}`)),

		h.Ln("I26: a selection with its braces", "shop --select '{ id }'").Exits(2).Sends().Says("without outer braces"),
		h.Ln("I26: and without", "shop --select id").Exits(0).Prints(`{"id":"id-1"}` + "\n"),
		h.Ln("I36: HTTP 404", "shop").Mode("raw 404 not found").Exits(5).Prints("").Says("not_found", "HTTP 404"),
		h.Ln("I54: --json is one line, whatever else names it", "shop --select id").Term("in,out,err").Each(
			h.V("--json").Prints(`{"id":"id-1"}`+"\n"), h.V("-o json --json").Prints(`{"id":"id-1"}`+"\n"), h.V("--json -o json").Prints(`{"id":"id-1"}`+"\n"), h.V("-o json").Shows("{\n")),
		h.Ln("I60: a page that cannot print says the answer was partial", "order list --all --select id").Full(5).Answer(
			`{"data":{"orders":{"edges":[{"cursor":"a","node":{"id":"o1"}}],"pageInfo":{"hasNextPage":false,"endCursor":"a"}}},"errors":[{"message":"one row is missing"}]}`).Exits(12).Says("one row is missing"),
		h.Ln("I79: a change whose answer cannot print", "product delete --id p1 --yes").Full(5).Exits(12).Sends(`{"id":"p1"}`).Says("(the change had run)"),
		h.Ln("I80: an answer that was lost", merge).Exits(8).Each(h.V("").Mode("raw 502 bad").Says(sent), h.V("").Mode("raw 500 {}").Says(sent)),
		h.Ln("I80: no GraphQL", merge).Exits(1).Each(h.V("").Mode("raw 200 <html>").Says(sent), h.V("").Mode("raw 204 ").Says(sent)),
		h.Ln("I80: a query says nothing of a change", "shop").Mode("raw 502 bad").Exits(8).Never("change"),
		h.Ln("I80: nothing was sent", merge).Host("http://ADDR/graphql").Exits(8).Sends().Never("may have run", "had run"),
		h.Ln("I80: refused by the API", merge).Answer(`{"data":null,"errors":[{"message":"no","extensions":{"code":"THROTTLED"}}]}`).Exits(7).Never("may have run", "had run"),
		h.Ln("I81: Tab after a command that takes no word", "__complete order list ''").Exits(0).Sends().Shows(":4\n"),

		h.Ln("ok: one object", "shop").Exits(0).Shows(`"name":"name-1"`).Sends("null"),
		h.Ln("ok: by its word or its flag", "customer get").Each(h.V("c1").Sends(`{"id":"c1"}`), h.V("--id c1").Sends(`{"id":"c1"}`), h.V("c1 --id c2").Exits(2).Sends(), h.V("").Exits(2).Sends()),
		h.Ln("ok: the group's other names", "").Exits(0).Each(h.V("cust get c1").Sends(`{"id":"c1"}`), h.V("customers get c1").Sends(`{"id":"c1"}`), h.V("customer ls").Sends("null"), h.V("cust list -q ada").Sends(`{"query":"ada"}`)),
		h.Ln("ok: a default the schema has is told, not sent", "customer list --dry-run").Exits(0).Sends().Shows(`"variables":{}`),
		h.Ln("ok: a field picked by an alias", "customer list -o table").Exits(0).Shows("ID    DISPLAY NAME   CITY    ORDERS\nid-1  displayName-1  city-1  1\n"),
		h.Ln("ok: columns that compute", "order list -o table").Exits(0).Shows("NUMBER  STATUS       TOTAL         CUSTOMER       ITEMS  CREATED\n", "1       OPEN         amount-1 USD  displayName-1  3      22d ago\n"),
		h.Ln("ok: a guest's order", "order list -o table --no-headers").Answer(
			strings.Replace(page("o7", "false", "a"), `"number":1`, `"number":7`, 1)).
			Exits(0).Prints("7  OPEN  5.00 EUR  guest  0  24h ago\n"),
		h.Ln("ok: a union's rows", "product media --product-id p1 -o table").Exits(0).Shows("KIND   URL    INFO", "Image  url-1  alt-1", "Video  url-2  2s"),
		h.Ln("ok: an interface's", "search ada --select '__typename displayName'").Exits(0).Sends(`{"query":"ada"}`).Shows(`"__typename":"Customer"`, `"__typename":"Product"`),
		h.Ln("ok: errors beside the object", "customer create --display-name ada -o table").Exits(0).Shows("ID    EMAIL    ERRORS\nid-1  email-1  field-1.field-2: message-1; field-1.field-2: message-2\n"),
		h.Ln("ok: as JSON", "customer create --display-name ada").Exits(0).Shows(payload),
		h.Ln("ok: pages by their cursor", "order list --all --select 'id number'").Answer(page("o1", "true", "a"), page("o2", "true", "b"), page("o3", "false", "c")).Exits(0).
			Prints(`{"id":"o1","number":1}`+"\n"+`{"id":"o2","number":1}`+"\n"+`{"id":"o3","number":1}`+"\n").Sends(`{"first":100}`, `{"after":"a","first":100}`, `{"after":"b","first":100}`),
		h.Ln("ok: --limit stops", "order list --limit 2 -o ids").Answer(page("o1", "true", "a"), page("o2", "true", "b")).Exits(0).Prints("o1\no2\n").Sends(`{"first":2}`, `{"after":"a"`),
		h.Ln("ok: a size over Max is cut to it", "order list --all --first 999 -o ids").Exits(0).Prints("id-1\nid-2\n").Sends(`{"first":250}`),
		h.Ln("ok: a repeated cursor", "order list --all -o ids").Answer(page("o1", "true", "a")).Exits(11).Says("paging_loop"),
		h.Ln("I55: an empty page", "order list").Answer(orders).Exits(0).Each(h.V("-o ids").Prints(""), h.V("--all").Prints(""), h.V("--all --jq .").Prints("[]\n")),

		h.Ln("ok: no question without --force", "customer delete c1").Exits(0).Sends(`{"id":"c1"}`),
		h.Ln("ok: a question with --force", "customer delete c1 --force").Each(
			h.V("").Exits(10).Sends(), h.V("--yes=false").Exits(10).Sends(), h.V("--yes").Exits(0).Sends(`{"force":true,"id":"c1"}`)),
		h.Ln("ok: a condition over two arguments", cancel).Each(
			h.V("--refund").Exits(10).Sends(), h.V("--refund=false").Exits(0).Sends(`"refund":false`), h.V("--refund=false --reason 'Fraud 7'").Exits(2).Sends(), h.V("--refund --yes").Exits(0).Sends(`"refund":true`)),
		h.Ln("ok: its question", cancel+" --refund --dry-run").Exits(0).Sends().Shows(`"confirm":"Cancel o1 (late), refund true?"`),
		h.Ln("ok: a list in a question", "tag rm c1 a b --dry-run").Exits(0).Sends().Shows(`"confirm":"Remove `),
		h.Ln("ok: --yes where nothing asks", "shop --yes --select id").Exits(0).Prints(`{"id":"id-1"}` + "\n"),

		h.Ln("ok: a secret from stdin", "customer create --display-name ada --phrase-stdin").Input("«typed»").Exits(0).Sends(`{"input":{"displayName":"ada","phrase":"«typed»"}}`),
		h.Ln("ok: not in inline JSON", `customer create --input-json '{"displayName":"ada","phrase":"«typed»"}'`).Exits(2).Sends(),
		h.Ln("ok: hidden in a dry run", "customer create --display-name ada --phrase-stdin --dry-run").Input("«typed»").Exits(0).Sends().Shows(`"phrase":"[redacted]"`),
		h.Ln("ok: masked in every format", "webhook list").Exits(0).Each(h.V(""), h.V("-o yaml"), h.V("-o table"), h.V("--jq '.nodes[].signingSecret'").Prints(`"••••••"`+"\n"+`"••••••"`+"\n")),
		h.Ln("ok: shown on demand", "webhook get w1 --show-secrets").Reveal().Exits(0).Shows("«signing»"),
		h.Ln("ok: a command that shows it", "webhook create --topic t --url u -o env").Reveal().Exits(0).Prints("WEBHOOK_SECRET=«signing»\n"),
		h.Ln("ok: never in the mask mode", "webhook create --topic t --url u -o env --show-secrets").With("AGENT").Exits(0).Shows("••••••"),
		h.Ln("ok: a default that is an age", "access-token create --title t").Reveal().Exits(0).Sends(`{"expiresAt":"2027-01-22T12:00:00Z","title":"t"}`).Shows("«access»"),
		h.Ln("ok: a nested object by its flags", product+" --price-currency INR --published-on 2026-12-24 --metadata '{\"a\":1.50}'").Exits(0).Sends(
			`{"input":{"metadata":{"a":1.50},"price":{"amount":"1","currency":"INR"},"publishedOn":"2026-12-24","title":"t"}}`),
		h.Ln("ok: what it lacks", "product create --title t").Exits(2).Sends().Says("missing --price-amount"),
		h.Ln("ok: an enum in any case, a deprecated value too", "order count --status open --status closed").Exits(0).Sends(`{"filter":{"status":["OPEN","CLOSED"]}}`),
		h.Ln("ok: every page's flags are described", "describe --json order list").Exits(0).Shows(`"paging":`, `"key":"all"`, `"key":"limit"`),
	}
}
