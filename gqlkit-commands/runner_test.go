package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// shopEnv is an env on the shop list, signed in, in a folder whose
// project file names project "shop-api".
func shopEnv(t *testing.T) *env {
	t.Helper()
	e := newEnv(t, genList(t, shopSDL, shopConfig))
	e.login("tok_123", map[string]string{"workspaceId": "ws_7"})
	if err := os.WriteFile(filepath.Join(e.cwd, "acme.json"), []byte(`{"project":"shop-api","environment":"dev"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	e.fake.on("project", `{"slug":"shop-api","environments":[{"id":"env_11","slug":"dev"},{"id":"env_12","slug":"prod"}]}`)
	return e
}

func TestVarListResolvesAndSendsToken(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.fake.on("variables", `[{"id":"v_1","key":"API_URL","secret":false,"value":"https://api.example.com","note":"","updatedAt":"2026-12-10T09:00:00Z"},{"id":"v_2","key":"DB","secret":true,"value":"postgres://x","note":null,"updatedAt":null}]`)
	r := e.run("", "var", "list", "-e", "prod")
	if r.code != 0 {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	want := `[{"id":"v_1","key":"API_URL","secret":false,"value":"••••••","note":"","updatedAt":"2026-12-10T09:00:00Z"},{"id":"v_2","key":"DB","secret":true,"value":"••••••","note":null,"updatedAt":null}]` + "\n"
	if r.stdout != want {
		t.Fatalf("stdout\n got %s\nwant %s", r.stdout, want)
	}
	reqs := e.fake.requests()
	if len(reqs) != 2 {
		t.Fatalf("requests = %d, want resolver + command", len(reqs))
	}
	if got := reqs[1].Variables; got["environmentId"] != "env_12" || got["workspaceId"] != "ws_7" {
		t.Fatalf("variables = %v", got)
	}
	if h := reqs[1].Header.Get("Authorization"); h != "Bearer tok_123" {
		t.Fatalf("auth header = %q", h)
	}
	if h := reqs[1].Header.Get("X-Acme-Client"); h != "cli/v1.2.3" {
		t.Fatalf("client header = %q", h)
	}
	// --show-secrets prints real values; the group alias works.
	r = e.run("", "vars", "list", "--show-secrets", "--jq", "[.[] | select(.secret) | .value]")
	if strings.TrimSpace(r.stdout) != `["postgres://x"]` {
		t.Fatalf("show secrets: %q %s", r.stdout, r.stderr)
	}
}

func TestResolverNotFound(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	r := e.run("", "var", "list", "-e", "staging")
	if r.code != commandspec.ExitNotFound {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	if got := r.errLine(t); got.Message != "Project shop-api has no environment staging." || got.Code != CodeNotFound {
		t.Fatalf("error = %+v", got)
	}
}

func TestTableOnTerminal(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.tty = [3]bool{false, true, false}
	e.fake.on("variables", `[{"id":"v_1","key":"API_URL","secret":false,"value":"x","note":"","updatedAt":"2026-12-19T09:00:00Z"}]`)
	r := e.run("", "var", "list")
	want := "ID   KEY      SECRET  VALUE   NOTE  UPDATED\nv_1  API_URL  false   ••••••        3h ago\n"
	if r.stdout != want {
		t.Fatalf("table\n got %q\nwant %q", r.stdout, want)
	}
}

func TestSecretArgument(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.fake.on("setVariable", `{"id":"v_9","key":"DB","secret":true,"value":"postgres://secret","note":"n","updatedAt":null}`)
	// S1: a secret given in argv is refused, and the value is never echoed.
	r := e.run("", "var", "set", "DB", "--value", "postgres://leak")
	if r.code != commandspec.ExitUsage || strings.Contains(r.stderr, "postgres://leak") {
		t.Fatalf("exit %d, stderr %q", r.code, r.stderr)
	}
	if got := r.errLine(t).Message; got != "--value is secret and cannot be given on the command line; use --value-stdin or run on a terminal to be asked." {
		t.Fatalf("message %q", got)
	}
	// From stdin, with --trace: the trace redacts the value and the token.
	r = e.run("postgres://secret", "var", "set", "DB", "--value-stdin", "--secret", "--note", "n", "--trace")
	if r.code != 0 {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	if strings.Contains(r.stderr, "postgres://secret") || strings.Contains(r.stderr, "tok_123") {
		t.Fatalf("trace leaks: %s", r.stderr)
	}
	if !strings.Contains(r.stderr, `"value":"[redacted]"`) {
		t.Fatalf("trace has no redacted value: %s", r.stderr)
	}
	reqs := e.fake.requests()
	if got := reqs[len(reqs)-1].Variables["value"]; got != "postgres://secret" {
		t.Fatalf("sent value = %v", got)
	}
	// The answer's secret field is masked on output.
	if !strings.Contains(r.stdout, `"value":"••••••"`) {
		t.Fatalf("stdout %s", r.stdout)
	}
	// Optional secret, no stdin flag, no terminal: omitted, not prompted.
	r = e.run("", "var", "set", "DB", "--note", "only the note")
	if r.code != 0 {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	reqs = e.fake.requests()
	if _, ok := reqs[len(reqs)-1].Variables["value"]; ok {
		t.Fatal("value sent although not given")
	}
}

func TestConfirmation(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.fake.on("deleteVariable", `true`)
	r := e.run("", "var", "delete", "OLD_FLAG")
	if r.code != commandspec.ExitConfirmationRequired {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	if got := r.errLine(t); got.Code != CodeConfirmationRequired || got.Message != "var delete changes data; pass --yes to run it without a terminal." {
		t.Fatalf("error %+v", got)
	}
	for _, q := range e.fake.requests() {
		if strings.Contains(q.Query, "deleteVariable") {
			t.Fatal("the delete was sent without --yes")
		}
	}
	r = e.run("", "var", "delete", "OLD_FLAG", "--yes")
	if r.code != 0 || strings.TrimSpace(r.stdout) != "true" {
		t.Fatalf("exit %d out %q err %s", r.code, r.stdout, r.stderr)
	}
	// On a terminal, "n" stops with exit 10 and "y" runs.
	e.tty = [3]bool{true, true, true}
	if r = e.run("n\n", "var", "delete", "OLD_FLAG"); r.code != commandspec.ExitConfirmationRequired || !strings.Contains(r.stderr, "Delete OLD_FLAG from shop-api/dev? [y/N]") {
		t.Fatalf("no: exit %d err %q", r.code, r.stderr)
	}
	if r = e.run("y\n", "var", "delete", "OLD_FLAG"); r.code != 0 {
		t.Fatalf("yes: exit %d err %q", r.code, r.stderr)
	}
}

func TestDryRunSendsNothing(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	r := e.run("", "var", "delete", "OLD_FLAG", "-e", "prod", "--dry-run")
	if r.code != 0 {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	if n := len(e.fake.requests()); n != 0 {
		t.Fatalf("dry run sent %d requests", n)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil {
		t.Fatal(err)
	}
	vars := got["variables"].(map[string]any)
	if vars["environmentId"] != "$resolved:environmentId" || vars["key"] != "OLD_FLAG" || vars["workspaceId"] != "ws_7" {
		t.Fatalf("variables %v", vars)
	}
	if got["headers"].(map[string]any)["Authorization"] != "[redacted]" {
		t.Fatalf("headers %v", got["headers"])
	}
	if got["confirm"] != "Delete OLD_FLAG from shop-api/prod?" {
		t.Fatalf("confirm %v", got["confirm"])
	}
	if lk := got["lookups"].([]any); len(lk) != 1 {
		t.Fatalf("lookups %v", lk)
	}
}

func TestExportFormats(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.fake.on("exportEnvironment", `{"project":"shop-api","environment":"dev","values":[{"key":"API_URL","value":"https://api.example.com"},{"key":"DB","value":"postgres://db"}]}`)
	r := e.run("", "export")
	if r.stdout != "API_URL=https://api.example.com\nDB=postgres://db\n" {
		t.Fatalf("env: %q %s", r.stdout, r.stderr)
	}
	r = e.run("", "export", "--format", "docker")
	if r.stdout != "API_URL=https://api.example.com\nDB=postgres://db\n" {
		t.Fatalf("docker: %q", r.stdout)
	}
	r = e.run("", "export", "-o", "table")
	if !strings.Contains(r.stdout, "DB       ••••••") {
		t.Fatalf("table must mask: %q", r.stdout)
	}
	r = e.run("", "export", "-o", "json")
	if !strings.Contains(r.stdout, "postgres://db") {
		t.Fatalf("json shows (secrets: show): %q", r.stdout)
	}
	r = e.run("", "export", "-o", "nope")
	if r.code != commandspec.ExitUsage {
		t.Fatalf("unknown format exit %d", r.code)
	}
	if v := e.fake.requests()[0].Variables; v["project"] != "shop-api" || v["environment"] != "dev" {
		t.Fatalf("bound values %v", v)
	}
}

func TestImportFlagsAndConditionalConfirm(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.fake.on("importEnv", `3`)
	envFile := filepath.Join(e.cwd, ".env")
	if err := os.WriteFile(envFile, []byte("A=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := e.run("", "import", envFile)
	if r.code != 0 {
		t.Fatalf("merge: exit %d %s", r.code, r.stderr)
	}
	v := e.fake.requests()[len(e.fake.requests())-1].Variables
	if v["text"] != "A=1\n" || v["apply"] != true || v["mode"] != nil {
		t.Fatalf("vars %v", v)
	}
	if r = e.run("", "import", envFile, "--replace"); r.code != commandspec.ExitConfirmationRequired {
		t.Fatalf("replace without --yes: exit %d", r.code)
	}
	if r = e.run("", "import", envFile, "--replace", "--preview"); r.code != 0 {
		t.Fatalf("replace preview needs no confirm: exit %d %s", r.code, r.stderr)
	}
	v = e.fake.requests()[len(e.fake.requests())-1].Variables
	if v["mode"] != "replace" || v["apply"] != false {
		t.Fatalf("vars %v", v)
	}
	if r = e.run("A=2\n", "import", "-"); r.code != 0 {
		t.Fatalf("stdin: exit %d %s", r.code, r.stderr)
	}
	if v = e.fake.requests()[len(e.fake.requests())-1].Variables; v["text"] != "A=2\n" {
		t.Fatalf("stdin text %v", v)
	}
}

func TestInputFlatteningAndEnums(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.fake.on("createProduct", `{"id":"p_7","title":"Mug","priceCents":1200,"tags":["kitchen","gift"]}`)
	r := e.run("", "product", "create", "--input-json", `{"title":"Cup","priceCents":5}`, "--title", "Mug", "--price-cents", "1200", "--tags", "kitchen", "--tags", "gift")
	if r.code != 0 {
		t.Fatalf("exit %d %s", r.code, r.stderr)
	}
	in := e.fake.requests()[0].Variables["input"].(map[string]any)
	if in["title"] != "Mug" || in["priceCents"] != float64(1200) || len(in["tags"].([]any)) != 2 {
		t.Fatalf("input %v", in)
	}
	if r = e.run("", "product", "create", "--price-cents", "5"); r.code != commandspec.ExitUsage || !strings.Contains(r.stderr, "--title is required") {
		t.Fatalf("missing field: exit %d %s", r.code, r.stderr)
	}
	if r = e.run("", "product", "create", "--input-title", "x", "--input-price-cents", "lots"); r.code != commandspec.ExitUsage {
		t.Fatalf("bad int: exit %d", r.code)
	}
	e.fake.on("orders", `{"edges":[],"pageInfo":{"hasNextPage":false,"endCursor":null}}`)
	if r = e.run("", "order", "list", "--status", "paid,shipped"); r.code != 0 {
		t.Fatalf("enum list: exit %d %s", r.code, r.stderr)
	}
	reqs := e.fake.requests()
	if got := reqs[len(reqs)-1].Variables["status"].([]any); got[0] != "PAID" || got[1] != "SHIPPED" {
		t.Fatalf("status %v", got)
	}
	if r = e.run("", "order", "list", "--status", "lost"); r.code != commandspec.ExitUsage {
		t.Fatalf("bad enum: exit %d", r.code)
	}
}

func TestErrorMapping(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.fake.handlers["cancelOrder"] = func(gqlReq) (int, string, map[string]string) {
		return 200, `{"data":null,"errors":[{"message":"Order #1041 has shipped.","path":["cancelOrder"],"extensions":{"code":"ORDER_ALREADY_SHIPPED"}}]}`, map[string]string{"X-Request-Id": "01JFZ3"}
	}
	r := e.run("", "order", "cancel", "o_41", "--yes")
	if r.code != commandspec.ExitConflict {
		t.Fatalf("exit %d %s", r.code, r.stderr)
	}
	got := r.errLine(t)
	if got.Code != "ORDER_ALREADY_SHIPPED" || got.RequestID != "01JFZ3" || got.Exit != 6 {
		t.Fatalf("error %+v", got)
	}
	if strings.Count(strings.TrimSpace(r.stderr), "\n") != 0 {
		t.Fatalf("stderr is more than one line without a terminal: %q", r.stderr)
	}
	e.fake.handlers["order"] = func(gqlReq) (int, string, map[string]string) {
		return 200, `{"errors":[{"message":"signed out","extensions":{"code":"auth.signed_out"}}]}`, nil
	}
	if r = e.run("", "order", "get", "o_1"); r.code != commandspec.ExitUnauthenticated {
		t.Fatalf("prefix: exit %d", r.code)
	}
	e.fake.handlers["order"] = func(gqlReq) (int, string, map[string]string) { return 401, `unauthorized`, nil }
	if r = e.run("", "order", "get", "o_1"); r.code != commandspec.ExitUnauthenticated {
		t.Fatalf("http 401: exit %d", r.code)
	}
	e.fake.handlers["order"] = func(gqlReq) (int, string, map[string]string) {
		return 200, `{"data":{"order":{"id":"o_1"}},"errors":[{"message":"customer hidden","path":["order","customer"]}]}`, nil
	}
	if r = e.run("", "order", "get", "o_1"); r.code != commandspec.ExitPartial || !strings.Contains(r.stdout, `"o_1"`) {
		t.Fatalf("partial: exit %d out %q", r.code, r.stdout)
	}
	// The server does not know the document: exit 9.
	if r = e.run("", "key", "current"); r.code != commandspec.ExitSchemaMismatch {
		t.Fatalf("schema mismatch: exit %d %s", r.code, r.stderr)
	}
}

func TestRetries(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	n := 0
	e.fake.handlers["order"] = func(gqlReq) (int, string, map[string]string) {
		n++
		if n == 1 {
			return 503, `busy`, map[string]string{"Retry-After": "3"}
		}
		return 200, `{"data":{"order":{"id":"o_1"}}}`, nil
	}
	r := e.run("", "order", "get", "o_1")
	if r.code != 0 || n != 2 {
		t.Fatalf("exit %d after %d tries: %s", r.code, n, r.stderr)
	}
	if len(e.sleeps) != 1 || e.sleeps[0].Seconds() != 3 {
		t.Fatalf("sleeps %v, want Retry-After 3s", e.sleeps)
	}
	// Retry-After beyond maxWait: exit 7 at once.
	e.fake.handlers["order"] = func(gqlReq) (int, string, map[string]string) {
		return 429, `slow down`, map[string]string{"Retry-After": "3600"}
	}
	if r = e.run("", "order", "get", "o_1"); r.code != commandspec.ExitRateLimited {
		t.Fatalf("maxWait: exit %d %s", r.code, r.stderr)
	}
	// A mutation that reached the server is not retried.
	m := 0
	e.fake.handlers["cancelOrder"] = func(gqlReq) (int, string, map[string]string) { m++; return 503, `busy`, nil }
	if r = e.run("", "order", "cancel", "o_1", "--yes"); r.code != commandspec.ExitUnavailable || m != 1 {
		t.Fatalf("mutation: exit %d after %d tries", r.code, m)
	}
	// A query is retried up to max (2) times.
	q := 0
	e.fake.handlers["order"] = func(gqlReq) (int, string, map[string]string) { q++; return 502, `bad gateway`, nil }
	if r = e.run("", "order", "get", "o_1"); r.code != commandspec.ExitUnavailable || q != 3 {
		t.Fatalf("query: exit %d after %d tries", r.code, q)
	}
}

func TestPaging(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.fake.handlers["orders"] = func(r gqlReq) (int, string, map[string]string) {
		if r.Variables["after"] == nil {
			return 200, `{"data":{"orders":{"edges":[{"node":{"id":"o_1","number":"#1","status":"PAID","total":1,"customer":{"id":"c","email":"alice@example.com","name":"A"},"createdAt":"2026-12-19T09:00:00Z"},"cursor":"c1"}],"pageInfo":{"hasNextPage":true,"endCursor":"c1"}}}}`, nil
		}
		return 200, `{"data":{"orders":{"edges":[{"node":{"id":"o_2","number":"#2","status":"SHIPPED","total":2,"customer":{"id":"c","email":"bob@example.com","name":"B"},"createdAt":"2026-12-18T09:00:00Z"},"cursor":"c2"}],"pageInfo":{"hasNextPage":false,"endCursor":"c2"}}}}`, nil
	}
	r := e.run("", "order", "list", "--all")
	lines := strings.Split(strings.TrimSpace(r.stdout), "\n")
	if r.code != 0 || len(lines) != 2 || !strings.HasPrefix(lines[0], `{"id":"o_1"`) {
		t.Fatalf("relay ndjson: exit %d out %q err %s", r.code, r.stdout, r.stderr)
	}
	reqs := e.fake.requests()
	if reqs[0].Variables["first"] != float64(100) || reqs[1].Variables["after"] != "c1" {
		t.Fatalf("paging vars %v %v", reqs[0].Variables, reqs[1].Variables)
	}
	r = e.run("", "order", "list", "--all", "--limit", "1")
	if strings.Count(strings.TrimSpace(r.stdout), "\n") != 0 {
		t.Fatalf("limit 1: %q", r.stdout)
	}
	r = e.run("", "order", "list", "--all", "-o", "emails")
	if r.stdout != "alice@example.com\nbob@example.com\n" {
		t.Fatalf("lines format: %q %s", r.stdout, r.stderr)
	}
	e.tty = [3]bool{false, true, false}
	r = e.run("", "order", "list", "--all")
	if !strings.Contains(r.stdout, "NUMBER  STATUS   CUSTOMER\n#1      PAID     alice@example.com\n#2      SHIPPED  bob@example.com") {
		t.Fatalf("table: %q", r.stdout)
	}
	r = e.run("", "order", "list")
	if !strings.Contains(r.stdout, "#1") || strings.Contains(r.stdout, "#2") {
		t.Fatalf("one page table: %q", r.stdout)
	}
	e.tty = [3]bool{}

	// Cursor paging.
	e.fake.handlers["customers"] = func(r gqlReq) (int, string, map[string]string) {
		if r.Variables["cursor"] == nil {
			return 200, `{"data":{"customers":{"customers":[{"id":"c1","email":"a@example.com","name":"A"}],"next":"n2"}}}`, nil
		}
		return 200, `{"data":{"customers":{"customers":[{"id":"c2","email":"b@example.com","name":"B"}],"next":null}}}`, nil
	}
	if r = e.run("", "customer", "list", "--all", "--jq", ".id"); r.stdout != "\"c1\"\n\"c2\"\n" {
		t.Fatalf("cursor: %q %s", r.stdout, r.stderr)
	}

	// Offset paging: --limit sets the page size and the stop; a short page
	// ends the walk.
	e.fake.handlers["products"] = func(r gqlReq) (int, string, map[string]string) {
		all := []string{"p1", "p2", "p3", "p4", "p5"}
		off, lim := int(r.Variables["offset"].(float64)), int(r.Variables["limit"].(float64))
		var items []string
		for i := off; i < len(all) && i < off+lim; i++ {
			items = append(items, `{"id":"`+all[i]+`","title":"t","priceCents":1,"tags":[]}`)
		}
		return 200, `{"data":{"products":[` + strings.Join(items, ",") + `]}}`, nil
	}
	if r = e.run("", "product", "list", "--all", "--limit", "4", "--jq", ".id"); r.stdout != "\"p1\"\n\"p2\"\n\"p3\"\n\"p4\"\n" {
		t.Fatalf("offset limit: %q %s", r.stdout, r.stderr)
	}
	e.vars["ACME_OUTPUT"] = "yaml"
	r = e.run("", "product", "list", "--all", "--jq", "length")
	delete(e.vars, "ACME_OUTPUT")
	if strings.TrimSpace(r.stdout) != "5" {
		t.Fatalf("offset all collected: %q %s", r.stdout, r.stderr)
	}
}

func TestDescribe(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	r := e.run("", "describe", "--json", "var", "set")
	if r.code != 0 {
		t.Fatalf("exit %d %s", r.code, r.stderr)
	}
	var d struct {
		App     string `json:"app"`
		Command struct {
			Name       string           `json:"name"`
			Positional []string         `json:"positional"`
			Flags      []map[string]any `json:"flags"`
			Values     []map[string]any `json:"values"`
		} `json:"command"`
		ExitCodes map[string]string `json:"exitCodes"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &d); err != nil {
		t.Fatal(err)
	}
	if d.App != "acme" || d.Command.Name != "var set" || d.Command.Positional[0] != "key" || d.ExitCodes["10"] != "confirmation_required" {
		t.Fatalf("describe %+v", d)
	}
	var flags []string
	for _, f := range d.Command.Flags {
		if f["hidden"] == true {
			continue
		}
		flags = append(flags, f["flag"].(string))
	}
	if strings.Join(flags, ",") != "value-stdin,secret,note" {
		t.Fatalf("flags %v", flags)
	}
	if r = e.run("", "describe", "--llms"); !strings.HasPrefix(r.stdout, "# acme\n") || strings.Contains(r.stdout, "key current") {
		t.Fatalf("llms: %q", r.stdout[:min(200, len(r.stdout))])
	}
	if r = e.run("", "commands", "--json"); r.code != 0 || !strings.Contains(r.stdout, `"commands":[`) {
		t.Fatalf("commands alias: %d", r.code)
	}
}

// TestBareGroupFollowsQueryList: with naming.queryList "ls", the list
// verb is "ls" and a bare group runs it.
func TestBareGroupFollowsQueryList(t *testing.T) {
	cfg := strings.Replace(shopConfig, `"app": {`, `"naming": { "queryList": "ls" }, "app": {`, 1)
	cfg = strings.Replace(cfg, `"orders": { "name": "order list", `, `"orders": { `, 1)
	e := newEnv(t, genList(t, shopSDL, cfg))
	e.login("tok_a", nil)
	e.fake.on("orders", `{"edges":[{"node":{"id":"o_1","number":"#1","status":"PAID","total":1,"customer":{"id":"c","email":"alice@example.com","name":"A"},"createdAt":"2026-12-19T09:00:00Z"},"cursor":"c1"}],"pageInfo":{"hasNextPage":false,"endCursor":"c1"}}`)
	r := e.run("", "order", "-o", "json")
	if r.code != 0 || !strings.Contains(r.stdout, "o_1") {
		t.Fatalf("bare group: exit %d out %q err %s", r.code, r.stdout, r.stderr)
	}
	if r = e.run("", "order", "ls", "-o", "json"); r.code != 0 {
		t.Fatalf("order ls: exit %d %s", r.code, r.stderr)
	}
}

// TestIntFlagHelpNamesInt: an int argument's flag says "int" in help, and
// a wrong value is still a usage error.
func TestIntFlagHelpNamesInt(t *testing.T) {
	e := newEnv(t, genList(t, shopSDL, shopConfig))
	r := e.run("", "product", "create", "--help")
	if !regexp.MustCompile(`--price-cents int\b`).MatchString(r.stdout) {
		t.Fatalf("help: %s", r.stdout)
	}
}

// TestFallbacksShareOneLookup: values whose fallbacks send the same query
// cost one request per run (an app's workspace, project and environment all
// come from one currentAccessKey).
func TestFallbacksShareOneLookup(t *testing.T) {
	sdl := `type Key { ws: ID! project: String! env: String! } type Item { id: ID! }
type Query { key: Key items(ws: ID!, project: String!, env: String!): [Item!]! }`
	cfg := `{"app":{"name":"acme","envPrefix":"ACME"},
"values":{
 "ws":{"flag":"","env":"","fallback":{"query":"query { key { ws project env } }","pick":".key.ws"}},
 "project":{"flag":"project","fallback":{"query":"query { key { ws project env } }","pick":".key.project"}},
 "env":{"flag":"env","fallback":{"query":"query { key { ws project env } }","pick":".key.env"}}},
"arguments":{"ws":{"value":"ws"},"project":{"value":"project"},"env":{"value":"env"}},
"commands":{"key":{"hidden":true},"items":{"name":"item list"}}}`
	e := newEnv(t, genList(t, sdl, cfg))
	e.fake.on("key", `{"ws":"w1","project":"p1","env":"dev"}`)
	e.fake.on("items", `[{"id":"i1"}]`)
	if r := e.run("", "item", "list"); r.code != 0 {
		t.Fatalf("exit %d %s", r.code, r.stderr)
	}
	reqs := e.fake.requests()
	if len(reqs) != 2 || reqs[1].Variables["ws"] != "w1" || reqs[1].Variables["project"] != "p1" || reqs[1].Variables["env"] != "dev" {
		t.Fatalf("%d requests: %+v", len(reqs), reqs)
	}
}
