package commands

import (
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// leakSDL has an answer field of every shape: strings, a number inside a
// string, a number, a secret, a nested object and a list.
const leakSDL = `
type Inner { s: String! }
type Thing { id: ID! s: String! num: String! n: Int! token: String! inner: Inner! list: [String!]! }
type Query { thing(id: ID!): Thing! things: [Thing!]! }
type Mutation { touch(id: ID!): Thing! }
`

// The sentinels: every value of the answer holds one of them, so an error
// line that repeats any value shows it.
const (
	leakWord   = "zq-sent"
	leakNumber = "7319573"
	leakThing  = `{"id":"zq-sent-id","s":"zq-sent-s","num":"73195731","n":73195732,"token":"zq-sent-token","inner":{"s":"zq-sent-inner"},"list":["zq-sent-item","73195733"]}`
)

// leakFormats are a format of every kind, each set to fail on this answer
// at run time in a way that could quote a value: a lines path over a
// string, template actions over a string, key-value keys no style can
// write, a table column over a string and a Go renderer whose own error
// quotes the answer.
var leakFormats = map[string]*commandspec.Format{
	"linedeep": {Kind: commandspec.FormatLines, Path: ".s.y"},
	"linelist": {Kind: commandspec.FormatLines, Path: ".list.y"},
	"tfield":   {Kind: commandspec.FormatTemplate, Text: "{{.s.y}}\n"},
	"trange":   {Kind: commandspec.FormatTemplate, Text: "{{range .s}}{{.}}{{end}}\n"},
	"tindex":   {Kind: commandspec.FormatTemplate, Text: "{{index .s 1}}{{index .list 9}}\n"},
	"tslice":   {Kind: commandspec.FormatTemplate, Text: "{{slice .s 99}}\n"},
	"tcmp":     {Kind: commandspec.FormatTemplate, Text: "{{if lt .s .n}}x{{end}}\n"},
	"kvshell":  {Kind: commandspec.FormatKeyValue, Key: "s", Value: "token", Style: commandspec.KVShell},
	"kvdotenv": {Kind: commandspec.FormatKeyValue, Key: "num", Value: "s"},
	"kvplain":  {Kind: commandspec.FormatKeyValue, Key: "id", Value: `.s + "\n"`, Style: commandspec.KVPlain},
	"kvdeep":   {Kind: commandspec.FormatKeyValue, Key: ".s.y", Value: "s"},
	"tcol":     {Kind: commandspec.FormatTable, Columns: []commandspec.Column{{Title: "X", Path: ".s.y"}}},
	"gobad":    {Kind: commandspec.FormatGo},
}

// leakJQ are --jq expressions that fail at run time over this answer, each
// in a way gojq words with the value it stopped at.
var leakJQ = []string{
	".s | tonumber", ".num | tonumber | error", ".s | keys", ".s + 1", ".n / 0", ".n % 0", "error(.s)", "error(.inner)",
	".s[0]", ".s.y", ".list | .[.s]", "{(.n): 1}", ".s | fromjson", ".s | @base64d", ".s | split(.n)", ".s | test(.n)",
	".inner | implode", ".s | .[]", ".n | ascii_downcase", ".s | halt_error", ".s | ltrimstr(.n) | tonumber", ".list[] | tonumber",
	".s * 1e12", ".list | join(.inner)", ".s | getpath([.n])", ".inner | has(.n)", ".list | .[.n]", ".s | splits(.n)",
	".list | first(.[] | error)", ".inner.s | strptime(.)", ".s | @sh \"\\(.inner)\"", ".list | @csv", ".inner | @tsv",
	".list | flatten(-1)", ".s | ascii", ".s | tojson | fromjson | .x", ".n | tostring | .[.inner]", ".list | .[1] | tonumber | . / 0",
}

func leakList(t *testing.T) []byte {
	t.Helper()
	return genListWith(t, leakSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Output.Formats = leakFormats
		m.Secrets.Fields = []string{"Thing.token"}
		m.Add(&commandspec.Command{Name: "show", Kind: commandspec.KindCustom, Summary: "Print a value", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		m.Add(&commandspec.Command{Name: "fetch", Kind: commandspec.KindCustom, Summary: "Print a call's answer", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		return nil
	}))
}

// TestNoAnswerValueInAnError (C2): no error line repeats a value of the
// answer. A sentinel sits in every answer field (strings, a number inside
// a string, a number, a secret, a nested object, list items); each is
// driven through every output error path: every format kind set to fail
// at run time, and --jq expressions that fail at run time in every way
// gojq quotes a value, for generated commands (a query, a list, a
// mutation), api graphql and a custom command's c.Print of a raw value and
// of a call's *Result, with and without --show-secrets. stderr never holds
// a sentinel.
func TestNoAnswerValueInAnError(t *testing.T) {
	matrix(t)
	t.Parallel()
	list := leakList(t)
	commands := [][]string{
		{"thing", "--id", "x"}, {"things"}, {"touch", "--id", "x"},
		{"api", "graphql", "--query", `{ thing(id: "x") { id s num n token inner { s } list } }`},
		{"show"}, {"fetch"},
	}
	formats := []string{""}
	for f := range leakFormats {
		formats = append(formats, f)
	}
	jqs := append([]string{""}, leakJQ...)
	runs, failed := 0, 0
	for _, show := range []bool{false, true} {
		for _, args := range commands {
			for _, f := range formats {
				for _, jq := range jqs {
					if f != "" && jq != "" && f != "linedeep" && f != "kvshell" {
						continue // each format's own failure is walked once without --jq, and two with
					}
					line := append([]string{}, args...)
					if f != "" {
						line = append(line, "-o", f)
					}
					if jq != "" {
						line = append(line, "--jq", jq)
					}
					if show {
						line = append(line, "--show-secrets")
					}
					e := newEnv(t, list)
					e.fake.on("thing", leakThing)
					e.fake.on("things", "["+leakThing+","+leakThing+"]")
					e.fake.on("touch", leakThing)
					e.setup = leakSetup
					r := e.run("", line...)
					runs++
					if r.code != 0 {
						failed++
					}
					if strings.Contains(r.stderr, leakWord) || strings.Contains(r.stderr, leakNumber) {
						t.Errorf("%q: exit %d, stderr repeats an answer value: %s", line, r.code, r.stderr)
					}
				}
			}
		}
	}
	if failed < runs/2 {
		t.Fatalf("only %d of %d runs failed: the error paths are not reached", failed, runs)
	}
}

// leakSetup registers the custom commands and the Go format of the leak
// test: the renderer's own error quotes the whole answer.
func leakSetup(a *App) {
	a.Handle("show", func(c *Ctx) error {
		return c.Print(map[string]any{
			"id": "zq-sent-id", "s": "zq-sent-s", "num": "73195731", "n": 73195732, "token": "zq-sent-token",
			"inner": map[string]any{"s": "zq-sent-inner"}, "list": []any{"zq-sent-item", "73195733"},
		})
	})
	a.Handle("fetch", func(c *Ctx) error {
		res, err := c.Call("thing", map[string]any{"id": "x"})
		if err != nil || res == nil {
			return err
		}
		return c.Print(res)
	})
	a.Format("gobad", func(_ io.Writer, data any) error {
		return fmt.Errorf("cannot render %v", data)
	})
}
