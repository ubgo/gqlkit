package commands_test

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/spf13/cobra"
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
	for _, secret := range []string{sentinel, credential} {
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
		c.Whoami = func(c *commands.Ctx, _ cmdlist.WhoamiArgs, next func() error) error {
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
					return `{"data":null,"errors":[{"message":` + quoted("bad "+f+" and "+credential) + `,"path":[` + quoted(f) + `],"extensions":{"code":` + quoted(f) + `}}]}`
				},
				"a partial answer": func(a asked) string {
					return `{"data":{"` + a.field() + `":` + answers[a.field()] + `},"errors":[{"message":` + quoted("bad "+f) + `}]}`
				},
				"a plain error": func(asked) string { return `{"error":{"message":` + quoted(credential+f) + `}}` },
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

// A secret in Go prints as itself nowhere but through Reveal, and Show gives
// what the command may print.
func TestSecretInGo(t *testing.T) {
	t.Parallel()
	type holder struct {
		S    commands.Secret               `json:"s"`
		P    *commands.Secret              `json:"p"`
		Many []commands.Secret             `json:"many"`
		Opt  commands.Opt[commands.Secret] `json:"opt,omitzero"`
	}
	for _, c := range []struct {
		args  []string
		mask  bool
		shown []string // of the variables URL (no secret) and DB
	}{
		{args: []string{"run", "--", "x"}, shown: []string{"https://example.com", "••••••"}},
		{args: []string{"run", "--", "x"}, mask: true, shown: []string{"https://example.com", "••••••"}},
	} {
		var shown []string
		s := &session{t: t, mask: c.mask}
		s.code = func(code *cmdlist.Code) {
			code.RunCommand = func(c *commands.Ctx, _ cmdlist.RunInput) error {
				rows, err := commands.Do(c, cmdlist.VariableListOp, cmdlist.VariableListVars{ProjectID: "p"})
				if err != nil {
					return err
				}
				for _, r := range rows {
					shown = append(shown, c.Show(r.Value))
				}
				v := rows[1].Value
				if v.Reveal() != sentinel {
					t.Errorf("Reveal gives %q", v.Reveal())
				}
				h := holder{S: v, P: &v, Many: []commands.Secret{v}, Opt: commands.Some(v)}
				b, err := json.Marshal(h)
				if err != nil {
					return err
				}
				var log strings.Builder
				slog.New(slog.NewTextHandler(&log, nil)).Info("x", "s", v, "h", h)
				noSecret(t, "a printed secret", fmt.Sprintf("%v %+v %#v %s %q %x %d", h, h, h, v, v, v, v)+fmt.Sprint(v, &v)+string(b)+log.String())
				return commands.Print(c, h)
			}
		}
		if code := s.run(c.args...); code != 0 {
			t.Fatal(s.stderr.String())
		}
		if !slices.Equal(shown, c.shown) {
			t.Errorf("mask mode %t: Show gives %q", c.mask, shown)
		}
		if want := `{"s":"••••••","p":"••••••","many":["••••••"],"opt":"••••••"}` + "\n"; s.stdout.String() != want {
			t.Errorf("Print writes %s", s.stdout.String())
		}
	}
}

// Two secrets as the keys of a map look alike, and neither value is lost.
func TestSecretKeys(t *testing.T) {
	t.Parallel()
	s := &session{t: t, code: func(code *cmdlist.Code) {
		code.RunCommand = func(c *commands.Ctx, _ cmdlist.RunInput) error {
			return commands.Print(c, map[commands.Secret]int{c.MarkSecret(sentinel): 1, c.MarkSecret(sentinel + "2"): 2, c.MarkSecret(sentinel + "3"): 3})
		}
	}}
	if code := s.run("run", "--", "x"); code != 0 || s.stdout.String() != `{"••••••":1,"••••••:2":2,"••••••:3":3}`+"\n" {
		t.Errorf("exit %d, printed %s: %s", code, s.stdout.String(), s.stderr.String())
	}
}

// The export shows its secrets on purpose, so its Go code may too.
func TestShowFollowsTheOperation(t *testing.T) {
	t.Parallel()
	s := &session{t: t}
	s.code = func(code *cmdlist.Code) {
		code.RunCommand = func(c *commands.Ctx, _ cmdlist.RunInput) error {
			rows, err := commands.Do(c, cmdlist.VariableExportOp, cmdlist.VariableExportVars{ProjectID: "p"})
			if err != nil {
				return err
			}
			_, err = fmt.Fprint(c.Stdout, c.Show(rows[1].Value))
			return err
		}
	}
	if code := s.run("run", "--", "x"); code != 0 || s.stdout.String() != sentinel {
		t.Errorf("exit %d %q", code, s.stdout.String())
	}
}

// A server or a log writes a secret in its own way, and the error that quotes
// it still hides it.
func TestSecretInOtherForms(t *testing.T) {
	t.Parallel()
	const secret = "a\"b'c<d>&\tZz9"
	inJSON := func(v string) string { b, _ := json.Marshal(v); return string(b) }
	for name, quoted := range map[string]string{
		"SQL":                        strings.ReplaceAll(secret, "'", "''"),
		"JSON in a text of JSON":     inJSON(inJSON(secret)),
		"blanks folded into one":     strings.Join(strings.Fields(secret), " "),
		"JSON, its angles escaped":   inJSON(secret),
		"upper case":                 strings.ToUpper(secret),
		"the variables as they came": inJSON(`{"value":` + inJSON(secret) + `}`),
	} {
		s := &session{t: t, stdin: strings.NewReader(secret), answer: func(asked) string {
			return `{"errors":[{"message":` + inJSON("refused: "+quoted) + `}]}`
		}}
		code := s.run("variable", "set", "DB", "--value-stdin")
		if m := s.failure().Message; code != 1 || !strings.Contains(m, "refused: ") || strings.Contains(strings.ToLower(m), "zz9") || strings.Contains(m, "c<") || strings.Contains(m, "u003c") {
			t.Errorf("%s: exit %d: %s", name, code, m)
		}
	}
}

// A secret field may be a scalar that holds any JSON: it is masked whole, and
// the app's Go has it as that JSON.
func TestSecretOfAnyJSON(t *testing.T) {
	t.Parallel()
	for held, masked := range map[string]string{`{"k":["zz9-zz9"]}`: `"••••••"`, `["zz9-zz9",7]`: `["••••••","••••••"]`, `[["zz9-zz9"]]`: `[["••••••"]]`} {
		answer := func(asked) string { return `{"data":{"viewer":{"id":"u1","name":"Bo","apiToken":` + held + `}}}` }
		s := &session{t: t, answer: answer}
		if code := s.run("whoami"); code != 0 || s.stdout.String() != `{"id":"u1","name":"Bo","apiToken":`+masked+"}\n" {
			t.Errorf("%s: exit %d, printed %s%s", held, code, s.stdout.String(), s.stderr.String())
		}
		s = &session{t: t, answer: answer, code: func(code *cmdlist.Code) {
			code.StatusCommand = func(c *commands.Ctx, _ cmdlist.StatusInput) error {
				me, err := commands.Do(c, cmdlist.WhoamiOp, cmdlist.WhoamiVars{})
				if err != nil {
					return err
				}
				if text := me.APIToken.Reveal(); text != held {
					t.Errorf("Reveal gives %s, want %s", text, held)
				}
				return errors.New("about zz9-zz9")
			}
		}}
		if code := s.run("status"); code != 1 || !strings.Contains(s.stderr.String(), "about [redacted]") {
			t.Errorf("%s: exit %d: %s", held, code, s.stderr.String())
		}
	}
}

// A field that is a list of lists has a Secret for each text in it, and a mask
// for each where it prints.
func TestSecretsInListsOfLists(t *testing.T) {
	t.Parallel()
	type vars struct{}
	op := &commands.Operation[vars, [][]commands.Secret]{
		Command: "codes", Field: "codes", Kind: commands.KindQuery, Document: "{ codes }", Secrets: []commands.SecretField{{Path: ""}},
	}
	s := &session{t: t, answer: func(asked) string { return `{"data":{"codes":[["zz9-zz9"],[]]}}` }, code: func(code *cmdlist.Code) {
		code.StatusCommand = func(c *commands.Ctx, _ cmdlist.StatusInput) error {
			codes, err := commands.Do(c, op, vars{})
			if err == nil && codes[0][0].Reveal() != "zz9-zz9" {
				t.Error("the first text is not the server's")
			}
			return errors.Join(err, commands.Print(c, codes), commands.Run(c, nil, op, vars{}))
		}
	}}
	const one = `[["••••••"],[]]` + "\n"
	if code := s.run("status"); code != 0 || s.stdout.String() != one+one {
		t.Errorf("exit %d, printed %s%s", code, s.stdout.String(), s.stderr.String())
	}
}

// An optional secret nobody gave is left out of the request.
func TestOptionalSecret(t *testing.T) {
	t.Parallel()
	type vars struct {
		Key   string           `json:"key"`
		Value *commands.Secret `json:"value,omitzero"`
	}
	op := &commands.Operation[vars, bool]{Command: "x", Field: "setVariable", Kind: commands.KindMutation, Document: "mutation($key: String!, $value: String) { setVariable(key: $key, value: $value) }"}
	for want, given := range map[string]bool{`{"key":"A"}`: false, `{"key":"A","value":` + quoted(sentinel) + `}`: true} {
		s := &session{t: t, answer: func(asked) string { return data("setVariable", "true") }}
		s.code = func(code *cmdlist.Code) {
			code.RunCommand = func(c *commands.Ctx, _ cmdlist.RunInput) error {
				v := vars{Key: "A"}
				if given {
					v.Value = commands.Ptr(c.MarkSecret(sentinel))
				}
				_, err := commands.Do(c, op, v)
				return err
			}
		}
		if code := s.run("run", "--", "x"); code != 0 {
			t.Errorf("%s: exit %d %s", want, code, s.stderr.String())
		} else if got := s.sent()[0].Variables; !reflect.DeepEqual(got, jsonOf(t, want)) {
			t.Errorf("sent %v, want %s", got, want)
		}
	}
}

// "api graphql" masks by the field and the type it stands on, whatever its
// alias and however the document gets there. A hook has named every field with
// a secret's name (Public), so what is left is a type the document does not
// tell: that one is masked by the name.
func TestRawDocumentMasksByType(t *testing.T) {
	t.Parallel()
	set := commands.Settings{
		RawAPI: true, Mask: "XX", Secrets: map[string]string{"token": ""}, Public: []string{"Badge.token"},
		Leads: map[string]map[string]string{"query": {"badge": "Badge", "deep": "Deep"}, "Deep": {"badge": "Badge"}, "Badge": {}},
	}
	for doc, want := range map[string]string{
		"{ x: badge { token } }": "open", "{ x: badge { t: token } }": "open", "{ x: deep { badge { token } } }": "open", "{ x: any { ... on Badge { token } } }": "open",
		"query { x: deep { ...F } } fragment F on Deep { badge { ... { token } } }": "open",
		"{ x: sess { token } }": "XX", "{ x: sess { t: token } }": "XX", "{ x: deep { sess { token } } }": "XX", "{ x: badge { sess { token } } }": "XX", "{ x: any { ... on Sess { token } } }": "XX",
		"{ x: any { ...F } } fragment F on Sess { t: token }":         "XX",
		"{ x: any { token } }":                                        "XX", // an interface tells no type
		"{ x: any { ... on Badge { token } ... on Sess { token } } }": "XX", // one name for two types
		"{ x: badge2 { token } }":                                     "XX", // a field this list does not know
		"mutation { x: badge { token } }":                             "XX", // a mutation of that name may give anything
	} {
		name := "token"
		if strings.Contains(doc, "t: token") {
			name = "t"
		}
		answer := `{"` + name + `":"open"}`
		for _, way := range []string{"sess", "badge"} { // from the inmost
			if strings.Contains(doc, way+" { token") && !strings.Contains(doc, "x: "+way) || strings.Contains(doc, "badge { ... {") && way == "badge" {
				answer = `{"` + way + `":` + answer + `}`
			}
		}
		var out, errs strings.Builder
		app, err := commands.New(&cobra.Command{Use: "acme"}, set, commands.Options{Stdout: &out, Stderr: &errs, Terminal: &commands.Terminal{}, Send: func(contextOf, cobraCommand, commands.Request) (*commands.Response, error) {
			return &commands.Response{Status: 200, Data: json.RawMessage(`{"x":` + answer + `}`)}, nil
		}})
		if err == nil {
			err = app.Add()
		}
		if err != nil {
			t.Fatal(err)
		}
		if code := app.Execute([]string{"api", "graphql", "--query", doc}); code != 0 || !strings.Contains(out.String(), `"`+want+`"`) {
			t.Errorf("%s of %s: exit %d, %s%s, want %s", doc, answer, code, out.String(), errs.String(), want)
		}
	}
}

// Two types have a secret field of one name, one of them only where the field
// beside it says so: a raw document goes by the type's own condition, and by
// "always" where it tells no type.
func TestRawDocumentTakesATypesOwnCondition(t *testing.T) {
	t.Parallel()
	set := commands.Settings{
		RawAPI: true, Mask: "XX", Secrets: map[string]string{"value": "", "Var.value": "secret"},
		Leads: map[string]map[string]string{"query": {"vars": "Var"}},
	}
	for doc, want := range map[string]string{
		"{ vars { value secret } }":                  `[{"value":"XX","secret":true},{"value":"plain","secret":false}]`,
		"{ vars { value } }":                         `[{"value":"XX"},{"value":"XX"}]`, // nothing says that it is plain
		"{ other: vars { value secret } }":           `[{"value":"XX","secret":true},{"value":"plain","secret":false}]`,
		"{ reveal { value secret } }":                `[{"value":"XX","secret":true},{"value":"XX","secret":false}]`,
		"{ any { value secret } }":                   `[{"value":"XX","secret":true},{"value":"XX","secret":false}]`,
		"{ any { ... on Var { value secret } } }":    `[{"value":"XX","secret":true},{"value":"plain","secret":false}]`,
		"{ any { ... on Reveal { value secret } } }": `[{"value":"XX","secret":true},{"value":"XX","secret":false}]`,
	} {
		key, _, _ := strings.Cut(strings.TrimPrefix(doc, "{ "), " ")
		key = strings.TrimSuffix(key, ":")
		rows := `[{"value":"hidden","secret":true},{"value":"plain","secret":false}]`
		if !strings.Contains(doc, "secret") {
			rows = `[{"value":"hidden"},{"value":"plain"}]`
		}
		var out, errs strings.Builder
		app, err := commands.New(&cobra.Command{Use: "acme"}, set, commands.Options{Stdout: &out, Stderr: &errs, Terminal: &commands.Terminal{}, Send: func(contextOf, cobraCommand, commands.Request) (*commands.Response, error) {
			return &commands.Response{Status: 200, Data: json.RawMessage(`{"` + key + `":` + rows + `}`)}, nil
		}})
		if err == nil {
			err = app.Add()
		}
		if err != nil {
			t.Fatal(err)
		}
		if code := app.Execute([]string{"api", "graphql", "--query", doc}); code != 0 || strings.TrimSpace(out.String()) != `{"`+key+`":`+want+`}` {
			t.Errorf("%s: exit %d, %s%s, want %s", doc, code, out.String(), errs.String(), want)
		}
	}
}
