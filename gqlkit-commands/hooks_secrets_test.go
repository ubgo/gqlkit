package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// hookList is leakFieldsList with two after hooks on every command.
func hookList(t *testing.T) []byte {
	t.Helper()
	var list commandspec.List
	if err := json.Unmarshal(leakFieldsList(t), &list); err != nil {
		t.Fatal(err)
	}
	list.Hooks.After = []commandspec.HookRef{{Hook: "spy", Commands: []string{"*"}}, {Hook: "insider", Commands: []string{"*"}}}
	b, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// F21: an after hook without NeedsSecrets saw the variables redacted but
// the errors and the data as the server wrote them, so a logging hook
// wrote the password. Every way a secret comes in is crossed with every
// field of an error by every way the server fills it, in every encoding,
// with the secret in the data beside it: the hook without NeedsSecrets sees
// none, the one with it all of it.
func TestAfterHookSeesNoSecret(t *testing.T) {
	matrix(t)
	t.Parallel()
	list := hookList(t)
	for form, write := range leakForms {
		said := write(leakSecret)
		for _, way := range leakWays {
			for _, field := range errFields {
				if field.rest && way.stdin == nil {
					continue
				}
				e := leakFieldsEnv(t, list, nil)
				e.tty = [3]bool{way.tty, false, false}
				var spied, inside []string
				setup := e.setup
				e.setup = func(a *App) {
					setup(a)
					see := func(into *[]string) Hook {
						return func(h *HookCtx) error {
							b, _ := json.Marshal(h)
							var plain any
							_ = json.Unmarshal(b, &plain)
							*into = append(*into, string(h.Data)+fmt.Sprint(plain))
							return nil
						}
					}
					a.Hook("spy", see(&spied))
					a.Hook("insider", see(&inside), NeedsSecrets)
				}
				e.fake.handlers[way.field] = func(gqlReq) (int, string, map[string]string) {
					v, _ := json.Marshal(leakSecret)
					note, _ := json.Marshal("saved " + said)
					row := `{"id":"v1","key":"K","secret":true,"value":` + string(v) + `,"note":` + string(note) + `}`
					data := `{"` + way.field + `":` + row + `}`
					if way.stdin == nil {
						data = `{"variables":[` + row + `]}`
					}
					return field.answer(said, data)
				}
				in := ""
				if way.stdin != nil {
					in = way.stdin(leakSecret)
				}
				e.run(in, way.args...)
				what := form + " / " + way.name + " / " + field.name
				if len(spied) == 0 || len(spied) != len(inside) {
					t.Errorf("%s: the hooks ran %d and %d times", what, len(spied), len(inside))
					continue
				}
				got := strings.Join(spied, "\n")
				for _, s := range append([]string{said, leakSecret}, leakShows...) {
					if strings.Contains(got, s) {
						t.Errorf("%s: the hook saw %q: %s", what, s, got)
						break
					}
				}
				if field.name == "message" && (!strings.Contains(got, redacted) || !strings.Contains(strings.Join(inside, "\n"), leakSecret)) {
					t.Errorf("%s: want [redacted] for one hook and the secret for the other: %s", what, got)
				}
			}
		}
	}
}

// A word of a secret phrase, quoted alone in an error's message, path or
// extensions, is hidden from such a hook too.
func TestAfterHookSeesNoPieceOfASecret(t *testing.T) {
	t.Parallel()
	list := decodeList(t, genListWith(t, `type Query { a: Int } type Mutation { signIn(pw: String!): Boolean }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.Field("signIn").Arg("pw").Secret = true
		m.Hooks.After = []commandspec.HookRef{{Hook: "spy", Commands: []string{"*"}}}
		return nil
	})))
	saw := ""
	a, err := Mount(appRoot(), list, Options{
		Send: func(context.Context, *cobra.Command, Request) (*Response, error) {
			return &Response{Errors: []GraphQLError{{Message: "no horse here", Path: []any{"horse"}, Extensions: map[string]any{"near": "a horse"}}}}, nil
		},
		Stdin: strings.NewReader("correct horse battery"), Stdout: io.Discard, Stderr: io.Discard, Terminal: &Terminal{},
	})
	if err != nil {
		t.Fatal(err)
	}
	a.Hook("spy", func(h *HookCtx) error { saw = fmt.Sprint(h.Errors); return nil })
	a.Run([]string{"sign-in", "--pw-stdin"})
	if saw == "" || strings.Contains(saw, "horse") {
		t.Errorf("the hook saw %q", saw)
	}
}

// The other half of F21: a hook that changes the data without seeing its
// secrets loses none. It drops a row, adds one, moves a value, renames a
// key and changes a plain field; what prints is the real value where the
// hook left its mark. A server's text that looks like a mark is no mark.
func TestAfterHookKeepsHiddenValues(t *testing.T) {
	t.Parallel()
	list := genList(t, `type Entry { key: String! value: String secret: Boolean note: String count: Int } type Query { entries: [Entry!]! }`, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Secrets.Fields = []string{"Entry.value"}
		m.Secrets.When = map[string]string{"Entry.value": "secret"}
		m.Hooks.After = []commandspec.HookRef{{Hook: "edit", Commands: []string{"*"}}}
		return nil
	}))
	const answer = `[{"key":"A","value":"s3cret-<one>","secret":true,"note":"has s3cret-<one> in it","count":7},{"key":"B","value":"gone-secret","secret":true},{"key":"C","value":"plain","secret":false,"note":"[redacted:1]"},{"key":"D","value":null,"secret":true}]`
	run := func(edit Hook) (string, string) {
		e := newEnv(t, list)
		e.fake.on("entries", answer)
		saw := ""
		e.setup = func(a *App) {
			a.Hook("edit", func(h *HookCtx) error { saw = string(h.Data); return edit(h) })
		}
		r := e.run("", "entry", "list", "--show-secrets", "--json")
		if r.code != 0 {
			t.Fatalf("exit %d: %s", r.code, r.stderr)
		}
		return saw, strings.TrimSpace(r.stdout)
	}
	saw, out := run(func(*HookCtx) error { return nil })
	if want := `{"entries":[{"key":"A","value":"[redacted:2]","secret":true,"note":"[redacted:4]","count":7},{"key":"B","value":"[redacted:3]","secret":true},{"key":"C","value":"plain","secret":false,"note":"[redacted:1]"},{"key":"D","value":null,"secret":true}]}`; saw != want {
		t.Errorf("the hook saw\n%s\nwant\n%s", saw, want)
	}
	if out != answer {
		t.Errorf("unchanged data prints\n%s\nwant\n%s", out, answer)
	}
	_, out = run(func(h *HookCtx) error {
		var d struct{ Entries []map[string]any }
		if err := json.Unmarshal(h.Data, &d); err != nil {
			return err
		}
		a, c := d.Entries[0], d.Entries[2]
		c["note"], c["key"] = a["value"], "sea"
		b, err := json.Marshal(map[string]any{"entries": []any{c, a, map[string]any{"key": "new", "value": "[redacted:9]"}}})
		h.Data = b
		return err
	})
	if want := `[{"key":"sea","note":"s3cret-<one>","secret":false,"value":"plain"},{"count":7,"key":"A","note":"has s3cret-<one> in it","secret":true,"value":"s3cret-<one>"},{"key":"new","value":"[redacted:9]"}]`; out != want {
		t.Errorf("changed data prints\n%s\nwant\n%s", out, want)
	}
}

// What the answer says in plain is the hook's as before: numbers, a short
// value and a value that is no secret, although the run read a secret of a
// few characters or of common words.
func TestAfterHookSeesPlainData(t *testing.T) {
	t.Parallel()
	for _, secret := range []string{"7", "abc", "the blue key"} {
		e := leakFieldsEnv(t, hookList(t), nil)
		saw, setup := "", e.setup
		e.setup = func(a *App) {
			setup(a)
			a.Hook("spy", func(h *HookCtx) error { saw = string(h.Data); return nil })
			a.Hook("insider", func(*HookCtx) error { return nil }, NeedsSecrets)
		}
		const data = `{"setVariable":{"id":7,"key":"abc","note":"one blue thing"}}`
		e.fake.on("setVariable", strings.TrimSuffix(strings.TrimPrefix(data, `{"setVariable":`), "}"))
		e.run(secret+"\n", "var", "set", "K", "--value-stdin")
		var got, want any
		if json.Unmarshal([]byte(saw), &got) != nil || json.Unmarshal([]byte(data), &want) != nil || fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("secret %q: the hook saw %s, want %s", secret, saw, data)
		}
	}
}
