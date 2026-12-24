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

// Findings of the second blind test of the rewrite about lists: P4, P5 and P13.

// pageServer answers a list with one page after the other, the last for ever.
func pageServer(field string, pages ...string) func(asked) string {
	n := 0
	return func(a asked) string {
		if a.Query == workspaceQuery {
			return ""
		}
		n++
		page := pages[min(n, len(pages))-1]
		if strings.HasPrefix(page, `{"data"`) || strings.HasPrefix(page, `{"errors"`) {
			return page
		}
		return data(field, page)
	}
}

// ids are the items a run printed, in any format that has them on one line each.
func idsOf(s *session) string {
	return strings.Join(strings.Fields(strings.NewReplacer(`{"id":"`, "", `"}`, "", `"`, "").Replace(s.stdout.String())), " ")
}

// lists are the lists of the sample app, one of each paging style.
var lists = []struct {
	command, field, page string
}{
	{"widget list", "widgets", `{"nodes":[ROWS],"pageInfo":{"hasNextPage":true,"endCursor":"cPAGE"}}`},
	{"event list", "events", `{"items":[ROWS],"next":"cPAGE"}`},
	{"job list", "jobs", `{"rows":[ROWS],"page":{"total":9}}`},
	{"report list", "reports", `{"rows":[ROWS],"totalPages":9}`},
}

func listPage(page string, n int, ids ...string) string {
	rows := make([]string, len(ids))
	for i, id := range ids {
		rows[i] = `{"id":"` + id + `"}`
	}
	return strings.NewReplacer("ROWS", strings.Join(rows, ","), "PAGE", fmt.Sprint(n)).Replace(page)
}

// P4: a server that ignores the page asked for sends the first one for ever. It
// was printed until the total was reached, with exit 0. Two equal rows in a page
// show that the rows do not tell the items apart, and then it is no proof.
func TestRegressionThePageBefore(t *testing.T) {
	t.Parallel()
	for _, l := range lists {
		for _, c := range []struct {
			flags string
			pages [][]string
			want  string
			exit  int
		}{
			{"--all", [][]string{{"1", "2"}, {"1", "2"}}, "1 2", 11},
			{"--limit 3", [][]string{{"1", "2"}, {"1", "2"}}, "1 2", 11},
			{"--limit 5", [][]string{{"1", "2"}, {"3", "4"}, {"3", "4"}}, "1 2 3 4", 11},
			{"--limit 2", [][]string{{"1", "2"}, {"1", "2"}}, "1 2", 0},
			{"--limit 6", [][]string{{"1", "1"}, {"1", "1"}, {"1", "1"}}, "1 1 1 1 1 1", 0},
			{"--limit 4", [][]string{{"1", "2"}, {"2", "1"}}, "1 2 2 1", 0},
			{"--limit 5", [][]string{{"1", "2", "3"}, {"1", "2"}}, map[bool]string{true: "1 2 3 1 2", false: "1 2 3"}[l.command == "report list"], map[bool]int{true: 0, false: 11}[l.command == "report list"]},
		} {
			var pages []string
			for i, ids := range c.pages {
				pages = append(pages, listPage(l.page, i, ids...))
			}
			// The cursor is a new one each time, as a server gives it that counts.
			n, next := 0, pageServer(l.field, pages...)
			s := &session{t: t, answer: func(a asked) string {
				n++
				return strings.Replace(next(a), fmt.Sprintf(`"c%d"`, len(pages)-1), fmt.Sprintf(`"n%d"`, n), 1)
			}}
			code := s.run(strings.Fields(l.command + " --select id " + c.flags)...)
			if code != c.exit || idsOf(s) != c.want || code == 11 && s.failure().Code != commands.CodePagingLoop {
				t.Errorf("%s %s, pages %v: exit %d, printed %q, want %d and %q: %s", l.command, c.flags, c.pages, code, idsOf(s), c.exit, c.want, s.stderr.String())
			}
		}
	}
}

// P5: a later page that fails lost what the pages before it gave, but in JSON.
// Every format prints it, and the error keeps its reason and says it is a part.
func TestRegressionALaterPageFails(t *testing.T) {
	t.Parallel()
	for _, l := range lists {
		first := listPage(l.page, 1, "1", "2")
		for reason, bad := range map[string]string{
			"no such luck":        `{"errors":[{"message":"no such luck","extensions":{"code":"x.NOT_FOUND"}}]}`,
			"HTTP 200, no JSON":   `<html>`,
			"has no field":        `{"data":{}}`,
			"must not be":         `{"data":{"` + l.field + `":null}}`,
			"is not what was ask": `{"data":{"` + l.field + `":7}}`,
		} {
			for _, out := range []string{"", "-o table --no-headers", "--jq .[].id", "-o yaml", "-o json"} {
				server := pageServer(l.field, first, bad)
				s := &session{t: t, answer: server}
				code := s.run(strings.Fields(l.command + " --all --select id " + out)...)
				if code == 2 && strings.HasPrefix(out, "-o") {
					continue // no such format there
				}
				printed := s.stdout.String()
				e := s.failure()
				if code != 11 || !strings.Contains(printed, "1") || !strings.Contains(printed, "2") || !strings.Contains(e.Message, "the list is a part: the run ended after 2 items") {
					t.Errorf("%s %s, %s: exit %d, printed %q: %s", l.command, out, reason, code, printed, s.stderr.String())
				}
				if reason == "no such luck" && (e.Code != "x.NOT_FOUND" || !strings.Contains(e.Message, reason)) {
					t.Errorf("%s: the reason is lost: %s", l.command, s.stderr.String())
				}
			}
			// The first page is a failure as any other command's.
			s := &session{t: t, answer: pageServer(l.field, bad)}
			if code := s.run(strings.Fields(l.command + " --all --select id")...); code == 11 || code == 0 || s.stdout.Len() > 0 || strings.Contains(s.stderr.String(), "a part") {
				t.Errorf("%s, a first page, %s: exit %d, printed %q: %s", l.command, reason, code, s.stdout.String(), s.stderr.String())
			}
		}
	}
}

// markList is a list whose end marks may be null by the schema.
type markList struct {
	Rows     []markRow `json:"rows"`
	PageInfo *struct {
		HasNextPage *bool   `json:"hasNextPage"`
		EndCursor   *string `json:"endCursor"`
	} `json:"pageInfo"`
	Info *struct {
		More  *bool   `json:"more"`
		Next  *string `json:"next"`
		Total *int    `json:"total"`
	} `json:"info"`
	Next *string `json:"next"`
}

type markRow struct {
	ID string `json:"id"`
}

type markVars struct {
	Limit *int    `json:"limit,omitzero"`
	At    *int    `json:"at,omitzero"`
	After *string `json:"after,omitzero"`
}

// P13: an end mark that is null by the schema's leave ended the list with exit
// 0. Only a cursor that is null, where nothing else could tell, is an end.
func TestRegressionANullEndMark(t *testing.T) {
	t.Parallel()
	const limit = "limit"
	for name, c := range map[string]struct {
		style commands.Pager
		marks string            // of a page that more pages follow
		later map[string]string // what the page after it has instead, and the code
	}{
		"offset": {commands.OffsetPages{LimitVar: limit, OffsetVar: "at", Items: "rows", Total: "info.total", PageSize: 2, MaxItems: 100}, `"info":{"more":null,"next":null,"total":4}`, map[string]string{
			`"info":{"more":true,"next":"x","total":null}`: commands.CodePagingCut, `"info":null`: commands.CodePagingCut, `"info":{"more":null,"next":null}`: commands.CodePagingCut, "": commands.CodePagingCut, `"info":{"more":null,"next":null,"total":4}`: "",
		}},
		"number": {commands.NumberPages{LimitVar: limit, PageVar: "at", Items: "rows", HasNext: "info.more", PageSize: 2, MaxItems: 100}, `"info":{"total":null,"next":null,"more":true}`, map[string]string{
			`"info":{"total":null,"next":null,"more":null}`: commands.CodePagingCut, `"info":null`: commands.CodePagingCut, `"info":{"total":null,"next":null}`: commands.CodePagingCut, "": commands.CodePagingCut, `"info":{"total":null,"next":null,"more":false}`: "",
		}},
		"number of a count": {commands.NumberPages{LimitVar: limit, PageVar: "at", Items: "rows", TotalPages: "info.total", PageSize: 2, MaxItems: 100}, `"info":{"more":null,"next":null,"total":2}`, map[string]string{
			`"info":{"more":true,"next":"x","total":null}`: commands.CodePagingCut, `"info":null`: commands.CodePagingCut, `"info":{"more":null,"next":null,"total":2}`: "",
		}},
		"relay": {commands.RelayPages{FirstVar: limit, AfterVar: "after", Items: "rows", PageSize: 2, MaxItems: 100}, `"pageInfo":{"hasNextPage":true,"endCursor":"a"}`, map[string]string{
			`"pageInfo":null`: commands.CodePagingCut, `"pageInfo":{"hasNextPage":null,"endCursor":null}`: commands.CodePagingCut, `"pageInfo":{"endCursor":null}`: commands.CodePagingCut,
			`"pageInfo":{"hasNextPage":true,"endCursor":null}`: commands.CodePagingCut, `"pageInfo":{"hasNextPage":false,"endCursor":null}`: "", "": commands.CodePagingCut,
		}},
		"cursor in an object": {commands.CursorPages{LimitVar: limit, CursorVar: "after", Items: "rows", Next: "info.next", PageSize: 2, MaxItems: 100}, `"info":{"total":null,"more":null,"next":"a"}`, map[string]string{
			`"info":null`: commands.CodePagingCut, `"info":{"total":null,"more":null}`: commands.CodePagingCut, "": commands.CodePagingCut, `"info":{"total":null,"more":null,"next":null}`: "", `"info":{"total":null,"more":null,"next":""}`: "",
		}},
		"cursor": {commands.CursorPages{LimitVar: limit, CursorVar: "after", Items: "rows", Next: "next", PageSize: 2, MaxItems: 100}, `"next":"a"`, map[string]string{
			`"next":null`: "", `"next":""`: "", "": commands.CodePagingCut,
		}},
	} {
		for later, code := range c.later {
			var out, errs strings.Builder
			sent, others := 0, ""
			for _, field := range []string{"pageInfo", "info", "next"} { // which the style does not read
				if !strings.HasPrefix(c.marks, `"`+field+`"`) {
					others += `,"` + field + `":null`
				}
			}
			if later != "" {
				later = "," + later
			}
			app, err := commands.New(&cobra.Command{Use: "acme"}, commands.Settings{Name: "acme"}, commands.Options{
				Stdout: &out, Stderr: &errs, Terminal: &commands.Terminal{},
				Send: func(context.Context, *cobra.Command, commands.Request) (*commands.Response, error) {
					page := `{"rows":[]` + others + later + `}`
					switch sent++; sent {
					case 1:
						page = `{"rows":[{"id":"1"},{"id":"2"}]` + others + `,` + c.marks + `}`
					case 2:
						page = `{"rows":[{"id":"3"},{"id":"4"}]` + others + later + `}`
					}
					return &commands.Response{Status: 200, Data: json.RawMessage(`{"marks":` + page + `}`)}, nil
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			op := &commands.Operation[markVars, markList]{Command: "marks", Field: "marks", Kind: commands.KindQuery, Document: "query($limit: Int, $at: Int, $after: String) { marks(limit: $limit, at: $at, after: $after) { rows { id } pageInfo { hasNextPage endCursor } info { more next total } next } }"}
			cmd := &cobra.Command{Use: "marks", Args: commands.Words(0)}
			most, all := commands.LimitFlag(cmd, app, ""), commands.AllFlag(cmd, app)
			o := app.Output(cmd, commands.OutputSpec{Formats: []commands.Format{commands.JSON}})
			app.Run(cmd, func(ctx *commands.Ctx, _ []string) error {
				return commands.Pages(ctx, o, op, markVars{}, c.style, commands.PageRequest{Limit: most, All: all})
			})
			if err := app.Add(cmd); err != nil {
				t.Fatal(err)
			}
			exit := app.Execute([]string{"marks", "--all", "--jq", "[.[].id] | join(\" \")"})
			if out.String() != "\"1 2 3 4\"\n" || (code == "") != (exit == 0) || code != "" && (exit != 11 || !strings.Contains(errs.String(), `"code":"`+code+`"`)) {
				t.Errorf("%s, then %s: exit %d, printed %s, want all four and %q: %s", name, later, exit, out.String(), code, errs.String())
			}
		}
	}
}
