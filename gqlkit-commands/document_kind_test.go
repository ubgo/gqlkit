package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const kindSDL = `type Item { id: ID! name: String } type Query { item(mk: ID): Item } type Mutation { mk(name: String): Item } type Subscription { tick: Item }`

// kindDocs are ways to write a document around one operation (OP): what
// stands before and after it says nothing of its kind.
var kindDocs = map[string]string{
	"alone":                      "OP",
	"a byte order mark":          "\ufeffOP",
	"blanks and commas":          " \r\n\t,, OP",
	"a comment":                  "# query { item { id } }\nOP",
	"a comment that names one":   "# mutation { mk { id } }\nOP",
	"a fragment before":          "fragment F on Item { id } OP",
	"a fragment called mutation": "fragment mutation on Item { id } OP",
	"two fragments before":       "fragment F on Item { ...query }\n#x\nfragment query on Item { id } OP",
	"a fragment after":           "OP fragment F on Item { id }",
	"a description":              `"mutation it is not" OP`,
	"a block description":        "\"\"\"\nmutation { mk { id } }\n\"\"\"\nOP",
	"a described fragment":       `"d" fragment F on Item { id } OP`,
}

// kindOps are operations of each kind and what sending one may do.
var kindOps = []struct{ op, kind string }{
	{"mutation { mk { id } }", commandspec.KindMutation},
	{"mutation query { mk { id } }", commandspec.KindMutation},
	{"mutation M($a: Item = {query: {b: 1}}) @d(x: {y: 1}) { mk { id } }", commandspec.KindMutation},
	{"mutation{mk(name:\"{ \\\" }\"){id}}", commandspec.KindMutation},
	{"query { item { id } }", commandspec.KindQuery},
	{"query mutation { item { id } }", commandspec.KindQuery},
	{"query Q($mutation: ID) @mutation { item(mk: $mutation) { mutation: id } }", commandspec.KindQuery},
	{"{ mutation: item { id } }", commandspec.KindQuery},
	{"subscription { tick { id } }", commandspec.KindQuery},
}

// TestDocumentKindEveryOrder (blind test 8, J48): the kind was read from a
// document's first word, so one that starts with a fragment or a
// description, or whose change comes second, was a query for the app's Send,
// and a sender that retries queries ran the change twice.
func TestDocumentKindEveryOrder(t *testing.T) {
	t.Parallel()
	for name, around := range kindDocs {
		for _, op := range kindOps {
			doc := strings.Replace(around, "OP", op.op, 1)
			if got := commandspec.DocumentKind(doc); got != op.kind {
				t.Errorf("%s: DocumentKind(%q) = %s, want %s", name, doc, got, op.kind)
			}
			if fault := commandspec.LookupFault(doc); (fault == "") != (op.kind == commandspec.KindQuery && !strings.HasPrefix(op.op, "subscription")) {
				t.Errorf("%s: LookupFault(%q) = %q", name, doc, fault)
			}
			// Two operations: a request names none, so any change counts.
			for _, second := range kindOps {
				want := op.kind
				if second.kind == commandspec.KindMutation {
					want = second.kind
				}
				both := doc + "\n" + second.op
				if got := commandspec.DocumentKind(both); got != want {
					t.Errorf("%s: DocumentKind(%q) = %s, want %s", name, both, got, want)
				}
				if commandspec.LookupFault(both) == "" {
					t.Errorf("%s: LookupFault(%q) takes two operations", name, both)
				}
			}
		}
	}
	// One that cannot be read to its end: a server refuses it, and if it does
	// not, the change it names may run.
	for doc, want := range map[string]string{
		`{ item(mk: "x) { id } } mutation { mk { id } }`: commandspec.KindMutation,
		`{ item(mk: "x) { id } }`:                        commandspec.KindQuery,
		`} mutation { mk { id } }`:                       commandspec.KindMutation,
		`zork mutation { mk { id } }`:                    commandspec.KindMutation,
		"mutation":                                       commandspec.KindMutation,
	} {
		if got := commandspec.DocumentKind(doc); got != want {
			t.Errorf("DocumentKind(%q) = %s, want %s", doc, got, want)
		}
	}
}

// TestEveryWayInSaysItsKind sends each document by every way one comes in:
// what Send, a hook's request, a dry run and the line of a failed run say is
// the document's kind, whatever the list's Kind says.
func TestEveryWayInSaysItsKind(t *testing.T) {
	t.Parallel()
	for name, around := range kindDocs {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, op := range kindOps {
				doc := strings.Replace(around, "OP", op.op, 1)
				file := filepath.Join(t.TempDir(), "op.graphql")
				if err := os.WriteFile(file, []byte(doc), 0o600); err != nil {
					t.Fatal(err)
				}
				own := func(kind string) func(l *commandspec.List) {
					return func(l *commandspec.List) {
						c := l.Command("item get")
						c.Document, c.SelectPlaceholder, c.Kind, c.Args = doc, "", kind, nil
					}
				}
				for way, tc := range map[string]struct {
					edit  func(l *commandspec.List)
					stdin string
					args  []string
				}{
					"--query":                          {args: []string{"api", "graphql", "--query", doc}},
					"--file":                           {args: []string{"api", "graphql", "--file", file}},
					"stdin":                            {args: []string{"api", "graphql", "--file", "-"}, stdin: doc},
					"c.Query":                          {args: []string{"run"}},
					"a command's Document, a query":    {args: []string{"item", "get"}, edit: own(commandspec.KindQuery)},
					"a command's Document, a mutation": {args: []string{"item", "get"}, edit: own(commandspec.KindMutation)},
				} {
					e := newEnv(t, genList(t, kindSDL))
					e.edit = func(l *commandspec.List) {
						l.Commands = append(l.Commands, runCommand(nil))
						if tc.edit != nil {
							tc.edit(l)
						}
					}
					e.setup = func(a *App) { a.Handle("run", func(c *Ctx) error { return c.Query(doc, nil, nil) }) }
					sent := ""
					e.sendErrFor = func(req Request) error { sent = req.Kind; return errors.New("lost") }
					at := fmt.Sprintf("%s, %q", way, doc)
					r := e.run(tc.stdin, tc.args...)
					if sent != op.kind || r.code != commandspec.ExitUnavailable {
						t.Errorf("%s: Send got the kind %q, want %s: exit %d %s", at, sent, op.kind, r.code, r.stderr)
					}
					if said := strings.Contains(r.stderr, saidMay); said != (op.kind == commandspec.KindMutation) {
						t.Errorf("%s: a %s failed and the line says %s", at, op.kind, r.stderr)
					}
					var dry struct{ Kind string }
					r = e.run(tc.stdin, append(tc.args, "--dry-run")...)
					if err := json.Unmarshal([]byte(r.stdout), &dry); err != nil || dry.Kind != op.kind {
						t.Errorf("%s: the dry run says %q, want %s: %s%s", at, dry.Kind, op.kind, r.stdout, r.stderr)
					}
					if tc.edit == nil {
						continue
					}
					var said struct{ Command struct{ Kind string } }
					r = e.run("", "describe", "item", "get", "--json")
					if err := json.Unmarshal([]byte(r.stdout), &said); err != nil || said.Command.Kind != op.kind {
						t.Errorf("%s: describe says %q, want %s: %s%s", at, said.Command.Kind, op.kind, r.stdout, r.stderr)
					}
				}
			}
		})
	}
}

// lookupWays put a document in each place a lookup of an argument has one.
func lookupWays(doc string) map[string]func(e *env, l *commandspec.List, a *commandspec.Arg) {
	return map[string]func(e *env, l *commandspec.List, a *commandspec.Arg){
		"Fallback": func(_ *env, l *commandspec.List, a *commandspec.Arg) {
			l.Values = map[string]*commandspec.Value{"own": {Fallback: &commandspec.Fallback{Query: doc, Pick: ".item.id"}}}
			a.Source = &commandspec.ArgSource{Value: "own"}
		},
		"Resolve": func(_ *env, l *commandspec.List, a *commandspec.Arg) {
			look := &commandspec.Resolve{Query: doc, Pick: ".item.id"}
			l.Arguments = map[string]*commandspec.ListBinding{"own": {Resolve: look}}
			a.Source = &commandspec.ArgSource{Resolve: "own"}
		},
		"commands.Query": func(e *env, l *commandspec.List, a *commandspec.Arg) {
			l.Values = map[string]*commandspec.Value{"own": {}}
			a.Source = &commandspec.ArgSource{Value: "own"}
			e.value = func(ctx context.Context, _ *cobra.Command, _ string) (string, bool, error) {
				_, err := Query(ctx, doc, nil)
				return "i1", err == nil, err
			}
		},
	}
}

// TestALookupNeverChanges: a lookup is sent before the confirmation and by
// commands that only read. One that Go code made a change or a subscription
// (the generator refuses a list's own) ends the run with nothing sent, in a
// dry run too. Two operations: one_operation_test.go.
func TestALookupNeverChanges(t *testing.T) {
	t.Parallel()
	docs := map[string]string{}
	for name, around := range kindDocs {
		for _, op := range []string{"mutation { mk { id } }", "subscription { tick { id } }"} {
			docs[name+", "+op] = strings.Replace(around, "OP", op, 1)
		}
	}
	docs["a query"] = "fragment mutation on Item { id } query { item { ...mutation } }"
	for name, doc := range docs {
		for way, set := range lookupWays(doc) {
			for _, dry := range []bool{false, true} {
				e := newEnv(t, genList(t, kindSDL))
				e.edit = func(l *commandspec.List) {
					set(e, l, l.Command("mk").Arg("name"))
				}
				e.fake.handlers["mk"] = func(gqlReq) (int, string, map[string]string) { return 200, `{"data":{"mk":{"id":"1"}}}`, nil }
				e.sendErrFor = func(req Request) error {
					if req.Command == commandspec.LookupCommand || strings.HasPrefix(req.Command, commandspec.ResolveCommand) {
						return Exit(70, "looked_up", "looked up")
					}
					return nil
				}
				args := []string{"mk"}
				if dry {
					args = append(args, "--dry-run")
				}
				r := e.run("", args...)
				at := fmt.Sprintf("%s, %s, dry run %v", way, name, dry)
				if name == "a query" {
					if want := map[bool]int{false: 70, true: 0}[dry]; r.code != want {
						t.Errorf("%s: exit %d, want %d: %s", at, r.code, want, r.stderr)
					}
					continue
				}
				if r.code != commandspec.ExitAPIError || e.sent != 0 || !strings.Contains(r.stderr, `"code":"internal"`) || !strings.Contains(r.stderr, "it holds ") || !strings.Contains(r.stderr, "own") {
					t.Errorf("%s: exit %d, %d sent, %s; want an internal error that names the lookup", at, r.code, e.sent, r.stderr)
				}
			}
		}
	}
}
