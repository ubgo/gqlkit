package commands

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// payloadRefusals are the ways an API says in the payload that it refused a
// change, with no GraphQL error.
var payloadRefusals = map[string]string{
	"userErrors":          `{"id":null,"ok":null,"userErrors":[{"message":"taken"}],"error":null}`,
	"ok false":            `{"id":null,"ok":false,"userErrors":[],"error":null}`,
	"an error in a union": `{"id":null,"ok":null,"userErrors":[],"error":{"message":"taken"}}`,
}

// refusals is an after hook that maps them all to exit 6.
func refusals(h *HookCtx) error {
	var answer map[string]struct {
		Ok         *bool
		UserErrors []struct{ Message string }
		Error      *struct{ Message string }
	}
	if err := json.Unmarshal(h.Data, &answer); err != nil {
		return err
	}
	for _, p := range answer {
		if len(p.UserErrors) > 0 || p.Error != nil || p.Ok != nil && !*p.Ok {
			return Exit(commandspec.ExitConflict, "refused", "the API refused the change")
		}
	}
	return nil
}

// TestAHooksRefusalKeepsItsOwnWords (blind test 9, K25): an after hook that
// ended a change the API refused in its payload got "(the change had run)"
// after its words, the opposite of what it found. Every payload x every way a
// change is sent, alone and after one that ran; without the hook such an
// answer is exit 0, as the docs say.
func TestAHooksRefusalKeepsItsOwnWords(t *testing.T) {
	t.Parallel()
	list := genListWith(t, `type Fault { message: String } type Paid { id: ID ok: Boolean userErrors: [Fault!] error: Fault }
type Query { box: Paid } type Mutation { pay: Paid first: Paid lapse: Paid }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Hooks.After = []commandspec.HookRef{{Hook: "refusals", Commands: []string{"*"}}}
		m.Field("lapse").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
		m.Add(runCommand(nil))
		return nil
	}))
	const done = `{"id":"1","ok":true,"userErrors":[],"error":null}`
	call := func(names ...string) Handler {
		return func(c *Ctx) error {
			for _, name := range names {
				if _, err := c.Call(name, nil); err != nil {
					return err
				}
			}
			return nil
		}
	}
	query := func(c *Ctx) error {
		return c.Query("mutation { pay { id ok userErrors { message } error { message } } }", nil, nil)
	}
	const own = "the API refused the change"
	for name, payload := range payloadRefusals {
		for _, tc := range []struct {
			way    string
			args   []string
			handle Handler
			says   string
		}{
			{"generated", []string{"pay"}, nil, own},
			{"wrapped", []string{"lapse"}, nil, own},
			{"a query", []string{"box"}, nil, own},
			{"api graphql", []string{"api", "graphql", "--query", "mutation { pay { id ok userErrors { message } error { message } } }"}, nil, own},
			{"c.Call", []string{"run"}, call("pay"), own},
			{"c.Query", []string{"run"}, query, own},
			{"after one that ran", []string{"run"}, call("first", "pay"), own + saidEarlier},
		} {
			for _, mapped := range []bool{true, false} {
				e := newEnv(t, list)
				e.fake.on("first", done)
				for _, f := range []string{"pay", "lapse", "box"} {
					e.fake.on(f, payload)
				}
				e.setup = func(a *App) {
					a.Hook("refusals", func(h *HookCtx) error {
						if !mapped {
							return nil
						}
						return refusals(h)
					})
					a.Wrap("lapse", func(_ *Ctx, next func() (*Result, error)) (*Result, error) { return next() })
					if tc.handle == nil {
						tc.handle = call()
					}
					a.Handle("run", tc.handle)
				}
				r := e.run("", tc.args...)
				if !mapped {
					if r.code != 0 || r.stderr != "" {
						t.Errorf("%s, %s, no hook: exit %d %s", name, tc.way, r.code, r.stderr)
					}
					continue
				}
				if r.code != commandspec.ExitConflict || r.stdout != "" || !strings.Contains(r.stderr, `"message":"`+tc.says+`"`) {
					t.Errorf("%s, %s: exit %d, want the message %q: %s%s", name, tc.way, r.code, tc.says, r.stdout, r.stderr)
				}
			}
		}
	}
}

// The message of an after hook's Exit may quote the answer, whose words also
// stood in the hook's own ones as "(not shown)"; what a person typed and a
// secret, of the answer too, stay hidden. A handler's Exit is as before.
func TestAHooksRefusalQuotesTheAnswer(t *testing.T) {
	t.Parallel()
	list := genListWith(t, `type Fault { message: String token: String } type Paid { id: ID userErrors: [Fault!] } type Mutation { pay(name: String): Paid }`,
		commandgen.Config{}, hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			m.Hooks.After = []commandspec.HookRef{{Hook: "refusals", Commands: []string{"pay"}}}
			m.Secrets.Fields = []string{"Fault.token"}
			m.Add(runCommand(nil))
			return nil
		}))
	for _, tc := range []struct {
		name, says string
		hook       bool
	}{
		{"the hook", "the change was refused: the name (not shown) is taken by (not shown)", true},
		{"a handler", "(not shown) change was refused: (not shown)", false},
	} {
		e := newEnv(t, list)
		e.fake.on("pay", `{"id":null,"userErrors":[{"message":"the name sprocket is taken by","token":"tok-hunter-77"}]}`)
		e.setup = func(a *App) {
			refuse := func(data []byte) error {
				var answer struct {
					Pay struct {
						UserErrors []struct{ Message, Token string }
					}
				}
				if err := json.Unmarshal(data, &answer); err != nil {
					return err
				}
				why := answer.Pay.UserErrors[0]
				return Exit(commandspec.ExitConflict, "refused", "the change was refused: "+why.Message+" "+why.Token)
			}
			a.Hook("refusals", func(h *HookCtx) error {
				if !tc.hook {
					return nil
				}
				return refuse(h.Data)
			}, NeedsSecrets)
			a.Handle("run", func(c *Ctx) error {
				res, err := c.Call("pay", map[string]any{"name": "sprocket"})
				if err != nil {
					return err
				}
				return refuse([]byte(`{"pay":` + string(res.Raw) + `}`))
			})
		}
		args := []string{"pay", "--name", "sprocket"}
		if !tc.hook {
			args = []string{"run"}
		}
		r := e.run("", args...)
		if r.code != commandspec.ExitConflict || !strings.Contains(r.stderr, `"message":"`+tc.says) {
			t.Errorf("%s: exit %d, want %q: %s", tc.name, r.code, tc.says, r.stderr)
		}
	}
}
