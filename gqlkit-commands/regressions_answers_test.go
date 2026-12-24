package commands_test

import (
	"strings"
	"testing"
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
