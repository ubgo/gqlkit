package commands_test

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/sample/cmdlist"
)

// Bugs of the first version that can come back: REGRESSIONS.md tells each one.
// A case is named by the finding of the blind test that showed it, or by what
// went wrong.

// A value is sent with every digit and character typed, or refused.
func TestRegressionValues(t *testing.T) {
	t.Parallel()
	const since, floats = "widget list --created-after", "api graphql --query query($f:Float){x(f:$f)} --var"
	time := func(text string) string { return `"createdAfter":"` + text + `"` }
	for _, c := range []struct{ name, line, value, sent string }{
		{"an age that is no number", since, "NaNd", ""},
		{"an endless age", since, "Infw", ""},
		{"an age past every date", since, "1e300d", ""},
		{"J80: a fraction of zeros", since, "2026-12-01T10:00:00.000Z", time("2026-12-01T10:00:00.000Z")},
		{"J80: twelve digits of a second", since, "2026-12-01T10:00:00.123456789012Z", time("2026-12-01T10:00:00.123456789012Z")},
		{"J80: an hour of one digit", since, "2026-12-01T9:00:00Z", ""},
		{"J80: a comma in the seconds", since, "2026-12-01T10:00:00,5Z", ""},
		{"J80: a zone of 60 minutes", since, "2026-12-01T10:00:00+05:60", ""},
		{"J81: an exponent in an age", since, "1e1d", ""},
		{"J81: an underscore in an age", since, "1_0d", ""},
		{"J81: a hexadecimal age", since, "0x1p4d", ""},
		{"an empty item of a list", "widget list --tags", "", `"tags":[""]`},
		{"a carriage return in an item", "widget list --tags", "a\rb", `"tags":["a\rb"]`},
		{"J77: half a character in a key", "widget create --name A --metadata", `{"\ud83d":1,"\ud83e":2}`, ""},
		{"D11: a number in JSON", "widget create --name A --metadata", `{"n":1.2345678901234567890123}`, `"metadata":{"n":1.2345678901234567890123}`},
		{"D11: a number of --var", floats, "f=1.2345678901234567890123", `{"f":1.2345678901234567890123}`},
	} {
		s := &session{t: t, answer: func(a asked) string {
			if a.field() == "x" {
				return data("x", "1")
			}
			return ""
		}}
		code := s.run(append(strings.Fields(c.line), c.value)...)
		switch sent := s.sent(); {
		case c.sent == "" && (code != 2 || len(sent) > 0):
			t.Errorf("%s: exit %d, sent %v: %s", c.name, code, sent, s.stderr.String())
		case c.sent != "" && (code != 0 || len(sent) != 1 || !strings.Contains(jsonText(sent[0].Variables), c.sent)):
			t.Errorf("%s: exit %d, sent %v, want %s: %s", c.name, code, sent, c.sent, s.stderr.String())
		}
	}
	for _, text := range []string{"1e1d", "1_0d", "0x1p4d", "NaNd", "1e300d"} {
		code, stderr, _ := one(t, "--every "+text, func(app *commands.App, cmd *cobra.Command) {
			every := commands.DurationFlag(cmd, "every", "")
			app.Run(cmd, func(*commands.Ctx, []string) error { _, _, err := every.Get(); return err })
		})
		if code != 2 {
			t.Errorf("J81: a length of %s: exit %d: %s", text, code, stderr)
		}
	}
}

// What a person types at a prompt is theirs to the last blank, and each prompt
// of a run gets its own line.
func TestRegressionPrompts(t *testing.T) {
	t.Parallel()
	s := &session{t: t, in: true, err: true, stdin: strings.NewReader("  two words \n")}
	if code := s.run("variable", "set", "DB"); code != 0 || s.sent()[0].Variables["value"] != "  two words " {
		t.Errorf("blanks around a secret: exit %d, sent %v: %s", code, s.sent(), s.stderr.String())
	}
	var secret string
	s = &session{t: t, in: true, err: true, stdin: strings.NewReader("one-secret\ny\nyes\n"), code: func(code *cmdlist.Code) {
		code.InitCommand = func(c *commands.Ctx, _ cmdlist.InitInput) error {
			key, err := c.ReadSecret("key: ", false)
			secret = key.Reveal()
			return errors.Join(err, c.Confirm("First?"), c.Confirm("Second?"))
		}
	}}
	if code := s.run("init", "--name", "A"); code != 0 || secret != "one-secret" {
		t.Errorf("three prompts: exit %d, read %q: %s", code, secret, s.stderr.String())
	}
}

// A wrong line of the app's own commands, and of the raw one, ends with the exit
// that says so.
func TestRegressionExits(t *testing.T) {
	t.Parallel()
	mount := func(root *cobra.Command, out io.Writer) (*commands.App, *strings.Builder) {
		var errs strings.Builder
		app, err := commands.New(root, commands.Settings{Name: "acme"}, commands.Options{
			Stdout: out, Stderr: &errs, Terminal: &commands.Terminal{},
			Send: func(contextOf, cobraCommand, commands.Request) (*commands.Response, error) { return nil, nil },
		})
		if err == nil {
			err = app.Add()
		}
		if err != nil {
			t.Fatal(err)
		}
		return app, &errs
	}
	t.Run("a command with a PersistentPreRunE of its own", func(t *testing.T) {
		t.Parallel()
		root := &cobra.Command{Use: "acme"}
		root.AddCommand(&cobra.Command{
			Use: "login", PersistentPreRunE: func(*cobra.Command, []string) error { return nil },
			RunE: func(*cobra.Command, []string) error { return errors.New("the keychain is locked") },
		})
		app, errs := mount(root, io.Discard)
		if code := app.Execute([]string{"login"}); code != 1 || !strings.Contains(errs.String(), "the keychain is locked") {
			t.Errorf("exit %d: %s", code, errs.String())
		}
	})
	t.Run("B11: an unknown word of a group added after Mount", func(t *testing.T) {
		t.Parallel()
		app, errs := mount(&cobra.Command{Use: "acme"}, io.Discard)
		group := &cobra.Command{Use: "cache", Short: "The cache"}
		group.AddCommand(&cobra.Command{Use: "clear", Run: func(*cobra.Command, []string) {}})
		app.Root().AddCommand(group)
		if code := app.Execute([]string{"cache", "nope"}); code != 2 {
			t.Errorf("exit %d: %s", code, errs.String())
		}
	})
	t.Run("I61: --version on a full disk", func(t *testing.T) {
		t.Parallel()
		app, errs := mount(&cobra.Command{Use: "acme", Version: "1.0"}, failingWriter{syscall.ENOSPC})
		if code := app.Execute([]string{"--version"}); code != 12 {
			t.Errorf("exit %d: %s", code, errs.String())
		}
	})
	for name, args := range map[string][]string{
		"B13: two documents":              {"api", "graphql", "--query", "{ a }", "--file", tempFile(t, "{ b }")},
		"C3: a value in a short flag":     {"widget", "get", "w1", "-xzz7"},
		"C3: a flag without a name":       {"widget", "get", "w1", "--=zz7"},
		"C3: a value after three hyphens": {"widget", "get", "w1", "---zz7"},
	} {
		s := &session{t: t}
		if code := s.run(args...); code != 2 || len(s.requests) > 0 || strings.Contains(s.stderr.String(), "zz7") {
			t.Errorf("%s: exit %d, %d requests: %s", name, code, len(s.requests), s.stderr.String())
		}
	}
	s := &session{t: t, answer: func(asked) string {
		return `{"data":{"widget":` + widgetJSON + `},"errors":[{"message":"no owner"}]}`
	}, code: func(code *cmdlist.Code) {
		code.RunCommand = func(c *commands.Ctx, _ cmdlist.RunInput) error {
			_, err := commands.Do(c, cmdlist.WidgetGetOp, cmdlist.WidgetGetVars{WorkspaceID: "w", ID: "w1"})
			return fmt.Errorf("while reading: %w", err)
		}
	}}
	if code := s.run("run", "--", "x"); code != 11 {
		t.Errorf("a partial answer's error, wrapped: exit %d: %s", code, s.stderr.String())
	}
}

// J29: a field of an item under the name of the cursor is not the cursor.
func TestRegressionCursorsName(t *testing.T) {
	t.Parallel()
	s := &session{t: t, answer: func(a asked) string {
		if strings.Contains(jsonText(a.Variables), `"after":"c"`) {
			return data("events", `{"items":[{"next":"2"}],"next":null}`)
		}
		return data("events", `{"items":[{"next":"1"}],"next":"c"}`)
	}}
	if code := s.run("event", "list", "--workspace", "w", "--all", "--select", "next: id"); code != 0 || s.stdout.String() != `{"next":"1"}`+"\n"+`{"next":"2"}`+"\n" {
		t.Errorf("exit %d, printed %q: %s", code, s.stdout.String(), s.stderr.String())
	}
}

// K31: calls that wait for one lookup share its failure.
func TestRegressionFailedLookupIsShared(t *testing.T) {
	t.Parallel()
	for name, send := range map[string]commands.Sender{
		"an error of the API": func(contextOf, cobraCommand, commands.Request) (*commands.Response, error) {
			return &commands.Response{Errors: []commands.GraphQLError{{Message: "busy"}}}, nil
		},
		"no answer": func(contextOf, cobraCommand, commands.Request) (*commands.Response, error) {
			return nil, errors.New("reset")
		},
	} {
		failedLookups(t, name, send)
	}
}

// failedLookups runs 20 calls of one lookup at a time and counts the requests.
func failedLookups(t *testing.T, name string, send commands.Sender) {
	t.Helper()
	var requests atomic.Int32
	s := &session{t: t, send: func(ctx contextOf, cmd cobraCommand, req commands.Request) (*commands.Response, error) {
		requests.Add(1)
		time.Sleep(50 * time.Millisecond) // the others now wait
		return send(ctx, cmd, req)
	}, code: func(code *cmdlist.Code) {
		code.RunCommand = func(c *commands.Ctx, _ cmdlist.RunInput) error {
			errs := make([]error, 20)
			var all sync.WaitGroup
			for i := range errs {
				all.Go(func() { _, errs[i] = commands.Lookup(c, cmdlist.WorkspaceInfoOp, cmdlist.WorkspaceInfoVars{}) })
			}
			all.Wait()
			for _, err := range errs {
				if err == nil {
					t.Error("a lookup that failed gave an answer")
				}
			}
			return errs[0]
		}
	}}
	if code := s.run("run", "--", "x"); code == 0 || requests.Load() != 1 {
		t.Errorf("%s: exit %d, %d requests: %s", name, code, requests.Load(), s.stderr.String())
	}
}

// J82: a value of the enum that is not among the choices is refused where
// another one differs from it in case alone.
func TestRegressionChoiceOfAnotherCase(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{"Low": "", "low": "low", "LOW": "low", "high": "HIGH"} {
		got := ""
		code, stderr, _ := one(t, "--e "+text, func(app *commands.App, cmd *cobra.Command) {
			e := commands.EnumFlag(cmd, "e", "", "low", "HIGH").Without("Low")
			app.Run(cmd, func(*commands.Ctx, []string) (err error) { got, _, err = e.Get(); return err })
		})
		if got != want || (code == 2) != (want == "") {
			t.Errorf("%s: exit %d, read as %q: %s", text, code, got, stderr)
		}
	}
}

// I43: a variable of an enum is read by the values of the schema, as a flag is.
func TestRegressionEnumOfAVariable(t *testing.T) {
	t.Parallel()
	const doc = "query($s: JobState) { jobs(state: $s) { rows { id } } }"
	for text, want := range map[string]string{"done": `{"s":"DONE"}`, "DONE": `{"s":"DONE"}`, "null": `{"s":null}`, "gone": "", "": ""} {
		s := &session{t: t}
		code := s.run("api", "graphql", "--query", doc, "--var", "s="+text)
		if sent := s.sent(); want == "" && (code != 2 || len(sent) > 0 || !strings.Contains(s.failure().Message, "RUNNING|DONE|FAILED")) || want != "" && (code != 0 || jsonText(sent[0].Variables) != want) {
			t.Errorf("s=%s: exit %d, sent %v, want %s: %s", text, code, sent, want, s.stderr.String())
		}
	}
}

// J45: a secret below a type that holds itself is one at every depth.
func TestRegressionSecretAtEveryDepth(t *testing.T) {
	t.Parallel()
	const held = `{"name":"a","next":{"password":"zz9-zz9","more":[{"step":{"password":["zz8-zz8"]}}]}}`
	run := func(args string) (int, string) {
		code, stderr, _ := one(t, args, func(app *commands.App, cmd *cobra.Command) {
			step := commands.JSONFlag(cmd, "step", "").Secrets("password")
			app.Run(cmd, func(*commands.Ctx, []string) error {
				if _, err := step.Raw(); err != nil {
					return err
				}
				return errors.New("the server quotes zz9-zz9 and zz8-zz8")
			})
		})
		return code, stderr
	}
	if code, stderr := run("--step " + held); code != 2 || strings.Contains(stderr, "zz9") {
		t.Errorf("in the command line: exit %d: %s", code, stderr)
	}
	if code, stderr := run("--step @" + tempFile(t, held)); code != 1 || strings.Contains(stderr, "zz9") || strings.Contains(stderr, "zz8") {
		t.Errorf("from a file: exit %d: %s", code, stderr)
	}
}

// J75: HTML in HTML, by an encoder that writes each symbol as a number.
func TestRegressionSecretInHTMLTwice(t *testing.T) {
	t.Parallel()
	numbers := func(text string) string {
		var b strings.Builder
		for _, r := range text {
			if r < 128 && !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789 ", r) {
				fmt.Fprintf(&b, "&#%d;", r)
				continue
			}
			b.WriteRune(r)
		}
		return b.String()
	}
	const secret = `ab<cd&ef"zz9`
	hex := strings.NewReplacer("&#60;", "&#x3C;", "&#38;", "&#x26;", "&#34;", "&#X22;")
	for name, text := range map[string]string{
		"once": numbers(secret), "twice": numbers(numbers(secret)), "by names": html.EscapeString(html.EscapeString(secret)),
		"hexadecimal": hex.Replace(numbers(secret)), "cut short": numbers(secret[:len(secret)-1]),
	} {
		s := &session{t: t, stdin: strings.NewReader(secret), answer: func(asked) string {
			return `{"errors":[{"message":` + quoted("refused: "+text) + `}]}`
		}}
		if code := s.run("variable", "set", "DB", "--value-stdin"); code != 1 || strings.Contains(s.failure().Message, "zz") {
			t.Errorf("%s: exit %d: %s", name, code, s.failure().Message)
		}
	}
}

// I56: what is done with the secrets of an answer, and of a dry run, grows with
// their number and not with its square.
func TestRegressionManySecrets(t *testing.T) { //nolint:paralleltest // it compares times
	const few, many = 2000, 16000
	for name, run := range map[string]func(rows string) int{
		"an answer": func(rows string) int {
			s := &session{t: t, answer: func(asked) string { return data("variables", rows) }}
			return s.run("variable", "list", "--project", "x")
		},
		"a dry run": func(rows string) int {
			s := &session{t: t, stdin: strings.NewReader(rows)}
			return s.run("variable", "import", "--project", "x", "--items", "-", "--dry-run")
		},
	} {
		took := map[int]time.Duration{}
		for _, n := range []int{few, many} {
			rows := secretRows(n)
			for range 3 {
				start := time.Now()
				if code := run(rows); code != 0 {
					t.Fatalf("%s of %d: exit %d", name, n, code)
				}
				if d := time.Since(start); took[n] == 0 || d < took[n] {
					took[n] = d
				}
			}
		}
		// 8 times as many: 64 times the time would be the square.
		if grew := float64(took[many]) / float64(took[few]); grew > 30 {
			t.Errorf("%s: %d take %v and %d take %v, %.0f times as long", name, few, took[few], many, took[many], grew)
		}
	}
}

func secretRows(n int) string {
	rows := make([]string, n)
	for i := range rows {
		rows[i] = fmt.Sprintf(`{"key":"K%d","value":"<secret>-%d-\"x\"","secret":true}`, i, i)
	}
	return "[" + strings.Join(rows, ",") + "]"
}

// I85: an answer that goes on after its Content-Length is not written to Go's
// log, which prints to stderr. It looks at the log of the process, so it runs
// alone.
func TestRegressionLongAnswerIsNotLogged(t *testing.T) { //nolint:paralleltest // it swaps the log's writer
	var logged syncBuffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer func(c net.Conn) { _ = c.Close() }(conn)
		body := data("widget", widgetJSON)
		_, _ = fmt.Fprintf(conn, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s", len(body), body)
		time.Sleep(50 * time.Millisecond)
		_, _ = io.WriteString(conn, `{"token":"zz9-zz9"}`)
		time.Sleep(50 * time.Millisecond)
	}))
	defer server.Close()
	s := &session{t: t}
	code := s.app(server.URL).Execute([]string{"widget", "get", "w1", "--workspace", "w"})
	time.Sleep(150 * time.Millisecond)
	log.Print("a line of the app's")
	if !strings.HasSuffix(logged.String(), " a line of the app's\n") {
		t.Errorf("the app's own log is lost: %q", logged.String())
	}
	if code != 0 || strings.Contains(logged.String()+s.stderr.String(), "zz9") {
		t.Errorf("exit %d, logged %q: %s", code, logged.String(), s.stderr.String())
	}
}

// syncBuffer is a buffer more than one goroutine writes to.
type syncBuffer struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.text.Write(p)
}

func (b *syncBuffer) String() string { b.mu.Lock(); defer b.mu.Unlock(); return b.text.String() }

// B3: a table that a selection leaves no column for is refused while nothing has
// run, and a field that is an object in one row is no column for a null.
func TestRegressionTableOfObjects(t *testing.T) {
	t.Parallel()
	for name, args := range map[string][]string{
		"a change":            {"widget", "create", "--name", "A", "--select", "owner { id }", "-o", "table"},
		"a list":              {"widget", "list", "--select", "owner { id }", "-o", "table"},
		"every page":          {"widget", "list", "--all", "--select", "o: owner { id }", "-o", "table"},
		"in a fragment":       {"widget", "get", "w1", "--select", "... on Widget { owner { id } }", "-o", "table"},
		"a raw change":        {"api", "graphql", "-o", "table", "--query", `mutation { shareWidget(id: "1") { id } }`},
		"a raw list of a few": {"api", "graphql", "-o", "table", "--query", "{ widgets { nodes { id } } }"},
	} {
		s := &session{t: t}
		if code := s.run(args...); code != 2 || len(s.requests) > 0 || !strings.Contains(s.failure().Message, "no table shows") {
			t.Errorf("%s: exit %d, %d requests: %s", name, code, len(s.requests), s.stderr.String())
		}
	}
	const rows = `{"nodes":[{"id":"1","owner":{"id":"u"}},{"id":"2","owner":null}],"pageInfo":{"hasNextPage":false,"endCursor":null}}`
	for line, want := range map[string]string{
		"widget list -o table --select":                    "ID\n1\n2\n",
		"widget list -o table --jq .nodes --select":        "ID\n1\n2\n",
		"api graphql -o table --jq .widgets.nodes --query": "ID\n1\n2\n",
	} {
		s := &session{t: t, answer: func(a asked) string {
			if a.field() == "widgets" {
				return data("widgets", rows)
			}
			return ""
		}}
		selection := "id owner { id }"
		if strings.HasPrefix(line, "api") {
			selection = "{ widgets { nodes { " + selection + " } } }"
		}
		if code := s.run(append(strings.Fields(line), selection)...); code != 0 || s.stdout.String() != want {
			t.Errorf("%s: exit %d, printed %q, want %q: %s", line, code, s.stdout.String(), want, s.stderr.String())
		}
	}
}
