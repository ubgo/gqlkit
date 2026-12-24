package commands

import (
	"context"
	"encoding/json"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// joinedEdits put a secret's mark into a text of the hook's own in every kind of
// place; want is that text with the real value.
var joinedEdits = []struct {
	name, want string
	do         func(o map[string]any, mark string)
}{
	{"a longer text", "Bearer " + shapeSentinel + ".", func(o map[string]any, m string) { o["label"] = "Bearer " + m + "." }},
	{"over a plain field", "Bearer " + shapeSentinel, func(o map[string]any, m string) { o["id"] = "Bearer " + m }},
	{"a longer key", "Bearer " + shapeSentinel, func(o map[string]any, m string) {
		o["extra"] = map[string]any{"Bearer " + m: 1, "Bearer2 " + m: map[string]any{"in": 2}}
	}},
	{"a JSON text", "Bearer:" + shapeSentinel, func(o map[string]any, m string) { o["label"] = `{"t":["Bearer:` + m + `"]}` }},
	{"a list", "Bearer " + shapeSentinel, func(o map[string]any, m string) { o["extra"] = []any{"open", []any{"Bearer " + m}} }},
	{"twice", "Bearer " + shapeSentinel + shapeSentinel, func(o map[string]any, m string) { o["label"] = "Bearer " + m + m }},
	{"under a secret's name", "Bearer " + shapeSentinel, func(o map[string]any, m string) { o["token"] = "Bearer " + m }},
}

// TestATextJoinedWithASecret (class guard, blind test 8, J76): an after hook
// without NeedsSecrets that makes a longer text of a secret left the mark
// itself in the output. Each kind of place it may put one × at the root, in a
// nested object, in rows and a page's × a generated command, --select, Call,
// CallAll, Query, api graphql, --all in a pipe and collected × every format
// and --jq × --show-secrets, the mask mode, both, none × a second hook that
// leaves it. Shown, the real value stands in it; else all of it is masked,
// and neither the secret nor the words around it print. No mark ever does.
func TestATextJoinedWithASecret(t *testing.T) {
	matrix(t)
	t.Parallel()
	l := wrongShapeList(t)
	formats := [][]string{{"-o", "json"}, {"-o", "yaml"}, {"-o", "self"}, {"-o", "text"}, {"-o", "gofmt"}, {"-o", "table"}, {"--jq", "."}, {"--jq", "tostring"}}
	for _, p := range hookedPlaces {
		for _, ed := range joinedEdits {
			t.Run(p.name+"/"+ed.name, func(t *testing.T) {
				t.Parallel()
				after := func(h *HookCtx) error {
					var data any
					if err := json.Unmarshal(h.Data, &data); err != nil {
						return err
					}
					b, err := json.Marshal(changeAt(data, p.path, func(o map[string]any) any {
						mark, _ := o["token"].(string)
						if !markShape.MatchString(mark) {
							t.Errorf("the hook saw %q for the secret", mark)
						}
						ed.do(o, mark)
						return o
					}))
					h.Data = b
					return err
				}
				for way, args := range p.ways {
					for _, format := range formats {
						for _, mode := range []string{"", "tty", "mask", "show", "show mask"} {
							run := slices.Concat(args, format)
							show, mask := strings.HasPrefix(mode, "show"), strings.HasSuffix(mode, "mask")
							if show {
								run = append(run, "--show-secrets")
							}
							r := runAnswer(t, l, p.data, true, after, nil, mask, mode == "tty", run...)
							label := way + " " + strings.Join(format, " ") + " " + mode
							if strings.Contains(r.stdout+r.stderr, "[redacted") {
								t.Errorf("%s: a mark prints: %q %s", label, r.stdout, r.stderr)
							}
							if rootTable := format[1] == "table" && (way == "api" || way == "query"); rootTable {
								continue // the data object has no plain field for one
							} else if r.code != 0 {
								t.Errorf("%s: exit %d %s", label, r.code, r.stderr)
							}
							if show && !mask {
								if slices.Contains(format, "table") {
									continue // which shows some fields only
								}
								if !strings.Contains(r.stdout, ed.want) {
									t.Errorf("%s: %q does not show %q", label, r.stdout, ed.want)
								}
								continue
							}
							if strings.Contains(r.stdout+r.stderr, "Bearer") || strings.Contains(r.stdout+r.stderr, shapeSentinel) {
								t.Errorf("%s: the text shows: %q %s", label, r.stdout, r.stderr)
							}
						}
					}
				}
			})
		}
	}
}

// TestASecondHookKeepsAJoinedText: a later hook, with NeedsSecrets or
// without, leaves the text a first one made, or joins it into another: it
// prints the same. The server's own text that looks like a mark stays.
func TestASecondHookKeepsAJoinedText(t *testing.T) {
	t.Parallel()
	const data = `{"project":{"id":"[redacted:1]","token":"` + shapeSentinel + `"}}`
	for _, tc := range []struct {
		name, second string
		opts         []HookOption
		want         string
	}{
		{"left", "", nil, "Bearer " + shapeSentinel},
		{"left by one that sees it", "", []HookOption{NeedsSecrets}, "Bearer " + shapeSentinel},
		{"joined again", "X-", nil, "X-Bearer " + shapeSentinel},
	} {
		for _, show := range []bool{false, true} {
			l := wrongShapeList(t)
			l.Hooks.After = []commandspec.HookRef{{Hook: "one", Commands: []string{"*"}}, {Hook: "two", Commands: []string{"*"}}}
			set := func(h *HookCtx, make func(o map[string]any) string) error {
				var data map[string]map[string]any
				err := json.Unmarshal(h.Data, &data)
				data["project"]["label"] = make(data["project"])
				h.Data, _ = json.Marshal(data)
				return err
			}
			args := []string{"project", "-o", "json"}
			if show {
				args = append(args, "--show-secrets")
			}
			r := runModelApp(t, l, &modelServer{}, func(a *App) {
				a.Format("gofmt", func(io.Writer, any) error { return nil })
				a.Handle("ask", func(*Ctx) error { return nil })
				a.Handle("calls", func(*Ctx) error { return nil })
				a.Hook("one", func(h *HookCtx) error {
					return set(h, func(o map[string]any) string { return "Bearer " + o["token"].(string) })
				})
				a.Hook("two", func(h *HookCtx) error {
					return set(h, func(o map[string]any) string { return tc.second + o["label"].(string) })
				}, tc.opts...)
			}, func(o *Options) {
				o.Send = func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
					return &Response{Data: picked(req.Document, json.RawMessage(data))}, nil
				}
			}, args...)
			want := `{"id":"[redacted:1]","token":"••••••","label":"••••••"}`
			if show {
				want = `{"id":"[redacted:1]","token":"` + shapeSentinel + `","label":"` + tc.want + `"}`
			}
			var got, wanted any
			_, _ = json.Unmarshal([]byte(r.stdout), &got), json.Unmarshal([]byte(want), &wanted)
			g, _ := json.Marshal(got)
			w, _ := json.Marshal(wanted)
			if r.code != 0 || string(g) != string(w) {
				t.Errorf("%s, show %v: exit %d %s%s, want %s", tc.name, show, r.code, r.stdout, r.stderr, want)
			}
		}
	}
}
