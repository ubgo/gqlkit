package commands

import (
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// round7DBSteps are the findings that show in the database, then the runs
// of "Checked and right".
func round7DBSteps() []step {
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
	return []step{
		// The default [] makes "ignore on conflict"; help said to give a column,
		// which makes it "update on conflict".
		ln("I1: a list whose default is [] is not required", upsert).exits(0).sends(`"on_conflict":{"constraint":"users_email_key"}`),
		ln("I1: nor said to be", "users insert --help").exits(0).shows("--on-conflict-update-columns").never("--on-conflict-update-columns stringArray   (required"),
		ln("I1: nor described so", "describe --json users insert").exits(0).shows(`{"flag":"on-conflict-update-columns","arg":"on_conflict.update_columns","type":"[users_update_column!]","kind":"enum","list":true,"choices":["email","name","balance"]`),
		ln("I6: a mistake is found before the lookup", "invoices update 7 --set-total x").exits(2).sends().says("--set-total takes a number"),
		ln("I6: a missing word too", "invoices update --set-total 1").exits(2).sends().says("NUMBER"),
		ln("I6: a right call looks up", "invoices update 7 --set-total 1").exits(0).sends("null", `{"_set":{"total":1},"pk_columns":{"number":7,"tenant_id":1}}`),
		ln("I8: a list of objects that is secret", "users insert-many --objects-stdin").edited(func(l *commandspec.List) { l.Command("users insert-many").Arg("objects").Secret = true }).
			input(`[{"email":"e","api_key":"«given»"}]`).exits(0).each(v("").sends(`{"objects":[{"api_key":"«given»","email":"e"}]}`), v("--dry-run").sends().shows("[redacted]")),
		ln("I30: a list of exactly the most items is whole", "events list --all --select id").edited(func(l *commandspec.List) { l.Paging.PageSize, l.Paging.MaxItems = 2, 4 }).
			answer(rows(1, 2), rows(3, 2), rows(5, 0)).exits(0).prints(`{"id":1}` + "\n" + `{"id":2}` + "\n" + `{"id":3}` + "\n" + `{"id":4}` + "\n"),
		ln("ok: one more is cut", "events list --all --select id").edited(func(l *commandspec.List) { l.Paging.PageSize, l.Paging.MaxItems = 2, 4 }).
			answer(rows(1, 2), rows(3, 2), rows(5, 1)).exits(11).says("paging_capped"),
		ln("I53: a refusal says what was sent", "invoices delete 7").exits(10).sends("null").never("nothing was sent"),

		ln("ok: a key of two columns", "invoices get 7").exits(0).each(
			v("").sends("null", `{"number":7,"tenant_id":1}`), v("--tenant 3").sends(`{"number":7,"tenant_id":3}`), v("-t 3").sends(`{"number":7,"tenant_id":3}`)),
		ln("ok: a value nothing gives", "invoices get 7").answer(`{"data":{"memberships":[]}}`).exits(2).sends("null").says("--tenant"),
		ln("ok: a row that is not there", "users get u1").mode("data null").exits(5).prints("").sends(`{"id":"u1"}`),
		ln("ok: 19 digits stay", "events get 9007199254740993 --jq .id").exits(0).prints("9007199254740991\n").sends(`{"id":9007199254740993}`),
		ln("ok: and a number's trailing zero", "users list --jq '.[0].balance'").exits(0).prints("12345678901234.5601\n"),
		ln("ok: a nested filter as JSON", `users list --where-json '{"_or":[{"email":{"_ilike":"%a%"}},{"_not":{"balance":{"_gt":10.50}}}]}'`).exits(0).
			sends(`{"where":{"_or":[{"email":{"_ilike":"%a%"}},{"_not":{"balance":{"_gt":10.50}}}]}}`),
		ln("ok: a mistake deep in it", `users list --where-json '{"_or":[{"_not":{"emial":{"_eq":"a"}}}]}'`).exits(2).sends().says("emial"),
		ln("ok: a wrong kind deep in it", `users list --where-json '{"_and":[{"login_count":{"_in":["x"]}}]}'`).exits(2).sends().says("login_count"),
		ln("ok: an order, an object per flag", `users list --order-by '{"email":"ASC"}' --order-by '{"id":"desc_nulls_last"}'`).exits(0).sends(`{"order_by":[{"email":"asc"},{"id":"desc_nulls_last"}]}`),
		ln("ok: a default that is a list of objects", "events list --limit 1 --jq length").exits(0).prints("1\n").sends(`{"limit":1,"offset":0}`),
		ln("ok: pages by offset", "events list --all --jq 'map(.id)'").edited(func(l *commandspec.List) { l.Paging.PageSize = 2 }).answer(rows(1, 2), rows(3, 1)).
			exits(0).prints("[1,2,3]\n").sends(`{"limit":2,"offset":0}`, `{"limit":2,"offset":2}`),
		ln("ok: an aggregate as one row", "users stats -o table").exits(0).shows("COUNT  AVG  SUM\n1      1.5  12345678901234.5601\n"),
		ln("ok: rows of a part of the answer", "invoices stats -o table").exits(0).shows("COUNT  SUM\n1      12345678901234.5601\n"),
		ln("ok: a format made with jq", "events list -o csv").exits(0).prints("9007199254740991,\"kind-1\",\"2026-12-01T10:00:00Z\"\n9007199254740992,\"kind-2\",\"2026-12-02T10:00:00Z\"\n"),

		ln("ok: every row asks", many).each(
			v("--where-json '{}'").exits(10).sends(), v(`--where-json '{"email":{"_eq":"a"}}'`).exits(10).sends(), v(`--where-json '{"id":{"_eq":"u1"}}'`).exits(0).sends(`{"where":{"id":{"_eq":"u1"}}}`),
			v("").exits(2).sends(), v("--where-json '{}' --yes").exits(0).sends(`{"where":{}}`)),
		ln("ok: its question", many+" --where-json '{}' --dry-run").exits(0).sends().shows(`"confirm":"Delete every row where {}?"`),
		ln("ok: a large balance asks for the id", change).each(
			v("--set-balance 5").exits(0).sends(`"balance":5`), v("--set-balance 5000").exits(10).sends(), v("--set-balance 5000 --yes").exits(10).sends(),
			v("--set-balance 5000 --confirm u1").exits(0).sends(`"balance":5000`), v("--inc-balance 1").exits(10).sends(), v("--inc-login-count 1").exits(0).sends(`{"_inc":{"login_count":1},"pk_columns":{"id":"u1"}}`)),
		ln("ok: a secret field from stdin", one+" --object-api-key-stdin").input("«given»").exits(0).sends(`"api_key":"«given»"`),
		ln("ok: a stored one is masked", "users get u1").exits(0).each(v("").shows(`"api_key":"••••••"`), v("--jq .api_key").prints(`"••••••"`+"\n"), v("-o yaml")),
		ln("ok: JSON appended", change+" --append-settings '{\"dark\":true}'").exits(0).sends(`{"_append":{"settings":{"dark":true}},"pk_columns":{"id":"u1"}}`),
		ln("ok: a list's default is told, not sent", "rebuild-search-index").exits(0).each(v("").sends("null"), v("--tables a --tables b").sends(`{"tables":["a","b"]}`)),
		ln("ok: a nested upsert", `users insert --object-json '{"email":"e","invoices":{"data":[{"number":1,"total":10.00}]}}'`).exits(0).sends(`{"object":{"email":"e","invoices":{"data":[{"number":1,"total":10.00}]}}}`),
		ln("ok: what it lacks", `users insert --object-json '{"invoices":{}}'`).exits(2).sends().says("object.invoices.data"),
	}
}
