package commands_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/sample/cmdlist"
)

// The tests drive the sample package, which stands for generated code, end to
// end in process: a command line in, requests to a loopback server, and what
// is printed out.

// sentinel is the secret every test looks for. As a URL, HTML, Go or JSON text
// it is written otherwise.
const sentinel = `s3cr3t<&"é/+ Zz9`

// credential is the app's credential.
const credential = "tok-credential-77"

// asked is one request the fake server got.
type asked struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables"`
}

// field is the root field a request asks for.
func (a asked) field() string {
	body := a.Query[strings.Index(a.Query, "{")+1:]
	return strings.FieldsFunc(body, func(r rune) bool { return strings.ContainsRune(" ({", r) })[0]
}

// session is one app and the server it talks to.
type session struct {
	t *testing.T
	// answer gives the body of an answer; nil answers by the root field.
	answer func(a asked) string
	status int

	stdin        io.Reader
	in, out, err bool // which streams are terminals
	mask         bool
	// direct writes stderr to the process's: this is a program of its own.
	direct         bool
	send           commands.Sender
	code           func(*cmdlist.Code)
	stdoutTo       io.Writer
	mu             sync.Mutex
	requests       []asked
	stdout, stderr strings.Builder
}

var clock = time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)

const widgetJSON = `{"id":"w1","name":"Gear","color":"RED","owner":{"id":"u1","name":"Bo"},"createdAt":"2026-01-08T12:00:00Z","tags":["a","b"]}`

// answers are the server's by root field.
var answers = map[string]string{
	"viewer":          `{"id":"u1","name":"Bo","apiToken":` + quoted(sentinel) + `}`,
	"widget":          widgetJSON,
	"createWidget":    widgetJSON,
	"shareWidget":     widgetJSON,
	"deleteWidget":    `true`,
	"widgets":         `{"nodes":[` + widgetJSON + `],"pageInfo":{"hasNextPage":false,"endCursor":null}}`,
	"jobs":            `{"rows":[{"id":"j1","state":"DONE","progress":1.50}],"page":{"total":1,"limit":50,"offset":0}}`,
	"accountSources":  `[{"source":{"id":"s1","name":"S"},"accounts":[{"id":"a1","name":"One","createdAt":"2026-01-08T12:00:00Z"},{"id":"a2","name":"Two","createdAt":"2026-01-08T12:00:00Z"}]},{"source":{"id":"s2","name":"T"},"accounts":[]}]`,
	"events":          `{"items":[{"id":"e1","kind":"CREATED","at":"2026-01-10T11:00:00Z"}],"next":null}`,
	"reports":         `{"rows":[{"id":"r1","name":"One"}],"totalPages":1}`,
	"renderReport":    `"id,name"`,
	"variables":       variablesJSON,
	"importVariables": variablesJSON,
	"setVariable":     `{"key":"DB","value":` + quoted(sentinel) + `,"secret":true}`,
	"workspace":       `{"id":"ws1","name":"Acme"}`,
}

var variablesJSON = `[{"key":"URL","value":"https://example.com","secret":false},{"key":"DB","value":` + quoted(sentinel) + `,"secret":true}]`

func quoted(s string) string { b, _ := json.Marshal(s); return string(b) }

func data(field, value string) string { return `{"data":{"` + field + `":` + value + `}}` }

func (s *session) serve(w http.ResponseWriter, r *http.Request) {
	var a asked
	dec := json.NewDecoder(r.Body)
	dec.UseNumber()
	if err := dec.Decode(&a); err != nil {
		s.t.Errorf("the request is no JSON: %v", err)
	}
	s.mu.Lock()
	s.requests = append(s.requests, a)
	s.mu.Unlock()
	if s.status != 0 {
		w.WriteHeader(s.status)
	}
	body := ""
	if s.answer != nil {
		body = s.answer(a)
	}
	if body == "" {
		body = data(a.field(), answers[a.field()])
	}
	_, _ = io.WriteString(w, body)
}

const workspaceQuery = "query { workspace { id name } }"

// appCode is the sample app's Go.
func appCode() cmdlist.Code {
	workspace := func(c *commands.Ctx) (id commands.ID, name string, err error) {
		if flag := c.RootFlag("workspace"); flag != "" {
			return commands.ID(flag), flag, nil
		}
		info, err := commands.Lookup(c, cmdlist.WorkspaceInfoOp, cmdlist.WorkspaceInfoVars{})
		return info.Workspace.ID, info.Workspace.Name, err
	}
	return cmdlist.Code{
		EnvironmentID: func(*commands.Ctx) (commands.ID, error) { return "", commands.ErrNotSet },
		ProjectID: func(c *commands.Ctx) (commands.ID, error) {
			if p := c.RootFlag("project"); p != "none" {
				return commands.ID("p-" + p), nil
			}
			return "", fmt.Errorf("pass --project: %w", commands.ErrNotSet)
		},
		TeamID:        func(*commands.Ctx) (commands.ID, error) { return "team1", nil },
		WorkspaceID:   func(c *commands.Ctx) (commands.ID, error) { id, _, err := workspace(c); return id, err },
		WorkspaceName: func(c *commands.Ctx) (string, error) { _, name, err := workspace(c); return name, err },
		IsLive: func(a cmdlist.WidgetDeleteArgs) bool {
			return *a.Force || !strings.HasPrefix(string(a.ID), "draft-")
		},
		ReplacesAll: func(a cmdlist.VariableImportArgs) bool {
			for _, i := range a.Items {
				if _, ok := i.Secret.Get(); !ok {
					panic("a default is missing in a list item")
				}
			}
			return *a.Mode == cmdlist.ImportModeReplace
		},
		InitCommand: func(c *commands.Ctx, in cmdlist.InitInput) error {
			if err := c.Confirm("Set up " + in.Name + "?"); err != nil {
				return err
			}
			_, err := fmt.Fprintf(c.Stdout, "init %+v dry=%t\n", in, c.DryRun())
			return err
		},
		RunCommand: func(c *commands.Ctx, in cmdlist.RunInput) error {
			_, err := fmt.Fprintf(c.Stdout, "run %+v\n", in)
			return err
		},
		StatusCommand: func(c *commands.Ctx, _ cmdlist.StatusInput) error {
			return commands.Print(c, status{Project: c.RootFlag("project"), Workspace: "ws1"})
		},
		Whoami:     func(_ *commands.Ctx, _ cmdlist.WhoamiArgs, next func() error) error { return next() },
		WidgetTags: func(row cmdlist.WidgetListRow) string { return strings.Join(row.Tags, ",") },
		WidgetMarkdown: func(w io.Writer, rows []cmdlist.WidgetListRow) error {
			for _, r := range rows {
				if _, err := fmt.Fprintf(w, "- %s (`%s`)\n", r.Name, r.ID); err != nil {
					return err
				}
			}
			return nil
		},
	}
}

type status struct {
	Project   string `json:"project"`
	Workspace string `json:"workspace"`
}

// run runs one command line and gives its exit code.
func (s *session) run(args ...string) int {
	s.t.Helper()
	server := httptest.NewServer(http.HandlerFunc(s.serve))
	defer server.Close()
	return s.app(server.URL).Execute(args)
}

func (s *session) app(url string) *commands.App {
	s.t.Helper()
	root := &cobra.Command{Use: "acme", Short: "Widgets of a workspace"}
	root.PersistentFlags().String("project", "main", "the project")
	root.PersistentFlags().String("workspace", "", "the workspace")
	root.PersistentFlags().Int("retries", 0, "a flag no command declares")
	root.AddCommand(&cobra.Command{Use: "version", Args: cobra.NoArgs, RunE: func(c *cobra.Command, _ []string) error {
		_, err := fmt.Fprintln(c.OutOrStdout(), "1.0")
		return err
	}}, &cobra.Command{Use: "fails", RunE: func(*cobra.Command, []string) error { return errors.New("plain failure") }})
	send := s.send
	if send == nil {
		send = commands.HTTPSender(url, func(r *http.Request) error {
			r.Header.Set("Authorization", "Bearer "+credential)
			r.Header.Set("X-Case", os.Getenv("ACME_TEST_CASE"))
			return nil
		})
	}
	code := appCode()
	if s.code != nil {
		s.code(&code)
	}
	stdin := s.stdin
	if stdin == nil {
		stdin = strings.NewReader("")
	}
	var stdout io.Writer = &s.stdout
	if s.stdoutTo != nil {
		stdout = s.stdoutTo
	}
	var stderr io.Writer = &s.stderr
	if s.direct {
		stderr = os.Stderr
	}
	return cmdlist.MustMount(root, code, commands.Options{
		Send: send, Version: "1.2.3", MaskSecrets: func() bool { return s.mask },
		Stdin: stdin, Stdout: stdout, Stderr: stderr,
		Terminal: &commands.Terminal{In: s.in, Out: s.out, Err: s.err},
		Now:      func() time.Time { return clock },
	})
}

// failure is the error line of a run.
func (s *session) failure() commands.Error {
	s.t.Helper()
	lines := strings.Split(strings.TrimSpace(s.stderr.String()), "\n")
	var e commands.Error
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &e); err != nil {
		s.t.Errorf("the last line of stderr is no error line: %q", s.stderr.String())
	}
	return e
}

// sent are the requests that were no lookup.
func (s *session) sent() []asked {
	var out []asked
	for _, a := range s.requests {
		if a.Query != workspaceQuery {
			out = append(out, a)
		}
	}
	return out
}

// tempFile writes a file with a text.
func tempFile(t *testing.T, text string) string {
	t.Helper()
	path := t.TempDir() + "/input"
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func jsonText(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return err.Error()
	}
	return strings.NewReplacer(`\u003c`, "<", `\u003e`, ">", `\u0026`, "&").Replace(string(b))
}
