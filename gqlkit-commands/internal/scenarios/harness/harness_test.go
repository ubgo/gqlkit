package harness

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

const testSDL = `
type Pet { id: ID! name: String key: String }
type Shop { id: ID! title: String }
union Hit = Pet | Shop
type Query { pet(id: ID!): Pet pets(n: Int = 2): [Pet!]! hits: [Hit!]! }
`

func testResolve(c *Call) any {
	switch c.Field {
	case "pet":
		if c.Args["id"] == "none" {
			return Err("no such pet", "NOT_FOUND")
		}
		return Obj{"id": c.Args["id"], "name": "Rex", "key": c.Secret("key")}
	case "hits":
		return []any{Obj{"__typename": "Pet", "id": "1", "name": "Rex"}, Obj{"__typename": "Shop", "id": "2", "title": "Acme"}}
	}
	return []any{}
}

// testApp stands for a mounted app: its first word says what it does.
type testApp struct {
	o   commands.Options
	run *Run
}

func (a testApp) Execute(args []string) int {
	switch args[0] {
	case "send":
		body, _ := json.Marshal(Obj{"query": args[1], "variables": json.RawMessage(args[2])})
		if slices.Contains(args, "--dry-run") {
			_, _ = fmt.Fprintf(a.o.Stdout, `{"variables":%s}`, a.dry(args[2]))
			return 0
		}
		res, err := http.Post(a.run.URL, "application/json", strings.NewReader(string(body)))
		if err != nil {
			return 8
		}
		defer func() { _ = res.Body.Close() }()
		_, _ = io.Copy(a.o.Stdout, res.Body)
	case "say":
		if _, err := io.WriteString(a.o.Stdout, args[1]); err != nil {
			_, _ = fmt.Fprintln(a.o.Stderr, err)
			return 12
		}
	case "stdin":
		b, _ := io.ReadAll(a.o.Stdin)
		_, _ = a.o.Stdout.Write(b)
	case "env":
		_, _ = io.WriteString(a.o.Stdout, a.run.Env(args[1]))
	case "panic":
		panic("oh no")
	case "ask":
		_, _ = fmt.Fprint(os.Stdout, "name: ")
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		_, _ = fmt.Fprint(os.Stdout, "hello ", line)
		return 7
	}
	return 0
}

// dry is what a dry run shows; LIES makes it differ from what is sent.
func (a testApp) dry(vars string) string {
	if a.run.Env("LIES") != "" {
		return `{"id":"other"}`
	}
	return vars
}

func testScenario() *Scenario {
	return &Scenario{
		Name: "test", App: "acme", Resolve: testResolve, Token: "tok-sentinel",
		InSecrets: map[string]string{"typed": "maple-river"}, OutSecrets: map[string]string{"key": Sentinel("", "key")},
		Shapes: map[string]string{"quotes": `a"%`},
		Mount: func(_ *cobra.Command, o commands.Options, r *Run) (Executor, error) {
			if r.Env("REFUSE") != "" {
				return nil, errors.New("no")
			}
			return testApp{o, r}, nil
		},
		Steps: []Step{Ln("a real terminal", "ask").Types("Al\r")},
	}
}

func TestMain(m *testing.M) {
	Main(testScenario())
	os.Exit(m.Run())
}

func testPlayer(t *testing.T) *player {
	t.Helper()
	return testScenario().player(t, gqlparser.MustLoadSchema(&ast.Source{Input: testSDL}))
}

const petLine = `send '{ pet(id: "1") { id } }' null`

// TestRun: what a step sets reaches the app, and what the app does comes
// back.
func TestRun(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		step   Step
		code   int
		stdout string
	}{
		"stdin":        {Ln("", "stdin").Input("two\nlines «typed»"), 0, "two\nlines maple-river"},
		"environment":  {Ln("", "env X").Env("X", "y"), 0, "y"},
		"a closed end": {Ln("", "say abcdef").CloseAfter(3), 12, "abc"},
		"a full disk":  {Ln("", "say abcdef").Full(2), 12, "ab"},
		"a panic":      {Ln("", "panic"), Panicked, ""},
		"no mount":     {Ln("", "say x").With("REFUSE"), NotMounted, ""},
		"no server":    {Ln("", petLine).Host("http://ADDR/graphql"), 8, ""},
		"a hang-up":    {Ln("", petLine).Answer("whole answer"), 0, "whole answer"},
	} {
		p := testPlayer(t)
		r, _ := p.run(p.sc, 0, tc.step, "", t.TempDir())
		if r.Code != tc.code || r.Stdout != tc.stdout {
			t.Errorf("%s: exit %d, stdout %q; want %d, %q (%s)", name, r.Code, r.Stdout, tc.code, tc.stdout, r.Stderr)
		}
	}
}

func TestRealTerminal(t *testing.T) {
	t.Parallel()
	p := testPlayer(t)
	r, _ := p.run(p.sc, 0, p.sc.Steps[0], "", t.TempDir())
	if r.Code != 7 || !strings.Contains(r.Stdout, "hello Al") {
		t.Errorf("exit %d, the terminal showed %q", r.Code, r.Stdout)
	}
}

// TestServer: the fake server answers as a real one does.
func TestServer(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ document, vars, want string }{
		"aliases, in the order asked": {`{ pet(id: "1") { b: name a: id } }`, "null", `{"data":{"pet":{"b":"Rex","a":"1"}}}`},
		"only what is asked":          {`query($i: ID!) { pet(id: $i) { id } }`, `{"i":"7"}`, `{"data":{"pet":{"id":"7"}}}`},
		"fragments of a union":        {`{ hits { __typename ... on Shop { title } ... on Pet { id } ...F } } fragment F on Pet { name }`, "null", `{"data":{"hits":[{"__typename":"Pet","id":"1","name":"Rex"},{"__typename":"Shop","title":"Acme"}]}}`},
		"an error without data":       {`{ pet(id: "none") { id } }`, "null", `{"data":null,"errors":[{"extensions":{"code":"NOT_FOUND"},"message":"no such pet"}]}`},
		"an unknown field":            {`{ pet(id: "1") { nope } }`, "null", "GRAPHQL_VALIDATION_FAILED"},
		"a wrong variable":            {`query($n: Int) { pets(n: $n) { id } }`, `{"n":"x"}`, "GRAPHQL_VALIDATION_FAILED"},
	} {
		p := testPlayer(t)
		r, log := p.run(p.sc, 0, Ln("", "send '"+tc.document+"' '"+tc.vars+"'"), "", t.TempDir())
		if !strings.Contains(r.Stdout, tc.want) {
			t.Errorf("%s: %s, want %s", name, r.Stdout, tc.want)
		}
		if len(log) != 1 || log[0].Document != tc.document || log[0].Vars != tc.vars {
			t.Errorf("%s: logged %+v", name, log)
		}
	}
}

// TestProblems: every check fails on a run that is wrong, and none on one
// that is right. Without it a broken check would pass every scenario.
func TestProblems(t *testing.T) {
	t.Parallel()
	good := Result{Code: 0, Stdout: `{"a":1}`, Stderr: `{"message":"x \"y\""}`}
	sent := []Request{{Document: "{ pet }", Vars: `{"id":"1"}`, Auth: "Bearer tok-sentinel"}}
	key := Sentinel("", "key")
	at := func(note string) Step { return Ln(note, "x") }
	for name, tc := range map[string]struct {
		step Step
		r    Result
		log  []Request
		bad  bool
	}{
		"right": {at("F1").Exits(0).Sends(`"id":"1"`).Prints(`{"a":1}`).Shows("a").ShowsTimes("a", 1).Says(`x "y"`).Never("zz").JSON(`{ "a": 1 }`).NotSent("pets"), good, sent, false},
		"exit":  {at("").Exits(2), good, sent, true}, "prints": {at("").Prints("a"), good, sent, true}, "shows": {at("").Shows("b"), good, sent, true},
		"shows times": {at("").ShowsTimes("a", 2), good, sent, true}, "says": {at("").Says("z"), good, sent, true}, "never": {at("").Never(`x "y"`), good, sent, true},
		"json": {at("").JSON(`{"a":1.0}`), good, sent, true}, "shell": {at("").Shell("A", "b"), good, sent, true}, "not sent": {at("").NotSent("pet"), good, sent, true},
		"another request": {at("").Sends(), good, sent, true}, "other variables": {at("").Sends(`"id":"2"`), good, sent, true}, "one request too few": {at("").Sends("", ""), good, sent, true},
		"a finding without an expectation": {at("K3: x"), good, sent, true}, "a line without one": {at("ok: x"), good, sent, false},

		"a given secret on stdout": {at(""), Result{Stdout: "maple-river"}, nil, true}, "echoed as data": {at("").Echoes(), Result{Stdout: "maple-river"}, nil, false},
		"a given secret on stderr":    {at("").Echoes(), Result{Stderr: "maple-river"}, nil, true},
		"a given secret in the query": {at(""), good, []Request{{Document: "maple-river"}}, true}, "written there": {at("").Literal(), good, []Request{{Document: "maple-river"}}, false},
		"the server's secret on stdout": {at(""), Result{Stdout: key}, nil, true}, "asked for": {at("").Reveal(), Result{Stdout: key}, nil, false},
		"the server's secret on stderr": {at("").Reveal(), Result{Stderr: key}, nil, true},
		"the token":                     {at("").Reveal().Echoes(), Result{Stderr: "tok-sentinel"}, nil, true}, "the token in a body": {at(""), good, []Request{{Body: "tok-sentinel"}}, true},
	} {
		if got := testScenario().problems(tc.step, tc.r, tc.log, "/tmp"); (len(got) > 0) != tc.bad {
			t.Errorf("%s: problems %q, want some: %v", name, got, tc.bad)
		}
	}
	if !showsSecret(`{"k":"a\"\u003cb"}`, `a"<b`) || !showsSecret(`{"k":"a\"<b"}`, `a"<b`) {
		t.Error("a secret written as JSON is not seen")
	}
}

func TestDryRunIsWhatIsSent(t *testing.T) {
	t.Parallel()
	for lies, want := range map[string]bool{"": true, "1": false} {
		p := testPlayer(t)
		st := Ln("", `send 'query($id: ID!) { pet(id: $id) { id } }' '{"id":"1"}'`).Env("LIES", lies)
		_, log := p.run(p.sc, 0, st, "", t.TempDir())
		st.line += " --dry-run"
		dry, dlog := p.run(p.sc, 0, st, "", t.TempDir())
		if got := dryAsSent(dry, dlog, log[0]); got != want {
			t.Errorf("lies %q: the same %v, want %v", lies, got, want)
		}
	}
}

// TestShapes: a step with shapes is searched for the secret in each.
func TestShapes(t *testing.T) {
	t.Parallel()
	p := testPlayer(t)
	other := p.sc.shaped(p.sc.Shapes["quotes"])
	st := Ln("", `send '{ pet(id: "1") { key } }' null`)
	r, log := p.run(other, 0, st, p.sc.Shapes["quotes"], t.TempDir())
	if got := other.leaks(st, r, log); len(got) != 1 {
		t.Errorf("leaks %q of %s", got, r.Stdout)
	}
}

func TestTranscriptHidesWhatChanges(t *testing.T) {
	t.Parallel()
	p := testPlayer(t)
	p.tx.step(Ln("n", "x").Env("A", "1"), Result{Stdout: "maple-river " + p.tx.url + " /w/f", Stderr: "tok-sentinel\n"}, []Request{{Document: "{ a }", Vars: "null"}}, "/w")
	want := "## n\n$ acme x\nenv: A=1\nexit: 0\nstdout:\n  | «typed» «server» «tmp»/f ⏎(no newline)\nstderr:\n  | «token»\nrequest 1: { a }\n  variables: null\n  authorization: \n\n"
	if got := p.tx.String(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestStaleFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for name, text := range map[string]string{"same.go": "a", "other.go": "b", "left.go": "c"} {
		if err := os.WriteFile(dir+"/"+name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got := staleFiles(dir, map[string][]byte{"same.go": []byte("a"), "other.go": []byte("B"), "missing.go": nil})
	if len(got) != 3 {
		t.Errorf("want other.go, missing.go and left.go, got %q", got)
	}
}

func TestShellWords(t *testing.T) {
	t.Parallel()
	for line, want := range map[string][]string{
		`a b  c`: {"a", "b", "c"}, `--q '{ a { b } }' x`: {"--q", "{ a { b } }", "x"}, `"--pin hunter" -n`: {"--pin hunter", "-n"}, `''`: {""},
		`$'a\x1b[31mred' b\ c`: {"a\x1b[31mred", "b c"}, `"say \"hi\"" ok`: {`say "hi"`, "ok"}, `--a='b c'd`: {"--a=b cd"}, `$'\'\n'`: {"'\n"}, `$x`: {"$x"},
	} {
		got, err := shellWords(line)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: got %q %v, want %q", line, got, err, want)
		}
	}
	for _, line := range []string{`'a`, `"a`, `$'a`} {
		if _, err := shellWords(line); err == nil {
			t.Errorf("%s: no error", line)
		}
	}
}

// What a Go version says of broken JSON is one text in a transcript, and what
// the runner says itself stays.
func TestSameOnEveryGo(t *testing.T) {
	for text, want := range map[string]string{
		`{"message":"--f is not JSON: unexpected end of JSON input","exit":2}`:                            `{"message":"--f is not JSON: «why»","exit":2}`,
		`{"message":"--f is not JSON: invalid character '\"' after x","exit":2}`:                          `{"message":"--f is not JSON: «why»","exit":2}`,
		`{"message":"a value of the app is no JSON: json: error for type json.RawMessage: EOF","exit":1}`: `{"message":"a value of the app is no JSON: «why»","exit":1}`,
		`{"message":"--f is not JSON: there is more after the JSON value","exit":2}`:                      `{"message":"--f is not JSON: there is more after the JSON value","exit":2}`,
	} {
		if got := sameOnEveryGo(text); got != want || sameOnEveryGo(got) != want {
			t.Errorf("%s\ngives %s\nwant  %s", text, got, want)
		}
	}
}
