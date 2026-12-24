package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const appValuesSDL = `
scalar Map
input In { a: Int b: Int = 2 sub: In }
type Item { id: ID! name: String secret: String owner: Item }
type Page { items: [Item!]! next: String }
type Query {
  one(id: ID, in: In, m: Map): Item
  two(id: ID): Item
  list(first: Int, after: String): Page!
  half: Item
  bad: Item
  fail: Item
  odd: Item
}
type Mutation { change(id: ID, in: In): Item }`

// appValues are what one app hands the runner and keeps for itself: the
// answers its sender gives, the variables its handler does, errors and the
// flag settings.
type appValues struct {
	Answer, Last, Half, Bad, Odd *Response
	Vars                         map[string]any
	Failure                      *Error
	Flags                        map[string]FlagName
	Args                         []string
	Raw                          json.RawMessage
	Printed                      map[string]any
	Result                       *Result
}

func newAppValues(args []string) *appValues {
	item := `{"id":"1","name":"n","secret":"sesame-1","extra":{"x":[1,2]},"owner":{"id":"2","name":"m","secret":"sesame-2","extra":3}}`
	page := func(next string) *Response {
		return &Response{Data: json.RawMessage(`{"extra": 1, "one":` + item + `,"two":` + item + `,"change":` + item + `,"list":{"items":[` + item + `,` + item + `],"next":` + next + `,"total":2}}`), Extensions: map[string]any{"cost": map[string]any{"n": 1.0}}, RequestID: "r1"}
	}
	fault := func(path ...any) []GraphQLError {
		return []GraphQLError{{Message: "no sesame-1", Path: path, Extensions: map[string]any{"code": "FORBIDDEN", "more": []any{map[string]any{"a": 1.0}}}, Fields: map[string]any{"code": "x", "at": []any{1.0}}}, {Message: "second"}}
	}
	return &appValues{
		Answer: page(`"c1"`), Last: page("null"),
		Half:    &Response{Data: json.RawMessage(`{"half":` + item + `,"extra":2}`), Errors: fault("half", "name")},
		Bad:     &Response{Data: json.RawMessage(`{"bad":null}`), Errors: fault("bad"), Status: 500},
		Odd:     &Response{Data: json.RawMessage(`{"odd":"text"}`), Errors: fault("odd"), Status: 403},
		Vars:    map[string]any{"id": "7", "in": map[string]any{"a": 1, "sub": map[string]any{"a": 3}}, "m": map[string]any{"l": []any{1, map[string]any{"k": "v"}}}},
		Failure: &Error{Code: "busy", Exit: 8, Message: "busy sesame-1"},
		Flags:   map[string]FlagName{commandspec.FlagJQ: {Name: "expr"}},
		Args:    args, Raw: json.RawMessage(` {"name":"n", "secret":"sesame-3"}`),
		Printed: map[string]any{"secret": "sesame-4", "rows": []any{map[string]any{"secret": "sesame-5", "id": 1}}},
		Result:  &Result{Raw: json.RawMessage(`{"secret":"sesame-6"}`)},
	}
}

func (v *appValues) send(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
	switch req.Operation {
	case "half":
		return v.Half, nil
	case "bad":
		return v.Bad, nil
	case "odd":
		return v.Odd, nil
	case "fail":
		return nil, v.Failure
	}
	after := req.Variables["after"]
	writeInto(req.Variables) // a request is the sender's
	if after != nil {
		return v.Last, nil
	}
	return v.Answer, nil
}

// writeInto changes each value in a variable, at any depth.
func writeInto(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k := range t {
			t[k] = writeInto(t[k])
		}
		return t
	case []any:
		for i := range t {
			t[i] = writeInto(t[i])
		}
		return t
	}
	return "written"
}

// app mounts a list over the values.
func (v *appValues) app(t *testing.T, list *commandspec.List, out *strings.Builder) *App {
	t.Helper()
	a, err := Mount(&cobra.Command{Use: "acme"}, list, Options{Send: v.send, Flags: v.Flags, Stdin: strings.NewReader(""), Stdout: out, Stderr: out, Terminal: &Terminal{}})
	if err != nil {
		t.Fatal(err)
	}
	a.Handle("mine", func(c *Ctx) error {
		var into any
		res, err := c.Call("one", v.Vars)
		if err != nil {
			return err
		}
		pages, err := c.CallAll("list", nil)
		if err != nil {
			return err
		}
		if err = c.Query("query($id: ID, $in: In, $m: Map) { one(id: $id, in: $in, m: $m) { id secret } }", v.Vars, &into); err != nil {
			return err
		}
		return errors.Join(c.Print(res), c.Print(res.Raw), c.Print(pages), c.Print(pages.Raw), c.Print(v.Raw), c.Print(v.Printed), c.Print(v.Result), c.Print(into))
	})
	a.Handle("refuse", func(*Ctx) error { return v.Failure })
	a.Wrap("change", func(_ *Ctx, next func() (*Result, error)) (*Result, error) {
		if _, err := next(); err != nil {
			return nil, err
		}
		return v.Result, nil
	})
	a.Hook("write", func(h *HookCtx) error {
		// What a hook gets is its own.
		h.Variables["id"] = "9"
		for i := range h.Data {
			if h.Data[i] == '1' {
				h.Data[i] = '8'
			}
		}
		for _, e := range h.Errors {
			if e.Extensions != nil {
				e.Extensions["code"] = "WRITTEN"
				e.Path[0] = "written"
				e.Fields["code"] = "written"
			}
		}
		return nil
	}, NeedsSecrets)
	a.Hook("bare", func(*HookCtx) error { return nil })
	return a
}

func appValuesList(t *testing.T, hooks ...string) *commandspec.List {
	t.Helper()
	return decodeList(t, genListWith(t, appValuesSDL, commandgen.Config{Flags: map[string]FlagName{commandspec.FlagJQ: {Name: "expr"}}}, hook(func(m *commandgen.Model) error {
		m.Secrets.Fields = []string{"Item.secret"}
		for _, h := range hooks {
			ref := commandspec.HookRef{Hook: h, Commands: []string{"*"}}
			m.Hooks.Before, m.Hooks.After = append(m.Hooks.Before, ref), append(m.Hooks.After, ref)
		}
		m.Values["who"] = &commandspec.Value{Fallback: &commandspec.Fallback{Query: "{ two { id name } }", Pick: ".two.id"}}
		for _, name := range []string{"mine", "refuse"} {
			m.Add(&commandspec.Command{Name: name, Kind: commandspec.KindCustom, Summary: name, Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		}
		m.Field("change").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
		return errors.Join(m.Fill(m.Field("two"), "id", "who"), m.Page(m.Field("list"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "first", Cursor: "after", Next: ".next", Items: ".items"}))
	})))
}

// Blind test 9 (K15, class guard): the runner never writes into what the app
// gave it. It dropped the fields a request had not selected from the
// sender's own answer, so an answer the app keeps (a cache, a table in a
// test) had lost them at its second use. Every kind of run, with no hook,
// one that sees no secrets and one that writes into all it gets × twice in
// a row, each run saying the same, and at the same time (go test -race).
func TestTheAppsValuesStayTheApps(t *testing.T) {
	t.Parallel()
	lines := []string{
		"one --id a --select id", "one --id a", "one --in-json {\"a\":1} -o table", "two", "two --expr .name", "list", "list --all", "list --all --select id", "list --limit 3 -o table",
		"half", "half --select id", "bad", "odd", "fail", "mine", "mine --show-secrets -o yaml", "refuse", "change --id a", "change --id a --dry-run",
		"one --in-json {\"sub\":{\"a\":1}} --show-secrets", "describe one", "--help",
	}
	raw := []string{"api", "graphql", "--query", "{ one { id } list { items { name } } }"}
	for _, hooks := range [][]string{nil, {"bare"}, {"write"}, {"bare", "write"}} {
		t.Run(fmt.Sprint(hooks), func(t *testing.T) {
			t.Parallel()
			list := appValuesList(t, hooks...)
			for _, line := range append(lines, "raw") {
				args := strings.Fields(line)
				if line == "raw" {
					args = raw
				}
				mine, kept := newAppValues(args), newAppValues(args)
				listKept := commandspec.Clone(list)
				run := func() string {
					var out strings.Builder
					a := mine.app(t, list, &out)
					return fmt.Sprintf("exit %d ", a.Run(mine.Args)) + out.String()
				}
				first := run()
				if strings.Contains(first, "unknown") {
					t.Errorf("%s: %s", line, first)
				}
				if again := run(); again != first {
					t.Errorf("%s: the second run says\n%s\nthe first\n%s", line, again, first)
				}
				var wg sync.WaitGroup
				for range 4 {
					wg.Add(1)
					go func() {
						defer wg.Done()
						if also := run(); also != first {
							t.Errorf("%s: a run beside others says\n%s\nthe first\n%s", line, also, first)
						}
					}()
				}
				wg.Wait()
				if !reflect.DeepEqual(mine, kept) {
					a, b := reflect.ValueOf(*mine), reflect.ValueOf(*kept)
					for i := range a.NumField() {
						if x, y := a.Field(i).Interface(), b.Field(i).Interface(); !reflect.DeepEqual(x, y) {
							t.Errorf("%s: the app's %s is written: %s, was %s", line, a.Type().Field(i).Name, output.SameText(jsonOf(x)), output.SameText(jsonOf(y)))
						}
					}
				}
				if !commandspec.Equal(list, listKept) {
					t.Errorf("%s: the app's list is written", line)
				}
			}
		})
	}
}

// jsonOf is a value of the app's as decoded JSON, to show it.
func jsonOf(v any) any {
	b, _ := json.Marshal(v)
	var x any
	_ = json.Unmarshal(b, &x)
	return x
}
