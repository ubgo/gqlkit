package commands_test

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"html"
	"net/url"
	"strconv"
	"strings"
	"testing"

	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/sample/cmdlist"
)

// forms are the ways a secret may be written.
func forms(s string) []string {
	raw := []byte(s)
	bare := func(q string) string { return q[1 : len(q)-1] }
	return []string{
		s, bare(quoted(s)), bare(sentinelText(s)), bare(strconv.Quote(s)), bare(strconv.QuoteToASCII(s)), url.QueryEscape(s), url.PathEscape(s), html.EscapeString(s),
		base64.StdEncoding.EncodeToString(raw), base64.URLEncoding.EncodeToString(raw), hex.EncodeToString(raw), strings.ToUpper(s), s[:12],
	}
}

func sentinelText(s string) string {
	return strings.NewReplacer(`\u003c`, "<", `\u0026`, "&", `\u003e`, ">").Replace(quoted(s))
}

func noSecret(t *testing.T, what, text string) {
	t.Helper()
	for _, secret := range []string{sentinel, token} {
		for i, f := range forms(secret) {
			if strings.Contains(strings.ToLower(text), strings.ToLower(f)) {
				t.Errorf("%s shows the secret (form %d): %s", what, i, text)
				return
			}
		}
	}
}

// waysIn are the ways a secret gets into a run.
var waysIn = map[string]struct {
	args  []string
	stdin string
	code  func(*cmdlist.Code)
}{
	"a secret argument": {args: []string{"variable", "set", "DB", "--value-stdin"}, stdin: sentinel},
	"a secret field":    {args: []string{"widget", "create", "--name", "A", "--signing-key-stdin"}, stdin: sentinel},
	"JSON on stdin":     {args: []string{"widget", "create", "--input-json", "-"}, stdin: `{"name":"A","signingKey":` + quoted(sentinel) + `}`},
	"JSON of a list":    {args: []string{"variable", "import", "--items", "-", "--yes"}, stdin: `[{"key":"A","value":` + quoted(sentinel) + `}]`},
	"--var-stdin":       {args: []string{"api", "graphql", "--query", "mutation($v: String!) { setVariable(value: $v) { key value } }", "--var-stdin", "v"}, stdin: sentinel},
	"a literal in a file": {
		args: []string{"api", "graphql", "--file", "-"}, stdin: "mutation { setVariable(value: " + strconv.Quote(sentinel) + ") { key value } }",
	},
	"MarkSecret": {args: []string{"whoami"}, code: func(c *cmdlist.Code) {
		c.Whoami = func(c *commands.Ctx, next func() (*commands.Result, error)) (*commands.Result, error) {
			c.MarkSecret(sentinel)
			return next()
		}
	}},
	"an answer": {args: []string{"variable", "list"}},
}

// No way out of a run shows a secret that came in by any way.
func TestNoWayOutShowsASecret(t *testing.T) {
	t.Parallel()
	for in, way := range waysIn {
		for _, f := range forms(sentinel) {
			for out, answer := range map[string]func(a asked) string{
				"a server's error": func(a asked) string {
					return `{"data":null,"errors":[{"message":` + quoted("bad "+f+" and "+token) + `,"path":[` + quoted(f) + `],"extensions":{"code":` + quoted(f) + `}}]}`
				},
				"a partial answer": func(a asked) string {
					return `{"data":{"` + a.field() + `":` + answers[a.field()] + `},"errors":[{"message":` + quoted("bad "+f) + `}]}`
				},
				"a plain error": func(asked) string { return `{"error":{"message":` + quoted(token+f) + `}}` },
			} {
				if in == "an answer" && out != "a partial answer" {
					continue // it is not known before it came
				}
				s := &session{t: t, stdin: strings.NewReader(way.stdin), code: way.code, answer: func(a asked) string {
					if a.Query == workspaceQuery {
						return ""
					}
					return answer(a)
				}}
				if code := s.run(way.args...); code == 0 {
					t.Errorf("%s, %s: exit 0", in, out)
				}
				noSecret(t, in+", "+out, s.stdout.String()+s.stderr.String())
			}
		}
		for _, extra := range [][]string{{"--dry-run"}, {"--json"}, {"-o", "yaml"}, {"-o", "table"}, {"--jq", "."}, {"--jq", ".. | strings | error"}} {
			s := &session{t: t, stdin: strings.NewReader(way.stdin), code: way.code}
			s.run(append(append([]string{}, way.args...), extra...)...)
			noSecret(t, in+" "+strings.Join(extra, " "), s.stdout.String()+s.stderr.String())
		}
		s := &session{t: t, stdin: strings.NewReader(way.stdin), code: way.code}
		s.send = func(_ contextOf, _ cobraCommand, req commands.Request) (*commands.Response, error) {
			if req.Command == "lookup" {
				return &commands.Response{Data: []byte(`{"workspace":{"id":"ws1","name":"Acme"}}`)}, nil
			}
			if in == "an answer" {
				return nil, fmt.Errorf("no")
			}
			panic("a client panics with " + sentinel)
		}
		if code := s.run(way.args...); in != "an answer" && (code != 1 || s.failure().Code != "internal") {
			t.Errorf("%s, a panic: exit %d %s", in, code, s.stderr.String())
		}
		noSecret(t, in+", a panic", s.stderr.String())
	}
}

// Secret answer fields are masked under any name, in every format, and shown
// only where the command or the person says so.
func TestAnswersAreMasked(t *testing.T) {
	t.Parallel()
	const alias = "a: value b: value secret"
	for _, args := range [][]string{
		{"variable", "list"}, {"variable", "list", "-o", "table"}, {"variable", "list", "-o", "yaml"}, {"variable", "list", "--jq", ".[1].value"},
		{"variable", "list", "--select", "key value"}, {"variable", "list", "--select", "key value secret: key"}, {"variable", "list", "--select", "x: value"},
		{"whoami"}, {"whoami", "--select", "t: apiToken"}, {"whoami", "-o", "table"}, {"variable", "export", "-o", "table"},
		{"api", "graphql", "--query", "{ variables(projectId: 1) { " + alias + " } }"},
		{"api", "graphql", "--query", "{ x: variables(projectId: 1) { ...F } } fragment F on Variable { a: value b: value secret }"},
	} {
		s := &session{t: t, answer: func(a asked) string {
			if a.field() == "viewer" {
				return data("viewer", `{"id":"u1","apiToken":`+quoted(sentinel)+`,"t":`+quoted(sentinel)+`}`)
			}
			row := `{"key":"DB","value":` + quoted(sentinel) + `,"secret":true,"a":` + quoted(sentinel) + `,"b":` + quoted(sentinel) + `,"x":` + quoted(sentinel) + `}`
			if strings.Contains(a.Query, "secret: key") {
				row = strings.Replace(row, `"secret":true`, `"secret":false`, 1)
			}
			if strings.Contains(a.Query, "x: variables") {
				return data("x", "["+row+"]")
			}
			return data("variables", "[{\"key\":\"A\",\"value\":\"1\",\"secret\":false,\"a\":\"1\",\"b\":\"1\",\"x\":\"1\"},"+row+"]")
		}}
		code := s.run(args...)
		noSecret(t, strings.Join(args, " "), s.stdout.String()+s.stderr.String())
		if code == 0 && !strings.Contains(s.stdout.String(), "••••••") {
			t.Errorf("%v prints no mask: %s", args, s.stdout.String())
		}
	}
	for _, args := range [][]string{{"variable", "export"}, {"whoami", "--show-secrets"}, {"variable", "list", "--show-secrets", "-o", "table"}, {"api", "graphql", "--query", "{ viewer { apiToken } }", "--show-secrets"}} {
		for _, mode := range []bool{false, true} {
			s := &session{t: t, mask: mode}
			if code := s.run(args...); code != 0 || strings.Contains(s.stdout.String(), "s3cr3t") == mode {
				t.Errorf("%v with the mask mode %t: exit %d %s%s", args, mode, code, s.stdout.String(), s.stderr.String())
			}
		}
	}
}

// What a handler decodes is what it may show, under any name it prints it.
func TestDecodeShowsWhatPrintWould(t *testing.T) {
	t.Parallel()
	for _, show := range []bool{false, true} {
		var decoded, real, queried, looked struct{ Viewer, APIToken any }
		s := &session{t: t}
		s.code = func(code *cmdlist.Code) {
			code.Whoami = func(c *commands.Ctx, next func() (*commands.Result, error)) (*commands.Result, error) {
				res, err := next()
				if err != nil {
					return nil, err
				}
				if err := res.Decode(&decoded); err != nil {
					return nil, err
				}
				if err := res.DecodeSecrets(&real); err != nil {
					return nil, err
				}
				if err := c.Query("{ viewer { apiToken } }", nil, &queried); err != nil {
					return nil, err
				}
				return res, c.Lookup("{ viewer { t: apiToken } }", nil, &looked)
			}
		}
		args := []string{"whoami"}
		if show {
			args = append(args, "--show-secrets")
		}
		if code := s.run(args...); code != 0 {
			t.Fatal(s.stderr.String())
		}
		if real.APIToken != sentinel || (decoded.APIToken == sentinel) != show {
			t.Errorf("show %t: Decode %v, DecodeSecrets %v", show, decoded.APIToken, real.APIToken)
		}
		if got := fmt.Sprint(queried.Viewer); strings.Contains(got, "s3cr3t") != show {
			t.Errorf("show %t: Query gives %v", show, got)
		}
	}
}
