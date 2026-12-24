package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// H54: an answer with data and errors is exit 11, and its line said code
// "partial" even when the server had given a code, so a script could not
// tell a missing permission from a missing row. The code is the server's
// when there is one, by every way an answer comes and at every place the
// list says the code is; "partial" stands only where the server gave none.
func TestPartialAnswerKeepsTheServersCode(t *testing.T) {
	t.Parallel()
	list := noAnswerList(t)
	data := map[string]string{
		"item": `{"item":{"id":"i1"}}`, "total": `{"total":7}`, "drop": `{"drop":true}`, "items": `{"items":[{"id":"i1"}]}`, "page": `{"page":{"items":[{"id":"i1"}],"next":null}}`,
	}
	ways := []struct {
		field string
		args  []string
	}{
		{"item", []string{"item", "--id", "i1"}},
		{"item", []string{"item", "--id", "i1", "-o", "table"}},
		{"item", []string{"item", "--id", "i1", "--jq", ".id"}},
		{"total", []string{"total"}},
		{"drop", []string{"drop", "--id", "i1"}},
		{"items", []string{"items"}},
		{"page", []string{"page"}},
		{"page", []string{"page", "--all"}},
		{"page", []string{"page", "--all", "--jq", "length"}},
		{"total", []string{"api", "graphql", "--query", "{ total }"}},
		{"item", []string{"run", "print"}},
		{"page", []string{"run", "partial"}},
		{"total", []string{"run", "query"}},
	}
	for _, tc := range []struct {
		name string
		ext  map[string]any
		path string // List.Errors.CodePath
		want string
	}{
		{name: "code", ext: map[string]any{"code": "NOT_FOUND"}, want: "NOT_FOUND"},
		{name: "mapped code", ext: map[string]any{"code": "FORBIDDEN"}, want: "FORBIDDEN"},
		{name: "number", ext: map[string]any{"code": 403}, want: "403"},
		{name: "another place", ext: map[string]any{"code": "x", "kind": "GONE"}, path: ".extensions.kind", want: "GONE"},
		{name: "no code", want: commandspec.CodePartial},
		{name: "null code", ext: map[string]any{"code": nil}, want: commandspec.CodePartial},
		{name: "empty code", ext: map[string]any{"code": ""}, want: commandspec.CodePartial},
	} {
		for _, status := range []int{0, 200, 403} {
			for _, way := range ways {
				l := decodeList(t, list)
				l.Errors.Exact = map[string]int{"FORBIDDEN": commandspec.ExitForbidden}
				if tc.path != "" {
					l.Errors.CodePath = tc.path
				}
				b, err := json.Marshal(l)
				if err != nil {
					t.Fatal(err)
				}
				r := runNoAnswer(t, b, noAnswerWay{args: way.args}, func(context.Context, *cobra.Command, Request) (*Response, error) {
					return &Response{Status: status, Data: json.RawMessage(data[way.field]), Errors: []GraphQLError{{Message: "warn", Extensions: tc.ext}}}, nil
				})
				label := fmt.Sprintf("%v, %s, status %d", way.args, tc.name, status)
				if r.stderr == "" {
					t.Errorf("%s: no error, exit %d", label, r.code)
					continue
				}
				exit, code := commandspec.ExitPartial, tc.want
				if way.args[0] == "run" && way.args[1] == "query" {
					// c.Query of a query hands no data over: the failure the
					// code or the status means.
					if exit = commandspec.ExitAPIError; status == 403 || tc.want == "FORBIDDEN" {
						exit = commandspec.ExitForbidden
					}
					if code == commandspec.CodePartial {
						code = commandspec.ExitNames[exit]
					}
				}
				if line := r.errLine(t); r.code != exit || line.Code != code || line.Exit != r.code {
					t.Errorf("%s: exit %d code %q, want %d %q", label, r.code, line.Code, exit, code)
				}
				if r.stdout == "" && way.args[0] != "run" {
					t.Errorf("%s: the data is not printed", label)
				}
			}
		}
	}
}
