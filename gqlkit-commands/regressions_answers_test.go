package commands_test

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/sample/cmdlist"
)

// Findings of the blind test of the rewrite, M4 to M11 and the L ones, each
// through whole command lines.

// M4: a page that lacks a field the paging reads is said under --select as
// without it, once its items are printed; it was the last page, and a cut list
// ended with exit 0.
func TestRegressionPageWithoutItsEndMark(t *testing.T) {
	t.Parallel()
	// The rows of the later page are others: the same ones would be the page again.
	other := strings.NewReplacer(`"id":"1"`, `"id":"2"`, `"id":"w1"`, `"id":"w2"`)
	const event, job = `{"id":"1","kind":"CREATED","at":"2026-01-10T11:00:00Z"}`, `{"id":"1","state":"DONE","progress":1}`
	const report = `{"id":"1","name":"One"}`
	for _, c := range []struct{ command, first, later, says string }{
		{"widget list", `{"nodes":[` + widgetJSON + `],"pageInfo":{"hasNextPage":true,"endCursor":"x"}}`, `{"nodes":[` + widgetJSON + `]}`, "data has no field pageInfo"},
		{"widget list", `{"nodes":[` + widgetJSON + `],"pageInfo":{"hasNextPage":true,"endCursor":"x"}}`, `{"nodes":[` + widgetJSON + `],"pageInfo":null}`, "data.pageInfo is null"},
		{"widget list", `{"nodes":[` + widgetJSON + `],"pageInfo":{"hasNextPage":true,"endCursor":"x"}}`, `{"nodes":[` + widgetJSON + `],"pageInfo":{"endCursor":"y"}}`, "data.pageInfo has no field hasNextPage"},
		{"widget list", `{"nodes":[` + widgetJSON + `],"pageInfo":{"hasNextPage":true,"endCursor":"x"}}`, `{"nodes":[` + widgetJSON + `],"pageInfo":{"hasNextPage":true}}`, "data.pageInfo has no field endCursor"},
		{"event list", `{"items":[` + event + `],"next":"x"}`, `{"items":[` + event + `]}`, "data has no field next"},
		{"event list", `{"items":[` + event + `],"next":"x"}`, `{"next":null}`, "data has no field items"},
		{"job list", `{"rows":[` + job + `],"page":{"total":9,"limit":1,"offset":0}}`, `{"rows":[` + job + `],"page":{"limit":1,"offset":1}}`, "data.page has no field total"},
		{"job list", `{"rows":[` + job + `],"page":{"total":9,"limit":1,"offset":0}}`, `{"rows":[` + job + `],"page":null}`, "data.page is null"},
		{"report list", `{"rows":[` + report + `],"totalPages":9}`, `{"rows":[` + report + `]}`, "data has no field totalPages"},
	} {
		for _, flags := range []string{"--all", "--limit 5", "--all --select id", "--all --select id --jq ."} {
			pages := 0
			s := &session{t: t, answer: func(a asked) string {
				if a.Query == workspaceQuery {
					return ""
				}
				if pages++; pages == 1 {
					return data(a.field(), c.first)
				}
				return data(a.field(), other.Replace(c.later))
			}}
			code := s.run(strings.Fields(c.command + " " + flags)...)
			if items := strings.HasSuffix(c.says, "items"); (s.failure().Code == commands.CodePagingCut) == items || strings.Contains(s.stdout.String(), `2"`) == items {
				t.Errorf("%s %s: printed %q: %s", c.command, flags, s.stdout.String(), s.stderr.String())
			}
			if code != 11 || !strings.Contains(s.failure().Message, c.says) {
				t.Errorf("%s %s: exit %d, want 11 and %q: %s", c.command, flags, code, c.says, s.stderr.String())
			}
		}
	}
}

// M9: every failure after a change was sent says so, an answer that is not what
// was asked for included; and one the server refused does not.
func TestRegressionBrokenAnswerOfAChange(t *testing.T) {
	t.Parallel()
	const may, ran = " (the change was sent and may have run)", " (the change had run)"
	for _, c := range []struct {
		body   string
		status int
		exit   int
		ends   string
	}{
		{body: `{"data":{"deleteWidget":null}}`, exit: 1, ends: may},
		{body: `{"data":{}}`, exit: 1, ends: may},
		{body: `{"data":[]}`, exit: 1, ends: may},
		{body: `{"data":"x"}`, exit: 1, ends: may},
		{body: `{"data":null}`, exit: 1, ends: may},
		{body: `{"data":{"deleteWidget":"x"}}`, exit: 1, ends: ran},
		{body: `{"data":{"deleteWidget":null}}`, status: 500, exit: 8, ends: may},
		{body: `{"data":{"deleteWidget":null},"errors":[{"message":"no"}]}`, exit: 1, ends: "no"},
		{body: `{"errors":[{"message":"no"}]}`, status: 400, exit: 1, ends: "no"},
		{body: `<html>`, status: 502, exit: 8, ends: "HTTP 502"},
	} {
		s := &session{t: t, status: c.status, answer: func(asked) string { return c.body }}
		code := s.run("widget", "delete", "draft-1", "--workspace", "w")
		if code != c.exit || !strings.HasSuffix(s.failure().Message, c.ends) {
			t.Errorf("%d %s: exit %d, want %d and %q: %s", c.status, c.body, code, c.exit, c.ends, s.stderr.String())
		}
	}
	// A sender of the app's that gives nothing at all.
	s := &session{t: t, send: func(contextOf, cobraCommand, commands.Request) (*commands.Response, error) {
		return &commands.Response{Status: http.StatusOK}, nil
	}}
	if code := s.run("widget", "delete", "draft-1", "--workspace", "w"); code != 1 || !strings.HasSuffix(s.failure().Message, may) {
		t.Errorf("no data: exit %d: %s", code, s.stderr.String())
	}
}

// M10: whole data under a failing HTTP status prints and is exit 11, which
// names the status; it was exit 0 without a word.
func TestRegressionDataWithAFailingStatus(t *testing.T) {
	t.Parallel()
	for _, status := range []int{401, 404, 500} {
		for line, want := range map[string]string{
			"widget delete draft-1 --workspace w":                      "true\n",
			"widget get w1 --workspace w":                              widgetJSON + "\n",
			"api graphql --query mutation{deleteWidget(id:1,force:1)}": `{"deleteWidget":true}` + "\n",
		} {
			s := &session{t: t, status: status}
			code := s.run(strings.Fields(line)...)
			e := s.failure()
			if code != 11 || e.Code != "partial" || !strings.Contains(e.Message, fmt.Sprintf("HTTP %d", status)) || s.stdout.String() != want {
				t.Errorf("HTTP %d, %s: exit %d, printed %q: %s", status, line, code, s.stdout.String(), s.stderr.String())
			}
		}
	}
	var got error
	var done bool
	s := &session{t: t, status: 500, code: func(code *cmdlist.Code) {
		code.RunCommand = func(c *commands.Ctx, _ cmdlist.RunInput) error {
			done, got = commands.Do(c, cmdlist.WidgetDeleteOp, cmdlist.WidgetDeleteVars{WorkspaceID: "w", ID: "w1"})
			return got
		}
	}}
	code := s.run("run", "--", "x")
	var e *commands.Error
	if !errors.As(got, &e) || code != 11 || e.Exit != 11 || !done || !strings.Contains(e.Message, "HTTP 500") {
		t.Errorf("Do gives %v and %v, exit %d", done, got, code)
	}
}

// M11: a declared root flag for one value is given once, wherever it stands.
func TestRegressionRootFlagTwice(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]int{
		"widget get w1 --workspace x --workspace y":                 2,
		"widget get w1 --workspace x --workspace x":                 2,
		"--workspace x widget get w1 --workspace=y":                 2,
		"--workspace=x widget --workspace y get w1":                 2,
		"--workspace x widget get w1":                               0,
		"widget get --workspace w1 -- --workspace":                  0,
		"widget create --workspace x --name=--workspace":            0,
		"widget get w1 --workspace x --retries 1 --retries 2":       0,
		"run --project a -- tool --project b --project c":           0,
		"api graphql --query {viewer{id}} --project a --project=b":  2,
		"describe widget --json --workspace x --workspace y --json": 2,
	} {
		s := &session{t: t}
		s.code = func(code *cmdlist.Code) {
			code.RunCommand = func(c *commands.Ctx, _ cmdlist.RunInput) error { c.RootFlag("project"); return nil }
		}
		code := s.run(strings.Fields(line)...)
		if code != want || want == 2 && (len(s.requests) > 0 || !strings.Contains(s.failure().Message, "is given twice")) {
			t.Errorf("%s: exit %d, want %d: %s", line, code, want, s.stderr.String())
		}
	}
}

// M11: a declared switch may say the same twice, and a list takes every item.
func TestRegressionRootSwitchAndListTwice(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]int{
		"go --live --live": 0, "go --live --live=TRUE": 0, "go --live -l": 0, "go --tag a --tag b": 0, "go --live --live=false": 2, "--live=false go -l": 2,
	} {
		root := &cobra.Command{Use: "acme"}
		root.PersistentFlags().BoolP("live", "l", false, "")
		root.PersistentFlags().StringSlice("tag", nil, "")
		app, err := commands.New(root, commands.Settings{Name: "acme", RootFlags: []string{"live", "tag"}}, commands.Options{
			Stdout: io.Discard, Stderr: io.Discard, Terminal: &commands.Terminal{},
			Send: func(contextOf, cobraCommand, commands.Request) (*commands.Response, error) { return nil, nil },
		})
		if err != nil {
			t.Fatal(err)
		}
		cmd := &cobra.Command{Use: "go", Args: commands.Words(0)}
		app.Run(cmd, func(*commands.Ctx, []string) error { return nil })
		if err := app.Add(cmd); err != nil {
			t.Fatal(err)
		}
		if code := app.Execute(strings.Fields(line)); code != want {
			t.Errorf("%s: exit %d, want %d", line, code, want)
		}
	}
}

// L1: a line break in an argument cannot pass for a line of the question.
func TestRegressionLineBreakInAQuestion(t *testing.T) {
	t.Parallel()
	s := &session{t: t, in: true, stdin: strings.NewReader("n\n")}
	s.run("widget", "delete", "a\nDelete everything? no", "--workspace", "w")
	if said := s.stderr.String(); !strings.Contains(said, `a\nDelete everything? no`) || strings.Contains(said, "\nDelete everything") {
		t.Errorf("asks %q", said)
	}
}

// L2: the message says why nobody is asked: the output's form on a terminal.
func TestRegressionWhyNobodyIsAsked(t *testing.T) {
	t.Parallel()
	for _, line := range []string{"widget delete w1 --workspace w --json", "variable set DB --json"} {
		for _, terminal := range []bool{true, false} {
			s := &session{t: t, in: terminal}
			code := s.run(strings.Fields(line)...)
			if says := strings.Contains(s.failure().Message, "here is no terminal to ask"); code == 0 || says == terminal {
				t.Errorf("%s, terminal %t: exit %d: %s", line, terminal, code, s.stderr.String())
			}
		}
	}
}

// L11: a dry run on a terminal does not ask for the secret it would not show.
func TestRegressionDryRunAsksForNoSecret(t *testing.T) {
	t.Parallel()
	s := &session{t: t, in: true, stdin: strings.NewReader("typed\n")}
	code := s.run("variable", "set", "DB", "--dry-run")
	if code != 0 || s.stderr.Len() > 0 || !strings.Contains(s.stdout.String(), `"value":"[redacted]"`) {
		t.Errorf("exit %d, %q: %s", code, s.stdout.String(), s.stderr.String())
	}
}

// L12: describe refuses a declared root flag, which it does not use, as every
// other command does.
func TestRegressionDescribeWithARootFlag(t *testing.T) {
	t.Parallel()
	for _, line := range []string{"describe --workspace x", "describe --llms --project x"} {
		s := &session{t: t}
		if code := s.run(strings.Fields(line)...); code != 2 || !strings.Contains(s.failure().Message, "describe does not use --") {
			t.Errorf("%s: exit %d: %s", line, code, s.stderr.String())
		}
	}
}
