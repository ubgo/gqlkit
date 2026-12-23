package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// wrongShapeSDL answers an object, a list, an interface, a scalar, a
// custom JSON scalar and a page, with secret fields at three depths.
const wrongShapeSDL = `
scalar JSON
interface Node { id: ID! }
type Key implements Node { id: ID! code: String }
type Team implements Node { id: ID! token: String keys: [Key!] }
type Project { id: ID! token: String meta: JSON team: Team }
type Page { items: [Project!] next: String }
type Query {
  project(id: ID): Project
  projects: [Project!]
  grid: [[Project!]]
  node(id: ID): Node
  title: String
  titles: [String!]
  blob: JSON
  page(limit: Int, cursor: String): Page
}
type Mutation { rotate(id: ID): Project }`

func wrongShapeList(t *testing.T) *commandspec.List {
	t.Helper()
	return decodeList(t, genListWith(t, wrongShapeSDL, commandgen.Config{Scalars: map[string]string{"JSON": commandspec.ArgJSON}}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Secrets.Fields = []string{"Project.token", "Team.token", "Key.code"}
		m.Output.Formats = map[string]*commandspec.Format{
			"self":  {Kind: commandspec.FormatLines, Path: "."},
			"text":  {Kind: commandspec.FormatTemplate, Text: "{{.}}\n"},
			"gofmt": {Kind: commandspec.FormatGo},
		}
		for _, n := range []string{"ask", "calls"} {
			m.Add(&commandspec.Command{Name: n, Kind: commandspec.KindCustom, Summary: "Send " + n, Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, MoreArgs: true}})
		}
		return m.Page(m.Field("page"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "limit", Cursor: "cursor", Next: ".next", Items: ".items"})
	})))
}

// wrongAt is one place of an answer: the data with v put there, and the
// place as the error names it.
type wrongAt struct {
	name  string
	field string // the root field
	cmd   []string
	doc   string
	put   func(v string) string
	at    string
	// takes are the kinds of value that belong there; null does everywhere.
	takes []string
	// raw: what a document written by hand takes there too, since it does
	// not say its field's type (a root list or scalar).
	raw []string
}

const wrongSel = "id token meta team { id token keys { id code } }"

var wrongPlaces = []wrongAt{
	{"data", "project", []string{"project"}, "{ project { " + wrongSel + " } }", func(v string) string { return v }, "data is", []string{"object"}, nil},
	{"object", "project", []string{"project"}, "{ project { " + wrongSel + " } }", func(v string) string { return `{"project":` + v + `}` }, "data.project is", []string{"object"}, []string{"list"}},
	{"mutation", "rotate", []string{"rotate"}, "mutation { rotate { " + wrongSel + " } }", func(v string) string { return `{"rotate":` + v + `}` }, "data.rotate is", []string{"object"}, []string{"list"}},
	{"list", "projects", []string{"projects"}, "{ projects { " + wrongSel + " } }", func(v string) string { return `{"projects":` + v + `}` }, "data.projects is", []string{"list"}, []string{"object"}},
	{"list item", "projects", []string{"projects"}, "{ projects { " + wrongSel + " } }", func(v string) string { return `{"projects":[{"id":"1"},` + v + `]}` }, "data.projects[1] is", []string{"object"}, []string{"list"}},
	{"list of lists", "grid", []string{"grid"}, "{ grid { " + wrongSel + " } }", func(v string) string { return `{"grid":[` + v + `]}` }, "data.grid[0] is", []string{"list"}, []string{"object"}},
	{"nested object", "project", []string{"project"}, "{ project { " + wrongSel + " } }", func(v string) string { return `{"project":{"id":"1","team":` + v + `}}` }, "data.project.team is", []string{"object", "list"}, nil},
	{"nested list item", "project", []string{"project"}, "{ project { " + wrongSel + " } }", func(v string) string { return `{"project":{"team":{"keys":[` + v + `]}}}` }, "data.project.team.keys[0] is", []string{"object", "list"}, nil},
	{"interface", "node", []string{"node"}, "{ node { __typename ...T } } fragment T on Team { keys { code } }", func(v string) string { return `{"node":` + v + `}` }, "data.node is", []string{"object"}, []string{"list"}},
	{"__typename", "node", []string{"node", "--select", "__typename id"}, "{ node { __typename id } }", func(v string) string { return `{"node":{"__typename":` + v + `}}` }, "data.node.__typename is", []string{"text"}, nil},
	{"alias", "project", []string{"project", "--select", "mine: team { t: token }"}, "{ project { mine: team { t: token } } }", func(v string) string { return `{"project":{"mine":` + v + `}}` }, "data.project.mine is", []string{"object", "list"}, nil},
	{"inline fragment", "node", []string{"node", "--select", "... on Team { keys { code } }"}, "{ node { ... on Team { keys { code } } } }", func(v string) string { return `{"node":{"keys":` + v + `}}` }, "data.node.keys is", []string{"object", "list"}, nil},
	{"scalar", "title", []string{"title"}, "{ title }", func(v string) string { return `{"title":` + v + `}` }, "data.title is", []string{"text", "number"}, []string{"object", "list"}},
	{"scalar item", "titles", []string{"titles"}, "{ titles }", func(v string) string { return `{"titles":["a",` + v + `]}` }, "data.titles[1] is", []string{"text", "number"}, []string{"object", "list"}},
	{"JSON scalar", "blob", []string{"blob"}, "{ blob }", func(v string) string { return `{"blob":` + v + `}` }, "", []string{"text", "number", "object", "list"}, nil},
	{"JSON field", "project", []string{"project"}, "{ project { " + wrongSel + " } }", func(v string) string { return `{"project":{"id":"1","meta":` + v + `}}` }, "", []string{"text", "number", "object", "list"}, nil},
	{"page", "page", []string{"page", "--all"}, "{ page { items { " + wrongSel + " } next } }", func(v string) string { return `{"page":` + v + `}` }, "data.page is", []string{"object"}, []string{"list"}},
	{"page item", "page", []string{"page", "--all"}, "{ page { items { " + wrongSel + " } next } }", func(v string) string { return `{"page":{"items":[` + v + `],"next":null}}` }, "data.page.items[0] is", []string{"object", "list"}, nil},
}

const shapeSentinel = "SEKRET-SHAPE"

// wrongValues are a value of each kind, holding the sentinel where it can;
// an object is a double-encoded answer's inside.
var wrongValues = map[string]string{
	"text":   `"{\"token\":\"` + shapeSentinel + `\"}"`,
	"number": "41999",
	"list":   `[{"note":"` + shapeSentinel + `"}]`,
	"object": `{"token":"` + shapeSentinel + `","code":"` + shapeSentinel + `"}`,
	"null":   "null",
}

// runShape runs wrongShapeList's app over a server that answers data, with
// its after hook when given.
func runShape(t *testing.T, l *commandspec.List, data string, after func(*HookCtx) error, masked, tty bool, args ...string) result {
	t.Helper()
	return runAnswer(t, l, data, after, nil, masked, tty, args...)
}

// runShapeWith runs an app of one custom command, show, over a server that
// answers data.
func runShapeWith(t *testing.T, l *commandspec.List, data string, masked bool, show func(*Ctx) error, args ...string) result {
	t.Helper()
	return runAnswer(t, l, data, nil, map[string]func(*Ctx) error{"show": show}, masked, false, args...)
}

func runAnswer(t *testing.T, l *commandspec.List, data string, after func(*HookCtx) error, handlers map[string]func(*Ctx) error, masked, tty bool, args ...string) result {
	t.Helper()
	send := func(context.Context, *cobra.Command, Request) (*Response, error) {
		return &Response{Data: json.RawMessage(data)}, nil
	}
	l = commandspec.Clone(l)
	if after != nil {
		l.Hooks.After = []commandspec.HookRef{{Hook: "after", Commands: []string{"*"}}}
	}
	var out, errOut strings.Builder
	a, err := Mount(&cobra.Command{Use: "acme"}, l, Options{Send: send, Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut, Terminal: &Terminal{Out: tty}, MaskSecrets: func() bool { return masked }})
	if err != nil {
		t.Fatal(err)
	}
	a.Format("gofmt", func(w io.Writer, data any) error {
		b, err := json.Marshal(data)
		_, _ = fmt.Fprintf(w, "%s\n", b)
		return err
	})
	for name, h := range handlers {
		a.Handle(name, h)
	}
	if handlers != nil {
		code := a.Run(args)
		return result{code: code, stdout: out.String(), stderr: errOut.String()}
	}
	a.Handle("ask", func(c *Ctx) error {
		var raw json.RawMessage
		if err := c.Query(c.Args[0], nil, &raw); err != nil {
			return err
		}
		return c.Print(raw)
	})
	a.Handle("calls", func(c *Ctx) error {
		call := c.Call
		if len(c.Args) > 1 {
			call = c.CallAll
		}
		res, err := call(c.Args[0], nil)
		if err != nil {
			return err
		}
		return c.Print(res)
	})
	if after != nil {
		a.Hook("after", after)
	}
	code := a.Run(args)
	return result{code: code, stdout: out.String(), stderr: errOut.String()}
}

// TestWrongShapedAnswerIsRefused (class guard, F2 and F71 of blind test
// 5): a value of every kind × every place of an answer (the data, a root
// object, list, list item, list of lists, mutation, interface, scalar and
// JSON scalar, a nested object and list item, an alias, a fragment, a page
// and its item) × a generated command, c.Call, c.Query and api graphql ×
// every format × terminal or pipe × the mask mode. A kind that does not
// belong there is exit 1, code api_error, naming the place, with nothing
// printed and no value in the line; one that does is never refused as a
// shape. A string for an object printed raw, with exit 0, its secrets
// included, in the mask mode too.
func TestWrongShapedAnswerIsRefused(t *testing.T) {
	t.Parallel()
	l := wrongShapeList(t)
	formats := []string{"", "json", "yaml", "table", "self", "text", "gofmt"}
	for _, p := range wrongPlaces {
		t.Run(p.name, func(t *testing.T) {
			t.Parallel()
			walkWrongPlace(t, l, formats, p)
		})
	}
}

func walkWrongPlace(t *testing.T, l *commandspec.List, formats []string, p wrongAt) {
	refused := 0
	for kind, v := range wrongValues {
		for _, way := range []string{"generated", "call", "query", "api"} {
			args := p.cmd
			takes := append([]string{"null"}, p.takes...)
			switch way {
			case "call":
				if len(p.cmd) > 1 && p.cmd[1] == "--select" {
					continue // Call takes no selection
				}
				args = append([]string{"calls"}, strings.ReplaceAll(strings.Join(p.cmd, " "), "--", ""))
				args = append(args[:1], strings.Fields(args[1])...)
			case "query":
				args, takes = []string{"ask", p.doc}, append(takes, p.raw...)
			case "api":
				args, takes = []string{"api", "graphql", "--query", p.doc}, append(takes, p.raw...)
			}
			for _, f := range formats {
				for _, mode := range []string{"", "tty", "mask"} {
					run := slices.Clone(args)
					if f != "" {
						run = append(run, "-o", f)
					}
					r := runShape(t, l, p.put(v), nil, mode == "mask", mode == "tty", run...)
					label := fmt.Sprintf("%s: %s, %q %s", p.name, kind, run, mode)
					if r.code == commandspec.ExitUsage {
						continue // a format this command does not take
					}
					if strings.Contains(r.stderr, shapeSentinel) || strings.Contains(r.stderr, "41999") {
						t.Errorf("%s: the error line holds a value: %s", label, r.stderr)
					}
					if slices.Contains(takes, kind) {
						if strings.Contains(r.stderr, "wrong shape") {
							t.Errorf("%s: refused: %s", label, r.stderr)
						}
						continue
					}
					refused++
					if r.code != commandspec.ExitAPIError || r.stdout != "" {
						t.Errorf("%s: exit %d %q %s, want exit 1 and nothing printed", label, r.code, r.stdout, r.stderr)
						continue
					}
					if e := r.errLine(t); e.Code != commandspec.CodeAPIError || !strings.Contains(e.Message, p.at) {
						t.Errorf("%s: %s, want api_error naming %q", label, r.stderr, p.at)
					}
				}
			}
		}
	}
	if refused == 0 && p.at != "" {
		t.Error("no run was refused: the walk checks nothing")
	}
}

// TestWrongShapeEdges: a missing root field, data that is not JSON, an
// after hook that repairs or breaks the answer, an answer with errors, and
// a document whose fragments contain themselves.
func TestWrongShapeEdges(t *testing.T) {
	t.Parallel()
	l := wrongShapeList(t)
	repair := func(h *HookCtx) error {
		var inner string
		if json.Unmarshal(h.Data, &inner) == nil {
			h.Data = json.RawMessage(inner)
		}
		return nil
	}
	spoilt := func(h *HookCtx) error {
		h.Data = json.RawMessage(`{"project":"` + shapeSentinel + `"}`)
		return nil
	}
	for _, tc := range []struct {
		name, data string
		after      func(*HookCtx) error
		args       []string
		exit       int
		says       string
	}{
		{"no root field", `{"other":1}`, nil, []string{"project"}, 1, "the answer has no project"},
		{"not JSON", `{"project":`, nil, []string{"project"}, 1, "not JSON"},
		{"encoded twice", `"{\"project\":{\"id\":\"1\"}}"`, nil, []string{"project"}, 1, "data is text"},
		{"encoded twice, repaired by a hook", `"{\"project\":{\"id\":\"1\"}}"`, repair, []string{"project"}, 0, ""},
		{"broken by a hook", `{"project":{"id":"1"}}`, spoilt, []string{"project"}, 1, "data.project is text"},
		{"fragments of themselves", `{"project":{"team":{"id":"1","token":"` + shapeSentinel + `"}}}`, nil,
			[]string{"api", "graphql", "--query", "{ project { ...P } } fragment P on Project { ...P team { ...T } } fragment T on Team { ...T id token }"}, 0, ""},
	} {
		r := runShape(t, l, tc.data, tc.after, true, false, tc.args...)
		if r.code != tc.exit || !strings.Contains(r.stderr, tc.says) || strings.Contains(r.stdout+r.stderr, shapeSentinel) {
			t.Errorf("%s: exit %d %q %s, want exit %d saying %q", tc.name, r.code, r.stdout, r.stderr, tc.exit, tc.says)
		}
	}
}

// BenchmarkAdmitAnswer: the check beside the decoding it goes with.
func BenchmarkAdmitAnswer(b *testing.B) {
	rows := strings.Repeat(`{"id":"1","token":"t","meta":{"a":[1,2]},"team":{"id":"1","token":"t","keys":[{"id":"1","code":"c"}]}},`, 20000)
	raw := json.RawMessage(`{"projects":[` + strings.TrimSuffix(rows, ",") + `]}`)
	for _, doc := range []string{"", "{ projects { " + wrongSel + " } }"} {
		b.Run(fmt.Sprintf("document %v", doc != ""), func(b *testing.B) {
			for b.Loop() {
				if _, err := admitAnswer(&call{command: "x", doc: doc}, &Response{Data: raw}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
