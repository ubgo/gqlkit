package commands_test

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/sample/cmdlist"
)

// Findings of the blind test of the rewrite, M4 to M11 and the L ones, each
// through whole command lines.

// M4: a page that lacks a field the paging reads is an error under --select as
// without it; it was the last page, and a cut list ended with exit 0.
func TestRegressionPageWithoutItsEndMark(t *testing.T) {
	t.Parallel()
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
				return data(a.field(), c.later)
			}}
			code := s.run(strings.Fields(c.command + " " + flags)...)
			if code != 1 || !strings.Contains(s.failure().Message, c.says) {
				t.Errorf("%s %s: exit %d, want 1 and %q: %s", c.command, flags, code, c.says, s.stderr.String())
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
