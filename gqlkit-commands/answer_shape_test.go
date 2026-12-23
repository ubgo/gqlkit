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
type Team implements Node { id: ID! token: String keys: [Key!] tags: [String!] metas: [JSON] codes: [String] }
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
		m.Secrets.Fields = []string{"Project.token", "Team.token", "Team.codes", "Key.code"}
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
	// not say its field's type (a list, a plain value).
	raw []string
}

const wrongSel = "id token meta team { id token keys { id code } tags metas codes }"

var wrongPlaces = []wrongAt{
	{"data", "project", []string{"project"}, "{ project { " + wrongSel + " } }", func(v string) string { return v }, "data is", []string{"object"}, nil},
	{"object", "project", []string{"project"}, "{ project { " + wrongSel + " } }", func(v string) string { return `{"project":` + v + `}` }, "data.project is", []string{"object"}, []string{"list"}},
	{"mutation", "rotate", []string{"rotate"}, "mutation { rotate { " + wrongSel + " } }", func(v string) string { return `{"rotate":` + v + `}` }, "data.rotate is", []string{"object"}, []string{"list"}},
	{"list", "projects", []string{"projects"}, "{ projects { " + wrongSel + " } }", func(v string) string { return `{"projects":` + v + `}` }, "data.projects is", []string{"list"}, []string{"object"}},
	{"list item", "projects", []string{"projects"}, "{ projects { " + wrongSel + " } }", func(v string) string { return `{"projects":[{"id":"1"},` + v + `]}` }, "data.projects[1] is", []string{"object"}, []string{"list"}},
	{"list of lists", "grid", []string{"grid"}, "{ grid { " + wrongSel + " } }", func(v string) string { return `{"grid":[` + v + `]}` }, "data.grid[0] is", []string{"list"}, []string{"object"}},
	{"nested object", "project", []string{"project"}, "{ project { " + wrongSel + " } }", func(v string) string { return `{"project":{"id":"1","team":` + v + `}}` }, "data.project.team is", []string{"object"}, []string{"list"}},
	{"nested list item", "project", []string{"project"}, "{ project { " + wrongSel + " } }", func(v string) string { return `{"project":{"team":{"keys":[` + v + `]}}}` }, "data.project.team.keys[0] is", []string{"object"}, []string{"list"}},
	{"interface", "node", []string{"node"}, "{ node { __typename ...T } } fragment T on Team { keys { code } }", func(v string) string { return `{"node":` + v + `}` }, "data.node is", []string{"object"}, []string{"list"}},
	{"__typename", "node", []string{"node", "--select", "__typename id"}, "{ node { __typename id } }", func(v string) string { return `{"node":{"__typename":` + v + `}}` }, "data.node.__typename is", []string{"text"}, nil},
	{"alias", "project", []string{"project", "--select", "mine: team { t: token }"}, "{ project { mine: team { t: token } } }", func(v string) string { return `{"project":{"mine":` + v + `}}` }, "data.project.mine is", []string{"object", "list"}, nil},
	{"inline fragment", "node", []string{"node", "--select", "... on Team { keys { code } }"}, "{ node { ... on Team { keys { code } } } }", func(v string) string { return `{"node":{"keys":` + v + `}}` }, "data.node.keys is", []string{"object", "list"}, nil},
	{"scalar", "title", []string{"title"}, "{ title }", func(v string) string { return `{"title":` + v + `}` }, "data.title is", []string{"text", "number"}, []string{"object", "list"}},
	{"scalar item", "titles", []string{"titles"}, "{ titles }", func(v string) string { return `{"titles":["a",` + v + `]}` }, "data.titles[1] is", []string{"text", "number"}, []string{"object", "list"}},
	{"JSON scalar", "blob", []string{"blob"}, "{ blob }", func(v string) string { return `{"blob":` + v + `}` }, "", []string{"text", "number", "object", "list"}, nil},
	{"JSON field", "project", []string{"project"}, "{ project { " + wrongSel + " } }", func(v string) string { return `{"project":{"id":"1","meta":` + v + `}}` }, "", []string{"text", "number", "object", "list"}, nil},
	{"page", "page", []string{"page", "--all"}, "{ page { items { " + wrongSel + " } next } }", func(v string) string { return `{"page":` + v + `}` }, "data.page is", []string{"object"}, []string{"list"}},
	{"page item", "page", []string{"page", "--all"}, "{ page { items { " + wrongSel + " } next } }", func(v string) string { return `{"page":{"items":[` + v + `],"next":null}}` }, "data.page.items[0] is", []string{"object"}, []string{"list"}},
	{"nested list", "project", []string{"project"}, "{ project { " + wrongSel + " } }", func(v string) string { return `{"project":{"team":{"keys":` + v + `}}}` }, "data.project.team.keys is", []string{"list"}, []string{"object"}},
	{"nested scalar", "project", []string{"project"}, "{ project { " + wrongSel + " } }", func(v string) string { return `{"project":{"id":` + v + `}}` }, "data.project.id is", []string{"text", "number"}, []string{"object", "list"}},
	{"nested secret", "projects", []string{"projects"}, "{ projects { " + wrongSel + " } }", func(v string) string { return `{"projects":[{"team":{"token":` + v + `}}]}` }, "data.projects[0].team.token is", []string{"text", "number"}, []string{"object", "list"}},
	{"nested secret list", "project", []string{"project"}, "{ project { " + wrongSel + " } }", func(v string) string { return `{"project":{"team":{"codes":` + v + `}}}` }, "data.project.team.codes", []string{}, []string{"text", "number", "object", "list"}},
	{"nested scalar list item", "page", []string{"page", "--all"}, "{ page { items { " + wrongSel + " } next } }", func(v string) string { return `{"page":{"items":[{"team":{"tags":["a",` + v + `]}}],"next":null}}` }, "data.page.items[0].team.tags[1] is", []string{"text", "number"}, []string{"object", "list"}},
	{"JSON list", "project", []string{"project"}, "{ project { " + wrongSel + " } }", func(v string) string { return `{"project":{"team":{"metas":` + v + `}}}` }, "data.project.team.metas is", []string{"list"}, []string{"text", "number", "object"}},
	{"JSON list item", "project", []string{"project"}, "{ project { " + wrongSel + " } }", func(v string) string { return `{"project":{"team":{"metas":[` + v + `]}}}` }, "", []string{"text", "number", "object", "list"}, nil},
}

// secret reports whether the place is a secret field, or holds only them.
func (p wrongAt) secret() bool { return strings.HasPrefix(p.name, "nested secret") }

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
	return runAnswer(t, l, data, false, after, nil, masked, tty, args...)
}

// runShapeWith runs an app of one custom command, show, over a server that
// answers data.
func runShapeWith(t *testing.T, l *commandspec.List, data string, masked bool, show func(*Ctx) error, args ...string) result {
	t.Helper()
	return runAnswer(t, l, data, false, nil, map[string]func(*Ctx) error{"show": show}, masked, false, args...)
}

func runAnswer(t *testing.T, l *commandspec.List, data string, pick bool, after func(*HookCtx) error, handlers map[string]func(*Ctx) error, masked, tty bool, args ...string) result {
	t.Helper()
	send := func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
		if pick {
			return &Response{Data: picked(req.Document, json.RawMessage(data))}, nil
		}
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
					fits := slices.Contains(takes, kind)
					r := runAnswer(t, l, p.put(v), fits, nil, nil, mode == "mask", mode == "tty", run...)
					label := fmt.Sprintf("%s: %s, %q %s", p.name, kind, run, mode)
					if r.code == commandspec.ExitUsage {
						continue // a format this command does not take
					}
					if strings.Contains(r.stderr, shapeSentinel) || strings.Contains(r.stderr, "41999") {
						t.Errorf("%s: the error line holds a value: %s", label, r.stderr)
					}
					if fits {
						if p.secret() && strings.Contains(r.stdout, shapeSentinel) {
							t.Errorf("%s: printed a secret: %s", label, r.stdout)
						}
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

// extraAt are the places a key the request did not ask for may stand: the
// command, a document that asks the same, the answer with @ where the key
// goes, and the place as the error names it.
var extraAt = []struct{ name, cmd, doc, data, at string }{
	{"data", "project", "{ project { id } }", `{"project":{"id":"1"}@}`, "data has"},
	{"object", "project", "{ project { id } }", `{"project":{"id":"1"@}}`, "data.project has"},
	{"mutation", "rotate", "mutation { rotate { id } }", `{"rotate":{"id":"1"@}}`, "data.rotate has"},
	{"list item", "projects", "{ projects { id } }", `{"projects":[{"id":"1"},{"id":"2"@}]}`, "data.projects[1] has"},
	{"list of lists", "grid", "{ grid { id } }", `{"grid":[[{"id":"1"@}]]}`, "data.grid[0][0] has"},
	{"nested object", "project", "{ project { team { id } } }", `{"project":{"team":{"id":"1"@}}}`, "data.project.team has"},
	{"nested list item", "project", "{ project { team { keys { id } } } }", `{"project":{"team":{"keys":[{"id":"1"@}]}}}`, "data.project.team.keys[0] has"},
	{"page", "page --all", "{ page { items { id } next } }", `{"page":{"items":[],"next":null@}}`, "data.page has"},
	{"page item", "page --all", "{ page { items { id } next } }", `{"page":{"items":[{"id":"1"@}],"next":null}}`, "data.page.items[0] has"},
	{"alias", "project --select mine:team{id}", "{ project { mine: team { id } } }", `{"project":{"mine":{"id":"1"@}}}`, "data.project.mine has"},
	{"inline fragment", "node --select id,...on~Team{keys{id}}", "{ node { ... on Team { keys { id } } } }", `{"node":{"keys":[{"id":"1"@}]}}`, "data.node.keys[0] has"},
	{"named fragment", "", "{ node { ...T } } fragment T on Team { ...K id } fragment K on Team { keys { ...I } } fragment I on Key { id }", `{"node":{"id":"1","keys":[{"id":"1"@}]}}`, "data.node.keys[0] has"},
	{"JSON scalar", "blob", "{ blob }", `{"blob":{"id":"1"@}}`, ""},
	{"JSON field", "project", "{ project { meta } }", `{"project":{"meta":{"id":"1","in":[{"a":1@}]}}}`, ""},
}

// extraKeys are keys no document above asks for, by whether the error
// names them: a secret field of another type, one in another case, a plain
// one, and server text that is no field's name.
var extraKeys = map[string]bool{"secretKey": true, "TOKEN": true, "note": true, "a b\\n" + shapeSentinel: false}

// TestUnselectedFieldIsRefused (class guard): a key the request did not
// ask for × every depth (the data, a root object, a mutation's, list
// items, nested ones, a page and its items, under an alias and fragments)
// × a value of every kind × a generated command, c.Call, c.CallAll,
// c.Query and api graphql × every format × the mask mode, --show-secrets
// off. It is exit 1, api_error, naming the place, with nothing printed and
// no value in the line; masks follow what was asked for, so a secret among
// such keys printed. Keys inside a custom scalar stay free.
func TestUnselectedFieldIsRefused(t *testing.T) {
	t.Parallel()
	l := wrongShapeList(t)
	l.Secrets.Fields = append(l.Secrets.Fields, "Project.secretKey")
	for _, p := range extraAt {
		t.Run(p.name, func(t *testing.T) {
			t.Parallel()
			ways := map[string][]string{"query": {"ask", p.doc}, "api": {"api", "graphql", "--query", p.doc}}
			if p.cmd != "" {
				words := strings.Fields(p.cmd)
				for i := range words {
					words[i] = strings.ReplaceAll(words[i], "~", " ")
				}
				ways["generated"] = words
				if !strings.Contains(p.cmd, "--select") {
					ways["call"] = append([]string{"calls"}, strings.Fields(strings.ReplaceAll(p.cmd, "--", ""))...)
				}
			}
			for way, args := range ways {
				for key, named := range extraKeys {
					for kind, v := range wrongValues {
						data := strings.ReplaceAll(p.data, "@", `,"`+key+`":`+v)
						for _, f := range []string{"", "json", "yaml", "table", "self", "gofmt"} {
							for _, mode := range []string{"", "tty", "mask"} {
								run := slices.Clone(args)
								if f != "" {
									run = append(run, "-o", f)
								}
								r := runShape(t, l, data, nil, mode == "mask", mode == "tty", run...)
								label := fmt.Sprintf("%s, %s: %q %s %q", way, kind, key, mode, run)
								switch {
								case r.code == commandspec.ExitUsage:
								case p.at == "":
									if strings.Contains(r.stderr, "wrong shape") {
										t.Errorf("%s: refused inside a custom scalar: %s", label, r.stderr)
									}
								case r.code != commandspec.ExitAPIError || r.stdout != "":
									t.Errorf("%s: exit %d %q %s, want exit 1 and nothing printed", label, r.code, r.stdout, r.stderr)
								case strings.Contains(r.stderr, shapeSentinel) || strings.Contains(r.stderr, "41999"):
									t.Errorf("%s: the error line holds a value: %s", label, r.stderr)
								default:
									e := r.errLine(t)
									if e.Code != commandspec.CodeAPIError || !strings.Contains(e.Message, p.at) || strings.Contains(e.Message, "("+key+")") != named {
										t.Errorf("%s: %s, want api_error naming %q (the key: %v)", label, r.stderr, p.at, named)
									}
								}
							}
						}
					}
				}
			}
		})
	}
}

// TestFragmentFieldsAreAsked: an object of any type may hold the fields of
// every fragment (which one applies is not known), under one key merged.
func TestFragmentFieldsAreAsked(t *testing.T) {
	t.Parallel()
	l := wrongShapeList(t)
	doc := "{ node { __typename ... on Key { id code } ...T } } fragment T on Team { t: token keys { id } ... on Node { keys { code } } }"
	for _, data := range []string{
		`{"node":{"__typename":"Key","id":"1","code":"c"}}`,
		`{"node":{"__typename":"Team","t":"x","keys":[{"id":"1","code":"c"}]}}`,
		`{"node":{"id":"1","code":"c","t":"x","keys":[]}}`,
		`{"node":{}}`,
	} {
		if r := runShape(t, l, data, nil, false, false, "api", "graphql", "--query", doc); r.code != 0 {
			t.Errorf("%s: exit %d %s", data, r.code, r.stderr)
		}
	}
}

// TestWrongShapeEdges: a missing root field, data that is not JSON, an
// after hook over a broken answer or that breaks one, an answer with errors, and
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
		{"encoded twice, which no hook sees", `"{\"project\":{\"id\":\"1\"}}"`, repair, []string{"project"}, 1, "data is text"},
		{"broken by a hook", `{"project":{"id":"1"}}`, spoilt, []string{"project"}, 1, "an after hook left text at data.project"},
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
	types := &commandspec.AnswerTypes{Lists: []string{"team.keys[]"}, Any: []string{"meta"}}
	for _, doc := range []string{"", "{ projects { " + wrongSel + " } }"} {
		b.Run(fmt.Sprintf("document %v", doc != ""), func(b *testing.B) {
			c := &call{command: "x", field: "projects", doc: doc, types: types}
			for b.Loop() {
				if _, err := admitAnswer(c, c.docNode(), &Response{Data: raw}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
