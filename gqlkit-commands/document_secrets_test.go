package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// docSecretSDL has a secret argument, a secret field, one nested deeper,
// a secret whole object and a secret JSON scalar.
const docSecretSDL = `
scalar Map
input Cred { name: String token: String }
input Login { user: String password: String cred: Cred }
type Query { echo(message: String): String note(text: String, n: Int): String }
type Mutation { signIn(input: Login): String keep(box: Cred): String store(data: Map): String }
`

// literalDoc is a document with a secret (%s) written into its text.
type literalDoc struct {
	name, doc string
}

// literalDocs are every place a secret argument's value can be written: as
// the argument, a field at any depth, in a whole secret object or JSON, as
// a variable's default, through fragments, in a second operation, as a
// block string, after non-ASCII text, as an enum.
var literalDocs = []literalDoc{
	{"argument", `{ echo(message: "%s") }`},
	{"block string", `{ echo(message: """%s""") }`},
	{"after other text", "{ note(text: \"é\\u00e9日\") echo(message: \"%s\") }"},
	{"field", `mutation { signIn(input: {user: "alice", password: "%s"}) }`},
	{"nested field", `mutation { signIn(input: {user: "alice", cred: {name: "x", token: "%s"}}) }`},
	{"whole secret object", `mutation { keep(box: {name: "%s"}) }`},
	{"secret JSON", `mutation { store(data: {a: [{b: "%s"}]}) }`},
	{"secret JSON's name", `mutation { store(data: {a: %s}) }`},
	{"default of the argument", `query($m: String = "%s") { echo(message: $m) }`},
	{"default of a field", `mutation($p: String = "%s") { signIn(input: {password: $p}) }`},
	{"object default", `mutation($in: Login = {user: "alice", password: "%s"}) { signIn(input: $in) }`},
	{"default inside a secret object", `mutation($n: String = "%s") { keep(box: {name: $n}) }`},
	{"fragment", `query { note(text: "x") ...F } fragment F on Query { echo(message: "%s") }`},
	{"inline fragment", `query { note(text: "x") ... on Query { x: echo(message: "%s") } }`},
	{"second operation", `query { note(text: "x") } query B { echo(message: "%s") }`},
}

func docSecretList(t *testing.T) []byte {
	t.Helper()
	return genListWith(t, docSecretSDL, commandgen.Config{InputObjects: commandgen.InputObjects{Flatten: commandspec.Ptr(2)}, Scalars: map[string]string{"Map": commandspec.ArgJSON}}, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Field("echo").Arg("message").Secret = true
		for _, f := range []string{"input.password", "input.cred.token"} {
			m.Field("signIn").Arg(f).Secret = true
		}
		m.Field("keep").Whole("box").Secret = true
		m.Field("store").Arg("data").Secret = true
		refs := []commandspec.HookRef{{Hook: "spy", Commands: []string{"*"}}, {Hook: "insider", Commands: []string{"*"}}}
		m.Hooks.Before, m.Hooks.After = refs, refs
		addProbes(m)
		return nil
	}))
}

// docRun runs args and checks the document everyone sees: the dry run and
// a hook without NeedsSecrets see it without secret, the hook with it and
// the server get it as doc.
func docRun(t *testing.T, list []byte, label, secret, doc, stdin string, args ...string) {
	t.Helper()
	for _, dry := range []bool{true, false} {
		e := newEnv(t, list)
		for _, f := range []string{"echo", "note", "signIn", "keep", "store", "user"} {
			e.fake.on(f, `"ok"`)
		}
		var spied, insider []string
		e.setup = func(a *App) {
			a.Hook("spy", func(h *HookCtx) error { spied = append(spied, h.Document); return nil })
			a.Hook("insider", func(h *HookCtx) error { insider = append(insider, h.Document); return nil }, NeedsSecrets)
			a.Handle("probe query", func(c *Ctx) error { return c.Query(doc, nil, nil) })
			a.Handle("probe read", func(c *Ctx) error {
				s, err := c.ReadSecret("Key:", "reason-stdin")
				if err != nil {
					return err
				}
				return c.Query(strings.ReplaceAll(doc, secret, s), nil, nil)
			})
		}
		run := args
		if dry {
			run = append(append([]string{}, args...), "--dry-run")
		}
		r := e.run(stdin, run...)
		if r.code != 0 || strings.Contains(r.stdout+r.stderr, secret) {
			t.Errorf("%s (dry run %v): exit %d, stdout %s stderr %s", label, dry, r.code, r.stdout, r.stderr)
			continue
		}
		if dry {
			if e.sent != 0 || !strings.Contains(r.stdout, redacted) {
				t.Errorf("%s: sent %d, dry-run line %s; want nothing sent and [redacted]", label, e.sent, r.stdout)
			}
			continue
		}
		if len(spied) != 2 || len(insider) != 2 {
			t.Errorf("%s: hooks ran %d and %d times", label, len(spied), len(insider))
		}
		for _, s := range spied {
			if strings.Contains(s, secret) || !strings.Contains(s, redacted) {
				t.Errorf("%s: a hook without NeedsSecrets saw %s", label, s)
			}
		}
		reqs := e.fake.requests()
		if len(reqs) != 1 || reqs[0].Query != doc || insider[0] != doc || insider[1] != doc {
			t.Errorf("%s: the document sent, or the one the hook with NeedsSecrets saw, is not the one given: %+v", label, reqs)
		}
	}
}

// Blind test 5, F6: a secret argument's value written into a document was
// sent from --query (while --var refused it), and printed in clear by
// --dry-run and given to hooks without NeedsSecrets from every source.
// Every place such a value can stand (literalDocs) × every way a document
// comes in: --query is exit 2 with nothing sent, a file, stdin and
// Ctx.Query send it as it is and show it as [redacted]. A value the run
// read as a secret (Ctx.ReadSecret) is hidden wherever the document holds
// it, in a plain argument, a longer text, a comment, a number or broken
// text.
func TestSecretWrittenInADocumentIsHidden(t *testing.T) {
	t.Parallel()
	list := docSecretList(t)
	const secret = "hunter2_doc"
	for _, d := range literalDocs {
		doc := fmt.Sprintf(d.doc, secret)
		file := filepath.Join(t.TempDir(), "op.graphql")
		if err := os.WriteFile(file, []byte(doc), 0o600); err != nil {
			t.Fatal(err)
		}
		docRun(t, list, d.name+" --file", secret, doc, "", "api", "graphql", "--file", file)
		docRun(t, list, d.name+" --file -", secret, doc, doc, "api", "graphql", "--file", "-")
		docRun(t, list, d.name+" Ctx.Query", secret, doc, "", "probe", "query")
		for _, dry := range []string{"--dry-run", "--no-headers"} {
			e := newEnv(t, list)
			e.setup = quietProbes
			r := e.run("", "api", "graphql", "--query", doc, dry)
			if r.code != commandspec.ExitUsage || e.sent != 0 || strings.Contains(r.stdout+r.stderr, secret) || !strings.Contains(r.stderr, "--var-stdin") {
				t.Errorf("%s --query %s: exit %d, sent %d, stdout %s stderr %s; want exit 2 naming --var-stdin", d.name, dry, r.code, e.sent, r.stdout, r.stderr)
			}
		}
	}
	for _, d := range []literalDoc{
		{"plain argument", `{ note(text: "%s") }`},
		{"longer text", `{ note(text: "Bearer %s!") }`},
		{"block string", `{ note(text: """ key: %s """) }`},
		{"comment", "{ note(text: \"x\") # the key is %s\n}"},
		{"broken text", `{ note(text: "%s") `},
	} {
		doc := fmt.Sprintf(d.doc, secret)
		docRun(t, list, "read secret, "+d.name, secret, doc, secret+"\n", "probe", "read", "--reason-stdin")
	}
	docRun(t, list, "read secret, number", "90210", `{ note(text: "x", n: 90210) }`, "90210\n", "probe", "read", "--reason-stdin")
	odd := `a" n: 1 text: "b`
	docRun(t, list, "read secret that closes its quotes", odd, `{ note(text: "`+odd+`") }`, odd+"\n", "probe", "read", "--reason-stdin")
}

// A document with no secret is shown byte for byte, and a null in a secret
// argument's place is no secret, on --query too.
func TestDocumentWithoutSecretsIsShownAsItIs(t *testing.T) {
	t.Parallel()
	list := docSecretList(t)
	for _, doc := range []string{
		"query  Q {\n  # été\n  note(text: \"a\\\"b\", n: 1)\n}",
		`{ echo(message: null) }`,
		`mutation { signIn(input: {user: "alice", password: null}) }`,
		`query($m: String) { echo(message: $m) }`,
	} {
		inv := &invocation{list: decodeList(t, list)}
		if got := inv.shownDocument(doc, nil); got != doc {
			t.Errorf("shown as %s, want %s", got, doc)
		}
		if err := inv.admitTypedDocument(doc); err != nil {
			t.Errorf("%s: %v", doc, err)
		}
	}
}
