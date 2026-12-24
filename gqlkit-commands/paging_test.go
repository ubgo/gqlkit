package commands_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// shop is a server with n items that serves them in each paging style, in pages
// of at most cap items whatever is asked for.
type shop struct{ n, cap int }

func intOf(v any, otherwise int) int {
	if n, ok := v.(json.Number); ok {
		i, _ := n.Int64()
		return int(i)
	}
	return otherwise
}

func (s shop) page(from, size int) (items string, to int) {
	to = min(s.n, from+min(size, s.cap))
	var list []string
	for i := from; i < to; i++ {
		list = append(list, fmt.Sprintf(`{"id":"%d"}`, i))
	}
	return "[" + strings.Join(list, ",") + "]", max(to, from)
}

func (s shop) answer(a asked) string {
	cursor := func(v any) int {
		text, _ := v.(string)
		at := 0
		_, _ = fmt.Sscanf(text, "c%d", &at)
		return at
	}
	next := func(to int) string {
		if to >= s.n {
			return "null"
		}
		return fmt.Sprintf(`"c%d"`, to)
	}
	switch a.field() {
	case "widgets":
		items, to := s.page(cursor(a.Variables["after"]), intOf(a.Variables["first"], 7))
		return data("widgets", fmt.Sprintf(`{"nodes":%s,"pageInfo":{"hasNextPage":%t,"endCursor":%s}}`, items, to < s.n, next(to)))
	case "events":
		page, _ := a.Variables["page"].(map[string]any)
		items, to := s.page(cursor(page["after"]), intOf(page["limit"], 7))
		return data("events", fmt.Sprintf(`{"items":%s,"next":%s}`, items, next(to)))
	case "jobs":
		items, _ := s.page(intOf(a.Variables["offset"], 0), intOf(a.Variables["limit"], 7))
		return data("jobs", fmt.Sprintf(`{"rows":%s,"page":{"total":%d}}`, items, s.n))
	case "reports":
		size := min(intOf(a.Variables["pageSize"], 7), s.cap)
		items, _ := s.page((intOf(a.Variables["pageNo"], 1)-1)*size, size)
		return data("reports", fmt.Sprintf(`{"rows":%s,"totalPages":%d}`, items, (s.n+size-1)/size))
	}
	return ""
}

func ids(from, to int) string {
	var b strings.Builder
	for i := from; i < to; i++ {
		fmt.Fprintf(&b, "{\"id\":\"%d\"}\n", i)
	}
	return b.String()
}

var pagedCommands = []struct {
	name, position, size string
	max                  int
}{
	{"widget list", "--after=c5", "--first=3", 250},
	{"event list", "--after=c5", "", 0},
	{"job list", "--offset=5", "", 200},
	{"report list", "--page-no=2", "--page-size=3", 0},
}

// Every style gives every item once and in order: with each stop, start and
// size, and with a server that sends fewer than it is asked for.
func TestPagesGiveEveryItem(t *testing.T) {
	t.Parallel()
	for _, p := range pagedCommands {
		for _, server := range []shop{{0, 50}, {1, 50}, {23, 50}, {23, 4}, {250, 500}, {601, 90}} {
			for _, flags := range [][]string{{"--all"}, {"--limit=1"}, {"--limit=10"}, {"--limit=300"}, {"--all", "--limit=10"}, {"--all", p.position}, {"--limit=4", p.position}, {"--all", p.size}, {"--limit=5", p.position, p.size}} {
				if flags[len(flags)-1] == "" {
					continue
				}
				from, to := 0, server.n
				line := strings.Join(flags, " ")
				if strings.Contains(line, p.position) {
					from = 5
					if p.name == "report list" { // page 2 of 7 or of 3
						from = min(7, server.cap)
						if strings.Contains(line, p.size) {
							from = 3
						}
					}
				}
				var limit int
				if at := strings.Index(line, "--limit="); at >= 0 {
					_, _ = fmt.Sscanf(line[at:], "--limit=%d", &limit)
					to = min(to, from+limit)
				}
				s := &session{t: t, answer: server.answer}
				code := s.run(append(append(strings.Fields(p.name), "--select=id"), flags...)...)
				if want := ids(from, to); code != 0 || s.stdout.String() != want {
					t.Errorf("%s %s of %+v: exit %d %s\ngot  %q\nwant %q", p.name, line, server, code, s.stderr.String(), s.stdout.String(), want)
				}
				for _, a := range s.sent() {
					size := intOf(a.Variables["first"], intOf(a.Variables["limit"], 0))
					if p.max > 0 && size > p.max || limit > 0 && size > limit {
						t.Errorf("%s %s asks for %d", p.name, line, size)
					}
				}
			}
		}
	}
}

// The page size never passes what the API takes.
func TestPageSizeIsCapped(t *testing.T) {
	t.Parallel()
	s := &session{t: t, answer: shop{601, 1000}.answer}
	if code := s.run("widget", "list", "--select=id", "--all", "--first=400"); code != 0 || s.stdout.String() != ids(0, 601) {
		t.Errorf("exit %d %s", code, s.stderr.String())
	}
	for _, a := range s.sent() {
		if intOf(a.Variables["first"], 0) != 250 {
			t.Errorf("a page of %v is asked for", a.Variables["first"])
		}
	}
}

// Without --all and --limit the one page prints as the server sent it.
func TestOnePageIsAsSent(t *testing.T) {
	t.Parallel()
	for _, p := range pagedCommands {
		s := &session{t: t, answer: shop{23, 50}.answer}
		if code := s.run(append(strings.Fields(p.name), "--select=id")...); code != 0 || !strings.HasPrefix(s.stdout.String(), "{") || len(s.sent()) != 1 {
			t.Errorf("%s: exit %d, %d requests: %s", p.name, code, len(s.sent()), s.stdout.String())
		}
	}
}

func TestPagesInFormats(t *testing.T) {
	t.Parallel()
	server := shop{3, 2}
	for flags, want := range map[string]string{
		"--all -o yaml":       "- id: \"0\"\n- id: \"1\"\n- id: \"2\"\n",
		"--all --jq length":   "3\n",
		"--all --jq .[1].id":  "\"1\"\n",
		"--limit 2 -o table":  "ID\n0\n1\n",
		"--jq .page.total":    "3\n",
		"--all --json":        ids(0, 3),
		"--limit 1 --dry-run": "",
	} {
		s := &session{t: t, answer: server.answer}
		code := s.run(append([]string{"job", "list", "--select=id"}, strings.Fields(flags)...)...)
		if strings.Contains(flags, "dry-run") {
			if !strings.Contains(s.stdout.String(), `"variables":{"limit":1,"offset":0,"workspaceId":"$lookup:workspaceId"}`) || len(s.requests) > 0 {
				t.Errorf("the dry run says %s", s.stdout.String())
			}
			continue
		}
		if code != 0 || s.stdout.String() != want {
			t.Errorf("%s: exit %d %q %s\nwant %q", flags, code, s.stdout.String(), s.stderr.String(), want)
		}
	}
	s := &session{t: t, answer: server.answer, out: true}
	if s.run("job", "list", "--all", "--json", "--select", "id"); s.stdout.String() != `[{"id":"0"},{"id":"1"},{"id":"2"}]`+"\n" {
		t.Errorf("on a terminal --json prints %q", s.stdout.String())
	}
}

// The stops: a run that did not reach the end says so with exit 11, and what
// came before prints.
func TestPagesStop(t *testing.T) {
	t.Parallel()
	events := func(items, next string) string { return data("events", `{"items":`+items+`,"next":`+next+`}`) }
	rows := func(ids []string) string {
		all, _ := json.Marshal(ids)
		return strings.NewReplacer(`["`, `[{"id":"`, `","`, `"},{"id":"`, `"]`, `"}]`, "null", "[]").Replace(string(all))
	}
	jobs := func(total int, ids ...string) string {
		return data("jobs", fmt.Sprintf(`{"rows":%s,"page":{"total":%d}}`, rows(ids), total))
	}
	reports := func(pages int, ids ...string) string {
		return data("reports", fmt.Sprintf(`{"rows":%s,"totalPages":%d}`, rows(ids), pages))
	}
	calls := func(pages ...string) func(asked) string {
		n := 0
		return func(a asked) string {
			if a.field() == "workspace" {
				return ""
			}
			n++
			return pages[min(n, len(pages))-1]
		}
	}
	for name, c := range map[string]struct {
		args       string
		answer     func(asked) string
		code, want string
		exit       int
	}{
		"a loop":               {"event list --all", calls(events(`[{"id":"1"}]`, `"a"`), events(`[{"id":"2"}]`, `"b"`), events(`[{"id":"3"}]`, `"a"`)), "paging_loop", "1 2 3", 11},
		"empty for ever":       {"event list --all", func(a asked) string { return strayCursor(a, events) }, "paging_cut", "", 11},
		"no way on":            {"widget list --all", calls(data("widgets", `{"nodes":[{"id":"1"}],"pageInfo":{"hasNextPage":true,"endCursor":null}}`)), "paging_cut", "1", 11},
		"a total too high":     {"job list --all", calls(data("jobs", `{"rows":[{"id":"1"}],"page":{"total":9}}`), data("jobs", `{"rows":[],"page":{"total":9}}`)), "paging_cut", "1", 11},
		"a total that shrinks": {"job list --all", calls(data("jobs", `{"rows":[{"id":"1"}],"page":{"total":3}}`), data("jobs", `{"rows":[{"id":"2"}],"page":{"total":2}}`)), "paging_cut", "1 2", 11},
		"the last page again":  {"job list --all", calls(jobs(3, "1", "2"), jobs(3, "3", "4"), jobs(3, "3", "4")), "paging_loop", "1 2 3 4", 11},
		"equal, not past it":   {"job list --all", calls(jobs(6, "1", "1"), jobs(6, "1", "1"), jobs(6, "1", "1")), "", "1 1 1 1 1 1", 0},
		"the page before":      {"job list --all", calls(jobs(3, "1"), jobs(3, "1"), jobs(3, "1")), "paging_loop", "1", 11},
		"past it, not equal":   {"job list --all", calls(jobs(3, "1", "2"), jobs(3, "3", "4"), jobs(3, "5"), jobs(3)), "", "1 2 3 4 5", 0},
		"numbers, again":       {"report list --all", calls(reports(0, "1"), reports(0, "2"), reports(0, "2")), "paging_loop", "1 2", 11},
		"numbers, equal":       {"report list --all", calls(reports(3, "1", "1"), reports(3, "1", "1"), reports(3, "1", "1")), "", "1 1 1 1 1 1", 0},
		"an empty page":        {"event list --all", calls(events(`[]`, `"a"`), events(`[{"id":"1"}]`, `null`)), "", "1", 0},
		"a null list":          {"event list --all", calls(events(`null`, `null`)), "api_error", "", 1},
		"a partial page":       {"event list --all", calls(events(`[{"id":"1"}]`, `"a"`), `{"data":{"events":{"items":[null],"next":"b"}},"errors":[{"message":"bad row","extensions":{"code":"ROW"}}]}`, events(`[{"id":"3"}]`, `null`)), "ROW", "1 null 3", 11},
		"a failing page":       {"event list --all", calls(events(`[{"id":"1"}]`, `"a"`), `{"data":null,"errors":[{"message":"gone","extensions":{"code":"x.NOT_FOUND"}}]}`), "x.NOT_FOUND", "1", 11},
		"items are no list":    {"event list --all", calls(events(`{"id":"1"}`, `null`)), "api_error", "", 1},
		"a cursor object":      {"event list --all", calls(events(`[]`, `{"a":1}`)), "api_error", "", 1},
		"more than one run":    {"job list --all", shop{10001, 500}.answer, "paging_capped", "10000 items", 11},
		"just enough":          {"job list --all", shop{10000, 500}.answer, "", "10000 items", 0},
		"cursors, capped":      {"event list --all", shop{10001, 500}.answer, "paging_capped", "10000 items", 11},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := &session{t: t, answer: c.answer}
			code := s.run(append(strings.Fields(c.args), "--select=id")...)
			got := strings.NewReplacer(`{"id":"`, "", `"}`, "", "\n", " ").Replace(strings.TrimSpace(s.stdout.String()))
			if strings.HasSuffix(c.want, "items") {
				got = fmt.Sprint(strings.Count(s.stdout.String(), "\n"), " items")
			}
			if code != c.exit || got != c.want {
				t.Errorf("exit %d, printed %q; want %d, %q (%s)", code, got, c.exit, c.want, s.stderr.String())
			}
			if c.exit != 0 && s.failure().Code != c.code {
				t.Errorf("code %q, want %q", s.failure().Code, c.code)
			}
		})
	}
}

// Rows are checked against the generated type page by page, and a Go column
// gets each as that type.
func TestPagesAreTyped(t *testing.T) {
	t.Parallel()
	page := func(rows, next string) string { return data("events", `{"items":[`+rows+`],"next":`+next+`}`) }
	const good = `{"id":"1","kind":"CREATED","at":"2026-01-10T11:00:00Z"}`
	s := &session{t: t, answer: func(a asked) string {
		if strings.Contains(jsonText(a.Variables), `"after":"c"`) {
			return page(`{"id":"2","kind":null,"at":"x"}`, "null")
		}
		return page(good, `"c"`)
	}}
	code := s.run("event", "list", "--all", "--workspace", "w")
	if code != 11 || s.stdout.String() != good+"\n" || !strings.Contains(s.failure().Message, "data.items[0].kind is null") {
		t.Errorf("exit %d, printed %q, %s", code, s.stdout.String(), s.stderr.String())
	}
}

// strayCursor always has another cursor and never an item.
func strayCursor(a asked, events func(items, next string) string) string {
	if a.field() == "workspace" {
		return ""
	}
	page, _ := a.Variables["page"].(map[string]any)
	after, _ := page["after"].(string)
	return events(`[]`, `"`+after+`x"`)
}

// An answer that is the list itself, with no count beside it, is followed by
// its rows: until a page has none.
func TestPagesOfABareList(t *testing.T) {
	t.Parallel()
	type vars struct {
		Limit  *int `json:"limit,omitzero"`
		Offset *int `json:"offset,omitzero"`
	}
	op := &commands.Operation[vars, []int]{
		Command: "nums", Field: "nums", Kind: commands.KindQuery, Document: "query($limit: Int, $offset: Int) { nums(limit: $limit, offset: $offset) }",
	}
	for args, want := range map[string]string{"--all": "[1,2,3,4,5]", "--limit 4": "[1,2,3,4]", "": "[1,2,3]"} {
		var out, errs strings.Builder
		root := &cobra.Command{Use: "acme"}
		app, err := commands.New(root, commands.Settings{Name: "acme"}, commands.Options{
			Stdout: &out, Stderr: &errs, Terminal: &commands.Terminal{},
			Send: func(_ context.Context, _ *cobra.Command, req commands.Request) (*commands.Response, error) {
				var v vars
				if err := json.Unmarshal(req.Variables, &v); err != nil {
					return nil, err
				}
				all, at := []string{"1", "2", "3", "4", "5"}, 0
				if v.Offset != nil {
					at = min(*v.Offset, len(all))
				}
				return &commands.Response{Status: 200, Data: json.RawMessage(`{"nums":[` + strings.Join(all[at:min(at+3, len(all))], ",") + "]}")}, nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		cmd := &cobra.Command{Use: "nums", Args: commands.Words(0)}
		limit, all := commands.LimitFlag(cmd, app, ""), commands.AllFlag(cmd, app)
		o := app.Output(cmd, commands.OutputSpec{Formats: []commands.Format{commands.JSON}})
		app.Run(cmd, func(c *commands.Ctx, _ []string) error {
			return commands.Pages(c, o, op, vars{}, commands.OffsetPages{LimitVar: "limit", OffsetVar: "offset", PageSize: 3, MaxItems: 100}, commands.PageRequest{Limit: limit, All: all})
		})
		if err := app.Add(cmd); err != nil {
			t.Fatal(err)
		}
		if code := app.Execute(append(strings.Fields("nums --jq ."), strings.Fields(args)...)); code != 0 || out.String() != want+"\n" {
			t.Errorf("nums %s: exit %d, printed %q, want %s: %s", args, code, out.String(), want, errs.String())
		}
	}
}

// A page size no page can have is refused on a single request too.
func TestPageSizeOfOneRequest(t *testing.T) {
	t.Parallel()
	for _, line := range []string{"widget list --first 0", "widget list --first=-2 --dry-run", "report list --page-size 0"} {
		s := &session{t: t}
		if code := s.run(strings.Fields(line)...); code != 2 || len(s.sent()) > 0 {
			t.Errorf("%s: exit %d, %d requests: %s", line, code, len(s.sent()), s.stderr.String())
		}
	}
}
