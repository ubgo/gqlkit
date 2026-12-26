package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/paging/pagingrun"
	"github.com/ubgo/gqlkit/gqlkit-commands/example/fake"
)

// pages answers a list of total rows, at most most of them a page.
func pages(total, most int) map[string]func(map[string]any) string {
	return map[string]func(map[string]any) string{"projects": func(vars map[string]any) string {
		list, _ := vars["list"].(map[string]any)
		offset, _ := list["offset"].(float64)
		rows := []map[string]string{}
		for i := int(offset); i < total && len(rows) < most; i++ {
			rows = append(rows, map[string]string{"id": fmt.Sprint(i)})
		}
		b, _ := json.Marshal(map[string]any{"data": map[string]any{"projects": map[string]any{"rows": rows, "page": map[string]int{"offset": int(offset), "limit": most, "total": total}}}})
		return string(b)
	}}
}

func TestPaging(t *testing.T) {
	for _, c := range []struct{ total, most, sent int }{{0, 2, 1}, {1, 2, 1}, {2, 2, 1}, {5, 2, 3}, {3, 1, 3}} {
		s := fake.New(t, pages(c.total, c.most))
		r := s.Run(run, false, "", "projects", "list", "--all", "--list-json", `{"search":"x"}`)
		// The body of every page, one after the other, as the server sent it.
		want := ""
		for _, request := range s.Requests {
			want += pages(c.total, c.most)["projects"](request.Variables)
		}
		var rows []struct{ ID string }
		for dec := json.NewDecoder(strings.NewReader(r.Out)); dec.More(); {
			var page struct {
				Data struct {
					Projects struct{ Rows []struct{ ID string } }
				}
			}
			if err := dec.Decode(&page); err != nil {
				t.Fatal(err)
			}
			rows = append(rows, page.Data.Projects.Rows...)
		}
		if r.Out != want || r.Code != 0 || len(rows) != c.total || len(s.Requests) != c.sent {
			t.Errorf("%+v: exit %d, %d rows, %d requests: %s", c, r.Code, len(rows), len(s.Requests), r.Err)
		}
		for i, row := range rows {
			if row.ID != fmt.Sprint(i) {
				t.Errorf("%+v: row %d is %s", c, i, row.ID)
			}
		}
		if list := s.Requests[0].Variables["list"].(map[string]any); list["search"] != "x" || list["limit"] != 2.0 {
			t.Errorf("%+v: sent %v", c, list)
		}
	}
	s := fake.New(t, pages(5, 2))
	if r := s.Run(run, false, "", "projects", "list"); r.Code != 0 || len(s.Requests) != 1 || len(s.Requests[0].Variables) != 0 {
		t.Errorf("one page: exit %d, %v", r.Code, s.Requests)
	}
	if r := s.Run(run, false, "", "projects", "list", "--all", "--list-json", `{"limit":1}`); r.Code != 2 || len(s.Requests) != 1 {
		t.Errorf("--all with a limit: exit %d", r.Code)
	}
	// Rows that vanish while the list is read end the command, not the list.
	s = fake.New(t, map[string]func(map[string]any) string{"projects": fake.Data(`{"projects":{"rows":[],"page":{"offset":0,"limit":2,"total":3}}}`)})
	if r := s.Run(run, false, "", "projects", "list", "--all"); r.Code != 1 || !strings.HasPrefix(r.Out, `{"data":{"projects":`) {
		t.Errorf("a list that shrank: exit %d %q", r.Code, r.Out)
	}
}

// TestNoTotal: without the server's total --all cannot know that it has every
// row, so it is an error, not a short list.
func TestNoTotal(t *testing.T) {
	for _, page := range []string{`{"offset":0,"limit":2,"total":null}`, `null`} {
		s := fake.New(t, map[string]func(map[string]any) string{"projects": fake.Data(`{"projects":{"rows":[{"id":"1"},{"id":"2"}],"page":` + page + `}}`)})
		if r := s.Run(run, false, "", "projects", "list", "--all"); r.Code != 1 || !strings.HasPrefix(r.Out, `{"data":{"projects":`) {
			t.Errorf("page %s: exit %d %q", page, r.Code, r.Out)
		}
	}
}

// TestTotalContradictsRows: a total below the rows that came is a server that
// does not count, or a list that changed: no short list, in either case.
func TestTotalContradictsRows(t *testing.T) {
	for _, total := range []string{"0", "-1", "1"} {
		s := fake.New(t, map[string]func(map[string]any) string{"projects": fake.Data(`{"projects":{"rows":[{"id":"1"},{"id":"2"}],"page":{"offset":0,"limit":2,"total":` + total + `}}}`)})
		if r := s.Run(run, false, "", "projects", "list", "--all"); r.Code != 1 || !strings.HasPrefix(r.Out, `{"data":{"projects":`) {
			t.Errorf("total %s: exit %d %q", total, r.Code, r.Out)
		}
	}
}

// TestRequiredList (blind 2, 18): --all needs no list. Without --all the
// request goes out as it was typed: the server says what it needs.
func TestRequiredList(t *testing.T) {
	s := fake.New(t, map[string]func(map[string]any) string{"logs": pages(3, 2)["projects"]})
	s.Answers["logs"] = func(vars map[string]any) string {
		return strings.Replace(pages(3, 2)["projects"](vars), `"projects"`, `"logs"`, 1)
	}
	if r := s.Run(run, false, "", "logs", "list", "--all"); r.Code != 0 || strings.Count(r.Out, `"id"`) != 3 {
		t.Errorf("--all: exit %d %s %s", r.Code, r.Out, r.Err)
	}
	sent := len(s.Requests)
	if r := s.Run(run, false, "", "logs", "list"); r.Code != 0 || len(s.Requests) != sent+1 || len(s.Requests[sent].Variables) != 0 {
		t.Errorf("one page without the list: exit %d %s", r.Code, r.Err)
	}
	if r := s.Run(run, false, "", "logs", "list", "--list-json", "{}"); r.Code != 0 {
		t.Errorf("one page: exit %d %s", r.Code, r.Err)
	}
}

// TestShrinkingTotal (25): a row deleted between two pages moves the rest, so
// one is never read; the total says so even when the count fits.
func TestShrinkingTotal(t *testing.T) {
	page := 0
	s := fake.New(t, map[string]func(map[string]any) string{"projects": func(map[string]any) string {
		page++
		return []string{`{"data":{"projects":{"rows":[{"id":"1"},{"id":"2"}],"page":{"offset":0,"limit":2,"total":4}}}}`,
			`{"data":{"projects":{"rows":[{"id":"4"}],"page":{"offset":2,"limit":2,"total":3}}}}`}[page-1]
	}})
	if r := s.Run(run, false, "", "projects", "list", "--all"); r.Code != 1 || !strings.HasPrefix(r.Out, `{"data":{"projects":`) {
		t.Errorf("exit %d %q", r.Code, r.Out)
	}
}

// TestAllKeepsText (37): the rows of --all are printed as the server sent them.
func TestAllKeepsText(t *testing.T) {
	s := fake.New(t, map[string]func(map[string]any) string{"projects": fake.Data(`{"projects":{"rows":[{"id":"<a>&"}],"page":{"offset":0,"limit":2,"total":1}}}`)})
	if r := s.Run(run, false, "", "projects", "list", "--all"); !strings.Contains(r.Out, `"<a>&"`) {
		t.Errorf("%s", r.Out)
	}
}

// TestLaterPageFails: what came before the failed page is printed too, and on
// a terminal each page is indented.
func TestLaterPageFails(t *testing.T) {
	const first, second = `{"data":{"projects":{"rows":[{"id":"1"}],"page":{"offset":0,"limit":2,"total":2}}}}`, `{"errors":[{"message":"m"}]}`
	for _, terminal := range []bool{false, true} {
		page := 0
		s := fake.New(t, map[string]func(map[string]any) string{"projects": func(map[string]any) string {
			page++
			return []string{first, second}[page-1]
		}})
		want := first + second
		if terminal {
			want = ""
			for _, body := range []string{first, second} {
				var b bytes.Buffer
				_ = json.Indent(&b, []byte(body), "", "  ")
				want += b.String() + "\n"
			}
		}
		if r := s.Run(func(app *commands.App, args []string) int {
			app.IsTerminal = func(any) bool { return terminal }
			return run(app, args)
		}, false, "", "projects", "list", "--all"); r.Code != 1 || r.Out != want {
			t.Errorf("exit %d\n%s", r.Code, r.Out)
		}
	}
}

// TestTotalMessage (L3): an earlier total is named only when there was one.
func TestTotalMessage(t *testing.T) {
	s := fake.New(t, map[string]func(map[string]any) string{"projects": fake.Data(`{"projects":{"rows":[],"page":{"offset":0,"limit":2,"total":10}}}`)})
	if r := s.Run(run, false, "", "projects", "list", "--all"); r.Code != 1 || strings.Count(r.Err, "10") != 1 {
		t.Errorf("%s", r.Err)
	}
}

// TestTotalKind: a total that is no whole number is what the error names.
func TestTotalKind(t *testing.T) {
	for _, total := range []string{`"4"`, "4.5", "true", "[]", "1e300"} {
		s := fake.New(t, map[string]func(map[string]any) string{"projects": fake.Data(`{"projects":{"rows":[],"page":{"offset":0,"limit":2,"total":` + total + `}}}`)})
		if r := s.Run(run, false, "", "projects", "list", "--all"); r.Code != 1 || !strings.Contains(r.Err, "page.total") {
			t.Errorf("%s: %s", total, r.Err)
		}
	}
}

// TestListAsTyped: what --all leaves in the argument is sent as typed, and an
// offset or limit beside it is refused, null too.
func TestListAsTyped(t *testing.T) {
	s := fake.New(t, map[string]func(map[string]any) string{"projects": fake.Data(`{"projects":{"rows":[],"page":{"offset":0,"limit":2,"total":0}}}`)})
	list := map[string]any{"list": json.RawMessage(`{"search":"\ud800","n":1e400}`)}
	if err := pagingrun.First(commands.Request{Variables: list}, "list", "list-json", 2); err != nil {
		t.Fatal(err)
	}
	if text, err := commands.JSON(list["list"]); err != nil || string(text) != `{"search":"\ud800","n":1e400,"offset":0,"limit":2}` {
		t.Errorf("%v %s", err, text)
	}
	for _, text := range []string{`{"limit":null}`, `{"offset":null}`, `{"offset":0}`} {
		if r := s.Run(run, false, "", "projects", "list", "--all", "--list-json", text); r.Code != 2 || len(s.Requests) > 0 {
			t.Errorf("%s: exit %d, %d sent", text, r.Code, len(s.Requests))
		}
	}
}

// TestTotalOfFloat: a whole number is one however the server writes it.
func TestTotalOfFloat(t *testing.T) {
	for _, total := range []string{"2.0", "2e0", "0.2e1"} {
		s := fake.New(t, map[string]func(map[string]any) string{"projects": fake.Data(`{"projects":{"rows":[{"id":"1"},{"id":"2"}],"page":{"offset":0,"limit":2,"total":` + total + `}}}`)})
		if r := s.Run(run, false, "", "projects", "list", "--all"); r.Code != 0 || len(s.Requests) != 1 {
			t.Errorf("%s: exit %d %s", total, r.Code, r.Err)
		}
	}
}
