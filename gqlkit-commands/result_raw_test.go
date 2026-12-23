package commands

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const resultSDL = `
type Key { id: ID! token: String! }
type KeyPage { items: [Key!]! next: String }
type Query { key(id: ID!): Key keys: [Key!]! page(cursor: String): KeyPage! other(id: ID!): Key code: String! }
`

// resultEnv has a wrapped, a replaced and an added command over resultSDL, whose
// tokens are secret. edit is what the app does with the Result it got.
func resultEnv(t *testing.T, unwrap bool, wrap Wrapper, handle Handler) *env {
	t.Helper()
	e := newEnv(t, genListWith(t, resultSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Output.Unwrap = commandspec.Ptr(unwrap)
		m.Secrets.Fields = []string{"Key.token", "Query.code"}
		m.Add(&commandspec.Command{Name: "run", Kind: commandspec.KindCustom, Summary: "Run a case", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		return m.Page(m.Field("page"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Cursor: "cursor", Next: ".next", Items: ".items"})
	})))
	e.fake.on("key", `{"id":"old","token":"old-secret"}`)
	e.fake.on("other", `{"id":"old","token":"old-secret"}`)
	e.fake.on("keys", `[{"id":"old","token":"old-secret"}]`)
	e.fake.on("page", `{"items":[{"id":"old","token":"old-secret"}],"next":null}`)
	e.fake.on("code", `"old-secret"`)
	e.edit = func(l *commandspec.List) {
		for _, name := range []string{"key", "keys", "page", "code"} {
			l.Command(name).Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
		}
		l.Command("other").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeReplace}
	}
	e.setup = func(a *App) {
		for _, name := range []string{"key", "keys", "page", "code"} {
			a.Wrap(name, wrap)
		}
		a.Handle("other", handle)
		a.Handle("run", handle)
	}
	return e
}

// rawEdits are the ways an app writes what a Result prints.
var rawEdits = map[string]func(r *Result, raw string) *Result{
	"new Result": func(_ *Result, raw string) *Result { return &Result{Raw: json.RawMessage(raw)} },
	"set Raw":    func(r *Result, raw string) *Result { r.Raw = json.RawMessage(raw); return r },
	"copy":       func(r *Result, raw string) *Result { c := *r; c.Raw = json.RawMessage(raw); return &c },
	"in place": func(r *Result, raw string) *Result {
		r.Raw = append(r.Raw[:0], raw...)
		return r
	},
}

// H8: a wrapper or a handler that set Result.Raw, or built a Result, had
// the old answer or null printed, exit 0. What Raw holds is what prints, by
// every way a Result comes to the output stage, in every format, masked as
// a value of the app's; nothing a mask hides shows for it.
func TestResultRawIsWhatPrints(t *testing.T) {
	t.Parallel()
	const obj, list = `{"id":"mine","token":"new-secret"}`, `[{"id":"mine","token":"new-secret"}]`
	for _, way := range []struct {
		args []string
		call string // the command a handler calls
		all  bool
		raw  string
		root string // the field List.Output.Unwrap off puts it under
	}{
		{args: []string{"key", "--id", "k"}, raw: obj, root: "key"},
		{args: []string{"key", "--id", "k"}, raw: list, root: "key"}, // another shape
		{args: []string{"keys"}, raw: list, root: "keys"},
		{args: []string{"page"}, raw: `{"items":` + list + `,"next":null}`, root: "page"},
		{args: []string{"page", "--all"}, raw: list},
		{args: []string{"other", "--id", "k"}, call: "other", raw: obj, root: "other"},
		{args: []string{"run"}, call: "key", raw: obj, root: "key"},
		{args: []string{"run"}, call: "keys", raw: list, root: "keys"},
		{args: []string{"run"}, call: "page", all: true, raw: list},
	} {
		for name, edit := range rawEdits {
			for _, unwrap := range []bool{true, false} {
				for _, out := range []string{"json", "yaml", "table"} {
					for _, show := range []bool{false, true} {
						e := resultEnv(t, unwrap, func(_ *Ctx, next func() (*Result, error)) (*Result, error) {
							r, err := next()
							if err != nil {
								return nil, err
							}
							return edit(r, way.raw), nil
						}, func(c *Ctx) error {
							call, vars := c.Call, map[string]any{}
							if way.all {
								call = c.CallAll
							}
							if way.raw == obj {
								vars["id"] = "k"
							}
							r, err := call(way.call, vars)
							if err != nil {
								return err
							}
							return c.Print(edit(r, way.raw))
						})
						args := append(append([]string{}, way.args...), "-o", out)
						if show {
							args = append(args, "--show-secrets")
						}
						label := fmt.Sprintf("%v, %s, unwrap %v", args, name, unwrap)
						r := e.run("", args...)
						if r.code != 0 || !strings.Contains(r.stdout, "mine") || strings.Contains(r.stdout, "old") {
							t.Errorf("%s: exit %d, printed %q, %s", label, r.code, r.stdout, r.stderr)
							continue
						}
						if strings.Contains(r.stdout, "new-secret") != show {
							t.Errorf("%s: the secret shows %v, want %v: %q", label, !show, show, r.stdout)
						}
						made := name == "new Result" && way.args[0] == "run" // not an answer of any command
						if want := `{"` + way.root + `":`; out == "json" && !made && strings.HasPrefix(r.stdout, want) != (!unwrap && way.root != "") {
							t.Errorf("%s: under its field: %q", label, r.stdout)
						}
					}
				}
			}
		}
	}
}

// A Result changed in part keeps what else it says, and one with nothing to
// print is said to have none.
func TestResultRawEdges(t *testing.T) {
	t.Parallel()
	run := func(raw string, build bool, args ...string) result {
		e := resultEnv(t, true, func(_ *Ctx, next func() (*Result, error)) (*Result, error) {
			r, err := next()
			if err == nil && build {
				r = &Result{}
			}
			if err == nil {
				r.Raw = json.RawMessage(raw)
			}
			return r, err
		}, func(c *Ctx) error { return c.Print((*Result)(nil)) })
		e.fake.handlers["key"] = func(gqlReq) (int, string, map[string]string) {
			return 200, `{"data":{"key":{"id":"old","token":"old-secret"}},"errors":[{"message":"half","extensions":{"code":"HALF"}}]}`, nil
		}
		return e.run("", args...)
	}
	if r := run(`{"id":"mine"}`, false, "key", "--id", "k"); r.code != commandspec.ExitPartial || r.stdout != `{"id":"mine"}`+"\n" || r.errLine(t).Code != "HALF" {
		t.Errorf("partial: exit %d %q %s", r.code, r.stdout, r.stderr)
	}
	if r := run(`{"id":"mine"}`, false, "key", "--id", "k", "--jq", ".id"); r.stdout != "\"mine\"\n" {
		t.Errorf("--jq: exit %d %q %s", r.code, r.stdout, r.stderr)
	}
	// A secret scalar has no field name: its command's own path masks it.
	if r := run(`"new-secret"`, false, "code"); r.code != 0 || strings.Contains(r.stdout, "new-secret") {
		t.Errorf("secret scalar: exit %d %q %s", r.code, r.stdout, r.stderr)
	}
	if r := run(`null`, false, "keys"); r.code != 0 || r.stdout != "null\n" {
		t.Errorf("null: exit %d %q %s", r.code, r.stdout, r.stderr)
	}
	for _, build := range []bool{true, false} {
		if r := run(``, build, "keys"); r.code != commandspec.ExitAPIError || r.stdout != "" || r.errLine(t).Code != commandspec.CodeInternal {
			t.Errorf("no Raw: exit %d %q %s", r.code, r.stdout, r.stderr)
		}
		if r := run(`{"id":`, build, "keys"); r.code != commandspec.ExitOutputFailed || r.stdout != "" {
			t.Errorf("not JSON: exit %d %q %s", r.code, r.stdout, r.stderr)
		}
	}
	if r := run(``, false, "run"); r.code != commandspec.ExitAPIError || r.errLine(t).Code != commandspec.CodeInternal || strings.Contains(r.stderr, "panicked") {
		t.Errorf("nil Result: exit %d %s", r.code, r.stderr)
	}
	if r := run(``, false, "run", "--dry-run"); r.code != 0 || r.stdout != "" {
		t.Errorf("nil Result in a dry run: exit %d %q %s", r.code, r.stdout, r.stderr)
	}
	big := &Result{Raw: bytes.Repeat([]byte("1"), 10)}
	if !big.changed() || rawSum(nil) == 0 {
		t.Error("a hand-made Result reads as the runner's")
	}
}
