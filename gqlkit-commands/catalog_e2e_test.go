package commands

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The catalog suites run the built testapp binary (internal/testapp) on
// command lists generated from the synthetic catalog schema (a Relay API
// like many e-commerce platforms, cursor, offset, page-number and token
// pages, plain lists, arguments named like the runner's flags) against a
// GraphQL server in the test process. Hermetic: temporary folders, no
// network beyond 127.0.0.1.

// catalogDir holds the catalog schema (the generator's golden tests use
// the same file, with the same settings as catalogSettings).
const catalogDir = "../gqlkit/pkg/commandgen/testdata"

// catalogSchema is the catalog's SDL file.
var catalogSchema = filepath.Join(catalogDir, "catalog", "schema.graphql")

// catalogSettings states the catalog's paging, as the generator's catalog
// fixture does.
func catalogSettings(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "catalog", Summary: "A synthetic shop with every paging shape"}
	m.Paging.PageSize, m.Paging.MaxItems = 500, 2000
	return do(
		pageBy(m, "products", commandspec.PagingSpec{Style: commandspec.PagingRelay, Max: 250}),
		pageBy(m, "customers", commandspec.PagingSpec{Style: commandspec.PagingCursor}),
		pageBy(m, "orders", commandspec.PagingSpec{Style: commandspec.PagingOffset}),
		m.Rename("reports", "report list"),
		pageBy(m, "reports", commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "pageNo", Limit: "pageSize", TotalPages: ".totalPages", Items: ".rows"}),
		m.Rename("logs", "log list"),
		pageBy(m, "logs", commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Limit: "perPage", HasNext: ".hasMore", Items: ".entries"}),
		m.Rename("events", "event list"),
		pageBy(m, "events", commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "maxResults", Cursor: "nextToken", Next: ".nextToken", Items: ".items"}),
		m.Rename("searchProducts", "product search"),
		m.Rename("rateLimit", "quota get"),
		m.Rename("exportProducts", "product export"),
		m.Rename("renderDocument", "document render"),
		pos(m, "deleteProduct", "id"),
		confirm(m, "deleteProduct", "", ""),
		m.Rename("approveRefund", "refund approve"),
		pos(m, "approveRefund", "id"),
		confirm(m, "approveRefund", "Approve refund {id}?", ""),
	)
}

// catalogBare names the app and sets nothing else.
func catalogBare(m *commandgen.Model) error { m.App.Name = "catalog"; return nil }

var (
	testappOnce sync.Once
	testappDir  string
	testappBin  string
	testappErr  error
)

// testapp builds internal/testapp once per test run.
func testapp(t *testing.T) string {
	t.Helper()
	testappOnce.Do(func() {
		testappDir, testappErr = os.MkdirTemp("", "gqlkit-testapp-")
		if testappErr != nil {
			return
		}
		testappBin = filepath.Join(testappDir, "testapp")
		out, err := exec.Command("go", "build", "-o", testappBin, "./internal/testapp").CombinedOutput()
		if err != nil {
			testappErr = fmt.Errorf("build testapp: %w\n%s", err, out)
		}
	})
	if testappErr != nil {
		t.Fatal(testappErr)
	}
	return testappBin
}

// catReq is one request the server got: its root field and variables.
type catReq struct {
	Field string
	Vars  map[string]any
}

// gqlServer answers GraphQL requests through handle, keyed by the root
// field; n counts that field's requests (1 for the first).
type gqlServer struct {
	url    string
	mu     sync.Mutex
	reqs   []catReq
	counts map[string]int
	handle func(field string, vars map[string]any, n int) (data any, errs []map[string]any)
}

var rootField = regexp.MustCompile(`^[^{]*\{\s*([_A-Za-z][_0-9A-Za-z]*)`)

func newGQLServer(t *testing.T, handle func(field string, vars map[string]any, n int) (any, []map[string]any)) *gqlServer {
	t.Helper()
	s := &gqlServer{counts: map[string]int{}, handle: handle}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		m := rootField.FindStringSubmatch(body.Query)
		if m == nil {
			http.Error(w, "no root field", http.StatusBadRequest)
			return
		}
		s.mu.Lock()
		s.counts[m[1]]++
		n := s.counts[m[1]]
		s.reqs = append(s.reqs, catReq{Field: m[1], Vars: body.Variables})
		s.mu.Unlock()
		data, errs := s.handle(m[1], body.Variables, n)
		out := map[string]any{"data": map[string]any{m[1]: data}}
		if data == nil && errs != nil {
			out["data"] = nil
		}
		if errs != nil {
			out["errors"] = errs
		}
		w.Header().Set("Content-Type", "application/json")
		b, _ := json.Marshal(out)
		_, _ = io.WriteString(w, pickedBody(body.Query, string(b)))
	}))
	t.Cleanup(srv.Close)
	s.url = srv.URL
	return s
}

func (s *gqlServer) requests() []catReq {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]catReq(nil), s.reqs...)
}

// listFrom generates a command list from the catalog schema with hooks
// and writes it, as JSON, to a temporary file for the testapp binary.
func listFrom(t *testing.T, hooks ...func(m *commandgen.Model) error) string {
	t.Helper()
	var opts []commandgen.Option
	for _, h := range hooks {
		opts = append(opts, commandgen.Hook(h))
	}
	res := genFrom(t, []string{catalogSchema}, nil, opts...)
	p := filepath.Join(t.TempDir(), "list.json")
	if err := os.WriteFile(p, listJSON(t, res.Model.List), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

type binRun struct {
	code           int
	stdout, stderr string
}

// runBin runs the testapp binary with a list and a server.
func runBin(t *testing.T, list, url string, args ...string) binRun {
	t.Helper()
	cmd := exec.Command(testapp(t), args...)
	cmd.Env = []string{"TESTAPP_LIST=" + list, "TESTAPP_URL=" + url, "HOME=" + t.TempDir(), "PATH=" + os.Getenv("PATH")}
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	code := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return binRun{code, out.String(), errOut.String()}
}

// items builds the records from to to (inclusive) with fields.
func items(from, to int, fields func(i int) map[string]any) []any {
	var out []any
	for i := from; i <= to; i++ {
		out = append(out, fields(i))
	}
	if out == nil {
		out = []any{}
	}
	return out
}

func intVar(v any, def int) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	}
	return def
}

func product(i int) map[string]any {
	return map[string]any{"id": "p" + strconv.Itoa(i), "title": "Widget " + strconv.Itoa(i), "priceCents": 100 * i}
}

// relayPage answers a Relay connection over total products, as an API
// that takes at most max a page answers (it refuses more).
func relayPage(vars map[string]any, total, max int) (any, []map[string]any) {
	first := intVar(vars["first"], 10)
	if first > max {
		return nil, []map[string]any{{"message": fmt.Sprintf("first must be at most %d", max), "extensions": map[string]any{"code": "BAD_PAGE_SIZE"}}}
	}
	start := 1
	if a, ok := vars["after"].(string); ok && a != "" {
		start, _ = strconv.Atoi(strings.TrimPrefix(a, "c"))
		start++
	}
	end := min(start+first-1, total)
	nodes := items(start, end, product)
	var edges []any
	for i, n := range nodes {
		edges = append(edges, map[string]any{"cursor": "c" + strconv.Itoa(start+i), "node": n})
	}
	return map[string]any{"nodes": nodes, "edges": edges, "pageInfo": map[string]any{"hasNextPage": end < total, "endCursor": "c" + strconv.Itoa(end)}}, nil
}

// catalogHandler answers every catalog query over fixed synthetic data:
// 600 products, 23 customers, 12 orders, 3 report pages of 4, 2 log pages
// of 5, 9 events.
func catalogHandler(field string, vars map[string]any, _ int) (any, []map[string]any) {
	switch field {
	case "products", "featuredProducts":
		return relayPage(vars, 600, 250)
	case "customers":
		limit := intVar(vars["limit"], 10)
		start := 1
		if a, ok := vars["after"].(string); ok && a != "" {
			start, _ = strconv.Atoi(a)
		}
		end := min(start+limit-1, 23)
		var next any
		if end < 23 {
			next = strconv.Itoa(end + 1)
		}
		return map[string]any{"customers": items(start, end, func(i int) map[string]any {
			return map[string]any{"id": "c" + strconv.Itoa(i), "email": fmt.Sprintf("user%d@example.com", i)}
		}), "nextCursor": next}, nil
	case "orders":
		limit, offset := intVar(vars["limit"], 10), intVar(vars["offset"], 0)
		end := min(offset+limit, 12)
		return items(offset+1, end, func(i int) map[string]any {
			return map[string]any{"id": "o" + strconv.Itoa(i), "number": "A-" + strconv.Itoa(i), "totalCents": i}
		}), nil
	case "reports":
		page, size := intVar(vars["pageNo"], 1), 4
		return map[string]any{"rows": items((page-1)*size+1, min(page*size, 12), func(i int) map[string]any {
			return map[string]any{"id": "r" + strconv.Itoa(i), "name": "Report " + strconv.Itoa(i)}
		}), "totalPages": 3}, nil
	case "logs":
		page := intVar(vars["page"], 1)
		return map[string]any{"entries": items((page-1)*5+1, page*5, func(i int) map[string]any {
			return map[string]any{"id": "l" + strconv.Itoa(i), "line": "line " + strconv.Itoa(i)}
		}), "hasMore": page < 2}, nil
	case "events":
		start := 1
		if tok, ok := vars["nextToken"].(string); ok && tok != "" {
			start, _ = strconv.Atoi(strings.TrimPrefix(tok, "t"))
		}
		limit := intVar(vars["maxResults"], 4)
		end := min(start+limit-1, 9)
		var next any
		if end < 9 {
			next = "t" + strconv.Itoa(end+1)
		}
		return map[string]any{"items": items(start, end, func(i int) map[string]any { return map[string]any{"id": "e" + strconv.Itoa(i), "kind": "created"} }), "nextToken": next}, nil
	case "tags":
		return []any{"blue", "green", "red"}, nil
	case "topProducts", "searchProducts", "exportProducts":
		return items(1, 3, product), nil
	case "rateLimit":
		return map[string]any{"name": "orders", "remaining": 42}, nil
	case "renderDocument":
		return map[string]any{"id": vars["id"], "body": "<p>hi</p>"}, nil
	case "deleteProduct", "approveRefund":
		return true, nil
	}
	return nil, []map[string]any{{"message": "unknown field " + field}}
}

// ndjson counts the JSON lines of a streamed answer.
func ndjson(t *testing.T, s string) int {
	t.Helper()
	n := 0
	for _, line := range strings.Split(strings.TrimSpace(s), "\n") {
		if line == "" {
			continue
		}
		if !json.Valid([]byte(line)) {
			t.Fatalf("not a JSON line: %q", line)
		}
		n++
	}
	return n
}

// sent is the variables of every request to field, in order.
func sent(s *gqlServer, field string) []map[string]any {
	var out []map[string]any
	for _, r := range s.requests() {
		if r.Field == field {
			out = append(out, r.Vars)
		}
	}
	return out
}

// TestCatalogNoConfigPagesNothing: with no hook nothing is paged, so no
// command has --all or the runner's --limit, each command sends one
// request with exactly the user's arguments, and the server's answer is
// printed as it came. An argument named limit (cursor and offset shapes,
// a price cap, a quota filter) stays the API's --limit.
func TestCatalogNoConfigPagesNothing(t *testing.T) {
	t.Parallel()
	list := listFrom(t, catalogBare)
	srv := newGQLServer(t, catalogHandler)
	for _, cmd := range [][]string{
		{"product", "list"}, {"customer", "list"}, {"order", "list"}, {"tag", "list"}, {"top-product", "list"},
		{"report", "get"}, {"log", "get"}, {"event", "get"}, {"search-product", "list"}, {"rate-limit", "get"},
	} {
		r := runBin(t, list, srv.url, append(cmd, "--help")...)
		if r.code != 0 || strings.Contains(r.stdout, "follow every page") || strings.Contains(r.stdout, "give the first N items") || strings.Contains(r.stdout, "--all") {
			t.Errorf("%v --help offers paging with no hook:\n%s", cmd, r.stdout)
		}
	}
	cases := []struct {
		args  []string
		field string
		vars  map[string]any
	}{
		{[]string{"product", "list", "--first", "3"}, "products", map[string]any{"first": float64(3)}},
		{[]string{"tag", "list"}, "tags", map[string]any{}},
		{[]string{"top-product", "list", "--first", "2"}, "topProducts", map[string]any{"first": float64(2)}},
		{[]string{"report", "get", "--page-no", "2", "--page-size", "5"}, "reports", map[string]any{"pageNo": float64(2), "pageSize": float64(5)}},
		{[]string{"event", "get", "--max-results", "4", "--next-token", "t3"}, "events", map[string]any{"maxResults": float64(4), "nextToken": "t3"}},
		{[]string{"customer", "list", "--limit", "7"}, "customers", map[string]any{"limit": float64(7)}},
		{[]string{"order", "list", "--limit", "5", "--offset", "2"}, "orders", map[string]any{"limit": float64(5), "offset": float64(2)}},
	}
	for _, tc := range cases {
		before := len(sent(srv, tc.field))
		r := runBin(t, list, srv.url, append(tc.args, "-o", "json")...)
		got := sent(srv, tc.field)
		if r.code != 0 || len(got) != before+1 || !json.Valid([]byte(r.stdout)) {
			t.Fatalf("%v: exit %d, %d requests\n%s%s", tc.args, r.code, len(got)-before, r.stdout, r.stderr)
		}
		if fmt.Sprint(got[len(got)-1]) != fmt.Sprint(tc.vars) {
			t.Errorf("%v sent %v, want %v", tc.args, got[len(got)-1], tc.vars)
		}
	}
	if r := runBin(t, list, srv.url, "product", "list", "--all"); r.code != commandspec.ExitUsage || r.stdout != "" {
		t.Fatalf("--all with no paging: exit %d %q", r.code, r.stdout)
	}
}

// TestCatalogConfiguredPaging: each style a hook states is followed to
// the end through the built binary: relay (pages of at most the
// configured max of 250, --limit as the page size and the stop), cursor,
// offset (a short page ends it), page numbers with a page count, page
// numbers with hasMore, and token pages; a relay shape turned off with
// paging: false fetches once.
func TestCatalogConfiguredPaging(t *testing.T) {
	t.Parallel()
	list := listFrom(t, catalogSettings)
	srv := newGQLServer(t, catalogHandler)

	r := runBin(t, list, srv.url, "product", "list", "--limit", "50", "-o", "json")
	if got := sent(srv, "products"); r.code != 0 || len(got) != 1 || got[0]["first"] != float64(50) {
		t.Fatalf("--limit 50: exit %d sent %v\n%s", r.code, got, r.stderr)
	}
	// --limit gives the items, as --all --limit does (one per line piped).
	if n := ndjson(t, r.stdout); n != 50 {
		t.Fatalf("--limit 50 printed %d items", n)
	}

	r = runBin(t, list, srv.url, "product", "list", "--all")
	got := sent(srv, "products")[1:]
	if r.code != 0 || ndjson(t, r.stdout) != 600 || len(got) != 3 {
		t.Fatalf("--all: exit %d, %d requests\n%s", r.code, len(got), r.stderr)
	}
	for i, v := range got {
		if v["first"] != float64(250) {
			t.Errorf("page %d asked first=%v (max 250)", i+1, v["first"])
		}
	}
	if got[0]["after"] != nil || got[1]["after"] != "c250" || got[2]["after"] != "c500" {
		t.Errorf("cursors not followed: %v", got)
	}

	before := len(sent(srv, "products"))
	r = runBin(t, list, srv.url, "product", "list", "--limit", "300")
	got = sent(srv, "products")[before:]
	if r.code != 0 || ndjson(t, r.stdout) != 300 || len(got) != 2 || got[0]["first"] != float64(250) || got[1]["first"] != float64(50) {
		t.Fatalf("--limit 300 (above the max): exit %d sent %v\n%s", r.code, got, r.stderr)
	}

	for _, tc := range []struct {
		args  []string
		field string
		items int
		pages int
		check func([]map[string]any) bool
	}{
		{[]string{"customer", "list", "--all"}, "customers", 23, 1, func(v []map[string]any) bool { return v[0]["limit"] == float64(500) }},
		{[]string{"customer", "list", "--limit", "5", "--all"}, "customers", 5, 1, func(v []map[string]any) bool { return v[0]["limit"] == float64(5) }},
		{[]string{"order", "list", "--all", "--limit", "10"}, "orders", 10, 1, func(v []map[string]any) bool { return v[0]["offset"] == float64(0) }},
		{[]string{"report", "list", "--all"}, "reports", 12, 3, func(v []map[string]any) bool {
			return v[0]["pageNo"] == float64(1) && v[1]["pageNo"] == float64(2) && v[2]["pageNo"] == float64(3)
		}},
		{[]string{"log", "list", "--all"}, "logs", 10, 2, func(v []map[string]any) bool { return v[1]["page"] == float64(2) }},
		{[]string{"event", "list", "--all"}, "events", 9, 1, func(v []map[string]any) bool { return v[0]["maxResults"] == float64(500) }},
	} {
		before := len(sent(srv, tc.field))
		r := runBin(t, list, srv.url, tc.args...)
		got := sent(srv, tc.field)[before:]
		if r.code != 0 || ndjson(t, r.stdout) != tc.items || len(got) != tc.pages || !tc.check(got) {
			t.Errorf("%v: exit %d, %d items, sent %v\n%s", tc.args, r.code, ndjson(t, r.stdout), got, r.stderr)
		}
	}
	// Small pages show the following of each style.
	small := listFrom(t, func(m *commandgen.Model) error {
		m.App.Name, m.Paging.PageSize = "catalog", 4
		return do(
			pageBy(m, "customers", commandspec.PagingSpec{Style: commandspec.PagingCursor}),
			pageBy(m, "orders", commandspec.PagingSpec{Style: commandspec.PagingOffset}),
			pageBy(m, "events", commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "maxResults", Cursor: "nextToken", Next: ".nextToken", Items: ".items"}),
		)
	})
	for _, tc := range []struct {
		args         []string
		field        string
		items, pages int
	}{
		{[]string{"customer", "list", "--all"}, "customers", 23, 6},
		{[]string{"order", "list", "--all"}, "orders", 12, 4},
		{[]string{"event", "get", "--all"}, "events", 9, 3},
	} {
		before := len(sent(srv, tc.field))
		r := runBin(t, small, srv.url, tc.args...)
		got := sent(srv, tc.field)[before:]
		if r.code != 0 || ndjson(t, r.stdout) != tc.items || len(got) != tc.pages {
			t.Errorf("small pages %v: exit %d, %d items, %d requests %v\n%s", tc.args, r.code, ndjson(t, r.stdout), len(got), got, r.stderr)
		}
	}

	r = runBin(t, list, srv.url, "featured-product", "list", "--help")
	if strings.Contains(r.stdout, "follow every page") {
		t.Errorf("paging: false still offers --all:\n%s", r.stdout)
	}
	before = len(sent(srv, "featuredProducts"))
	r = runBin(t, list, srv.url, "featured-product", "list", "--first", "2", "-o", "json")
	if got := sent(srv, "featuredProducts")[before:]; r.code != 0 || len(got) != 1 || fmt.Sprint(got[0]) != "map[first:2]" {
		t.Fatalf("paging false: exit %d sent %v", r.code, got)
	}
}

// TestCatalogAPIArgumentsKeepTheirNames: an API argument named like a
// translation flag (limit as a price cap or a quota filter, all, output,
// yes) keeps the flag, sent exactly as given; the runner adds no flag of
// that name there, and uses --cli-<name> where it still needs one (output,
// yes). A paged command whose page-size argument is limit has one --limit.
func TestCatalogAPIArgumentsKeepTheirNames(t *testing.T) {
	t.Parallel()
	list := listFrom(t, catalogSettings)
	srv := newGQLServer(t, catalogHandler)
	check := func(args []string, field string, want map[string]any) binRun {
		t.Helper()
		before := len(sent(srv, field))
		r := runBin(t, list, srv.url, args...)
		got := sent(srv, field)[before:]
		if r.code != 0 || len(got) != 1 || fmt.Sprint(got[0]) != fmt.Sprint(want) {
			t.Fatalf("%v: exit %d sent %v, want %v\n%s", args, r.code, got, want, r.stderr)
		}
		return r
	}
	check([]string{"product", "search", "--limit", "1500", "-o", "json"}, "searchProducts", map[string]any{"limit": float64(1500)})
	check([]string{"quota", "get", "--limit", "3", "-o", "json"}, "rateLimit", map[string]any{"limit": float64(3)})
	check([]string{"product", "export", "--all", "-o", "json"}, "exportProducts", map[string]any{"all": true})
	r := check([]string{"document", "render", "--id", "d1", "--output", "html", "--cli-output", "yaml"}, "renderDocument", map[string]any{"id": "d1", "output": "html"})
	if !strings.Contains(r.stdout, "body: <p>hi</p>") {
		t.Fatalf("--cli-output yaml: %q", r.stdout)
	}
	// The confirmation still works under --cli-yes; the API's --yes is sent.
	if r := runBin(t, list, srv.url, "refund", "approve", "r1", "--yes"); r.code != commandspec.ExitConfirmationRequired {
		t.Fatalf("API --yes must not answer the confirmation: exit %d %s", r.code, r.stderr)
	}
	check([]string{"refund", "approve", "r1", "--yes", "--cli-yes", "-o", "json"}, "approveRefund", map[string]any{"id": "r1", "yes": true})
	check([]string{"refund", "approve", "r1", "--cli-yes", "-o", "json"}, "approveRefund", map[string]any{"id": "r1"})
	// A paged command whose page-size argument is limit: one --limit.
	check([]string{"customer", "list", "--limit", "4", "-o", "json"}, "customers", map[string]any{"limit": float64(4)})

	for _, tc := range []struct {
		cmd       []string
		flag, doc string
	}{
		{[]string{"product", "search"}, "--limit", "Highest price, in cents."},
		{[]string{"quota", "get"}, "--limit", "The quota to read."},
		{[]string{"product", "export"}, "--all", "Include archived products."},
		{[]string{"document", "render"}, "--output", "Format the server renders: html or text."},
		{[]string{"refund", "approve"}, "--yes", "Acknowledge the refund policy."},
		{[]string{"customer", "list"}, "--limit", "page size and stop: API argument limit"},
	} {
		r := runBin(t, list, srv.url, append(tc.cmd, "--help")...)
		if n := strings.Count(r.stdout, tc.flag+" "); n != 1 || !strings.Contains(r.stdout, tc.doc) {
			t.Errorf("%v --help: %s shown %d times (want once, %q):\n%s", tc.cmd, tc.flag, n, tc.doc, r.stdout)
		}
	}
}

// TestCatalogPagingSafety: --all stops at List.Paging.MaxItems with a note; a
// server that gives the same cursor again is stopped with paging_loop
// (exit 11, the items read print), never an endless loop; an error on
// page 3 fails with its
// mapped exit. Collected output (a table, YAML, or listStream off) prints
// nothing when a page fails; streamed NDJSON has already printed the
// pages before it, and the exit code says the run failed.
func TestCatalogPagingSafety(t *testing.T) {
	t.Parallel()
	cfg := func(m *commandgen.Model) error {
		m.App.Name, m.Paging.PageSize, m.Paging.MaxItems = "catalog", 10, 25
		m.Errors.Exact = map[string]int{"RATE_LIMITED": 7}
		return pageBy(m, "products", commandspec.PagingSpec{Style: commandspec.PagingRelay})
	}
	list := listFrom(t, cfg)
	srv := newGQLServer(t, catalogHandler)
	r := runBin(t, list, srv.url, "product", "list", "--all")
	// The MaxItems stop with more items following ends with exit 11
	// (paging_capped) after the items read print; --limit above it reads
	// that many.
	if r.code != commandspec.ExitPartial || ndjson(t, r.stdout) != 25 || !strings.Contains(r.stderr, `"code":"paging_capped"`) || !strings.Contains(r.stderr, "stopped at 25 items, the most one run collects") {
		t.Fatalf("maxItems: exit %d, %d items\n%s", r.code, ndjson(t, r.stdout), r.stderr)
	}
	if r := runBin(t, list, srv.url, "product", "list", "--limit", "40"); r.code != 0 || ndjson(t, r.stdout) != 40 {
		t.Fatalf("--limit above maxItems: exit %d, %d items\n%s", r.code, ndjson(t, r.stdout), r.stderr)
	}

	loop := newGQLServer(t, func(field string, vars map[string]any, n int) (any, []map[string]any) {
		return map[string]any{"nodes": items(n*2-1, n*2, product), "pageInfo": map[string]any{"hasNextPage": true, "endCursor": "same"}}, nil
	})
	r = runBin(t, list, loop.url, "product", "list", "--all", "-o", "yaml")
	if r.code != commandspec.ExitPartial || strings.Count(r.stdout, "- id: ") != 4 || !strings.Contains(r.stderr, `"code":"paging_loop"`) || len(loop.requests()) != 2 {
		t.Fatalf("same cursor: exit %d, %d requests %q\n%s", r.code, len(loop.requests()), r.stdout, r.stderr)
	}

	failing := func() *gqlServer {
		return newGQLServer(t, func(field string, vars map[string]any, n int) (any, []map[string]any) {
			if n == 3 {
				return nil, []map[string]any{{"message": "slow down", "extensions": map[string]any{"code": "RATE_LIMITED"}}}
			}
			return relayPage(vars, 100, 250)
		})
	}
	for _, args := range [][]string{{"-o", "yaml"}, {"-o", "table"}} {
		s := failing()
		r = runBin(t, list, s.url, append([]string{"product", "list", "--all"}, args...)...)
		if r.code != commandspec.ExitRateLimited || r.stdout != "" || len(s.requests()) != 3 {
			t.Fatalf("error on page 3 %v: exit %d, %d requests, stdout %q\n%s", args, r.code, len(s.requests()), r.stdout, r.stderr)
		}
	}
	noStream := listFrom(t, cfg, func(m *commandgen.Model) error { m.Output.ListStream = commandspec.Ptr(false); return nil })
	s := failing()
	if r = runBin(t, noStream, s.url, "product", "list", "--all"); r.code != commandspec.ExitRateLimited || r.stdout != "" {
		t.Fatalf("error on page 3, listStream off: exit %d stdout %q", r.code, r.stdout)
	}
	s = failing()
	if r = runBin(t, list, s.url, "product", "list", "--all"); r.code != commandspec.ExitRateLimited || ndjson(t, r.stdout) != 20 {
		t.Fatalf("error on page 3, streamed: exit %d, %d lines (want the 20 of pages 1 and 2)", r.code, ndjson(t, r.stdout))
	}
}

// An API that counts pages from 0: --all starts at page 0 and stops at the
// last page by totalPages. Start 0 was read as "not set" and became 1, so
// the first page was never fetched.
func TestCatalogPagesFromZero(t *testing.T) {
	t.Parallel()
	s := newGQLServer(t, func(field string, vars map[string]any, _ int) (any, []map[string]any) {
		page := intVar(vars["pageNo"], 0)
		return map[string]any{"rows": items(page*2+1, page*2+2, func(i int) map[string]any {
			return map[string]any{"id": "r" + strconv.Itoa(i), "name": "Report " + strconv.Itoa(i)}
		}), "totalPages": 3}, nil
	})
	list := listFrom(t, func(m *commandgen.Model) error {
		m.App.Name = "catalog"
		return m.Edit("reports", func(c *commandspec.Command) error {
			c.Name = "report list"
			return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "pageNo", TotalPages: ".totalPages", Items: ".rows", Start: commandspec.Ptr(0)})
		})
	})
	r := runBin(t, list, s.url, "report", "list", "--all")
	if n := ndjson(t, r.stdout); r.code != 0 || n != 6 {
		t.Fatalf("exit %d, %d items, want 6 from pages 0 to 2:\n%s%s", r.code, n, r.stdout, r.stderr)
	}
	var pages []int
	for _, v := range sent(s, "reports") {
		pages = append(pages, intVar(v["pageNo"], -1))
	}
	if !slices.Equal(pages, []int{0, 1, 2}) {
		t.Fatalf("pages fetched: %v, want 0, 1, 2", pages)
	}
}
