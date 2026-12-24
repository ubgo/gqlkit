package db_test

import (
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// steps are the findings that show in the database, then the runs
// of "Checked and right".
func steps() []h.Step {
	const (
		one    = "users insert --object-email e@example.com"
		upsert = one + " --on-conflict-constraint users_email_key"
		many   = "users delete-many"
		change = "users update u1"
	)
	rows := func(from, n int) string {
		out := "["
		for i := range n {
			if i > 0 {
				out += ","
			}
			out += `{"id":` + string(rune('0'+from+i)) + `}`
		}
		return `{"data":{"events":` + out + `]}}`
	}
	return []h.Step{
		// The default [] makes "ignore on conflict"; help said to give a column,
		// which makes it "update on conflict".
		h.Ln("I1: a list whose default is [] is not required", upsert).Exits(0).Sends(`"on_conflict":{"constraint":"users_email_key"}`),
		h.Ln("I1: nor said to be", "users insert --help").Exits(0).Shows("--on-conflict-update-columns").Never("--on-conflict-update-columns stringArray   (required"),
		h.Ln("I1: nor described so", "describe --json users insert").Exits(0).Shows(`{"flag":"on-conflict-update-columns","arg":"on_conflict.update_columns"`, `"type":"[users_update_column!]!","kind":"enum"`, `"repeat":true,"choices":["email","name","balance"],"default":[]`),
		h.Ln("I6: a mistake is found before the lookup", "invoices update 7 --set-total x").Exits(2).Sends().Says("--set-total is not a number"),
		h.Ln("I6: a missing word too", "invoices update --set-total 1").Exits(2).Sends().Says("NUMBER"),
		h.Ln("I6: a right call looks up", "invoices update 7 --set-total 1").Exits(0).Sends("null", `{"_set":{"total":1},"pk_columns":{"number":7,"tenant_id":1}}`),
		h.Ln("I8: a list of objects that is secret", "users insert-many --objects -").
			Input(`[{"email":"e","api_key":"«given»"}]`).Exits(0).Each(h.V("").Sends(`{"objects":[{"api_key":"«given»","email":"e"}]}`), h.V("--dry-run").Sends().Shows("[redacted]")),
		h.Ln("I30: a list of exactly the most items is whole", "events list --all --select id").On(atMostFour).
			Answer(rows(1, 2), rows(3, 2), rows(5, 0)).Exits(0).Prints(`{"id":1}` + "\n" + `{"id":2}` + "\n" + `{"id":3}` + "\n" + `{"id":4}` + "\n"),
		h.Ln("ok: one more is cut", "events list --all --select id").On(atMostFour).
			Answer(rows(1, 2), rows(3, 2), rows(5, 1)).Exits(11).Says("paging_capped"),
		h.Ln("I53: a refusal says what was sent", "invoices delete 7").Exits(10).Sends("null").Never("nothing was sent"),

		h.Ln("ok: a key of two columns", "invoices get 7").Exits(0).Each(
			h.V("").Sends("null", `{"number":7,"tenant_id":1}`), h.V("--tenant 3").Sends(`{"number":7,"tenant_id":3}`), h.V("-t 3").Sends(`{"number":7,"tenant_id":3}`)),
		h.Ln("ok: a value nothing gives", "invoices get 7").Answer(`{"data":{"memberships":[]}}`).Exits(2).Sends("null").Says("--tenant"),
		h.Ln("ok: a row that is not there", "users get u1").Mode("data null").Exits(5).Prints("").Sends(`{"id":"u1"}`),
		h.Ln("ok: 19 digits stay", "events get 9007199254740993 --jq .id").Exits(0).Prints("9007199254740991\n").Sends(`{"id":9007199254740993}`),
		h.Ln("ok: and a number's trailing zero", "users list --jq '.[0].balance'").Exits(0).Prints("12345678901234.5601\n"),
		h.Ln("ok: a nested filter as JSON", `users list --where-json '{"_or":[{"email":{"_ilike":"%a%"}},{"_not":{"balance":{"_gt":10.50}}}]}'`).Exits(0).
			Sends(`{"where":{"_or":[{"email":{"_ilike":"%a%"}},{"_not":{"balance":{"_gt":10.50}}}]}}`),
		h.Ln("ok: a mistake deep in it", `users list --where-json '{"_or":[{"_not":{"emial":{"_eq":"a"}}}]}'`).Exits(2).Sends().Says("emial"),
		h.Ln("ok: a wrong kind deep in it", `users list --where-json '{"_and":[{"login_count":{"_in":["x"]}}]}'`).Exits(2).Sends().Says("login_count"),
		h.Ln("ok: an order, an object per flag", `users list --order-by '{"email":"ASC"}' --order-by '{"id":"desc_nulls_last"}'`).Exits(0).Sends(`{"order_by":[{"email":"asc"},{"id":"desc_nulls_last"}]}`),
		h.Ln("ok: a default that is a list of objects", "events list --limit 1 --jq length").Exits(0).Prints("1\n").Sends(`{"limit":1,"offset":0}`),
		h.Ln("ok: pages by offset", "events list --all --select id --jq 'map(.id)'").On(atMostFour).Answer(rows(1, 2), rows(3, 1), rows(4, 0)).
			Exits(0).Prints("[1,2,3]\n").Sends(`{"limit":2,"offset":0}`, `{"limit":2,"offset":2}`, `{"limit":1,"offset":3}`),
		h.Ln("ok: an aggregate as one row", "users stats -o table").Exits(0).Shows("COUNT  AVG  SUM\n1      1.5  12345678901234.5601\n"),
		h.Ln("ok: rows of a part of the answer", "invoices stats -o table").Exits(0).Shows("COUNT  SUM\n1      12345678901234.5601\n"),
		h.Ln("ok: every row asks", many).Each(
			h.V("--where-json '{}'").Exits(10).Sends(), h.V(`--where-json '{"email":{"_eq":"a"}}'`).Exits(10).Sends(), h.V(`--where-json '{"id":{"_eq":"u1"}}'`).Exits(0).Sends(`{"where":{"id":{"_eq":"u1"}}}`),
			h.V("").Exits(2).Sends(), h.V("--where-json '{}' --yes").Exits(0).Sends(`{"where":{}}`)),
		h.Ln("ok: its question", many+" --where-json '{}' --dry-run").Exits(0).Sends().Shows(`"confirm":"Delete every row where {}?"`),
		h.Ln("ok: a large balance asks for the id", change).Each(
			h.V("--set-balance 5").Exits(0).Sends(`"balance":5`), h.V("--set-balance 5000").Exits(10).Sends(), h.V("--set-balance 5000 --yes=false").Exits(10).Sends(),
			h.V("--set-balance 5000 --yes").Exits(0).Sends(`"balance":5000`), h.V("--inc-balance 1").Exits(10).Sends(), h.V("--inc-login-count 1").Exits(0).Sends(`{"_inc":{"login_count":1},"pk_columns":{"id":"u1"}}`)),
		h.Ln("ok: a secret field from stdin", one+" --object-api-key-stdin").Input("«given»").Exits(0).Sends(`"api_key":"«given»"`),
		h.Ln("ok: a stored one is masked", "users get u1").Exits(0).Each(h.V("").Shows(`"api_key":"••••••"`), h.V("--jq .api_key").Prints(`"••••••"`+"\n"), h.V("-o yaml")),
		h.Ln("ok: JSON appended", change+" --append-settings '{\"dark\":true}'").Exits(0).Sends(`{"_append":{"settings":{"dark":true}},"pk_columns":{"id":"u1"}}`),
		h.Ln("ok: a list's default is told, not sent", "rebuild-search-index").Exits(0).Each(h.V("").Sends("null"), h.V("--tables a --tables b").Sends(`{"tables":["a","b"]}`)),
		h.Ln("ok: a nested upsert", "users insert --object-json -").Input(`{"email":"e","invoices":{"data":[{"number":1,"total":10.00}]}}`).Exits(0).Sends(`{"object":{"email":"e","invoices":{"data":[{"number":1,"total":10.00}]}}}`),
		h.Ln("ok: what it lacks", "users insert --object-json -").Input(`{"invoices":{}}`).Exits(2).Sends().Says("object.invoices.data"),
	}
}
