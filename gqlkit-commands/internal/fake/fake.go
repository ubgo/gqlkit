// Package fake is the GraphQL server and the terminal of the examples'
// tests: it answers by root field and keeps what it was asked.
package fake

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit/pkg/graphqlclient"
)

// Request is one request the server got.
type Request struct {
	Query     string
	Variables map[string]any
}

// Server answers each root field with a function of the variables that
// returns the whole response body.
type Server struct {
	Answers  map[string]func(vars map[string]any) string
	Requests []Request
	url      string
}

var rootField = regexp.MustCompile(`\{\s*(\w+)`)

// New starts a server for the test.
func New(t *testing.T, answers map[string]func(vars map[string]any) string) *Server {
	s := &Server{Answers: answers}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q Request
		_ = json.NewDecoder(r.Body).Decode(&q)
		s.Requests = append(s.Requests, q)
		answer := s.Answers[rootField.FindStringSubmatch(q.Query)[1]]
		if answer == nil {
			http.Error(w, "<html>nothing here</html>", http.StatusBadGateway)
			return
		}
		_, _ = io.WriteString(w, answer(q.Variables))
	}))
	t.Cleanup(srv.Close)
	s.url = srv.URL
	return s
}

// Data is an answer with this data, whatever the variables.
func Data(json string) func(map[string]any) string {
	return func(map[string]any) string { return `{"data":` + json + `}` }
}

// Result is what one run printed and its exit code.
type Result struct {
	Code     int
	Out, Err string
}

// Run runs a command line against the server. terminal says that a person
// sits there and types stdin.
func (s *Server) Run(run func(app *commands.App, args []string) int, terminal bool, stdin string, args ...string) Result {
	var out, errOut bytes.Buffer
	app := &commands.App{
		Client:     func(*cobra.Command) (*graphqlclient.Client, error) { return graphqlclient.NewClient(s.url), nil },
		ExitCodes:  map[string]int{"not_found": 5},
		Stdin:      strings.NewReader(stdin),
		Stdout:     &out,
		Stderr:     &errOut,
		IsTerminal: func(stream any) bool { return terminal && stream != any(&out) },
	}
	code := run(app, args)
	return Result{Code: code, Out: out.String(), Err: errOut.String()}
}
