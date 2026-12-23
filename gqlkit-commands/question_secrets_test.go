package commands

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// knownSecrets are the ways a run comes to know a secret, each with what a
// handler does to get it.
var knownSecrets = map[string]struct {
	secret string
	learn  func(c *Ctx) error
}{
	"an answer's field":    {"sess-answer-value", func(c *Ctx) error { _, err := c.Call("sess", nil); return err }},
	"an answer's number":   {"48151623", func(c *Ctx) error { _, err := c.Call("sess", nil); return err }},
	"what ReadSecret read": {"hunter2-hunter2", func(c *Ctx) error { _, err := c.ReadSecret("Key:", "key-stdin"); return err }},
	"a short one read":     {"4711", func(c *Ctx) error { _, err := c.ReadSecret("Key:", "key-stdin"); return err }},
	"what MarkSecret named": {"MARKED-tok-55555", func(c *Ctx) error {
		MarkSecret(c.Context, "MARKED-tok-55555")
		return nil
	}},
	"a secret argument": {"arg-secret-31337", func(c *Ctx) error {
		_, err := c.Call("enter", map[string]any{"password": "arg-secret-31337"})
		return err
	}},
	"a secret in JSON": {"deep-secret-271828", func(c *Ctx) error {
		_, err := c.Call("enter", map[string]any{"password": "p-1234567", "creds": map[string]any{"token": "deep-secret-271828"}})
		return err
	}},
	"the request's token": {"tok_test", func(c *Ctx) error { return c.Query("{ ping }", nil, nil) }},
}

const questionSDL = `input Creds { token: String } type Sess { token: String! code: Int! } type Query { sess: Sess ping: Int }
type Mutation { enter(password: String!, creds: Creds): Boolean put(auth: String, list: [String!], obj: JSON, id: ID): Boolean } scalar JSON`

// questionEnv is an app whose handler learns a secret, then does what the
// test says.
func questionEnv(t *testing.T, kind string, then func(c *Ctx, secret string) error) *env {
	t.Helper()
	k := knownSecrets[kind]
	e := newEnv(t, genListWith(t, questionSDL, commandgen.Config{Scalars: map[string]string{"JSON": commandspec.ArgJSON},
		Naming: commandgen.Naming{Command: func(op *commandgen.Operation) string { return op.Name }}}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Hooks.Before = []commandspec.HookRef{{Hook: "spy", Commands: []string{"*"}}}
		m.Secrets.Fields = []string{"Sess.token", "Sess.code"}
		m.Field("enter").Arg("password").Secret = true
		m.Field("enter").Arg("creds.token").Secret = true
		m.Add(&commandspec.Command{Name: "ask", Kind: commandspec.KindCustom, Summary: "Ask", Custom: &commandspec.CustomSpec{
			Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{"key-stdin": {Type: commandspec.CustomFlagBool}},
		}})
		return nil
	})))
	e.fake.on("sess", `{"token":"sess-answer-value","code":48151623}`)
	e.fake.on("enter", `true`)
	e.fake.on("put", `true`)
	e.fake.on("ping", `1`)
	e.setup = func(a *App) {
		a.Hook("spy", func(*HookCtx) error { return nil })
		a.Handle("ask", func(c *Ctx) error {
			if err := k.learn(c); err != nil {
				return fmt.Errorf("learning it: %w", err)
			}
			return then(c, k.secret)
		})
	}
	return e
}

// Blind test 8, J17: c.Confirm printed a secret the run knew, where the page
// said the confirmation question shows [redacted]; the guards of what a hook
// and a dry run see never asked a question. Every kind of secret × every way a
// handler's words reach the terminal through the runner × every spelling of
// the secret in them: none shows it, and the words around it stay.
func TestNoQuestionShowsASecretTheRunKnows(t *testing.T) {
	matrix(t)
	t.Parallel()
	forms := map[string]func(s string) string{
		"as it is":      func(s string) string { return s },
		"after a word":  func(s string) string { return "Bearer " + s },
		"in JSON":       func(s string) string { return `{"token":"` + s + `"}` },
		"in base64":     func(s string) string { return base64.StdEncoding.EncodeToString([]byte("user:" + s)) },
		"in a URL":      func(s string) string { return "https://example.com/?t=" + url.QueryEscape(s) },
		"in upper case": strings.ToUpper,
	}
	ways := map[string]struct {
		do       func(c *Ctx, text string) error
		question bool
	}{
		"Confirm": {func(c *Ctx, text string) error { return c.Confirm(text) }, true},
		"ReadSecret's prompt": {func(c *Ctx, text string) error {
			_, err := c.ReadSecret(text, "key-stdin")
			return err
		}, true},
		"an error":           {func(_ *Ctx, text string) error { return errors.New(text) }, false},
		"an error with exit": {func(_ *Ctx, text string) error { return Exit(4, "locked", text) }, false},
	}
	for kind, k := range knownSecrets {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			for form, write := range forms {
				if len(k.secret) < minCut && (form == "in base64") {
					continue // too short to be told from the text around it (the page says so)
				}
				for way, w := range ways {
					e := questionEnv(t, kind, func(c *Ctx, secret string) error { return w.do(c, "Replace "+write(secret)+" of box?") })
					e.tty = [3]bool{true, true, true}
					r := e.run(k.secret+"\nn\n", "ask")
					at := fmt.Sprintf("%s, %s, %s", kind, form, way)
					said := r.stdout + r.stderr
					if strings.Contains(said, write(k.secret)) || strings.Contains(strings.ToLower(said), strings.ToLower(k.secret)) {
						t.Errorf("%s: %q", at, said)
					}
					mark := notShown
					if w.question {
						mark = redacted
					}
					if !strings.Contains(said, mark) || !strings.Contains(said, "Replace ") || !strings.Contains(said, " of box?") {
						t.Errorf("%s: want the words with %s: %q", at, mark, said)
					}
				}
			}
		})
	}
	// What is no secret stays, and a value to type back is one of the
	// question's texts too.
	e := questionEnv(t, "an answer's field", func(c *Ctx, _ string) error { return c.Confirm("Replace the token ending in 765 of s1?") })
	e.tty = [3]bool{true, true, true}
	if r := e.run("n\n", "ask"); !strings.Contains(r.stderr, "Replace the token ending in 765 of s1? [y/N]") {
		t.Errorf("a question with no secret in it: %q", r.stderr)
	}
	e = newEnv(t, genListWith(t, `type Query { a: Int } type Mutation { drop(id: ID!, pin: String!): Boolean }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Field("drop").Arg("pin").Secret = true
		m.Field("drop").Confirm = &commandspec.Confirm{Message: "Drop {id} with {pin}?", Match: "id"}
		return nil
	})))
	e.tty = [3]bool{true, true, true}
	if r := e.run("hunter2-hunter2\nno\n", "drop", "--id=hunter2-hunter2"); strings.Contains(r.stderr, "hunter2-hunter2") || !strings.Contains(r.stderr, "Type "+redacted+" to confirm") {
		t.Errorf("a value to type back that is the secret: %q", r.stderr)
	}
}

// Blind test 8, J18: the page said a secret is hidden inside a longer text
// ("Bearer [redacted]"), and the whole text was replaced. The whole text is
// the safer one (a user before a password is a part of the secret), so the
// page says it: the variables a hook gets, those of a dry run and a string of
// the document show the mark and nothing around it, in every place a text
// can stand.
func TestATextThatHoldsASecretIsHiddenWhole(t *testing.T) {
	t.Parallel()
	for kind := range knownSecrets {
		var hooked HookCtx
		dry := false
		e := questionEnv(t, kind, func(c *Ctx, secret string) error {
			text := "Bearer " + secret + " x"
			vars := map[string]any{"auth": text, "list": []any{text, "plain"}, "obj": map[string]any{"a": text, text: "plain"}}
			doc := fmt.Sprintf(`mutation { put(auth: %q, id: "plain") }`, text)
			if !dry {
				if _, err := c.Call("put", vars); err != nil {
					return err
				}
				return c.Query(doc, nil, nil)
			}
			c.inv.g.dryRun = true
			if _, err := c.Call("put", vars); err != nil {
				return err
			}
			return c.Query(doc, nil, nil)
		})
		e.tty = [3]bool{true, true, true}
		handler := e.setup
		var docs []string
		e.setup = func(a *App) {
			handler(a)
			a.Hook("spy", func(h *HookCtx) error {
				if strings.Contains(h.Document, "put(") {
					if len(h.Variables) > 0 {
						hooked = *h
						hooked.Variables = copyVars(h.Variables)
					}
					docs = append(docs, h.Document)
				}
				return nil
			})
		}
		check := func(what string, vars map[string]any, doc string) {
			t.Helper()
			b, _ := json.Marshal(vars)
			for _, m := range anyMark.FindAllString(string(b), -1) {
				b = []byte(strings.ReplaceAll(string(b), m, "*"))
			}
			if want := `{"auth":"*","list":["*","plain"],"obj":{"*":"plain","a":"*"}}`; string(b) != want {
				t.Errorf("%s, %s: %s; want %s", kind, what, b, want)
			}
			if want := `mutation { put(auth: "[redacted]", id: "plain") }`; doc != want {
				t.Errorf("%s, %s: the document is %s; want %s", kind, what, doc, want)
			}
		}
		stdin := knownSecrets[kind].secret + "\n"
		if r := e.run(stdin, "ask"); r.code != 0 || len(docs) != 2 {
			t.Fatalf("%s: exit %d, %d documents: %s", kind, r.code, len(docs), r.stderr)
		}
		check("a hook", hooked.Variables, docs[1])
		dry = true
		r := e.run(stdin, "ask")
		lines := strings.Split(strings.TrimSpace(r.stdout), "\n")
		var call, query struct {
			Variables map[string]any
			Document  string
		}
		if r.code != 0 || len(lines) < 2 || json.Unmarshal([]byte(lines[len(lines)-2]), &call) != nil || json.Unmarshal([]byte(lines[len(lines)-1]), &query) != nil {
			t.Fatalf("%s: a dry run: exit %d %s %s", kind, r.code, r.stdout, r.stderr)
		}
		check("a dry run", call.Variables, query.Document)
	}
	page, err := os.ReadFile("../docs/choosing/commands-secrets.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(page), "the whole text that holds it (`Bearer abc` becomes `[redacted]`") {
		t.Error("the page does not say that the whole text is hidden")
	}
}
