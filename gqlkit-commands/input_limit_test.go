package commands

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// endless is a stream that starts as start and goes on with x. It counts
// what is read, and ends at most, which no run should come near.
type endless struct {
	start      string
	read, most int
}

func (e *endless) Read(p []byte) (int, error) {
	if e.read >= e.most {
		return 0, io.EOF
	}
	n := 0
	for n < len(p) && n < 4096 {
		p[n] = 'x'
		if e.read+n < len(e.start) {
			p[n] = e.start[e.read+n]
		}
		n++
	}
	e.read += n
	return n, nil
}

// I72 (class guard): every input a run reads from stdin, a file or a
// prompt × a stream that does not end. It is refused with exit 2 once it
// passed the limit, nothing more is read, nothing is sent, and what was read
// is not repeated. An input of just the limit is taken.
func TestAnEndlessInputIsRefused(t *testing.T) {
	t.Parallel()
	const text, input = 6 << 10, 20 << 10
	l := decodeList(t, genListWith(t, `
scalar JSON
input In { name: String more: String }
type Query { ok: Int }
type Mutation { put(key: String, creds: JSON, body: String, spec: JSON, in: In): Int drop(id: String): Int }`, commandgen.Config{Scalars: map[string]string{"JSON": commandspec.ArgJSON}}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Field("put").Arg("key").Secret = true
		m.Field("put").Arg("creds").Secret = true
		m.Field("put").Arg("body").File = true
		m.Field("drop").Confirm = &commandspec.Confirm{Message: "Drop?"}
		m.Add(runCommand(map[string]*commandspec.CustomFlag{"key-stdin": {Type: commandspec.CustomFlagBool}}))
		return nil
	})))
	const doc = "mutation($s: JSON) { put(spec: $s) }"
	for _, tc := range []struct {
		name  string
		start string // what the input begins with; its end is for one that fits
		end   string
		limit int
		args  []string // FILE is a file that is as long
		asks  bool
	}{
		{"a secret", "", "", text, []string{"put", "--key-stdin"}, false},
		{"a secret JSON", `"`, `"`, input, []string{"put", "--creds-stdin"}, false},
		{"Ctx.ReadSecret", "", "", text, []string{"run", "--key-stdin"}, false},
		{"a file argument", "", "", input, []string{"put", "--body", "-"}, false},
		{"a JSON argument", `"`, `"`, input, []string{"put", "--spec", "-"}, false},
		{"an input object", `{"name":"`, `"}`, input, []string{"put", "--in-json", "-"}, false},
		{"a document", doc + " #", "", input, []string{"api", "graphql", "--file", "-"}, false},
		{"a variable", `"`, `"`, input, []string{"api", "graphql", "--query", doc, "--var-stdin", "s"}, false},
		{"a file", "", "", input, []string{"put", "--body", "FILE"}, false},
		{"a JSON file", `"`, `"`, input, []string{"put", "--spec", "@FILE"}, false},
		{"an object's file", `{"name":"`, `"}`, input, []string{"put", "--in-json", "FILE"}, false},
		{"a document's file", doc + " #", "", input, []string{"api", "graphql", "--file", "FILE"}, false},
		{"a secret prompt", "", "\n", text, []string{"run"}, true},
		{"a question", "", "\n", text, []string{"drop"}, true},
	} {
		for _, fits := range []bool{true, false} {
			fill := tc.limit - len(tc.start) - len(tc.end)
			content := tc.start + strings.Repeat("x", fill) + tc.end
			stream := &endless{start: tc.start, most: 1 << 20}
			var in io.Reader = stream
			if fits {
				in = strings.NewReader(content)
			} else {
				content += "x"
			}
			file := filepath.Join(t.TempDir(), "input")
			if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			args := make([]string, len(tc.args))
			for i, a := range tc.args {
				args[i] = strings.Replace(a, "FILE", file, 1)
			}
			s := &modelServer{}
			r := runModelApp(t, l, s, func(a *App) {
				a.limits = readLimits{text: text, input: input}
				a.Handle("run", func(c *Ctx) error {
					for range 2 { // the rest is not the next secret
						if _, err := c.ReadSecret("Key:", "key-stdin"); err != nil && !fits {
							_, err = c.ReadSecret("Key:", "key-stdin")
							return err
						} else if err != nil {
							return err
						}
						if tc.asks {
							break
						}
					}
					return nil
				})
			}, func(o *Options) { o.Stdin, o.Terminal = in, &Terminal{In: tc.asks, Err: true} }, args...)
			refused := r.code == commandspec.ExitUsage && strings.Contains(r.stderr, "at most") && len(s.requests) == 0
			if fits == refused {
				t.Errorf("%s, fits %v: exit %d %.300s", tc.name, fits, r.code, r.stderr)
			}
			if strings.Contains(r.stderr, "xxxx") {
				t.Errorf("%s: the input shows: %.300s", tc.name, r.stderr)
			}
			if most := 3*tc.limit + 8192; stream.read > most {
				t.Errorf("%s: read %d bytes, more than %d", tc.name, stream.read, most)
			}
		}
	}
}
