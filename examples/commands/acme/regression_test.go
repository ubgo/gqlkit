package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"mockapi/graph"

	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The regression suite of the acme example: help and describe goldens,
// every command with every output, and the exit-code table, all through
// the built binary against mockapi in-process (see e2e_test.go).

// countingMockapi is mockapi with a request counter, so a test can tell
// that --dry-run sent nothing.
func countingMockapi(t *testing.T) (string, *atomic.Int64) {
	t.Helper()
	var n atomic.Int64
	srv := handler.New(graph.NewExecutableSchema(graph.Config{Resolvers: &graph.Resolver{}}))
	srv.AddTransport(transport.POST{})
	mux := http.NewServeMux()
	mux.Handle("/query", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		srv.ServeHTTP(w, r.WithContext(graph.WithRequestHeaders(r.Context(), r.Header)))
	}))
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return ts.URL, &n
}

// describe is the binary's describe --json.
type describeDoc struct {
	Commands []struct {
		Name    string `json:"name"`
		Kind    string `json:"kind"`
		Summary string `json:"summary"`
	} `json:"commands"`
}

func describeCommands(t *testing.T, s *shell) describeDoc {
	t.Helper()
	r := s.run("", "describe", "--json")
	var d describeDoc
	if r.code != 0 || json.Unmarshal([]byte(r.stdout), &d) != nil {
		t.Fatalf("describe: %d %s", r.code, r.stderr)
	}
	return d
}

// TestDescribeGolden pins describe --json, the contract agents read.
func TestDescribeGolden(t *testing.T) {
	s := newShell(t, "http://127.0.0.1:1")
	r := s.run("", "describe", "--json")
	var buf bytes.Buffer
	if r.code != 0 || json.Indent(&buf, []byte(r.stdout), "", "  ") != nil {
		t.Fatalf("describe: %d %s", r.code, r.stderr)
	}
	golden(t, "describe.golden.json", append(buf.Bytes(), '\n'))
}

// TestHelpGolden pins --help of the root, every group, every command and
// every built-in: a flag renamed, a summary lost or a usage line changed
// shows up as a diff. No command's help may be without a summary.
func TestHelpGolden(t *testing.T) {
	s := newShell(t, "http://127.0.0.1:1")
	paths := [][]string{{}}
	seen := map[string]bool{}
	for _, c := range describeCommands(t, s).Commands {
		words := strings.Fields(c.Name)
		for i := 1; i <= len(words); i++ {
			p := strings.Join(words[:i], " ")
			if !seen[p] {
				seen[p] = true
				paths = append(paths, words[:i])
			}
		}
		if c.Summary == "" {
			t.Errorf("%s has no summary", c.Name)
		}
	}
	paths = append(paths, []string{"describe"}, []string{"version"}, []string{"api"}, []string{"api", "graphql"})
	for _, p := range paths {
		r := s.run("", append(slices.Clone(p), "--help")...)
		if r.code != 0 || r.stderr != "" {
			t.Errorf("%v --help: %d %s", p, r.code, r.stderr)
			continue
		}
		name := "acme"
		if len(p) > 0 {
			name = strings.Join(p, "_")
		}
		golden(t, filepath.Join("help", name+".txt"), []byte(r.stdout))
	}
}

// commandRun is one generated or custom command with arguments that work
// on mockapi's seed data.
type commandRun struct {
	name  string
	stdin string
	args  []string
	// scalar is an answer that is one plain value: its table is the
	// value alone, with no header row.
	scalar bool
}

// everyCommand names a run of every command describe lists, except fail
// (which always fails; TestExitCodes runs it).
var everyCommand = []commandRun{
	{name: "echo", stdin: "hi\n", args: []string{"echo", "--message-stdin"}, scalar: true},
	{name: "ping", args: []string{"ping"}, scalar: true},
	{name: "request-header", args: []string{"request-header", "X-Acme-Client"}, scalar: true},
	{name: "search", args: []string{"search", "a"}},
	{name: "server-info", args: []string{"server-info"}},
	{name: "sum", args: []string{"sum", "2", "3"}, scalar: true},
	{name: "todo complete-all", args: []string{"todo", "complete-all", "--yes"}, scalar: true},
	{name: "todo create", args: []string{"todo", "create", "--text", "Buy milk", "--user-id", "1", "--tags", "a", "--tags", "b", "--priority", "2"}},
	{name: "todo delete", args: []string{"todo", "delete", "2", "--yes"}, scalar: true},
	{name: "todo get", args: []string{"todo", "get", "1"}},
	{name: "todo list", args: []string{"todo", "list", "--open", "--limit", "5"}},
	{name: "todo page", args: []string{"todo", "page", "--text-contains", "o"}},
	{name: "todo stats", args: []string{"todo", "stats", "--by-user"}},
	{name: "todo update", args: []string{"todo", "update", "1", "--done", "--text-file", "-"}, stdin: "Tried\n"},
	{name: "user get", args: []string{"user", "get", "1"}},
	{name: "user list", args: []string{"user", "list"}},
	{name: "user upsert", args: []string{"user", "upsert", "--name", "Zed", "--role", "GUEST"}},
}

// TestEveryCommandEveryOutput runs every command three times on a fresh
// mockapi: as JSON (valid JSON), as a table (a header row and at least one
// row where the answer has fields; a scalar answer's table is its value,
// with no header), and with --dry-run (the request as JSON, no token in it, and
// nothing sent). A command describe lists that has no row here fails the
// test, so a new command cannot skip it.
func TestEveryCommandEveryOutput(t *testing.T) {
	names := map[string]bool{"fail": true}
	for _, c := range everyCommand {
		names[c.name] = true
	}
	for _, c := range describeCommands(t, newShell(t, "http://127.0.0.1:1")).Commands {
		if !names[c.Name] {
			t.Errorf("command %q has no row in everyCommand", c.Name)
		}
	}
	for _, c := range everyCommand {
		t.Run(c.name, func(t *testing.T) {
			host, sent := countingMockapi(t)
			s := newShell(t, host)
			r := s.run(c.stdin, append(slices.Clone(c.args), "-o", "json")...)
			if r.code != 0 || !validJSONLines(r.stdout) {
				t.Fatalf("-o json: %d %q %s", r.code, r.stdout, r.stderr)
			}
			r = s.run(c.stdin, append(slices.Clone(c.args), "-o", "table")...)
			lines := strings.Split(strings.TrimRight(r.stdout, "\n"), "\n")
			if r.code != 0 || strings.TrimSpace(lines[0]) == "" || (!c.scalar && (len(lines) < 2 || strings.ToUpper(lines[0]) != lines[0] || strings.TrimSpace(lines[1]) == "")) {
				t.Fatalf("-o table: %d\n%s\n%s", r.code, r.stdout, r.stderr)
			}
			before := sent.Load()
			r = s.run(c.stdin, append(slices.Clone(c.args), "--dry-run")...)
			if r.code != 0 || !strings.Contains(r.stdout, `"document":`) || strings.Contains(r.stdout, "tok_e2e") {
				t.Fatalf("--dry-run: %d\n%s\n%s", r.code, r.stdout, r.stderr)
			}
			if sent.Load() != before {
				t.Fatalf("--dry-run sent %d requests", sent.Load()-before)
			}
		})
	}
}

// TestTables pins the table shapes found wrong by hand: an unpaged
// connection tables its nodes (not only totalCount), and a union list
// shows every member type's fields (not only the first row's).
func TestTables(t *testing.T) {
	host, _ := countingMockapi(t)
	s := newShell(t, host)
	r := s.run("", "todo", "page", "-o", "table")
	if r.code != 0 || !strings.HasPrefix(r.stdout, "ID  TEXT") || !strings.Contains(r.stdout, "Try the ping query") {
		t.Fatalf("connection table:\n%s%s", r.stdout, r.stderr)
	}
	r = s.run("", "search", "e", "-o", "table")
	head := strings.Fields(strings.SplitN(r.stdout, "\n", 2)[0])
	for _, col := range []string{"TYPENAME", "TEXT", "NAME"} {
		if !slices.Contains(head, col) {
			t.Fatalf("union table lacks %s:\n%s", col, r.stdout)
		}
	}
}

// TestExitCodes is the exit-code table: each documented exit with a
// command that produces it, its code, and stdout empty on failure.
func TestExitCodes(t *testing.T) {
	host, _ := countingMockapi(t)
	cases := []struct {
		name string
		args []string
		exit int
		code string
	}{
		{"ok", []string{"ping"}, commandspec.ExitOK, ""},
		{"api error", []string{"fail"}, commandspec.ExitAPIError, "MOCK_FAILURE"},
		{"unknown command", []string{"nope"}, commandspec.ExitUsage, "usage"},
		{"unknown group verb", []string{"todo", "nope"}, commandspec.ExitUsage, "usage"},
		{"unknown built-in verb", []string{"api", "nope"}, commandspec.ExitUsage, "usage"},
		{"unknown flag", []string{"todo", "list", "--nope"}, commandspec.ExitUsage, "usage"},
		{"missing positional", []string{"todo", "get"}, commandspec.ExitUsage, "usage"},
		{"too many positionals", []string{"todo", "get", "1", "2"}, commandspec.ExitUsage, "usage"},
		{"missing required flag", []string{"todo", "create", "--text", "x"}, commandspec.ExitUsage, "usage"},
		{"bad enum", []string{"user", "upsert", "--name", "x", "--role", "KING"}, commandspec.ExitUsage, "usage"},
		{"bad int", []string{"sum", "one", "2"}, commandspec.ExitUsage, "usage"},
		{"bad format", []string{"ping", "-o", "xml"}, commandspec.ExitUsage, "usage"},
		{"--all on an unpaged command", []string{"user", "list", "--all"}, commandspec.ExitUsage, "usage"},
		{"secret in argv", []string{"echo", "--message", "x"}, commandspec.ExitUsage, "usage"},
		{"unauthenticated", []string{"fail", "--code", "UNAUTHENTICATED"}, commandspec.ExitUnauthenticated, "UNAUTHENTICATED"},
		{"forbidden", []string{"fail", "--code", "FORBIDDEN"}, commandspec.ExitForbidden, "FORBIDDEN"},
		{"not found (segment)", []string{"fail", "--code", "todo.NOT_FOUND"}, commandspec.ExitNotFound, "todo.NOT_FOUND"},
		{"not found (null get)", []string{"todo", "get", "999"}, commandspec.ExitNotFound, "not_found"},
		{"conflict", []string{"fail", "--code", "CONFLICT"}, commandspec.ExitConflict, "CONFLICT"},
		{"rate limited", []string{"fail", "--code", "RATE_LIMITED"}, commandspec.ExitRateLimited, "RATE_LIMITED"},
		{"unavailable", []string{"ping", "--host", "http://127.0.0.1:1"}, commandspec.ExitUnavailable, "unavailable"},
		{"schema mismatch", []string{"api", "graphql", "--query", "query { nope }"}, commandspec.ExitSchemaMismatch, "GRAPHQL_VALIDATION_FAILED"},
		{"confirmation required", []string{"todo", "delete", "1"}, commandspec.ExitConfirmationRequired, "confirmation_required"},
		{"partial", []string{"api", "graphql", "--query", "query { ping fail }"}, commandspec.ExitPartial, "MOCK_FAILURE"},
		{"output failed", []string{"todo", "list", "-o", "table", "--jq", "[.[0], 1]"}, commandspec.ExitOutputFailed, "output_failed"},
		{"raw failure is not partial", []string{"api", "graphql", "--query", "query { fail }"}, commandspec.ExitAPIError, "MOCK_FAILURE"},
	}
	documented := map[int]bool{}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newShell(t, host).run("", c.args...)
			if r.code != c.exit {
				t.Fatalf("exit %d, want %d: %s", r.code, c.exit, r.stderr)
			}
			if c.exit == 0 {
				return
			}
			lines := strings.Split(strings.TrimSpace(r.stderr), "\n")
			var e struct {
				Code string `json:"code"`
				Exit int    `json:"exit"`
			}
			if err := json.Unmarshal([]byte(lines[len(lines)-1]), &e); err != nil || e.Code != c.code || e.Exit != c.exit {
				t.Fatalf("error line %q, want code %s", r.stderr, c.code)
			}
			if c.exit != commandspec.ExitPartial && r.stdout != "" {
				t.Fatalf("a failure printed %q", r.stdout)
			}
		})
		documented[c.exit] = true
	}
	// Every exit describe documents is in the table, except 130 (a signal;
	// the runner's own tests send it).
	for code := range commandspec.ExitNames {
		if code != commandspec.ExitInterrupted && !documented[code] {
			t.Errorf("exit %d has no row", code)
		}
	}
}

// TestStatsOfAListThatIsNotWhole: the second page of the todos comes with an
// error, so what todo stats counts is said not to be all of them.
func TestStatsOfAListThatIsNotWhole(t *testing.T) {
	page := `{"id":"1","text":"a","done":false,"user":{"id":"u1","name":"Alice"}}`
	page = strings.Repeat(page+",", 99) + page
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if n++; n%2 == 1 {
			_, _ = io.WriteString(w, `{"data":{"todos":[`+page+`]}}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":{"todos":[]},"errors":[{"message":"a part is down","extensions":{"code":"SHARD_DOWN"}}]}`)
	}))
	t.Cleanup(srv.Close)
	for _, tc := range []struct{ flag, want string }{
		{"--by-user=false", `{"open":100,"done":0}`}, {"--by-user", `{"Alice":{"open":100,"done":0}}`},
	} {
		r := newShell(t, srv.URL).run("", "todo", "stats", tc.flag)
		if r.code != commandspec.ExitPartial || r.line() != tc.want || !strings.Contains(r.stderr, `"code":"SHARD_DOWN"`) {
			t.Errorf("%s: exit %d %q %q, want 11 and %s", tc.flag, r.code, r.stdout, r.stderr, tc.want)
		}
	}
}

// validJSONLines reports whether out is one JSON value, or one per line as
// a paged run (--limit, --all) prints its items in a pipe.
func validJSONLines(out string) bool {
	if json.Valid([]byte(out)) {
		return true
	}
	for line := range strings.Lines(strings.TrimSpace(out)) {
		if !json.Valid([]byte(line)) {
			return false
		}
	}
	return out != ""
}
