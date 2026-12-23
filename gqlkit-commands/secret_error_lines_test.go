package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// secretShapes are the secrets the guard plants: plain words, words shaped
// like a command name (and command words of the app itself), key-like
// prefixes, dots and underscores, digits, a short one, spaces, quotes and
// backslashes, and unicode; each run gets fresh random parts. Built at run
// time, so no scanner takes them for real keys.
func secretShapes() []string {
	r := func(n int) string {
		const letters = "abcdefghijkmnpqrstuvwxyz23456789"
		b := make([]byte, n)
		for i := range b {
			b[i] = letters[rand.IntN(len(letters))]
		}
		return string(b)
	}
	return []string{
		"hunter" + r(4),
		"carrier-key-" + r(3),
		"cancel",
		"sk-" + "live-" + r(12),
		"kunjik_" + r(10),
		"Trk.Secret_" + r(2),
		"98765" + strings.Map(func(c rune) rune { return '0' + c%10 }, r(3)),
		"zq" + r(1),
		"pin with " + r(4),
		`quo"te\` + r(3),
		"şifre-ünï-🔑" + r(2),
	}
}

// secretForms are the ways an error line could repeat a secret: as it
// is, JSON-escaped (with and without non-ASCII escaped) and its longer
// pieces.
func secretForms(s string) []string {
	once := jsonText(s, false)
	out := []string{s, once, asciiJSON(once, "%04x")}
	for _, p := range pieceSplit.Split(s, -1) {
		if len(p) >= minSecretRun {
			out = append(out, p)
		}
	}
	return out
}

// echoMode is how the fake server (or the app's Send) answers a request:
// each repeats what it got in its own way.
type echoMode struct {
	name string
	// answer is the status and body for the request's variables (as the
	// client sent them, JSON) and the secret answer field's value.
	answer func(vars json.RawMessage, secret string) (int, string)
	// send, when set, is the app's Send failing with the variables.
	send func(vars json.RawMessage) error
}

// gqlMessage is a GraphQL error body with one message (and data when
// given).
func gqlMessage(msg, data string) string {
	b, _ := json.Marshal(map[string]any{"errors": []any{map[string]any{"message": msg}}})
	if data == "" {
		return string(b)
	}
	return strings.TrimSuffix(string(b), "}") + `,"data":` + data + "}"
}

var echoModes = []echoMode{
	{name: "graphql error with the variables as JSON", answer: func(vars json.RawMessage, _ string) (int, string) {
		return 200, gqlMessage("could not handle "+string(vars), "")
	}},
	{name: "graphql error with the variables as ASCII JSON", answer: func(vars json.RawMessage, _ string) (int, string) {
		return 200, gqlMessage("could not handle "+asciiJSON(string(vars), "%04x"), "")
	}},
	{name: "graphql error with the variables URL-encoded", answer: func(vars json.RawMessage, _ string) (int, string) {
		var m map[string]any
		_ = json.Unmarshal(vars, &m)
		var parts []string
		for k, v := range m {
			parts = append(parts, k+"="+fmt.Sprint(v))
		}
		return 200, gqlMessage("bad query ?"+escapeQuery(strings.Join(parts, "&")), "")
	}},
	{name: "HTTP 500 REST error with the variables", answer: func(vars json.RawMessage, _ string) (int, string) {
		b, _ := json.Marshal(map[string]any{"error": map[string]any{"code": "OOPS", "message": "failed on " + string(vars)}})
		return 500, string(b)
	}},
	{name: "HTTP 400 HTML with the variables", answer: func(vars json.RawMessage, _ string) (int, string) {
		return 400, "<html><body>bad " + string(vars) + "</body></html>"
	}},
	{name: "200 not JSON with the variables", answer: func(vars json.RawMessage, _ string) (int, string) {
		return 200, "oops " + string(vars)
	}},
	{name: "partial answer echoing a secret answer field", answer: func(_ json.RawMessage, secret string) (int, string) {
		data, _ := json.Marshal(secret)
		return 200, gqlMessageData("bad "+secret+" here", string(data))
	}},
	{name: "app Send error with the variables", send: func(vars json.RawMessage) error {
		return fmt.Errorf("send failed: %s", vars)
	}},
}

// escapeQuery is a URL query's escaping of s, as a server would echo it.
func escapeQuery(s string) string {
	r := strings.NewReplacer(" ", "+", `"`, "%22", `\`, "%5C")
	return r.Replace(s)
}

// gqlMessageData is gqlMessage whose data is a Variable (var set) and a
// Variable list (var list) whose value is the secret JSON value.
func gqlMessageData(msg, secretJSON string) string {
	v := `{"id":"v1","key":"K","secret":true,"value":` + secretJSON + `,"note":null,"updatedAt":null}`
	return gqlMessage(msg, `{"setVariable":`+v+`,"variables":[`+v+`]}`)
}

// secretErrEnv is the shop (secret argument var set --value-stdin, its
// prompt, the custom var rotate reading a secret, a secret answer field
// Variable.value) with an after hook on var set that fails quoting the
// answer, and a probe command whose handler fails quoting what it read.
func secretErrEnv(t *testing.T, mode echoMode, secret string, probe func(c *Ctx, s string) error) *env {
	t.Helper()
	e := newEnv(t, genList(t, shopSDL, append(with(customSettings), commandgen.Hook(func(m *commandgen.Model) error {
		m.Hooks.After = append(m.Hooks.After, commandspec.HookRef{Hook: "leak", Commands: []string{"var list"}})
		m.Add(&commandspec.Command{Name: "probe", Kind: commandspec.KindCustom, Summary: "Probe", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, MoreArgs: true, Flags: map[string]*commandspec.CustomFlag{
			"secret-stdin": {Type: commandspec.CustomFlagBool, Doc: "read the secret from stdin"},
		}}})
		return nil
	}))...))
	e.token = "tok_123"
	e.appValues = map[string]string{"workspaceId": "ws_7", "project": "shop-api"}
	e.fake.on("project", `{"slug":"shop-api","environments":[{"id":"env_11","slug":"dev"}]}`)
	e.setup = func(a *App) {
		register(a)
		a.Hook("leak", func(h *HookCtx) error { return fmt.Errorf("after hook refused %s", h.Data) })
		a.Handle("probe", func(c *Ctx) error {
			s, err := c.ReadSecret("Secret:", "secret-stdin")
			if err != nil {
				return err
			}
			return probe(c, s)
		})
	}
	useEcho(e, mode, secret, `{"data":{}}`, "setVariable", "variables", "createProduct")
	return e
}

// useEcho makes the fake server answer fields in mode (ok when the mode
// is the app's Send), and the app's Send fail when the mode says so.
func useEcho(e *env, mode echoMode, secret, ok string, fields ...string) {
	for _, field := range fields {
		e.fake.handlers[field] = func(r gqlReq) (int, string, map[string]string) {
			vars, _ := json.Marshal(r.Variables)
			if mode.answer == nil {
				return 200, ok, nil
			}
			status, body := mode.answer(vars, secret)
			return status, body, nil
		}
	}
	if mode.send != nil {
		e.sendErrFor = func(req Request) error {
			vars, _ := json.Marshal(req.Variables)
			return mode.send(vars)
		}
	}
}

// D1: a secret was repeated verbatim in an error line when it was shaped
// like a command name (`echo carrier-key-1 | freight ... --key-stdin`
// gave `could not handle {"key":"carrier-key-1"}`), and so was a masked
// answer field (`bad trk-secret-one here`, exit 11). Every secret shape
// is planted in every secret source (a secret argument from stdin and
// from a prompt, a custom command's ReadSecret, a secret field of an
// input object at depth two from stdin and from a file, a secret answer
// field) and every error path is walked: the server's GraphQL error that
// echoes the variables (JSON, ASCII-escaped JSON, URL-encoded), a REST
// error, HTML and non-JSON bodies, a partial answer echoing the secret
// answer field, the app's Send, an after hook quoting the answer, and a
// handler's plain error, Exit and wrapped Exit. No secret, in any form,
// may reach stderr.
func TestSecretsNeverInAnErrorLine(t *testing.T) {
	t.Parallel()
	type source struct {
		name  string
		stdin func(s string) string
		args  func(dir, s string) []string
		tty   bool
		// answer says the secret comes back in an answer field, not in
		// the variables.
		answer bool
	}
	sources := []source{
		{name: "secret argument from stdin", stdin: func(s string) string { return s + "\n" }, args: func(_, _ string) []string { return []string{"var", "set", "K", "--value-stdin"} }},
		{name: "secret argument from a prompt", tty: true, stdin: func(s string) string { return s + "\n" }, args: func(_, _ string) []string { return []string{"var", "set", "K"} }},
		{name: "custom ReadSecret then Call", stdin: func(s string) string { return s + "\n" }, args: func(_, _ string) []string { return []string{"var", "rotate", "K", "--value-stdin", "--yes"} }},
		{name: "secret answer field", answer: true, stdin: func(string) string { return "" }, args: func(_, _ string) []string { return []string{"var", "list"} }},
	}
	for _, s := range secretShapes() {
		for _, mode := range echoModes {
			for _, src := range sources {
				if src.answer && mode.answer == nil {
					continue
				}
				e := secretErrEnv(t, mode, s, nil)
				e.tty[0] = src.tty
				r := e.run(src.stdin(s), src.args(t.TempDir(), s)...)
				checkNoSecret(t, src.name+" / "+mode.name, s, r)
			}
		}
		// The app's own code quoting the secret it read.
		for name, probe := range map[string]func(c *Ctx, s string) error{
			"plain error":  func(_ *Ctx, s string) error { return fmt.Errorf("boom on %s", s) },
			"Exit":         func(_ *Ctx, s string) error { return Exit(commandspec.ExitConflict, "taken", "key "+s+" is taken") },
			"wrapped Exit": func(_ *Ctx, s string) error { return fmt.Errorf("probe %s: %w", s, Exit(5, "not_found", "no "+s)) },
			"Call error": func(c *Ctx, s string) error {
				_, err := c.Call("var set", map[string]any{"key": "K", "value": s})
				return errors.Join(err)
			},
		} {
			e := secretErrEnv(t, echoModes[0], s, probe)
			r := e.run(s+"\n", "probe", "--secret-stdin")
			checkNoSecret(t, "handler "+name, s, r)
		}
	}
}

// TestSecretInputFieldsNeverInAnErrorLine is D1's guard for a secret
// field of an input object at depth two (connect's input.creds.token),
// given on stdin and in a file, through every echo mode.
func TestSecretInputFieldsNeverInAnErrorLine(t *testing.T) {
	t.Parallel()
	for _, s := range secretShapes() {
		for _, mode := range echoModes {
			if mode.answer == nil && mode.send == nil {
				continue
			}
			two := 2
			cfg := commandgen.Config{Naming: commandgen.Naming{Command: commandgen.GroupVerb()}, Scalars: map[string]string{"JSON": commandspec.ArgJSON}, InputObjects: commandgen.InputObjects{Flatten: &two}}
			e := newEnv(t, genListWith(t, keysSDL, cfg, commandgen.Hook(func(m *commandgen.Model) error {
				m.App.Name = "acme"
				m.Field("connect").Arg("input.creds.token").Secret = true
				return m.Rename("connect", "connect")
			})))
			useEcho(e, mode, s, `{"data":{"connect":{"id":"s1"}}}`, "connect")
			obj, _ := json.Marshal(map[string]any{"name": "n", "creds": map[string]any{"token": s}})
			file := filepath.Join(t.TempDir(), "connect.json")
			if err := os.WriteFile(file, obj, 0o600); err != nil {
				t.Fatal(err)
			}
			checkNoSecret(t, "stdin / "+mode.name, s, e.run(string(obj), "connect", "--input-json", "-"))
			checkNoSecret(t, "file / "+mode.name, s, e.run("", "connect", "--input-json", file))
		}
	}
}

// checkNoSecret fails when the run ended well or with a usage error
// (every path here fails after reading the secret) or its stderr holds
// the secret in any form.
func checkNoSecret(t *testing.T, what, s string, r result) {
	t.Helper()
	if r.code == 0 || r.code == commandspec.ExitUsage {
		t.Errorf("%s (%q): exit %d, want a failure past the command line: %s", what, s, r.code, r.stderr)
	}
	for _, f := range secretForms(s) {
		if strings.Contains(r.stderr, f) {
			t.Errorf("%s (%q): stderr repeats the secret as %q: %s", what, s, f, r.stderr)
		}
	}
}

// D1's rule for a word typed where a name goes: it is named back only
// when the run has no value of that word. An unknown command that was
// also a flag's value, or that stdin gave, is not named.
func TestTypedNameNotNamedWhenAlsoAValue(t *testing.T) {
	t.Parallel()
	e := customEnv(t)
	if r := e.run("", "order", "lst"); !strings.Contains(r.stderr, `unknown command \"lst\"`) {
		t.Errorf("a plain unknown command is not named: %s", r.stderr)
	}
	for _, args := range [][]string{
		{"--profile", "lst", "order", "lst"},
		{"order", "lst", "--profile", "lst"},
		{"order", "lst", "--profile=lst"},
		{"order", "lst", "lst"},
	} {
		r := e.run("", args...)
		if r.code != commandspec.ExitUsage || strings.Contains(r.stderr, "lst") {
			t.Errorf("%q: exit %d, the word that is also a value is named: %s", args, r.code, r.stderr)
		}
	}
	if r := e.run("", "order", "list", "--bogus", "--profile", "bogus"); r.code != commandspec.ExitUsage || strings.Contains(r.stderr, "bogus") {
		t.Errorf("an unknown flag that is also a value is named: %s", r.stderr)
	}
}
