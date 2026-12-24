package main

import (
	"bytes"
	"flag"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"

	"examples/commands/custom/cmdlist"
	"examples/commands/custom/fakeapi"
)

// The tests run the app in-process against the fake API on a random
// port: Options.Stdin, Stdout, Stderr, Terminal and Now replace the
// process's streams, terminal detection and clock.

var update = flag.Bool("update", false, "rewrite the tryit/ files from this run")

// fixedNow is the clock the tests give the app.
var fixedNow = time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)

// session is one fake API and the environment the app sees.
type session struct {
	t   *testing.T
	api *fakeapi.Server
	url string
}

func newSession(t *testing.T) *session {
	t.Helper()
	api := fakeapi.New()
	mux := http.NewServeMux()
	mux.Handle("/query", api)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &session{t: t, api: api, url: srv.URL}
}

// call is one run of the app: its environment, stdin, whether stdin is a
// terminal, and its arguments.
type call struct {
	env      map[string]string
	stdin    string
	terminal bool
	args     []string
}

// result is what one run printed (stdout and stderr in the order written)
// and its exit code.
type result struct {
	code   int
	output string
}

// ds:def id=custom-session-run-4s8qpt7y
func (s *session) run(c call) result {
	var out bytes.Buffer
	getenv := func(k string) string {
		if k == envHost {
			return s.url
		}
		return c.env[k]
	}
	app := newApp(getenv, commands.Options{
		Stdin:    strings.NewReader(c.stdin),
		Stdout:   &out,
		Stderr:   &out,
		Terminal: &commands.Terminal{In: c.terminal, Out: c.terminal, Err: c.terminal},
		Now:      func() time.Time { return fixedNow },
	})
	code := app.Run(c.args)
	return result{code: code, output: out.String()}
}

// TestRegistrations: every custom command, wrapper and hook the list
// declares is registered in Go, and nothing else is.
func TestRegistrations(t *testing.T) {
	if err := newApp(func(string) string { return "" }, commands.Options{}).Check(); err != nil {
		t.Fatal(err)
	}
}

// tryIt is one command the guides quote with its real output.
type tryIt struct {
	name     string
	env      map[string]string
	stdin    string
	args     []string
	showExit bool
}

var tryIts = []tryIt{
	{name: "list", args: []string{"widget", "list"}},
	{name: "whereami-fallback", args: []string{"whereami"}},
	{name: "whereami-flag", args: []string{"whereami", "--workspace", "ws_labs"}},
	{name: "whereami-app", env: map[string]string{envWorkspace: "ws_labs"}, args: []string{"whereami", "--project", "docs"}},
	{name: "whereami-flag-over-app", env: map[string]string{envWorkspace: "ws_labs"}, args: []string{"whereami", "-w", "ws_acme"}},
	{name: "list-project", args: []string{"widget", "list", "--project", "docs"}},
	{name: "list-not-found", args: []string{"widget", "list", "--project", "nope"}, showExit: true},
	{name: "list-project-id", args: []string{"widget", "list", "--project-id", "prj_docs"}},
	{name: "list-dry-run", args: []string{"widget", "list", "-w", "ws_labs", "--dry-run"}},
	{name: "paint-dry-run", args: []string{"widget", "paint", "w2", "blue", "-n"}},
	{name: "paint", args: []string{"widget", "paint", "w2", "blue"}},
	{name: "show", args: []string{"widget", "show", "w2"}},
	{name: "show-missing", args: []string{"widget", "show", "w9"}, showExit: true},
	{name: "rename", args: []string{"widget", "rename", "w2", "Cogwheel"}},
	{name: "rename-refused", args: []string{"widget", "rename", "w2", "Cog"}, showExit: true},
	{name: "delete", args: []string{"widget", "delete", "w3"}},
	{name: "exists", args: []string{"widget", "exists", "w9"}, showExit: true},
	{name: "rotate-key", stdin: "the-new-key-1234567", args: []string{"widget", "rotate-key", "w1", "--key-stdin", "--yes"}},
	{name: "rotate-key-no-yes", stdin: "the-new-key-1234567", args: []string{"widget", "rotate-key", "w1", "--key-stdin"}, showExit: true},
	{name: "set-key-short", stdin: "short", args: []string{"widget", "set-key", "w1", "--key-stdin"}, showExit: true},
	{name: "set-key-audit", env: map[string]string{envAudit: "1"}, stdin: "the-new-key-1234567", args: []string{"widget", "set-key", "w1", "--key-stdin"}},
	{name: "exec", args: []string{"exec", "--", "sh", "-c", `echo "$WIDGETS_WORKSPACE/$WIDGETS_PROJECT"; exit 3`}, showExit: true},
	{name: "exec-dry-run", args: []string{"exec", "--project", "docs", "-n", "--", "make", "deploy"}},
	{name: "exec-missing", args: []string{"exec"}, showExit: true},
	{name: "export", args: []string{"widget", "export", "w1", "--output", "csv", "--x-output", "yaml"}},
	{name: "export-help", args: []string{"widget", "export", "--help"}},
}

// TestTryIt runs every command the guides quote, each against a fresh
// fake, and compares the output with tryit/<name>.txt (go test -update
// rewrites them).
func TestTryIt(t *testing.T) {
	for _, tc := range tryIts {
		t.Run(tc.name, func(t *testing.T) {
			r := newSession(t).run(call{env: tc.env, stdin: tc.stdin, args: tc.args})
			if !tc.showExit && r.code != 0 {
				t.Fatalf("exit %d: %s", r.code, r.output)
			}
			got := "$ " + tc.commandLine() + "\n" + r.output
			if tc.showExit {
				got += "exit " + strconv.Itoa(r.code) + "\n"
			}
			golden(t, tc.name, got)
		})
	}
}

// commandLine is the shell line a reader types for the case.
func (tc tryIt) commandLine() string {
	var b strings.Builder
	if tc.stdin != "" {
		b.WriteString("echo " + tc.stdin + " | ")
	}
	for _, k := range []string{envWorkspace, envAudit} {
		if v := tc.env[k]; v != "" {
			b.WriteString(k + "=" + v + " ")
		}
	}
	b.WriteString("widgets")
	for _, a := range tc.args {
		b.WriteString(" " + shellQuote(a))
	}
	if tc.showExit {
		b.WriteString(`; echo "exit $?"`)
	}
	return b.String()
}

var plainArg = regexp.MustCompile(`^[A-Za-z0-9_./:=-]+$`)

func shellQuote(s string) string {
	if plainArg.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// golden compares got with tryit/<name>.txt, or writes it with -update.
func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("tryit", name+".txt")
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test -update)", err)
	}
	if string(want) != got {
		t.Errorf("%s differs (go test -update rewrites it):\n--- want\n%s--- got\n%s", path, want, got)
	}
}

// TestLookupsAreSentOncePerRun: the workspace fallback and the project
// lookup each cost one request, and the list then one more.
func TestLookupsAreSentOncePerRun(t *testing.T) {
	s := newSession(t)
	if r := s.run(call{args: []string{"widget", "list"}}); r.code != 0 {
		t.Fatalf("exit %d: %s", r.code, r.output)
	}
	var fields []string
	for _, req := range s.api.Requests() {
		fields = append(fields, req.Field)
	}
	if got := strings.Join(fields, ","); got != "currentAccessKey,projectBySlug,widgets" {
		t.Fatalf("requests: %s", got)
	}
}

// TestAnAnswerWithErrors: the server answers with data and an error. No
// handler says that all is well: a key that was not set is not "rotated", and
// what is printed of a widget ends with the error's line and exit 11.
func TestAnAnswerWithErrors(t *testing.T) {
	for _, tc := range []struct{ name, data, want string }{
		{"rotate-key", `{"setWidgetKey":false}`, `{"code":"STORE_READ_ONLY","message":"key store is read-only (the change had run)","exit":11}` + "\n"},
		{"show", `{"widget":{"id":"w1","name":"Bolt","color":null,"paintedBy":null}}`, `{"id":"w1","name":"Bolt","color":"","paintedBy":null,"url":"https://widgets.example.com/w/w1"}` + "\n" + `{"code":"STORE_READ_ONLY","message":"key store is read-only","exit":11}` + "\n"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"data":`+tc.data+`,"errors":[{"message":"key store is read-only","extensions":{"code":"STORE_READ_ONLY"}}]}`)
		}))
		t.Cleanup(srv.Close)
		s := &session{t: t, url: srv.URL}
		args := []string{"widget", tc.name, "w1"}
		if tc.name == "rotate-key" {
			args = append(args, "--key-stdin", "--yes")
		}
		r := s.run(call{env: map[string]string{envWorkspace: "ws_acme"}, stdin: "the-new-key-1234567\n", args: args})
		if r.code != commandspec.ExitPartial || r.output != tc.want {
			t.Errorf("%s: exit %d\n%swant\n%s", tc.name, r.code, r.output, tc.want)
		}
	}
}

// TestDryRunSendsNothing: a dry run lists the fallback and the app's
// Query lookup and sends no request at all.
func TestDryRunSendsNothing(t *testing.T) {
	s := newSession(t)
	r := s.run(call{args: []string{"widget", "paint", "w2", "blue", "--dry-run"}})
	if r.code != 0 || len(s.api.Requests()) != 0 {
		t.Fatalf("exit %d, %d requests: %s", r.code, len(s.api.Requests()), r.output)
	}
	if !strings.Contains(r.output, `"paintedBy":"$lookup:me"`) {
		t.Fatalf("no stand-in for the app's lookup: %s", r.output)
	}
}

// TestPromptsOnATerminal: with Options.Terminal saying stdin is a
// terminal, rotate-key asks for the key and a confirmation on stderr and
// reads both from Options.Stdin.
func TestPromptsOnATerminal(t *testing.T) {
	s := newSession(t)
	r := s.run(call{terminal: true, stdin: "the-new-key-1234567\ny\n", args: []string{"widget", "rotate-key", "w1"}})
	if r.code != 0 {
		t.Fatalf("exit %d: %s", r.code, r.output)
	}
	for _, want := range []string{"The old key stops working at once.", "New key:", "Rotate the key of widget w1? [y/N]", `"rotatedAt": "2026-01-02T03:04:05Z"`} {
		if !strings.Contains(r.output, want) {
			t.Errorf("no %q in %s", want, r.output)
		}
	}
	reqs := s.api.Requests()
	if last := reqs[len(reqs)-1]; last.Field != "setWidgetKey" || last.Variables["key"] != "the-new-key-1234567" {
		t.Fatalf("last request: %+v", last)
	}
}

// TestClashFailsAtMount: an app flag that the list also wants (a value's
// flag, a translation flag) fails at Mount, naming both. The list is cut
// to one command so the error has one clause (it has one per command).
func TestClashFailsAtMount(t *testing.T) {
	for name, flag := range map[string]string{"clash-value": "workspace", "clash-translation": "jq"} {
		root := &cobra.Command{Use: "widgets"}
		root.PersistentFlags().String(flag, "", "the app's own flag")
		list := cmdlist.List()
		list.Commands = slices.DeleteFunc(list.Commands, func(c *commandspec.Command) bool { return c.Name != "widget list" })
		_, err := commands.Mount(root, list, commands.Options{Send: commands.HTTPSender("http://127.0.0.1:1/query", nil)})
		if err == nil {
			t.Fatalf("Mount accepted a clash on --%s", flag)
		}
		golden(t, name, err.Error()+"\n")
	}
}

// The generated cmdlist/llms.txt is the page `widgets describe --llms`
// prints, but the one note under --yes (set Everywhere) that the app's own
// commands are not known at build time: gen/main.go and main.go share
// names.Flags and names.ClashPrefix.
func TestPublishedLlmsMatchesDescribe(t *testing.T) {
	t.Parallel()
	built, err := os.ReadFile(filepath.Join("cmdlist", "llms.txt"))
	if err != nil {
		t.Fatal(err)
	}
	r := newSession(t).run(call{args: []string{"describe", "--llms"}})
	if r.code != 0 {
		t.Fatalf("describe --llms: exit %d: %s", r.code, r.output)
	}
	var kept []string
	for _, l := range strings.Split(string(built), "\n") {
		if !strings.HasPrefix(l, "  - the app's own commands are not known") {
			kept = append(kept, l)
		}
	}
	if got := strings.Join(kept, "\n"); got != r.output {
		t.Errorf("cmdlist/llms.txt differs from describe --llms:\n--- generated\n%s\n--- describe\n%s", got, r.output)
	}
}

// TestSpellingKeepsEveryNumber: the hook rewrites a colour and nothing else,
// however large or odd the numbers of the answer are.
func TestSpellingKeepsEveryNumber(t *testing.T) {
	const answer = `{"list":[{"big":-98765432109876543210,"color":"grey","id":9007199254740993,"price":1.10,"rate":2.50E-7}]}`
	h := &commands.HookCtx{Data: []byte(answer)}
	if err := spelling(h); err != nil {
		t.Fatal(err)
	}
	if want := strings.Replace(answer, "grey", "gray", 1); string(h.Data) != want {
		t.Errorf("%s, want %s", h.Data, want)
	}
}
