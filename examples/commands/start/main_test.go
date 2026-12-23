package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tryit"

	"mockapi/graph"

	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// The tests run every command of the getting-started guide against
// mockapi served in-process, in page order (the guide creates, deletes and
// updates todos), and compare the page's output with the real one.

// guide is the page whose transcripts this example backs.
const guide = "../../../docs/commands/getting-started.md"

// appCommand is the built app as the guide runs it.
const appCommand = "./acme"

// The guide also runs the generator (checked by gen/main_test.go) and the
// app through go run.
var (
	genCommand = []string{"go", "run", "./gen"}
	goRunApp   = []string{"go", "run", "."}
)

// pageClock is the day the guide's outputs were taken, so the table's
// age column ("23mo ago") reads the same on any day.
var pageClock = time.Date(2026, 12, 19, 14, 37, 29, 0, time.UTC)

// serve starts mockapi on a random port and points the app at it.
func serve(t *testing.T) {
	t.Helper()
	srv := handler.New(graph.NewExecutableSchema(graph.Config{Resolvers: &graph.Resolver{}}))
	srv.AddTransport(transport.POST{})
	mux := http.NewServeMux()
	mux.Handle("/query", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		srv.ServeHTTP(w, r.WithContext(graph.WithRequestHeaders(r.Context(), r.Header)))
	}))
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	old := endpoint
	endpoint = ts.URL + "/query"
	t.Cleanup(func() { endpoint = old })
}

// runPage runs one transcript command in-process: stdout and stderr go to
// one buffer in the order written, as a terminal shows them.
func runPage(t *testing.T, r tryit.Run) string {
	t.Helper()
	for _, kv := range r.Env {
		name, value, _ := strings.Cut(kv, "=")
		t.Setenv(name, value)
	}
	defer func() {
		for _, kv := range r.Env {
			name, _, _ := strings.Cut(kv, "=")
			_ = os.Unsetenv(name)
		}
	}()
	var out bytes.Buffer
	stdin := ""
	if r.Stdin != nil {
		stdin = *r.Stdin
	}
	run(r.Args, commands.Options{
		Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &out,
		Terminal: &commands.Terminal{In: r.Stdin == nil, Out: !r.Pipe, Err: true},
		Now:      func() time.Time { return pageClock },
	})
	return out.String()
}

// TestGuideTranscripts runs every "Try it" command of the guide.
func TestGuideTranscripts(t *testing.T) {
	page, err := os.ReadFile(guide)
	if err != nil {
		t.Fatal(err)
	}
	runs, err := tryit.Runs(string(page), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) < 15 {
		t.Fatalf("found %d commands in %s; the transcripts were not read", len(runs), guide)
	}
	t.Setenv("ACME_TOKEN", "")
	serve(t)
	started := time.Now().Add(-time.Minute)
	fresh := func(ts string) bool {
		at, err := time.Parse(time.RFC3339, ts)
		return err == nil && at.After(started)
	}
	for _, r := range runs {
		switch {
		case r.Args[0] == appCommand:
			r.Args = r.Args[1:]
		case slices.Equal(r.Args[:3], genCommand):
			continue // the generator's summary: gen/main_test.go
		case slices.Equal(r.Args[:3], goRunApp):
			r.Args = r.Args[3:]
		default:
			t.Errorf("%s: the test cannot run %q", r, r.Args[0])
			continue
		}
		if got := r.Shown(runPage(t, r)); !tryit.SameOutput(r.Want, got, fresh) {
			t.Errorf("%s\n got:\n%s\nwant (the page):\n%s", r, got, r.Want)
		}
	}
}

// TestBuild builds the program as Step 4 does (`go build -o acme .`) and
// runs it piped, with the endpoint pointed at the test's mockapi.
func TestBuild(t *testing.T) {
	serve(t)
	bin := filepath.Join(t.TempDir(), "acme")
	build := exec.Command("go", "build", "-ldflags", "-X main.endpoint="+endpoint, "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	cmd := exec.Command(bin, "todo", "list", "--jq", ".[] | .text")
	cmd.Env = append(os.Environ(), "HOME="+t.TempDir())
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("acme todo list: %v\n%s", err, out)
	}
	if want := "\"Try the ping query\"\n\"Create your first todo\"\n"; string(out) != want {
		t.Errorf("acme todo list: got %q, want %q", out, want)
	}
}
