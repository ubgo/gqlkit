package commands

import (
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// round7Asks gives a command another question for one run.
func round7Asks(name string, k commandspec.Confirm) func(l *commandspec.List) {
	return func(l *commandspec.List) { l.Command(name).Confirm = &k }
}

// round7RelaySteps are the findings that show in the shop, then the runs of
// "Checked and right".
func round7RelaySteps() []step {
	const (
		product = `product create --title t --amount 1`
		payload = `"userErrors":[{"message":"message-1"`
		merge   = "customer merge c1 c2"
		cancel  = "order cancel o1 --reason late"
		orders  = `{"data":{"orders":{"edges":[],"pageInfo":{"hasNextPage":false,"endCursor":null},"totalCount":0}}}`
	)
	page := func(id, more, end string) string {
		return `{"data":{"orders":{"edges":[{"cursor":"` + end + `","node":{"id":"` + id + `","number":1}}],"pageInfo":{"hasNextPage":` + more + `,"endCursor":"` + end + `"},"totalCount":3}}}`
	}
	sent := "the change was sent and may have run"
	return []step{
		// The hook reads what the server will use: a nested default (I3), each
		// result of a condition (I2), a default that is an empty list (I3).
		ln("I3: a nested field's default asks", product).edited(round7Asks("product create", commandspec.Confirm{When: `.input.price.currency == "USD"`})).each(
			v("").exits(10).sends(), v("--currency USD").exits(10).sends(), v("--currency EUR").exits(0).sends(`"currency":"EUR"`)),
		ln("I3: a default []", product).edited(round7Asks("product create", commandspec.Confirm{When: `.input.tags == []`})).each(
			v("").exits(10).sends(), v("--tags a").exits(0).sends(`"tags":["a"]`)),
		ln("I3: a default of a list's items", "order create --line-items '{\"sku\":\"s\"}'").edited(round7Asks("order create", commandspec.Confirm{When: `any(.lineItems[]; .quantity == 1)`})).each(
			v("").exits(10).sends(), v("--yes").exits(0).sends(`{"lineItems":[{"sku":"s"}]}`)),
		ln("I2: any true result asks", "tag rm c1").edited(round7Asks("tag rm", commandspec.Confirm{When: `.tags[] == "vip"`})).each(
			v("vip").exits(10).sends(), v("vip old").exits(10).sends(), v("old vip").exits(10).sends(), v("vip vip").exits(10).sends(), v("old new").exits(0).sends(`{"id":"c1","tags":["old","new"]}`)),

		ln("I26: a selection with its braces", "shop --select '{ id }'").exits(2).sends().says("leave out the outer braces"),
		ln("I26: and without", "shop --select id").exits(0).prints(`{"id":"id-1"}` + "\n"),
		ln("I36: HTTP 404", "shop").mode("raw 404 not found").exits(5).prints("").says("not_found", "HTTP 404"),
		ln("I54: --json is one line, whatever else names it", "shop --select id").term("in,out,err").each(
			v("--json").prints(`{"id":"id-1"}`+"\n"), v("-o json --json").prints(`{"id":"id-1"}`+"\n"), v("--json -o json").prints(`{"id":"id-1"}`+"\n"), v("-o json").shows("{\n")),
		ln("I60: a page that cannot print says the answer was partial", "order list --all --select id").full(5).answer(
			`{"data":{"orders":{"edges":[{"cursor":"a","node":{"id":"o1"}}],"pageInfo":{"hasNextPage":false,"endCursor":"a"}}},"errors":[{"message":"one row is missing"}]}`).exits(12).says("one row is missing"),
		ln("I79: a change whose answer cannot print", "product delete --id p1 --yes").full(5).exits(12).sends(`{"id":"p1"}`).says("(the change had run)"),
		ln("I80: an answer that was lost", merge).exits(8).each(v("").mode("raw 502 bad").says(sent), v("").mode("raw 500 {}").says(sent)),
		ln("I80: no GraphQL", merge).exits(1).each(v("").mode("raw 200 <html>").says(sent), v("").mode("raw 204 ").says(sent)),
		ln("I80: a query says nothing of a change", "shop").mode("raw 502 bad").exits(8).never("change"),
		ln("I80: nothing was sent", merge).host("http://ADDR/graphql").exits(8).sends().never("may have run", "had run"),
		ln("I80: refused by the API", merge).answer(`{"data":null,"errors":[{"message":"no","extensions":{"code":"THROTTLED"}}]}`).exits(7).never("may have run", "had run"),
		ln("I81: Tab after a command that takes no word", "__complete order list ''").exits(0).sends().shows(":4\n"),

		ln("ok: one object", "shop").exits(0).shows(`"name":"name-1"`).sends("null"),
		ln("ok: by its word or its flag", "customer get").each(v("c1").sends(`{"id":"c1"}`), v("--id c1").sends(`{"id":"c1"}`), v("c1 --id c2").exits(2).sends(), v("").exits(2).sends()),
		ln("ok: the group's other names", "").exits(0).each(v("cust get c1").sends(`{"id":"c1"}`), v("customers get c1").sends(`{"id":"c1"}`), v("customer ls").sends("null"), v("cust list -q ada").sends(`{"query":"ada"}`)),
		ln("ok: a default the schema has is told, not sent", "customer list --dry-run").exits(0).sends().shows(`"variables":{}`),
		ln("ok: a field picked by an alias", "customer list -o table").exits(0).shows("ID    DISPLAY NAME   CITY    ORDERS\nid-1  displayName-1  city-1  1\n"),
		ln("ok: columns that compute", "order list -o table").exits(0).shows("NUMBER  STATUS       TOTAL         CUSTOMER       ITEMS  CREATED\n", "1       OPEN         amount-1 USD  displayName-1  3      22d ago\n"),
		ln("ok: a guest's order", "order list -o table --no-headers").answer(
			`{"data":{"orders":{"edges":[{"cursor":"a","node":{"number":7,"status":"OPEN","total":{"amount":"5.00","currency":"EUR"},"customer":null,"lineItems":[],"createdAt":"2026-12-22T12:00:00Z"}}],"pageInfo":{"hasNextPage":false,"endCursor":"a"}}}}`).
			exits(0).prints("7  OPEN  5.00 EUR  guest  0  24h ago\n"),
		ln("ok: a union's rows", "product media --product-id p1 -o table").exits(0).shows("KIND   URL    INFO", "Image  url-1  alt-1", "Video  url-2  2s"),
		ln("ok: an interface's", "search ada --select '__typename displayName'").exits(0).sends(`{"query":"ada"}`).shows(`"__typename":"Customer"`, `"__typename":"Product"`),
		ln("ok: errors beside the object", "customer create --display-name ada -o table").exits(0).shows("ID    EMAIL    ERRORS\nid-1  email-1  field-1.field-2: message-1; field-1.field-2: message-2\n"),
		ln("ok: as JSON", "customer create --display-name ada").exits(0).shows(payload),
		ln("ok: one format for every answer", "-o ids").exits(0).each(
			v("order list").prints("id-1\nid-2\n"), v("customer create --display-name ada").prints("id-1\n"), v("order close o1").prints("id-1\n"), v("shop").prints("id-1\n")),

		ln("ok: pages by their cursor", "order list --all --select 'id number'").answer(page("o1", "true", "a"), page("o2", "true", "b"), page("o3", "false", "c")).exits(0).
			prints(`{"id":"o1","number":1}`+"\n"+`{"id":"o2","number":1}`+"\n"+`{"id":"o3","number":1}`+"\n").sends(`{"first":100}`, `{"after":"a","first":100}`, `{"after":"b","first":100}`),
		ln("ok: --limit stops", "order list --limit 2 -o ids").answer(page("o1", "true", "a"), page("o2", "true", "b")).exits(0).prints("o1\no2\n").sends(`{"first":2}`, `{"after":"a"`),
		ln("ok: a size over Max is cut to it", "order list --all --first 999 -o ids").exits(0).prints("id-1\nid-2\n").sends(`{"first":250}`),
		ln("ok: a repeated cursor", "order list --all -o ids").answer(page("o1", "true", "a")).exits(11).says("paging_loop"),
		ln("I55: an empty page", "order list").answer(orders).exits(0).each(v("-o ids").prints(""), v("--all").prints(""), v("--all --jq .").prints("[]\n")),

		ln("ok: no question without --force", "customer delete c1").exits(0).sends(`{"id":"c1"}`),
		ln("ok: the id typed back", "customer delete c1 --force").each(
			v("").exits(10).sends(), v("--yes").exits(10).sends(), v("--confirm c2").exits(10).sends(), v("--confirm c1").exits(0).sends(`{"force":true,"id":"c1"}`)),
		ln("ok: a condition over two arguments", cancel).each(
			v("--refund").exits(10).sends(), v("--refund=false").exits(0).sends(`"refund":false`), v("--refund=false --reason 'Fraud 7'").exits(2).sends(), v("--refund --yes").exits(0).sends(`"refund":true`)),
		ln("ok: its question", cancel+" --refund --dry-run").exits(0).sends().shows(`"confirm":"Cancel o1 (late), refund true?"`),
		ln("ok: a list in a question", "tag rm c1 a b --dry-run").exits(0).sends().shows(`"confirm":"Remove `),
		ln("ok: --yes where nothing asks", "shop --yes --select id").exits(0).prints(`{"id":"id-1"}` + "\n"),

		ln("ok: a secret from stdin", "customer create --display-name ada --password-stdin").input("«typed»").exits(0).sends(`{"input":{"displayName":"ada","password":"«typed»"}}`),
		ln("ok: not in inline JSON", `customer create --input-json '{"displayName":"ada","password":"«typed»"}'`).exits(2).sends(),
		ln("ok: hidden in a dry run", "customer create --display-name ada --password-stdin --dry-run").input("«typed»").exits(0).sends().shows(`"password":"[redacted]"`),
		ln("ok: masked in every format", "webhook list").exits(0).each(v(""), v("-o yaml"), v("-o table"), v("--jq '.nodes[].signingSecret'").prints(`"••••••"`+"\n"+`"••••••"`+"\n")),
		ln("ok: shown on demand", "webhook get w1 --show-secrets").reveal().exits(0).shows("«signing»"),
		ln("ok: a command that shows it", "webhook create --topic t --url u -o env").reveal().exits(0).prints("WEBHOOK_SECRET=«signing»\n"),
		ln("ok: never in the mask mode", "webhook create --topic t --url u -o env --show-secrets").with("AGENT").exits(0).shows("••••••"),
		ln("ok: a default that is an age", "access-token create --title t").reveal().exits(0).sends(`{"expiresAt":"2027-01-22T12:00:00Z","title":"t"}`).shows("«access»"),
		ln("ok: a nested object by its flags", product+" --currency INR --published-on 2026-12-24 --metadata '{\"a\":1.50}'").exits(0).sends(
			`{"input":{"metadata":{"a":1.50},"price":{"amount":"1","currency":"INR"},"publishedOn":"2026-12-24","title":"t"}}`),
		ln("ok: what it lacks", "product create --title t").exits(2).sends().says("--amount is required"),
		ln("ok: an enum in any case, a deprecated value too", "order count --status open --status closed").exits(0).sends(`{"filter":{"status":["OPEN","CLOSED"]}}`),
		ln("ok: every page's flags are described", "describe --json order list").exits(0).shows(`"paging":`, `"key":"all"`, `"key":"limit"`),
	}
}
