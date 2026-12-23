package commands

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// stdinSDL is one mutation with every kind of input that can read stdin:
// a secret argument (--key-stdin), a secret field of an input object
// (--password-stdin), a JSON argument (--settings -), the object's JSON
// (--input-json -), a file flag (--note -) and a positional file (BODY -).
const stdinSDL = `
scalar JSON
input Login { user: String password: String }
type Query { ping: Boolean }
type Mutation { put(key: String, settings: JSON, note: String, body: String, input: Login): Boolean! }
`

// stdinEnv is the app of stdinSDL.
func stdinEnv(t *testing.T) *env {
	t.Helper()
	cfg := commandgen.Config{Naming: commandgen.Naming{Command: commandgen.GroupVerb()}, Scalars: map[string]string{"JSON": commandspec.ArgJSON}}
	e := newEnv(t, genListWith(t, stdinSDL, cfg, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		return m.Edit("put", func(c *commandspec.Command) error {
			c.Arg("key").Secret = true
			c.Arg("input.password").Secret = true
			c.Arg("note").File = true
			c.Arg("body").File = true
			return m.Positional(c, "body")
		})
	})))
	e.fake.on("put", "true")
	return e
}

// TestTwoStdinReadersRefusedBeforeReading (B7): two inputs that read stdin
// in one run are exit 2 "both read stdin" whatever stdin holds, nothing is
// sent, and the message never quotes what stdin held. Every pair of
// readers is tried with stdin that is a secret, JSON, empty and broken
// JSON. The blind test got "--input-json takes JSON: invalid character
// 'p'" (the secret's first letter) when stdin held the password.
func TestTwoStdinReadersRefusedBeforeReading(t *testing.T) {
	t.Parallel()
	e := stdinEnv(t)
	readers := [][]string{
		{"--key-stdin"},
		{"--password-stdin"},
		{"--settings", "-"},
		{"--input-json", "-"},
		{"--note", "-"},
		{"-"}, // BODY
	}
	stdins := []string{"hunter2\n", `{"user":"alice"}`, "", "hunter2{"}
	for i := range readers {
		for j := i + 1; j < len(readers); j++ {
			args := append(append([]string{"put"}, readers[i]...), readers[j]...)
			var first string
			for _, in := range stdins {
				r := e.run(in, args...)
				el := r.errLine(t)
				if r.code != commandspec.ExitUsage || !strings.Contains(el.Message, "both read stdin") || len(e.fake.requests()) != 0 {
					t.Errorf("%q with stdin %q: exit %d sent %d: %s", args, in, r.code, len(e.fake.requests()), r.stderr)
				}
				if strings.Contains(r.stderr, "hunter2") || strings.Contains(r.stderr, "'h'") || strings.Contains(r.stderr, "alice") {
					t.Errorf("%q: stdin shows in the error: %s", args, r.stderr)
				}
				if first == "" {
					first = el.Message
				} else if el.Message != first {
					t.Errorf("%q: the message depends on stdin: %q, then %q", args, first, el.Message)
				}
			}
		}
	}
	// One reader alone still works.
	if r := e.run("hunter2\n", "put", "--key-stdin", "--dry-run"); r.code != 0 {
		t.Errorf("one reader: exit %d %s", r.code, r.stderr)
	}
}

// TestJSONErrorsNeverQuoteTheValue (B7): JSON that does not parse is
// exit 2 naming the flag and where it broke, never a character of the
// text: it may be a secret piped by mistake or a value from argv.
func TestJSONErrorsNeverQuoteTheValue(t *testing.T) {
	t.Parallel()
	e := stdinEnv(t)
	for _, c := range []struct {
		stdin string
		args  []string
	}{
		{"hunter2\n", []string{"put", "--input-json", "-"}},
		{"hunter2\n", []string{"put", "--settings", "-"}},
		{"", []string{"put", "--settings", "hunter2"}},
		{"", []string{"put", "--settings", `{"a":hunter2}`}},
		{`{"user":"alice"`, []string{"put", "--input-json", "-"}},
	} {
		r := e.run(c.stdin, append(c.args, "--dry-run")...)
		el := r.errLine(t)
		if r.code != commandspec.ExitUsage || !strings.Contains(el.Message, "takes JSON") {
			t.Errorf("%q: exit %d %s", c.args, r.code, r.stderr)
		}
		if strings.Contains(r.stderr, "hunter2") || strings.Contains(r.stderr, "'h'") || strings.Contains(r.stderr, "alice") || strings.Contains(r.stderr, "invalid character") {
			t.Errorf("%q: the error quotes the value: %s", c.args, r.stderr)
		}
	}
}
