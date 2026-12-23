package commands

import (
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// rawSDL has a secret argument (echo's message), a secret field of an
// input object (signIn's input.password) and a plain argument (note's
// text) a handler may pass a secret it read to.
const rawSDL = `
input Login { user: String! password: String! }
type Query { echo(message: String!): String note(text: String): String resolved(key: String): String valued(key: String): String }
type Mutation { signIn(input: Login!): String }
`

// rawWay is one way a document written by hand reaches the runner with a
// secret in its variables: the command line, its stdin, the handler's
// document and variables, and the secret that must never be shown.
type rawWay struct {
	name  string
	args  []string
	stdin string
	doc   string
	vars  map[string]any
	// before is put before the secret read, in one text ("Bearer ").
	before string
}

// Blind test 4, E1: a secret argument's value passed in a document
// written by hand (api graphql --var-stdin, Ctx.Query, a value the
// handler read with Ctx.ReadSecret) was printed in clear by --dry-run and
// given to hooks without NeedsSecrets, while the generated command
// redacted the same value. Every raw-document way (api graphql's
// --var-stdin to a secret argument, to a field of an input literal, as a
// whole input object; Ctx.Query with a variable for a secret argument, an
// input literal's secret field, a whole input object, a root field
// selected through a fragment; a secret read with Ctx.ReadSecret passed
// to a plain argument) shows [redacted] in the dry-run line, the before
// hook and the after hook; a hook with NeedsSecrets sees the value, the
// server gets it, and a before hook's other edits are kept.
func TestRawDocumentsRedactSecretsLikeGeneratedOnes(t *testing.T) {
	t.Parallel()
	const secret = "hunter2-raw"
	login := `{"user":"alice","password":"` + secret + `"}`
	ways := []rawWay{
		{name: "api --var-stdin secret argument", args: []string{"api", "graphql", "--query", `query($m: String!){ echo(message: $m) }`, "--var-stdin", "m"}, stdin: secret + "\n"},
		{name: "api --var-stdin input literal field", args: []string{"api", "graphql", "--query", `mutation($p: String!){ signIn(input: {user: "alice", password: $p}) }`, "--var-stdin", "p"}, stdin: secret + "\n"},
		{name: "api --var-stdin whole input", args: []string{"api", "graphql", "--query", `mutation($in: Login!){ signIn(input: $in) }`, "--var-stdin", "in"}, stdin: login + "\n"},
		{name: "Ctx.Query secret argument", args: []string{"probe", "query"}, doc: `query($m: String!){ echo(message: $m) }`, vars: map[string]any{"m": secret}},
		{name: "Ctx.Query input literal field", args: []string{"probe", "query"}, doc: `mutation($p: String!){ signIn(input: {user: "alice", password: $p}) }`, vars: map[string]any{"p": secret}},
		{name: "Ctx.Query whole input", args: []string{"probe", "query"}, doc: `mutation($in: Login!){ signIn(input: $in) }`, vars: map[string]any{"in": map[string]any{"user": "alice", "password": secret}}},
		{name: "Ctx.Query through a fragment", args: []string{"probe", "query"}, doc: `query($m: String!){ note(text: "x") ...F } fragment F on Query { echo(message: $m) }`, vars: map[string]any{"m": secret}},
		{name: "Ctx.ReadSecret to a plain argument", args: []string{"probe", "read", "--reason-stdin"}, stdin: secret + "\n", doc: `query($t: String){ note(text: $t) }`},
		{name: "Ctx.ReadSecret in a longer text", args: []string{"probe", "read", "--reason-stdin"}, stdin: secret + "\n", doc: `query($t: String){ note(text: $t) }`, before: "Bearer "},
	}
	list := genList(t, rawSDL, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Field("echo").Arg("message").Secret = true
		m.Field("signIn").Arg("input.password").Secret = true
		m.Hooks.Before = []commandspec.HookRef{{Hook: "spy", Commands: []string{"*"}}, {Hook: "insider", Commands: []string{"*"}}}
		m.Hooks.After = []commandspec.HookRef{{Hook: "spy", Commands: []string{"*"}}, {Hook: "insider", Commands: []string{"*"}}}
		addProbes(m)
		// Lookups a dry run lists: a resolver whose document passes an app
		// value to the secret argument, and a value whose function asks
		// the server (commands.Query) with the secret.
		m.Values["sv"] = &commandspec.Value{Flag: commandspec.Ptr("")}
		m.Values["vq"] = &commandspec.Value{Flag: commandspec.Ptr("")}
		m.Arguments["rk"] = &commandspec.ListBinding{Resolve: &commandspec.Resolve{Query: `query($sv: String!){ echo(message: $sv) }`, Uses: []string{"sv"}, Pick: ".echo"}}
		a := m.Field("resolved").Arg("key")
		a.Source, a.HiddenFlag = &commandspec.ArgSource{Resolve: "rk"}, true
		return m.Fill(m.Field("valued"), "key", "vq")
	}))
	// The lookups a dry run lists show the secret as [redacted].
	names := map[string]string{}
	for _, c := range decodeList(t, list).Commands {
		names[c.Field] = c.Name
	}
	for _, field := range []string{"resolved", "valued"} {
		cmd := names[field]
		e := newEnv(t, list)
		e.appValues = map[string]string{"sv": secret}
		e.value = func(ctx context.Context, _ *cobra.Command, name string) (string, bool, error) {
			switch name {
			case "sv":
				return secret, true, nil
			case "vq":
				_, err := Query(ctx, `query($m: String!){ echo(message: $m) }`, map[string]any{"m": secret})
				return "", false, err
			}
			return "", false, nil
		}
		e.setup = quietProbes
		r := e.run("", append(strings.Fields(cmd), "--dry-run")...)
		if r.code != 0 || e.sent != 0 || strings.Contains(r.stdout+r.stderr, secret) || !strings.Contains(r.stdout, `"lookups"`) || !strings.Contains(r.stdout, redacted) {
			t.Errorf("%s --dry-run: exit %d, sent %d, stdout %s stderr %s; want the lookup listed with [redacted]", cmd, r.code, e.sent, r.stdout, r.stderr)
		}
	}
	for _, w := range ways {
		for _, dry := range []bool{true, false} {
			label := w.name + map[bool]string{true: " --dry-run", false: ""}[dry]
			e := newEnv(t, list)
			for _, f := range []string{"echo", "signIn", "note"} {
				e.fake.on(f, `"ok"`)
			}
			var mu sync.Mutex
			var spied, insider []string
			e.setup = func(a *App) {
				a.Hook("spy", func(h *HookCtx) error {
					b, _ := json.Marshal(h.Variables)
					mu.Lock()
					spied = append(spied, string(b))
					mu.Unlock()
					if h.Phase == PhaseBefore {
						h.Variables["edited"] = "by-spy" // an edit the hook may make
					}
					return nil
				})
				a.Hook("insider", func(h *HookCtx) error {
					b, _ := json.Marshal(h.Variables)
					mu.Lock()
					insider = append(insider, string(b))
					mu.Unlock()
					return nil
				}, NeedsSecrets)
				a.Handle("probe query", func(c *Ctx) error { return c.Query(w.doc, w.vars, nil) })
				a.Handle("probe read", func(c *Ctx) error {
					s, err := c.ReadSecret("Reason:", "reason-stdin")
					if err != nil {
						return err
					}
					return c.Query(w.doc, map[string]any{"t": w.before + s}, nil)
				})
			}
			args := append([]string{}, w.args...)
			if dry {
				args = append(args, "--dry-run")
			}
			r := e.run(w.stdin, args...)
			if r.code != 0 {
				t.Errorf("%s: exit %d, stderr %s", label, r.code, r.stderr)
				continue
			}
			if strings.Contains(r.stdout+r.stderr, secret) {
				t.Errorf("%s: the secret was printed: stdout %s stderr %s", label, r.stdout, r.stderr)
			}
			if dry {
				if e.sent != 0 || !strings.Contains(r.stdout, redacted) {
					t.Errorf("%s: sent %d, dry-run line %s, want nothing sent and [redacted]", label, e.sent, r.stdout)
				}
				continue
			}
			mu.Lock()
			for _, s := range spied {
				if strings.Contains(s, secret) || !strings.Contains(s, redacted) {
					t.Errorf("%s: a hook without NeedsSecrets saw %s", label, s)
				}
			}
			for _, s := range insider {
				if !strings.Contains(s, secret) {
					t.Errorf("%s: the hook with NeedsSecrets saw %s, not the secret", label, s)
				}
			}
			if len(spied) != 2 || len(insider) != 2 {
				t.Errorf("%s: hooks ran %d and %d times, want 2 each", label, len(spied), len(insider))
			}
			mu.Unlock()
			reqs := e.fake.requests()
			if len(reqs) != 1 {
				t.Errorf("%s: sent %d requests", label, len(reqs))
				continue
			}
			b, _ := json.Marshal(reqs[0].Variables)
			if !strings.Contains(string(b), secret) || strings.Contains(string(b), redacted) || reqs[0].Variables["edited"] != "by-spy" {
				t.Errorf("%s: sent %s, want the real secret and the hook's edit", label, b)
			}
		}
	}
}

// addProbes adds the commands "probe query" and "probe read
// --reason-stdin", whose handlers send a document.
func addProbes(m *commandgen.Model) {
	m.Add(&commandspec.Command{Name: "probe query", Kind: commandspec.KindCustom, Summary: "Send a document", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
	m.Add(&commandspec.Command{Name: "probe read", Kind: commandspec.KindCustom, Summary: "Read a secret and send it", Custom: &commandspec.CustomSpec{
		Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{"reason-stdin": {Type: commandspec.CustomFlagBool}},
	}})
}

// quietProbes registers the hooks spy and insider and the addProbes
// handlers, all doing nothing.
func quietProbes(a *App) {
	for _, h := range []string{"spy", "insider"} {
		a.Hook(h, func(*HookCtx) error { return nil })
	}
	for _, c := range []string{"probe query", "probe read"} {
		a.Handle(c, func(*Ctx) error { return nil })
	}
}

// callsMethod reports a call of the method name (inv.shownRaw).
func callsMethod(fn ast.Expr, name string) bool {
	sel, ok := fn.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == name
}

// Blind test 4, E1 (structure): every request the runner builds carries
// its secret variables. A call is built in one of three places, each of
// which fills secretVars: a generated command (exec.go), Ctx.Call
// (ctx.go), and a document written by hand (admitRaw in instage_api.go, for
// api graphql, Ctx.Query, resolver and value lookups). A new &call{...}
// anywhere else would be a document whose secrets nobody looked for. A
// lookup a dry run lists and does not send shows its variables through
// shownRaw.
func TestEveryCallKnowsItsSecrets(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	built := 0
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			id, isID := lit.Type.(*ast.Ident)
			if !isID {
				return true
			}
			if id.Name == "dryLookup" {
				for _, el := range lit.Elts {
					kv, ok := el.(*ast.KeyValueExpr)
					k, isKey := kv.Key.(*ast.Ident)
					if !ok || !isKey {
						continue
					}
					want := map[string]string{"Document": "shownDocument", "Variables": "shownRaw"}[k.Name]
					if want == "" {
						continue
					}
					if c, ok := kv.Value.(*ast.CallExpr); !ok || !callsMethod(c.Fun, want) {
						t.Errorf("%s lists a dry-run lookup's %s as given; pass it through %s", fset.Position(lit.Pos()), k.Name, want)
					}
				}
				return true
			}
			if id.Name != "call" {
				return true
			}
			built++
			for _, el := range lit.Elts {
				if kv, ok := el.(*ast.KeyValueExpr); ok {
					if k, ok := kv.Key.(*ast.Ident); ok && k.Name == "secretVars" {
						return true
					}
				}
			}
			t.Errorf("%s builds a call without its secret variables; use admitRaw for a document written by hand", fset.Position(lit.Pos()))
			return true
		})
	}
	if built == 0 {
		t.Fatal("found no call literal: the guard looks at nothing")
	}
}
