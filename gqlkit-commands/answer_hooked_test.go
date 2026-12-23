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
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// hookChange is what an after hook does to one object of an answer.
type hookChange struct {
	name string
	do   func(o map[string]any) any
	// shows is text the output must hold; refused: the run ends with exit
	// 1, hook_failed. leaks: the hook shows the secret itself, by choice.
	shows          string
	refused, leaks bool
}

// The objects changed have a secret token, an id and, in a team, a list of
// keys with a secret code.
var hookChanges = []hookChange{
	{name: "nothing", do: func(o map[string]any) any { return o }},
	{name: "add a field", do: func(o map[string]any) any { o["label"] = "computed-1"; return o }, shows: "computed-1"},
	{name: "add a secret's name", do: func(o map[string]any) any { o["CODE"] = shapeSentinel; o["code"] = shapeSentinel; return o }},
	{name: "add an object with a secret", do: func(o map[string]any) any {
		o["extra"] = map[string]any{"label": "computed-1", "in": []any{map[string]any{"token": shapeSentinel}}}
		return o
	}, shows: "computed-1"},
	{name: "remove a field", do: func(o map[string]any) any { delete(o, "id"); return o }},
	{name: "remove the secret", do: func(o map[string]any) any { delete(o, "token"); return o }},
	{name: "rename a field", do: func(o map[string]any) any { o["label"] = "computed-1"; delete(o, "id"); return o }, shows: "computed-1"},
	{name: "rename the secret", do: func(o map[string]any) any { o["shown"] = o["token"]; delete(o, "token"); return o }, shows: shapeSentinel, leaks: true},
	{name: "secret to an object", do: func(o map[string]any) any { o["token"] = map[string]any{"is": o["token"]}; return o }},
	{name: "secret to a list", do: func(o map[string]any) any { o["token"] = []any{o["token"]}; return o }},
	{name: "plain field to an object", do: func(o map[string]any) any {
		o["id"] = map[string]any{"token": o["token"], "label": "computed-1"}
		return o
	}, shows: "computed-1"},
	{name: "object to a list", do: func(o map[string]any) any { return []any{o} }},
	{name: "object to a map of them", do: func(o map[string]any) any { return map[string]any{"by": o} }},
	{name: "object to null", do: func(map[string]any) any { return nil }},
	{name: "object to text", do: func(o map[string]any) any { return fmt.Sprint(o) }, refused: true},
	{name: "object to a list of texts", do: func(o map[string]any) any { return []any{fmt.Sprint(o)} }, refused: true},
}

const (
	hookedTeam    = `{"id":"2","token":"` + shapeSentinel + `","keys":[{"id":"3","code":"` + shapeSentinel + `"}]}`
	hookedProject = `{"id":"1","token":"` + shapeSentinel + `","team":` + hookedTeam + `}`
	hookedSel     = "id token team { id token keys { id code } }"
)

// hookedPlaces are the objects a hook changes, by their path in the data.
var hookedPlaces = []struct {
	name, data string
	path       []any
	ways       map[string][]string
}{
	{"root", `{"project":` + hookedProject + `}`, []any{"project"}, hookedWays("project", "project")},
	{"nested", `{"project":` + hookedProject + `}`, []any{"project", "team"}, hookedWays("project", "project")},
	{"rows", `{"projects":[` + hookedProject + `]}`, []any{"projects", 0}, hookedWays("projects", "projects")},
	{"nested in rows", `{"projects":[` + hookedProject + `]}`, []any{"projects", 0, "team"}, hookedWays("projects", "projects")},
	{"page rows", `{"page":{"items":[` + hookedProject + `],"next":null}}`, []any{"page", "items", 0}, map[string][]string{
		"paged": {"page", "--all"}, "one page": {"page"}, "callall": {"calls", "page", "all"}, "call": {"calls", "page"},
		"api": {"api", "graphql", "--query", "{ page { items { " + hookedSel + " } next } }"},
	}},
}

func hookedWays(command, field string) map[string][]string {
	doc := "{ " + field + " { " + hookedSel + " } }"
	return map[string][]string{
		"generated": {command}, "select": {command, "--select", hookedSel}, "call": {"calls", command},
		"api": {"api", "graphql", "--query", doc}, "query": {"ask", doc},
	}
}

// changeAt puts do's result in place of the object at path.
func changeAt(v any, path []any, do func(map[string]any) any) any {
	if len(path) == 0 {
		return do(v.(map[string]any))
	}
	switch k := path[0].(type) {
	case string:
		o := v.(map[string]any)
		o[k] = changeAt(o[k], path[1:], do)
	case int:
		l := v.([]any)
		l[k] = changeAt(l[k], path[1:], do)
	}
	return v
}

// TestAfterHookChangesTheAnswer (class guard): an after hook that adds,
// removes, renames or replaces a field by another kind × at the root, in a
// nested object, in list rows and a page's × a generated command, one with
// --select, c.Call, c.CallAll, c.Query, api graphql and --all × a pipe, a
// terminal and the mask mode. What it added prints; a secret under its own
// name prints masked wherever the hook put it; a text where an object with
// secrets was is refused (hook_failed), nothing printed, no value named.
func TestAfterHookChangesTheAnswer(t *testing.T) {
	t.Parallel()
	l := wrongShapeList(t)
	for _, p := range hookedPlaces {
		for _, ch := range hookChanges {
			t.Run(p.name+"/"+ch.name, func(t *testing.T) {
				t.Parallel()
				after := func(h *HookCtx) error {
					var data any
					if err := json.Unmarshal(h.Data, &data); err != nil {
						return err
					}
					b, err := json.Marshal(changeAt(data, p.path, ch.do))
					h.Data = b
					return err
				}
				for way, args := range p.ways {
					for _, mode := range []string{"", "tty", "mask"} {
						run := append(slices.Clone(args), "-o", "json")
						r := runAnswer(t, l, p.data, true, after, nil, mode == "mask", mode == "tty", run...)
						label := fmt.Sprintf("%s %s", way, mode)
						if strings.Contains(r.stderr, shapeSentinel) || !ch.leaks && strings.Contains(r.stdout, shapeSentinel) {
							t.Errorf("%s: a secret shows: %q %s", label, r.stdout, r.stderr)
						}
						if ch.refused {
							if r.code != commandspec.ExitAPIError || r.stdout != "" || r.errLine(t).Code != commandspec.CodeHook {
								t.Errorf("%s: exit %d %q %s, want exit 1 hook_failed", label, r.code, r.stdout, r.stderr)
							}
							continue
						}
						null := ch.name == "object to null" && p.name == "root" && r.code == commandspec.ExitNotFound
						if r.code != 0 && !null || !strings.Contains(r.stdout, ch.shows) {
							t.Errorf("%s: exit %d %q %s, want exit 0 showing %q", label, r.code, r.stdout, r.stderr, ch.shows)
						}
					}
				}
			})
		}
	}
}

// TestAfterHookSeesACheckedAnswer: the hooks run on an answer whose shape
// was checked. A wrong one ends the run before them; with errors in the
// answer they get null for it, and the server's error stays. A hook may
// write into Data itself, and may add the field a format reads.
func TestAfterHookSeesACheckedAnswer(t *testing.T) {
	t.Parallel()
	l := wrongShapeList(t)
	// A secret field elsewhere has the name of a plain one here.
	l.Secrets.Fields = append(l.Secrets.Fields, "Other.id")
	l.Hooks.After = []commandspec.HookRef{{Hook: "after", Commands: []string{"*"}}}
	l.Output.Formats["labels"] = &commandspec.Format{Kind: commandspec.FormatLines, Path: ".label"}
	l.Output.Formats["cols"] = &commandspec.Format{Kind: commandspec.FormatTable, Columns: []commandspec.Column{{Title: "LABEL", Path: ".label"}}}
	label := func(h *HookCtx) error {
		h.Data = json.RawMessage(strings.Replace(string(h.Data), `"id":"1"`, `"id":"1","label":"one"`, 1))
		return nil
	}
	inPlace := func(h *HookCtx) error {
		copy(h.Data[strings.Index(string(h.Data), `"1"`):], `"7"`)
		return nil
	}
	none := func(*HookCtx) error { return nil }
	for _, tc := range []struct {
		name, data string
		errs       bool
		hook       func(*HookCtx) error
		args       []string
		exit       int
		sees, says string
	}{
		{"wrong shape", `{"project":"x"}`, false, none, []string{"project"}, 1, "", "data.project is text"},
		{"unselected field", `{"project":{"id":"1","note":"n"}}`, false, none, []string{"project"}, 0, `{"project":{"id":"1"}}`, `{"id":"1"}`},
		{"errors and a wrong shape", `{"project":"x"}`, true, none, []string{"project"}, 1, "null", "the server said no"},
		{"errors and data", `{"project":{"id":"1"}}`, true, none, []string{"project"}, 11, `{"project":{"id":"1"}}`, "the server said no"},
		{"written in place", `{"project":{"id":"1"}}`, false, inPlace, []string{"project"}, 0, `{"project":{"id":"1"}}`, `"id":"7"`},
		{"a computed line", `{"projects":[{"id":"1"}]}`, false, label, []string{"projects", "-o", "labels"}, 0, `{"projects":[{"id":"1"}]}`, "one"},
		{"a computed column", `{"projects":[{"id":"1"}]}`, false, label, []string{"projects", "-o", "cols"}, 0, `{"projects":[{"id":"1"}]}`, "LABEL\none"},
		{"a column nobody added", `{"projects":[{"id":"1"}]}`, false, none, []string{"projects", "-o", "cols"}, 12, `{"projects":[{"id":"1"}]}`, "cannot print this answer"},
		{"text for an object with no secret", `{"node":{"id":"1"}}`, false, func(h *HookCtx) error { h.Data = json.RawMessage(`{"node":"Acme (1)"}`); return nil }, []string{"node"}, 0, `{"node":{"id":"1"}}`, "Acme (1)"},
		{"not JSON", `{"project":{"id":"1"}}`, false, func(h *HookCtx) error { h.Data = json.RawMessage("{"); return nil }, []string{"project"}, 1, `{"project":{"id":"1"}}`, "not JSON"},
	} {
		var out, errOut strings.Builder
		saw := ""
		a := MustMount(&cobra.Command{Use: "acme"}, commandspec.Clone(l), Options{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut, Terminal: &Terminal{},
			Send: func(context.Context, *cobra.Command, Request) (*Response, error) {
				r := &Response{Data: json.RawMessage(tc.data)}
				if tc.errs {
					r.Errors = []GraphQLError{{Message: "the server said no"}}
				}
				return r, nil
			}})
		a.Format("gofmt", func(io.Writer, any) error { return nil })
		a.Handle("ask", func(*Ctx) error { return nil })
		a.Handle("calls", func(*Ctx) error { return nil })
		a.Hook("after", func(h *HookCtx) error { saw = string(h.Data); return tc.hook(h) }, AddsFields)
		code := a.Run(tc.args)
		if all := out.String() + errOut.String(); code != tc.exit || saw != tc.sees || !strings.Contains(all, tc.says) {
			t.Errorf("%s: exit %d, the hook saw %q, %s; want exit %d, %q, %q", tc.name, code, saw, all, tc.exit, tc.sees, tc.says)
		}
	}
}
