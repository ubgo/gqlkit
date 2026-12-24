package commands

import (
	"fmt"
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
				refusedUnsent(t, e, r, "both read stdin", fmt.Sprintf("%q with stdin %q", args, in))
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

// TestOneArgumentReadsStdinOnce (blind test 8, J46): "-" given twice to one
// list is exit 2 before stdin is read, as two arguments that name it are;
// each list that reads files or JSON × as flags, words or both, with commas
// or without, needed or not. One "-" among other items is read.
func TestOneArgumentReadsStdinOnce(t *testing.T) {
	t.Parallel()
	const sdl = `
scalar JSON
input I { n: Int }
type Query { ping: Boolean }
type Mutation { files(v: [String!]!, note: String): Boolean  objects(v: [I!]!, note: String): Boolean  data(v: [JSON], note: String): Boolean }
`
	for _, comma := range []string{commandspec.CommaNone, commandspec.CommaAll} {
		for _, field := range []string{"files", "objects", "data"} {
			for _, word := range []bool{false, true} {
				e := newEnv(t, genListWith(t, sdl, commandgen.Config{Scalars: map[string]string{"JSON": commandspec.ArgJSON}}, hook(func(m *commandgen.Model) error {
					m.App.Name = "acme"
					m.Flags.Lists.Comma = comma
					for _, c := range m.Commands {
						if err := m.Rename(c.Field, c.Field); err != nil {
							return err
						}
						if a := c.Arg("note"); a != nil {
							a.File = true
						}
					}
					m.Field("files").Arg("v").File = true
					if word {
						return m.Positional(m.Field(field), "v...")
					}
					return nil
				})))
				e.fake.on(field, "true")
				give := func(items ...string) []string {
					args := []string{field}
					for _, it := range items {
						if !word {
							args = append(args, "--v")
						}
						args = append(args, it)
					}
					return args
				}
				refused := [][]string{give("-", "-"), give("-", `{"n":2}`, "-"), append(give("-"), "--note", "-")}
				if comma == commandspec.CommaAll && field == "files" {
					refused = append(refused, append(give("a.txt,-"), "--note", "-"))
					if !word { // as a word pflag reads "-,-" as a short flag
						refused = append(refused, give("-,-"))
					}
				}
				for _, args := range refused {
					r := e.run(`{"n":1}`, args...)
					refusedUnsent(t, e, r, "stdin", fmt.Sprintf("comma %s, %q", comma, args))
				}
				if r := e.run(`{"n":1}`, give("-")...); r.code != 0 || len(e.fake.requests()) != 1 {
					t.Errorf("comma %s, %q: exit %d: %s", comma, give("-"), r.code, r.stderr)
				}
			}
		}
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

// refusedUnsent fails unless r is a usage error saying want and nothing
// was sent.
func refusedUnsent(t *testing.T, e *env, r result, want, what string) {
	t.Helper()
	if n := len(e.fake.requests()); r.code != commandspec.ExitUsage || !strings.Contains(r.stderr, want) || n != 0 {
		t.Errorf("%s: exit %d, %d sent: %s", what, r.code, n, r.stderr)
	}
}
