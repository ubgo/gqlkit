package commands

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// echoSentinel stands for a value a person gives (a pasted token): it must
// never come back in an error. It has no command name's shape (capitals,
// an underscore), so not even a message that names a mistyped command
// repeats it.
const echoSentinel = "Zq9Sentinel_x"

// B14: a usage error repeated part of the command line: --jq quoted the
// whole expression, and its errors quoted the answer's values. Every
// usage error below holds the sentinel in an argument (or in the answer a
// --jq reads), and none may repeat it. The documented exceptions, a format
// name (-o) and a file name (--file, @file), are not swept.
func TestUsageErrorsNeverRepeatAValue(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.fake.on("order", `{"id":"o_1","number":"#1","status":"PAID","total":1,"customer":{"id":"c_1","email":"a@example.com","name":"`+echoSentinel+`"},"createdAt":"2026-12-19T09:00:00Z"}`)
	e.fake.on("orders", `{"edges":[],"pageInfo":{"hasNextPage":false,"endCursor":null}}`)
	s := echoSentinel
	for _, args := range [][]string{
		// --jq: parse and compile errors (run errors: below).
		{"order", "get", "o_1", "--jq", ".[" + s},
		{"order", "get", "o_1", "--jq", ". " + s},
		{"order", "get", "o_1", "--jq", s},
		{"order", "get", "o_1", "--jq", "$" + s},
		{"api", "graphql", "--query", "{ order(id: 1) { id } }", "--jq", ". " + s},
		// --select that does not parse.
		{"order", "get", "o_1", "--select", "id " + s + " {"},
		{"order", "get", "o_1", "--select", "id { " + s + `: "x" }`},
		// Values of the wrong kind.
		{"order", "list", "--status", s},
		{"order", "list", "--first", s},
		{"order", "list", "--limit", s},
		{"product", "list", "--offset", s},
		{"product", "create", "--title", "a", "--price-cents", s},
		{"var", "set", "-e", "dev", "--key", "K", "--value", "v", "--secret=" + s},
		{"product", "create", "--input-json", `{"title":` + s + `}`},
		{"api", "graphql", "--query", "{ me { id } }", "--var", s},
		// Words where a command goes, and extra words.
		{s},
		{"order", s},
		{"help", s},
		{"help", "order", s},
		{"completion", s},
		{"api", s},
		{"describe", s},
		{"describe", "--json", s},
		{"describe", "--llms", s},
		{"order", "get", "o_1", s},
		{"key", "current", s},
	} {
		r := e.run("", args...)
		if r.code != commandspec.ExitUsage {
			t.Errorf("%v: exit %d, want %d: %s", args, r.code, commandspec.ExitUsage, r.stderr)
			continue
		}
		if strings.Contains(r.stdout+r.stderr, s) {
			t.Errorf("%v: the value is repeated: %s", args, r.stderr)
		}
	}
	// A --jq that fails over every answer the document can have is refused
	// before it is sent (exit 2); one only the answer tells comes once the
	// request was answered: exit 12 output_failed (B1). The same rule.
	for _, tc := range []struct {
		jq   string
		exit int
	}{
		{`"` + s + `" | error`, commandspec.ExitUsage},
		{`.customer.name | keys`, commandspec.ExitUsage},
		{`{(.customer.name): 1} | .` + s + `.a | keys`, commandspec.ExitOutputFailed},
		{`.customer.name | tonumber`, commandspec.ExitOutputFailed},
		{`if .customer.name then "` + s + `" | error else 1 end`, commandspec.ExitOutputFailed},
	} {
		r := e.run("", "order", "get", "o_1", "--jq", tc.jq)
		if r.code != tc.exit || strings.Contains(r.stdout+r.stderr, s) {
			t.Errorf("--jq %s: exit %d, want %d, the value not repeated: %s", tc.jq, r.code, tc.exit, r.stderr)
		}
	}
}

// B14: an unknown command's message did not say which word was unknown.
// A word with a command name's shape is named back (agents.md: a command
// name may be); the sweep above checks that any other word is not.
func TestUnknownCommandNamesTheWord(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	for _, args := range [][]string{{"ordr"}, {"order", "lst"}, {"help", "ordr"}, {"help", "order", "lst"}, {"completion", "bsh"}, {"describe", "ordr"}} {
		r := e.run("", args...)
		word := args[len(args)-1]
		if r.code != commandspec.ExitUsage {
			t.Errorf("%v: exit %d", args, r.code)
			continue
		}
		if el := r.errLine(t); !strings.Contains(el.Message, `"`+word+`"`) {
			t.Errorf("%v: the message does not name %q: %s", args, word, el.Message)
		}
	}
}
