package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// TestADocumentIsOneOperationEveryWayIn (blind test 8, J48): a document with
// two operations was sent with exit 0, though a request names no operation,
// so a server that follows the spec refuses it. Every way a document comes
// in × what stands around the operations × each pair of kinds, sent and in a
// dry run: exit 2 that names both, nothing sent. The same document with its
// first operation alone, fragments beside it, is sent.
func TestADocumentIsOneOperationEveryWayIn(t *testing.T) {
	matrix(t)
	pairs := []struct{ first, second, names string }{
		{"query A { item { id } }", "query B { item { id } }", "it holds 2 operations (A, B)"},
		{"query A { item { id } }", "mutation B { mk { id } }", "it holds 2 operations (A, B)"},
		{"mutation query { mk { id } }", "{ item { id } }", "it holds 2 operations (query, one with no name)"},
		{"{ item { id } }", "mutation { mk { id } } subscription C { tick { id } }", "it holds 3 operations (one with no name, one with no name, C)"},
		{"query A { item { id } }", "{a} {b} {c} {d} query E {e} query F {f}", "it holds 7 operations (A, one with no name, one with no name, one with no name, one with no name, 2 more)"},
	}
	for name, around := range kindDocs {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, p := range pairs {
				alone := strings.Replace(around, "OP", p.first, 1)
				both := alone + "\n" + p.second
				for way, start := range documentWays(t) {
					// A list's lookup must also read: jq picks from its answer.
					_, err := parser.ParseQuery(&ast.Source{Input: alone})
					lookup := strings.HasPrefix(way, "a lookup") && (err != nil || commandspec.LookupFault(alone) != "")
					if doc := start(alone); !lookup {
						if r := doc.run(); r.code != 70 || !strings.Contains(r.stderr, "it was sent") {
							t.Errorf("%s, %s, %q: exit %d %s; want it sent", way, name, alone, r.code, r.stderr)
						}
					}
					for _, flags := range [][]string{nil, {"--dry-run"}} {
						doc := start(both)
						r := doc.run(flags...)
						if r.code != commandspec.ExitUsage || doc.sent != 0 || r.stdout != "" || !strings.Contains(r.stderr, p.names+", and a request names none: keep one") {
							t.Errorf("%s, %s, %q %v: exit %d, %d sent, %s%s; want exit 2 that says %s", way, name, both, flags, r.code, doc.sent, r.stdout, r.stderr, p.names)
						}
					}
				}
			}
		})
	}
}

// documentRun is an app with one document in one place, and the command
// line that sends it.
type documentRun struct {
	*env
	stdin string
	args  []string
}

func (d documentRun) run(flags ...string) result {
	return d.env.run(d.stdin, append(append([]string{}, d.args...), flags...)...)
}

// documentWays are the ways a document comes in.
func documentWays(t *testing.T) map[string]func(doc string) documentRun {
	app := func(edit func(e *env, l *commandspec.List), args ...string) documentRun {
		e := newEnv(t, genList(t, kindSDL))
		e.edit = func(l *commandspec.List) {
			l.Commands = append(l.Commands, runCommand(nil))
			if edit != nil {
				edit(e, l)
			}
		}
		e.setup = func(a *App) { a.Handle("run", func(*Ctx) error { return nil }) }
		e.sendErrFor = func(Request) error { return Exit(70, "sent", "it was sent") }
		return documentRun{env: e, args: args}
	}
	handler := func(h func(c *Ctx) error, edit func(l *commandspec.List)) documentRun {
		d := app(func(_ *env, l *commandspec.List) {
			if edit != nil {
				edit(l)
			}
		}, "run")
		d.setup = func(a *App) { a.Handle("run", h) }
		return d
	}
	own := func(l *commandspec.List, doc string) {
		c := l.Command("item get")
		c.Document, c.SelectPlaceholder = doc, ""
		// An argument a lookup gives: the refusal comes before it is sent.
		l.Values = map[string]*commandspec.Value{"mine": {Fallback: &commandspec.Fallback{Query: "{ item { id } }", Pick: ".item.id"}}}
		c.Args = []*commandspec.Arg{{Name: "mk", Var: "mk", Kind: commandspec.ArgString, Source: &commandspec.ArgSource{Value: "mine"}}}
	}
	source := func(set func(e *env, l *commandspec.List, a *commandspec.Arg)) documentRun {
		return app(func(e *env, l *commandspec.List) { set(e, l, l.Command("mk").Arg("name")) }, "mk")
	}
	return map[string]func(doc string) documentRun{
		"--query": func(doc string) documentRun { return app(nil, "api", "graphql", "--query", doc) },
		"--file": func(doc string) documentRun {
			file := filepath.Join(t.TempDir(), "op.graphql")
			if err := os.WriteFile(file, []byte(doc), 0o600); err != nil {
				t.Fatal(err)
			}
			return app(nil, "api", "graphql", "--file", file)
		},
		"stdin": func(doc string) documentRun {
			d := app(nil, "api", "graphql", "--file", "-")
			d.stdin = doc
			return d
		},
		"c.Query": func(doc string) documentRun {
			return handler(func(c *Ctx) error { return c.Query(doc, nil, nil) }, nil)
		},
		"a command's Document": func(doc string) documentRun {
			return app(func(_ *env, l *commandspec.List) { own(l, doc) }, "item", "get")
		},
		"c.Call": func(doc string) documentRun {
			return handler(func(c *Ctx) error { _, err := c.Call("item get", nil); return err }, func(l *commandspec.List) { own(l, doc) })
		},
		"a lookup, Fallback": func(doc string) documentRun {
			return source(func(_ *env, l *commandspec.List, a *commandspec.Arg) {
				l.Values = map[string]*commandspec.Value{"own": {Fallback: &commandspec.Fallback{Query: doc, Pick: ".item.id"}}}
				a.Source = &commandspec.ArgSource{Value: "own"}
			})
		},
		"a lookup, Resolve": func(doc string) documentRun {
			return source(func(_ *env, l *commandspec.List, a *commandspec.Arg) {
				l.Arguments = map[string]*commandspec.ListBinding{"own": {Resolve: &commandspec.Resolve{Query: doc, Pick: ".item.id"}}}
				a.Source = &commandspec.ArgSource{Resolve: "own"}
			})
		},
		"a lookup, commands.Query": func(doc string) documentRun {
			return source(func(e *env, l *commandspec.List, a *commandspec.Arg) {
				l.Values = map[string]*commandspec.Value{"own": {}}
				a.Source = &commandspec.ArgSource{Value: "own"}
				e.value = func(ctx context.Context, _ *cobra.Command, _ string) (string, bool, error) {
					_, err := Query(ctx, doc, nil)
					return "i1", err == nil, err
				}
			})
		},
	}
}

// TestSendNeedsOneOperation: the last check before Send, for a way in that
// forgot its own.
func TestSendNeedsOneOperation(t *testing.T) {
	t.Parallel()
	err := sendable("query A { a } query B { b }", nil)
	var e *Error
	if !errors.As(err, &e) || e.Exit != commandspec.ExitUsage || !strings.Contains(e.Message, "(A, B)") {
		t.Error(fmt.Sprint("two operations are sendable: ", err))
	}
	// Broken text is the server's to refuse, whatever it seems to hold.
	if err := sendable(`query A { a(x: "q) } query B { b }`, nil); err != nil {
		t.Error(err)
	}
}
