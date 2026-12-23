package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const utf8SDL = `
scalar JSON
input In { text: String! secret: String }
input Key { key: String! }
type Out { id: ID! }
type Query { ping: String find(v: ID!): Out look(slug: String!): Out }
type Mutation {
  text(v: String!): Out! file(v: String!): Out! list(v: [String!]!): Out! json(v: JSON!): Out! grid(v: [[String!]!]!): Out!
  enter(v: String!): Out! upload(input: Key!): Out! object(input: In!): Out! valued(v: String!): Out!
}
`

// TestTextThatIsNotUTF8IsRefused (blind test 5, F15, F59): JSON carries
// UTF-8 only, so a Latin-1 byte was sent as U+FFFD, a password too, with
// exit 0. Every way text comes in refuses it with exit 2, naming the
// input and never showing it, and nothing is sent: a word, a flag, a
// list's item, a file, stdin, a prompt, JSON of every kind, a named
// value's flag and the app's, api graphql's document and variables,
// --select, Ctx.Call, Ctx.Query and Ctx.ReadSecret. Text in UTF-8 is sent
// byte for byte, a NUL and a byte order mark in it included; a byte order
// mark before JSON is skipped.
func TestTextThatIsNotUTF8IsRefused(t *testing.T) {
	t.Parallel()
	list := decodeList(t, genListWith(t, utf8SDL, commandgen.Config{Scalars: map[string]string{"JSON": commandspec.ArgJSON}}, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		for _, f := range []string{"text", "json"} {
			if err := pos(m, f, "v"); err != nil {
				return err
			}
		}
		if err := pos(m, "list", "v..."); err != nil {
			return err
		}
		m.Field("file").Arg("v").File = true
		m.Field("enter").Arg("v").Secret = true
		m.Field("upload").Whole("input").Secret = true
		m.Field("object").Arg("input.secret").Secret = true
		if err := m.Fill(m.Field("valued"), "v", "pv"); err != nil {
			return err
		}
		m.Values["pv"].Flag = commandspec.Ptr("pv")
		m.Add(&commandspec.Command{Name: "probe", Kind: commandspec.KindCustom, Summary: "Go code", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"how"}}})
		return nil
	})))
	const bad, good = "caf\xe9pw", "caf\u00e9\x00\ufeffpw"
	dir := t.TempDir()
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	type run struct {
		args  []string
		stdin string
		tty   bool
		value string
	}
	do := func(v string, r run) (int, string, string, string) {
		var out, errOut bytes.Buffer
		sent := ""
		a, err := Mount(appRoot(), list, Options{
			Send: func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
				b, _ := json.Marshal(map[string]any{"doc": req.Document, "vars": req.Variables})
				sent = string(b)
				return &Response{Data: json.RawMessage(`{"` + req.Operation + `":{"id":"1"}}`)}, nil
			},
			Value: func(context.Context, *cobra.Command, string) (string, bool, error) {
				return r.value, r.value != "", nil
			},
			Stdin: strings.NewReader(r.stdin), Stdout: &out, Stderr: &errOut, Terminal: &Terminal{In: r.tty, Err: r.tty},
		})
		if err != nil {
			t.Fatal(err)
		}
		a.Handle("probe", func(c *Ctx) error {
			var err error
			switch c.Args[0] {
			case "call":
				_, err = c.Call("text", map[string]any{"v": v})
			case "call-json":
				_, err = c.Call("json", map[string]any{"v": map[string]any{"a": []any{v}}})
			case "query":
				err = c.Query("query($v: String!) { look(slug: $v) { id } }", map[string]any{"v": v}, nil)
			case "document":
				err = c.Query("query { look(slug: \""+v+"\") { id } }", nil, nil)
			case "secret":
				var s string
				if s, err = c.ReadSecret("Secret:", ""); err == nil {
					_, err = c.Call("text", map[string]any{"v": s})
				}
			}
			return err
		})
		code := a.Run(r.args)
		return code, sent, out.String(), errOut.String()
	}
	quote := func(v string) string { // JSON with v's bytes as they are
		return `"` + strings.ReplaceAll(v, "\x00", `\u0000`) + `"`
	}
	ways := func(v string) map[string]run {
		q := quote(v)
		doc := func(v string) string { return "mutation { text(v: " + v + ") { id } }" }
		return map[string]run{
			"word":                     {args: []string{"text", v}},
			"flag":                     {args: []string{"text", "--v", v}},
			"list word":                {args: []string{"list", "ok", v}},
			"list flag":                {args: []string{"list", "--v", "ok", "--v", v}},
			"field flag":               {args: []string{"object", "--text", v}},
			"file":                     {args: []string{"file", "--v", write("text.txt", v)}},
			"file stdin":               {args: []string{"file", "--v", "-"}, stdin: v},
			"secret stdin":             {args: []string{"enter", "--v-stdin"}, stdin: v},
			"secret prompt":            {args: []string{"enter"}, stdin: v + "\n", tty: true},
			"secret object":            {args: []string{"upload", "--input-json-stdin"}, stdin: `{"key":` + q + `}`},
			"secret field":             {args: []string{"object", "--text", "ok", "--secret-stdin"}, stdin: v},
			"JSON word":                {args: []string{"json", q}},
			"JSON @file":               {args: []string{"json", "@" + write("a.json", q)}},
			"JSON stdin":               {args: []string{"json", "-"}, stdin: q},
			"inner list":               {args: []string{"grid", "--v", "[" + q + "]"}},
			"object inline":            {args: []string{"object", "--input-json", `{"text":` + q + `}`}},
			"object @file":             {args: []string{"object", "--input-json", "@" + write("b.json", `{"text":`+q+`}`)}},
			"object path":              {args: []string{"object", "--input-json", write("c.json", `{"text":`+q+`}`)}},
			"object stdin":             {args: []string{"object", "--input-json", "-"}, stdin: `{"text":` + q + `}`},
			"value flag":               {args: []string{"valued", "--pv", v}},
			"app value":                {args: []string{"valued"}, value: v},
			"--query":                  {args: []string{"api", "graphql", "--query", doc(q)}},
			"--file":                   {args: []string{"api", "graphql", "--file", write("d.graphql", doc(q))}},
			"--file stdin":             {args: []string{"api", "graphql", "--file", "-"}, stdin: doc(q)},
			"--var":                    {args: []string{"api", "graphql", "--query", "mutation($v: String!) { text(v: $v) { id } }", "--var", "v=" + v}},
			"--var JSON":               {args: []string{"api", "graphql", "--query", "mutation($v: JSON!) { json(v: $v) { id } }", "--var", "v=[" + q + "]"}},
			"--var-stdin":              {args: []string{"api", "graphql", "--query", "mutation($v: String!) { enter(v: $v) { id } }", "--var-stdin", "v"}, stdin: v},
			"--select":                 {args: []string{"text", "ok", "--select", `id @include(if: true) x: id(a: ` + q + `)`}},
			"Ctx.Call":                 {args: []string{"probe", "call"}},
			"Ctx.Call JSON":            {args: []string{"probe", "call-json"}},
			"Ctx.Query variable":       {args: []string{"probe", "query"}},
			"Ctx.Query document":       {args: []string{"probe", "document"}},
			"Ctx.ReadSecret at prompt": {args: []string{"probe", "secret"}, stdin: v + "\n", tty: true},
		}
	}
	for name, r := range ways(bad) {
		for _, dry := range []bool{false, true} {
			if dry {
				r.args = append(r.args, "--dry-run")
			}
			code, sent, out, stderr := do(bad, r)
			if code != commandspec.ExitUsage || sent != "" || out != "" || !strings.Contains(stderr, "is not UTF-8 text") || strings.Contains(stderr, "caf") {
				t.Errorf("%s (dry run %v): exit %d, sent %s, printed %q; want exit 2 saying it is not UTF-8 text: %s", name, dry, code, sent, out, stderr)
			}
		}
	}
	for name, r := range ways(good) {
		// The document of a query holds the text itself, where a NUL is no
		// GraphQL character; argv cannot hold one either.
		text := good
		if strings.HasPrefix(name, "--query") || strings.HasPrefix(name, "--file") || name == "--select" || name == "Ctx.Query document" {
			continue
		}
		b, _ := json.Marshal(text)
		code, sent, _, stderr := do(good, r)
		if code != 0 || !strings.Contains(sent, string(b)) {
			t.Errorf("%s: exit %d, sent %q; want %s in it: %s", name, code, sent, b, stderr)
		}
	}
	// PowerShell and some editors start a file with a byte order mark.
	for name, r := range map[string]run{
		"JSON file":     {args: []string{"json", "@" + write("bom.json", "\ufeff[1]")}},
		"object stdin":  {args: []string{"object", "--input-json", "-"}, stdin: "\ufeff{\"text\":\"a\"}"},
		"secret object": {args: []string{"upload", "--input-json-stdin"}, stdin: "\ufeff{\"key\":\"a\"}"},
		"document":      {args: []string{"api", "graphql", "--file", write("bom.graphql", "\ufeffmutation { text(v: \"a\") { id } }")}},
	} {
		if code, sent, _, stderr := do("", r); code != 0 || sent == "" {
			t.Errorf("%s with a byte order mark: exit %d, sent %q: %s", name, code, sent, stderr)
		}
	}
}
