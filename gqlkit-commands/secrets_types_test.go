package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const typedSDL = `
scalar JSON
input In { title: String password: String deep: JSON }
type Query { ok: Int }
type Mutation { save(in: In, password: String, creds: JSON, note: JSON): Int }`

const givenWord = "wooden-chair"

type (
	sentText string
	typedIn  struct {
		Title    string `json:"title,omitempty"`
		Password string `json:"password"`
	}
	typedDeep struct {
		Deep *typedIn `json:"deep"`
	}
	typedMarshal struct{ secret string }
	typedWords   struct{ secret string }
)

func (m typedMarshal) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]string{"password": m.secret})
}
func (m typedWords) MarshalText() ([]byte, error) { return []byte(m.secret), nil }

// typedTexts and typedObjects are the Go values an app may write a secret
// text, and an object with one, in.
func typedTexts() map[string]any {
	text, named := givenWord, sentText(givenWord)
	raw, _ := json.Marshal(givenWord)
	return map[string]any{
		"string": text, "*string": &text, "named string": named, "*named string": &named, "raw JSON": json.RawMessage(raw), "text marshaler": typedWords{givenWord},
		"[]string": []string{givenWord}, "[]any": []any{text}, "[1]string": [1]string{text},
	}
}

// typedLists are the same in lists, for an argument that is secret whole.
func typedLists() map[string]any {
	out := typedObjects()
	out["maps in a list"] = []map[string]any{{"password": givenWord}}
	out["structs in a list in a map"] = map[string]any{"all": []typedIn{{"t", givenWord}}}
	return out
}

func typedObjects() map[string]any {
	in := typedIn{"t", givenWord}
	p := &in
	return map[string]any{
		"a struct with no tags": untagged{givenWord}, "a key in capitals": map[string]any{"PASSWORD": givenWord},
		"map": map[string]any{"password": givenWord}, "struct": in, "*struct": p, "**struct": &p, "map of text": map[string]string{"password": givenWord},
		"map of a named text": map[sentText]sentText{"password": givenWord}, "raw JSON": json.RawMessage(`{"password":"` + givenWord + `"}`),
		"marshaler": typedMarshal{givenWord}, "a struct in a map": map[string]any{"deep": in}, "a struct in a struct": typedDeep{p},
		"a map in a map": map[string]map[string]any{"deep": {"password": givenWord}}, "a pointer in a map": map[string]*string{"password": &in.Password},
	}
}

// untagged is a struct whose field has no json tag: it is sent as Password.
type untagged struct{ Password string }

// typedUse is a request with a secret at one of the places the list marks.
type typedUse struct {
	name string
	doc  string // "" for Ctx.Call
	arg  string
	give func() map[string]any
}

var typedUses = []typedUse{
	{"a field, Query", "mutation($in: In, $note: JSON) { save(in: $in, note: $note) }", "in", typedObjects},
	{"a field's variable, Query", "mutation($p: String, $note: JSON) { save(in: {password: $p}, note: $note) }", "p", typedTexts},
	{"an argument, Query", "mutation($p: String, $note: JSON) { save(password: $p, note: $note) }", "p", typedTexts},
	{"a JSON argument, Query", "mutation($c: JSON, $note: JSON) { save(creds: $c, note: $note) }", "c", typedLists},
	{"a text argument, Call", "", "password", typedTexts},
	{"a JSON argument, Call", "", "creds", typedLists},
	{"an object, Call", "", "in", typedObjects},
}

// I47 (class guard): every Go type that can carry a secret into a request ×
// every place the list marks secret, in Ctx.Query and Ctx.Call × given by
// the handler or by a hook with NeedsSecrets × the same secret beside it in
// a plain argument. A dry run, a hook without NeedsSecrets and an error
// line that quotes the request or the secret do not show it, and the API
// gets what the app gave. Only maps and texts were looked into.
func TestSecretInEveryGoTypeIsHidden(t *testing.T) {
	t.Parallel()
	l := decodeList(t, genListWith(t, typedSDL, commandgen.Config{Scalars: map[string]string{"JSON": commandspec.ArgJSON}}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		for _, a := range []string{"in.password", "in.deep", "password", "creds"} {
			m.Field("save").Arg(a).Secret = true
		}
		m.Hooks.Before = []commandspec.HookRef{{Hook: "first", Commands: []string{"*"}}, {Hook: "sets", Commands: []string{"*"}}, {Hook: "spy", Commands: []string{"*"}}}
		m.Hooks.After = []commandspec.HookRef{{Hook: "spy", Commands: []string{"*"}}}
		m.Add(runCommand(nil))
		return nil
	})))
	for _, use := range typedUses {
		for name, v := range use.give() {
			for _, mode := range []string{"dry run", "handler", "hook"} {
				label := use.name + ", " + name + ", " + mode
				vars := map[string]any{use.arg: v, "note": map[string]any{"again": givenWord}}
				saw, sent := "", ""
				var spy Hook = func(h *HookCtx) error { saw += fmt.Sprint(h.Document, h.Variables, h.Errors); return nil }
				args := []string{"run"}
				if mode == "dry run" {
					args = append(args, "--dry-run")
				}
				r := runModelApp(t, l, &modelServer{}, func(a *App) {
					a.Hook("first", spy)
					a.Hook("spy", spy)
					a.Hook("sets", func(h *HookCtx) error {
						if mode == "hook" {
							h.Variables = vars
						}
						return nil
					}, NeedsSecrets)
					a.Handle("run", func(c *Ctx) error {
						given := vars
						if mode == "hook" {
							given = nil
						}
						if use.doc != "" {
							return c.Query(use.doc, given, nil)
						}
						_, err := c.Call("save", given)
						return err
					})
				}, func(o *Options) {
					o.Send = func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
						b, err := json.Marshal(req.Variables)
						sent = string(b)
						return &Response{Errors: []GraphQLError{{Message: "refused " + givenWord + " in " + sent}}}, err
					}
				}, args...)
				if strings.Contains(r.stdout+r.stderr, givenWord) {
					t.Errorf("%s: printed %s%s", label, r.stdout, r.stderr)
				}
				if use.doc == "" && r.code == commandspec.ExitUsage && sent == "" {
					continue // Ctx.Call may refuse a type, without a word of the secret
				}
				if strings.Contains(saw, givenWord) || mode != "dry run" && !strings.Contains(saw, redacted) {
					t.Errorf("%s: a hook saw %s", label, saw)
				}
				if mode == "dry run" {
					if r.code != 0 || !strings.Contains(r.stdout, redacted) {
						t.Errorf("%s: exit %d %s%s", label, r.code, r.stdout, r.stderr)
					}
					continue
				}
				// Call reads a value as its JSON, whose keys have no order.
				var plain any
				given, _ := json.Marshal(v)
				_ = json.Unmarshal(given, &plain)
				want, _ := json.Marshal(plain)
				if !strings.Contains(sent, string(want)) && !strings.Contains(sent, string(given)) {
					t.Errorf("%s: sent %s, want %s in it; exit %d %s", label, sent, want, r.code, r.stderr)
				}
			}
		}
	}
}
