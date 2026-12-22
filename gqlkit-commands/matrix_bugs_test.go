package commands

import (
	"reflect"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The bugs the combination matrix and FuzzValues found, each in its
// smallest form.

const bugsSDL = `
type Item { id: ID! name: String }
type Page { rows: [Item!]! more: Boolean! }
type Query {
  items(limit: Int, offset: Int): [Item!]!
  numbered(page: Int, perPage: Int): Page!
  grid(cells: [[Int!]!]!): Int
  tagged(tags: [String!]!): Int
  greet(name: String): String
  login(pin: String): String
}`

// bugsRun runs one command of bugsSDL and returns what was sent.
func bugsRun(t *testing.T, edit func(m *commandgen.Model) error, answer string, args ...string) (result, []Request) {
	t.Helper()
	list := genListWith(t, bugsSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		if edit == nil {
			return nil
		}
		return edit(m)
	}))
	s := &modelServer{schema: modelSchema(t, bugsSDL)}
	if answer != "" {
		s.fail = func(int, Request, *Response) (*Response, error) { return &Response{Data: []byte(answer)}, nil }
	}
	r := runModel(t, decodeList(t, list), s, args...)
	if len(s.refused) > 0 {
		t.Errorf("%q: the schema refuses %s", args, s.refused[0])
	}
	return r, s.requests
}

func wantSent(t *testing.T, reqs []Request, want ...map[string]any) {
	t.Helper()
	var got []any
	for _, r := range reqs {
		got = append(got, asJSON(t, r.Variables))
	}
	var all []any
	for _, w := range want {
		all = append(all, asJSON(t, w))
	}
	if !reflect.DeepEqual(got, all) {
		t.Errorf("sent %v, want %v", got, all)
	}
}

// Each use of a list-of-lists flag is one inner list.
func TestListOfListsFlag(t *testing.T) {
	t.Parallel()
	r, reqs := bugsRun(t, nil, "", "grid", "--cells", "[1,2]", "--cells", "[3]")
	if r.code != 0 {
		t.Fatalf("exit %d %s", r.code, r.stderr)
	}
	wantSent(t, reqs, map[string]any{"cells": []any{[]any{1, 2}, []any{3}}})
}

// One empty string in a list arrives as it is, and a line end inside an
// item is kept.
func TestListItemsArriveAsTyped(t *testing.T) {
	t.Parallel()
	for _, items := range [][]any{{""}, {"a\r\nb"}, {`"`, "", "a,b"}} {
		args := []string{"tagged"}
		for _, x := range items {
			args = append(args, "--tags="+x.(string))
		}
		_, reqs := bugsRun(t, nil, "", args...)
		wantSent(t, reqs, map[string]any{"tags": items})
	}
}

// A default a hook gives an optional argument is sent: help shows it.
func TestHookDefaultIsSent(t *testing.T) {
	t.Parallel()
	_, reqs := bugsRun(t, func(m *commandgen.Model) error {
		return m.Edit("greet", func(c *commandspec.Command) error { c.Arg("name").Default = "you"; return nil })
	}, "", "greet")
	wantSent(t, reqs, map[string]any{"name": "you"})
}

// A whole-number default above 2^53 is sent in full.
func TestBigDefaultIsExact(t *testing.T) {
	t.Parallel()
	const big = int64(9007199254740993)
	res := genResult(t, "scalar Long\ntype Query { at(n: Long): Int }", hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		return m.Edit("at", func(c *commandspec.Command) error { c.Arg("n").Default = big; return nil })
	}))
	if got := res.Model.Commands[0].Args[0].Default; got != big {
		t.Errorf("the default is %v (%T)", got, got)
	}
	if code := string(res.Files["commands_gen.go"]); !strings.Contains(code, "int64(9007199254740993)") {
		t.Error("the generated code rounds the default")
	}
}

// The confirmation question names a secret argument as [redacted], on the
// terminal and in a dry run.
func TestConfirmHidesSecrets(t *testing.T) {
	t.Parallel()
	list := genListWith(t, bugsSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		return m.Edit("login", func(c *commandspec.Command) error {
			c.Arg("pin").Secret = true
			c.Confirm = &commandspec.Confirm{Message: "Use {pin}?"}
			return nil
		})
	}))
	for _, dry := range []bool{false, true} {
		args := []string{"login", "--pin-stdin"}
		if dry {
			args = append(args, "--dry-run")
		}
		r := runModelApp(t, decodeList(t, list), &modelServer{schema: modelSchema(t, bugsSDL)}, nil, func(o *Options) {
			o.Stdin, o.Terminal = strings.NewReader("hunter2\ny\n"), &Terminal{In: true, Err: true}
		}, args...)
		if out := r.stdout + r.stderr; strings.Contains(out, "hunter2") || !strings.Contains(out, "Use [redacted]?") {
			t.Errorf("dry run %v: %s", dry, out)
		}
	}
}

// --all starts where the person says and reads pages of the size given;
// numbered pages keep one size to the end of a run.
func TestAllStartsWhereAsked(t *testing.T) {
	t.Parallel()
	paged := func(m *commandgen.Model) error {
		m.Paging.PageSize = 4
		return do(
			m.Edit("items", func(c *commandspec.Command) error {
				return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingOffset})
			}),
			m.Edit("numbered", func(c *commandspec.Command) error {
				return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Limit: "perPage", HasNext: ".more", Items: ".rows"})
			}),
		)
	}
	_, reqs := bugsRun(t, paged, `{"items":[]}`, "items", "--all", "--offset", "7")
	wantSent(t, reqs, map[string]any{"limit": 4, "offset": 7})
	const more = `{"numbered":{"rows":[{"id":"a"},{"id":"b"}],"more":true}}`
	_, reqs = bugsRun(t, paged, more, "numbered", "--all", "--page", "3", "--per-page", "2", "--limit", "3")
	wantSent(t, reqs, map[string]any{"page": 3, "perPage": 2}, map[string]any{"page": 4, "perPage": 2})
	// More than one page of the size given, without --all.
	_, reqs = bugsRun(t, paged, more, "numbered", "--per-page", "2", "--limit", "3")
	wantSent(t, reqs, map[string]any{"page": 1, "perPage": 2}, map[string]any{"page": 2, "perPage": 2})
}

// A fallback's Pick may read a value that is not set: it is null.
func TestPickReadsUnsetValue(t *testing.T) {
	t.Parallel()
	r, reqs := bugsRun(t, func(m *commandgen.Model) error {
		m.Values = map[string]*commandspec.Value{
			"region": {},
			"name":   {Fallback: &commandspec.Fallback{Query: "{ items { id name } }", Pick: `$region // .items[0].name`}},
		}
		return m.Edit("greet", func(c *commandspec.Command) error {
			a := c.Arg("name")
			a.Required = true
			return m.Fill(c, "name", "name")
		})
	}, "", "greet")
	if r.code != 0 || len(reqs) != 2 {
		t.Fatalf("exit %d, %d requests: %s", r.code, len(reqs), r.stderr)
	}
	if got := reqs[1].Variables["name"]; got != "name-1" {
		t.Errorf("name is %v", got)
	}
}

// HiddenFlag hides a secret argument's --<flag>-stdin too.
func TestHiddenSecretFlag(t *testing.T) {
	t.Parallel()
	r, _ := bugsRun(t, func(m *commandgen.Model) error {
		return m.Edit("login", func(c *commandspec.Command) error {
			a := c.Arg("pin")
			a.Secret, a.HiddenFlag = true, true
			return nil
		})
	}, "", "login", "--help")
	if strings.Contains(r.stdout, "pin") {
		t.Errorf("the help shows it:\n%s", r.stdout)
	}
}
