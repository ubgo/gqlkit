package commands

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// A Confirm.When that parses but fails when it runs (error(...), a
// type error) is the app's mistake, not the API's: every way to run the
// command (a terminal, --yes, a pipe, --dry-run) ends with code internal
// and nothing sent. One that does not parse fails generation
// (TestEveryExpressionAndGlobFailsGenerationWhenBroken). Blind test 3
// (D10): it ended as api_error, the dry run left the question out.
func TestConfirmWhenFailureIsInternal(t *testing.T) {
	t.Parallel()
	for _, when := range []string{`error("x")`, `(.id | explode) + 1`, `.id | tonumber`} {
		list := genListWith(t, `type Query { ping: Boolean } type Mutation { drop(id: ID!): Boolean! }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			m.Field("drop").Confirm = &commandspec.Confirm{When: when}
			return nil
		}))
		for _, args := range [][]string{{"drop", "--id", "d1"}, {"drop", "--id", "d1", "--yes"}, {"drop", "--id", "d1", "--dry-run"}} {
			e := newEnv(t, list)
			r := e.run("", args...)
			var line struct {
				Code string `json:"code"`
				Exit int    `json:"exit"`
			}
			if err := json.Unmarshal([]byte(lastErrLine(r.stderr)), &line); err != nil {
				t.Fatalf("%s %v: %v: %q", when, args, err, r.stderr)
			}
			if line.Code != commandspec.CodeInternal || r.code != commandspec.ExitAPIError || len(e.fake.requests()) > 0 {
				t.Errorf("When %s, %v: code %q exit %d, %d sent; want %s, exit %d, none sent: %s", when, args, line.Code, r.code, len(e.fake.requests()), commandspec.CodeInternal, commandspec.ExitAPIError, r.stderr)
			}
		}
	}
}

// lastErrLine is the last line of stderr: the JSON error line.
func lastErrLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}
