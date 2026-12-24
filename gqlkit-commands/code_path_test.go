package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestCodePathReadsTheWholeError (blind test 8, J64): Errors.CodePath is
// read over a GraphQL error as the server sent it, and an error body that
// is not GraphQL keeps its code whatever the path is. It walks every place
// a code can stand × the default path, the place's own, others and a path
// with `//` × the HTTP status × the ways an app sends; the exit code and
// the error line agree. The runner kept message, path and extensions of an
// error only, and put a plain body's code where the default path reads it.
// Every older test of CodePath used a path in extensions and a GraphQL
// error.
func TestCodePathReadsTheWholeError(t *testing.T) {
	t.Parallel()
	const plain = "a plain body"
	bodies := []struct{ place, body string }{
		{".extensions.code", `{"errors":[{"message":"gone","extensions":{"code":"todo.gone"}}]}`},
		{".extensions.reason", `{"errors":[{"message":"gone","extensions":{"reason":"todo.gone"}}]}`},
		{".extensions.gate.code", `{"errors":[{"message":"gone","extensions":{"gate":{"code":"todo.gone"}}}]}`},
		{".code", `{"errors":[{"message":"gone","code":"todo.gone"}]}`},
		{".code", `{"data":null,"errors":[{"message":"gone","locations":[{"line":1,"column":2}],"path":["item"],"code":"todo.gone"}]}`},
		{".error.type", `{"errors":[{"message":"gone","error":{"type":"todo.gone"}}]}`},
		{plain, `{"error":{"code":"todo.gone","message":"gone"}}`},
		{plain, `{"code":"todo.gone","message":"gone"}`},
	}
	places := []string{".extensions.code", ".extensions.reason", ".extensions.gate.code", ".code", ".error.type"}
	paths := map[string][]string{"": {".extensions.code"}, ".code // .extensions.code": {".code", ".extensions.code"}, ".extensions.reason // .code": {".extensions.reason", ".code"}}
	for _, p := range places {
		paths[p] = []string{p}
	}
	list := noAnswerList(t)
	for _, b := range bodies {
		t.Run(b.body, func(t *testing.T) {
			t.Parallel()
			for path, reads := range paths {
				for _, status := range []int{200, 400, 404, 500} {
					if b.place == plain && status == 200 {
						continue // no answer at all, whatever it holds
					}
					l := decodeList(t, list)
					l.Errors.Exact = map[string]int{"todo.gone": commandspec.ExitForbidden}
					if path != "" {
						l.Errors.CodePath = path
					}
					raw, err := json.Marshal(l)
					if err != nil {
						t.Fatal(err)
					}
					want := map[int]Error{
						200: {Code: commandspec.CodeAPIError, Exit: commandspec.ExitAPIError}, 400: {Code: commandspec.CodeAPIError, Exit: commandspec.ExitAPIError},
						404: {Code: commandspec.ExitNames[commandspec.ExitNotFound], Exit: commandspec.ExitNotFound}, 500: {Code: commandspec.ExitNames[commandspec.ExitUnavailable], Exit: commandspec.ExitUnavailable},
					}[status]
					found := b.place == plain
					for _, r := range reads {
						found = found || r == b.place
					}
					if found {
						want = Error{Code: "todo.gone", Exit: commandspec.ExitForbidden}
					}
					for way, send := range codeSenders(t, status, b.body) {
						if b.place == plain && way != "HTTPSender" {
							continue // the app's own to read
						}
						r := runNoAnswer(t, raw, noAnswerWay{args: []string{"item", "--id", "i1"}}, send)
						if line := r.errLine(t); r.code != want.Exit || line.Exit != r.code || line.Code != want.Code || line.Message != "gone" {
							t.Errorf("CodePath %q, status %d, %s: exit %d, line %+v; want exit %d, code %s", path, status, way, r.code, line, want.Exit, want.Code)
						}
					}
				}
			}
		})
	}
}

// codeSenders are the ways an app sends, each getting this answer.
func codeSenders(t *testing.T, status int, body string) map[string]Sender {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return map[string]Sender{
		"HTTPSender": HTTPSender(srv.URL, nil),
		"a Sender that decodes the body into a Response": func(context.Context, *cobra.Command, Request) (*Response, error) {
			resp := &Response{Status: status}
			return resp, json.Unmarshal([]byte(body), resp)
		},
		"a Sender that builds the error": func(context.Context, *cobra.Command, Request) (*Response, error) {
			var sent struct{ Errors []map[string]any }
			if err := json.Unmarshal([]byte(body), &sent); err != nil {
				return nil, err
			}
			resp := &Response{Status: status}
			for _, f := range sent.Errors {
				e := GraphQLError{Message: fmt.Sprint(f["message"]), Fields: f}
				e.Extensions, _ = f["extensions"].(map[string]any)
				resp.Errors = append(resp.Errors, e)
			}
			return resp, nil
		},
	}
}
