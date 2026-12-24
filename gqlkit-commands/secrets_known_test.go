package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const knownSDL = `
scalar Map
type Key { id: ID! token: String! serial: Map! }
type Note { text: String data: Map }
type Query { key: Key! vault: Key! echo(message: String!): String note(text: String, data: Map): Note! }`

const (
	knownText   = "kn-Zq81x-77"
	knownNumber = "918273645546372819"
	knownKey    = `{"id":"k1","token":"` + knownText + `","serial":` + knownNumber + `}`
)

// knownWay is a way a value becomes a secret the run knows. dry: also when
// nothing is sent.
type knownWay struct {
	name string
	dry  bool
	// learn does it and gives the value as the handler holds it.
	learn func(c *Ctx) (any, error)
}

func learnt(name string, dry bool, learn func(c *Ctx) error) knownWay {
	return knownWay{name, dry, func(c *Ctx) (any, error) { return knownText, learn(c) }}
}

var knownWays = []knownWay{
	learnt("MarkSecret in the handler", true, func(c *Ctx) error { MarkSecret(c.Context, knownText); return nil }),
	learnt("MarkSecret in Send", false, func(c *Ctx) error { return c.Query(`{ note(text: "mark") { text } }`, nil, nil) }),
	learnt("a header of the request", false, func(c *Ctx) error { return c.Query(`{ note(text: "header") { text } }`, nil, nil) }),
	learnt("ReadSecret", true, func(c *Ctx) error { _, err := c.ReadSecret("Key:", "key-stdin"); return err }),
	learnt("a secret argument of an earlier call", true, func(c *Ctx) error { _, err := c.Call("echo", map[string]any{"message": knownText}); return err }),
	learnt("a secret literal of an earlier document", true, func(c *Ctx) error { return c.Query(`{ echo(message: "`+knownText+`") }`, nil, nil) }),
	{"a secret field of an earlier answer", false, func(c *Ctx) (any, error) {
		var out struct{ Key struct{ Token string } }
		return knownText, c.Query("{ key { token } }", nil, &out)
	}},
	{"a text in an earlier secret answer", false, func(c *Ctx) (any, error) { _, err := c.Call("vault", nil); return knownText, err }},
	{"a number of an earlier answer", false, func(c *Ctx) (any, error) { _, err := c.Call("vault", nil); return json.Number(knownNumber), err }},
	{"a number of an earlier answer, decoded", false, func(c *Ctx) (any, error) {
		res, err := c.Call("vault", nil)
		if err != nil {
			return nil, err
		}
		var v map[string]any
		err = res.Decode(&v)
		return v["serial"], err
	}},
}

// knownPlaces are where a handler puts the value in its next request.
var knownPlaces = map[string]func(v any) (doc string, vars map[string]any){
	"a variable":       func(v any) (string, map[string]any) { return knownDoc, map[string]any{"d": v} },
	"in a longer text": func(v any) (string, map[string]any) { return knownDoc, map[string]any{"d": fmt.Sprint("Bearer ", v)} },
	"in an object and a list": func(v any) (string, map[string]any) {
		return knownDoc, map[string]any{"d": map[string]any{"in": []any{"a", v}}}
	},
	"a Go list": func(v any) (string, map[string]any) {
		return knownDoc, map[string]any{"d": []string{"a", fmt.Sprint(v)}}
	},
	"a Go struct": func(v any) (string, map[string]any) {
		return knownDoc, map[string]any{"d": &struct {
			Name string `json:"name"`
			Key  any    `json:"key"`
		}{"mine", v}}
	},
	"raw JSON": func(v any) (string, map[string]any) {
		b, _ := json.Marshal([]any{v})
		return knownDoc, map[string]any{"d": json.RawMessage(b)}
	},
	"a key": func(v any) (string, map[string]any) {
		return knownDoc, map[string]any{"d": map[string]any{fmt.Sprint(v): 1, "a": 2}}
	},
	"a Go map's key": func(v any) (string, map[string]any) {
		return knownDoc, map[string]any{"d": map[string]int{fmt.Sprint(v): 1}}
	},
	"the document": func(v any) (string, map[string]any) {
		return `{ note(data: ` + knownLiteral(v) + `) { text data } }`, nil
	},
	"a list in it": func(v any) (string, map[string]any) {
		return `{ note(data: {in: [1, ` + knownLiteral(v) + `]}) { text data } }`, nil
	},
	"a comment of it": func(v any) (string, map[string]any) { return "{ note { text data } } # with " + fmt.Sprint(v), nil },
}

const knownDoc = `query($d: Map) { note(text: "x", data: $d) { text data } }`

func knownLiteral(v any) string { b, _ := json.Marshal(v); return string(b) }

func knownList(t *testing.T) *commandspec.List {
	t.Helper()
	return decodeList(t, genListWith(t, knownSDL, commandgen.Config{Scalars: map[string]string{"Map": commandspec.ArgJSON}}, hook(func(m *commandgen.Model) error {
		m.App.Name, m.Secrets.Fields = "acme", []string{"Key.token", "Query.vault"}
		m.Field("echo").Arg("message").Secret = true
		refs := []commandspec.HookRef{{Hook: "spy", Commands: []string{"*"}}, {Hook: "insider", Commands: []string{"*"}}}
		m.Hooks.Before, m.Hooks.After = refs, refs
		m.Add(runCommand(map[string]*commandspec.CustomFlag{"key-stdin": {Type: commandspec.CustomFlagBool}}))
		return m.Select(m.Field("vault"), "id token serial")
	})))
}

// knownSend answers as knownKey says, and repeats what it got where the
// schema says nothing secret is, in the data (a value, a longer text, a key)
// and, when fails, in an error.
func knownSend(fails bool, sent *[]Request) Sender {
	number := "7" // the number is a secret once an answer gave it
	return func(ctx context.Context, _ *cobra.Command, req Request) (*Response, error) {
		*sent = append(*sent, req)
		switch {
		case strings.Contains(req.Document, `"mark"`):
			MarkSecret(ctx, knownText)
		case strings.Contains(req.Document, `"header"`):
			r, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://localhost/graphql", nil)
			if err != nil {
				return nil, err
			}
			r.Header.Set("X-Api-Key", knownText)
			markRequest(r)
		}
		if strings.Contains(req.Document, "vault") {
			number = knownNumber
		}
		data := map[string]any{"key": json.RawMessage(knownKey), "vault": json.RawMessage(knownKey), "echo": "ok"}
		b, _ := json.Marshal(map[string]any{"vars": req.Variables, "doc": req.Document, knownText: json.Number(number), "list": []string{knownText}})
		data["note"] = map[string]any{"text": "got " + knownText, "data": json.RawMessage(b)}
		all, _ := json.Marshal(data)
		resp := &Response{Data: picked(req.Document, all)}
		if fails && strings.Contains(req.Document, "data }") {
			resp.Errors = []GraphQLError{{Message: "no " + knownText + " " + number, Extensions: map[string]any{"near": []any{map[string]any{knownText: knownText}}}, Fields: map[string]any{"code": knownText}}}
		}
		return resp, nil
	}
}

// showsKnown is the secret s shows, in a spelling Go gives it, or "".
func showsKnown(s string) string {
	for _, x := range []string{knownText, knownNumber[:12], "9.18273"} {
		if strings.Contains(s, x) {
			return x
		}
	}
	return ""
}

// I69 (class guard): every way a value becomes a secret the run knows ×
// every place a handler puts it in its next request × a server that
// repeats it in an answer or in an error × a dry run. A hook without
// NeedsSecrets sees none of it, in the document, the variables, the data or
// the errors, as a value, in a longer text or as a key; the one with it and
// the server see the request as it was given. Two ways did not count: what
// commands.MarkSecret named and what an earlier answer held.
func TestKnownSecretsNeverReachAHook(t *testing.T) {
	t.Parallel()
	l := knownList(t)
	for _, way := range knownWays {
		for place, put := range knownPlaces {
			for _, mode := range []string{"answer", "error", "dry run"} {
				if mode == "dry run" && !way.dry {
					continue
				}
				label := way.name + ", " + place + ", " + mode
				var spied, inside []string
				var sent []Request
				see := func(into *[]string) Hook {
					return func(h *HookCtx) error {
						if strings.Contains(h.Document, "note") && !strings.Contains(h.Document, "mark") && !strings.Contains(h.Document, "header") {
							b, _ := json.Marshal(h)
							*into = append(*into, string(b)+string(h.Data)+h.Document+fmt.Sprint(h.Variables))
						}
						return nil
					}
				}
				var given string
				args := []string{"run", "--key-stdin", "-o", "json"}
				if mode == "dry run" {
					args = append(args, "--dry-run")
				}
				r := runModelApp(t, l, &modelServer{}, func(a *App) {
					a.Hook("spy", see(&spied))
					a.Hook("insider", see(&inside), NeedsSecrets)
					a.Handle("run", func(c *Ctx) error {
						v, err := way.learn(c)
						if err != nil {
							return err
						}
						doc, vars := put(v)
						b, _ := json.Marshal(nonNil(vars))
						given = doc + string(b)
						return c.Query(doc, vars, nil)
					})
				}, func(o *Options) {
					o.Send, o.Stdin = knownSend(mode == "error", &sent), strings.NewReader(knownText)
				}, args...)
				if r.code != 0 && mode != "error" {
					t.Errorf("%s: exit %d %s", label, r.code, r.stderr)
					continue
				}
				if s := showsKnown(r.stderr + r.stdout); s != "" {
					t.Errorf("%s: printed %s: %s%s", label, s, r.stdout, r.stderr)
				}
				if mode == "dry run" {
					continue
				}
				if s := showsKnown(strings.Join(spied, "\n")); s != "" {
					t.Errorf("%s: a hook without NeedsSecrets saw %s:\n%s", label, s, strings.Join(spied, "\n"))
				}
				if len(spied) != 2 || len(inside) != 2 || showsKnown(inside[0]) == "" || !strings.Contains(spied[0], redacted[:9]) {
					t.Errorf("%s: want [redacted] for one hook and the secret for the other:\n%q\n%q", label, spied, inside)
				}
				last := sent[len(sent)-1]
				if b, _ := json.Marshal(last.Variables); last.Document+string(b) != given {
					t.Errorf("%s: sent %s%s, want %s", label, last.Document, b, given)
				}
			}
		}
	}
}

// What a before hook changes beside a secret it did not see is sent, and
// the secret keeps its value: under a key it saw redacted, in a Go struct,
// next to a field it added. A Go value it left alone is sent as it was.
func TestHookChangesAroundKnownSecrets(t *testing.T) {
	t.Parallel()
	type box struct {
		Name string `json:"name"`
		Key  string `json:"key"`
	}
	l := knownList(t)
	for _, tc := range []struct {
		name string
		in   any
		edit func(d any) any
		want string
	}{
		{"a key", map[string]any{knownText: 1, "a": 2}, func(d any) any { d.(map[string]any)["a"] = 3; return d }, `{"a":3,"` + knownText + `":1}`},
		{"a struct", box{"mine", knownText}, func(d any) any { d.(map[string]any)["name"] = "yours"; return d }, `{"key":"` + knownText + `","name":"yours"}`},
		{"a struct left alone", box{"mine", knownText}, func(d any) any { return d }, `{"name":"mine","key":"` + knownText + `"}`},
		{"a struct with no secret", box{"mine", "k"}, func(d any) any { _ = d.(box); return d }, `{"name":"mine","key":"k"}`},
		{"a number", map[string]any{"n": json.Number(knownNumber)}, func(d any) any { d.(map[string]any)["m"] = 1; return d }, `{"m":1,"n":` + knownNumber + `}`},
	} {
		var sent []Request
		r := runModelApp(t, l, &modelServer{}, func(a *App) {
			a.Hook("spy", func(h *HookCtx) error {
				if d, ok := h.Variables["d"]; ok && h.Phase == PhaseBefore {
					h.Variables["d"] = tc.edit(d)
				}
				return nil
			})
			a.Hook("insider", func(*HookCtx) error { return nil })
			a.Handle("run", func(c *Ctx) error {
				if _, err := c.Call("vault", nil); err != nil {
					return err
				}
				return c.Query(knownDoc, map[string]any{"d": tc.in}, nil)
			})
		}, func(o *Options) { o.Send = knownSend(false, &sent) }, "run")
		b, _ := json.Marshal(sent[len(sent)-1].Variables["d"])
		if r.code != 0 || string(b) != tc.want {
			t.Errorf("%s: exit %d %s, sent %s, want %s", tc.name, r.code, r.stderr, b, tc.want)
		}
		if _, same := sent[len(sent)-1].Variables["d"].(box); strings.Contains(tc.name, "alone") && !same {
			t.Errorf("%s: sent as %T", tc.name, sent[len(sent)-1].Variables["d"])
		}
	}
}

// What is no secret stays readable for such a hook: the words the person
// typed, a setting a header carries, a field name that is also a secret's
// text, and a short or common word of a secret object.
func TestHookStillSeesPlainValues(t *testing.T) {
	t.Parallel()
	saw := ""
	var sent []Request
	r := runModelApp(t, knownList(t), &modelServer{}, func(a *App) {
		a.Hook("spy", func(h *HookCtx) error { b, _ := json.Marshal(h.Variables); saw = string(b); return nil })
		a.Hook("insider", func(*HookCtx) error { return nil })
		a.Handle("run", func(c *Ctx) error {
			if _, err := c.Call("vault", nil); err != nil {
				return err
			}
			return c.Query(knownDoc, map[string]any{"d": map[string]any{"token": "k1", "area": "north-east", "typed": c.Flags.String("note")}}, nil)
		})
	}, func(o *Options) {
		inner := knownSend(false, &sent)
		o.Send = func(ctx context.Context, cmd *cobra.Command, req Request) (*Response, error) {
			r, _ := http.NewRequestWithContext(ctx, http.MethodPost, "http://localhost/graphql?area=north-east", nil)
			r.Header.Set("X-Area", "north-east")
			markRequest(r)
			return inner(ctx, cmd, req)
		}
	}, "run")
	if want := `{"d":{"area":"north-east","token":"k1","typed":""}}`; r.code != 0 || saw != want {
		t.Errorf("exit %d %s: the hook saw %s, want %s", r.code, r.stderr, saw, want)
	}
}

// vaultSays answers every request with the vault, its serial as written.
func vaultSays(serial string) Sender {
	return func(context.Context, *cobra.Command, Request) (*Response, error) {
		return &Response{Data: json.RawMessage(`{"vault":{"id":"k1","token":"` + knownText + `","serial":` + serial + `}}`)}, nil
	}
}

// heldSpellings are the ways a Go program writes a secret number it
// decoded: into a map (float64), a float32, whole after a float, as text.
var heldSpellings = map[string]func(raw json.RawMessage) any{
	"map":     func(raw json.RawMessage) any { var v map[string]any; _ = json.Unmarshal(raw, &v); return v },
	"number":  func(raw json.RawMessage) any { return map[string]any{"got": heldNumber[float64](raw)} },
	"alone":   func(raw json.RawMessage) any { return heldNumber[float64](raw) },
	"float32": func(raw json.RawMessage) any { return map[string]any{"got": heldNumber[float32](raw)} },
	"whole":   func(raw json.RawMessage) any { return map[string]any{"got": int64(heldNumber[float64](raw))} },
	"exact":   func(raw json.RawMessage) any { return map[string]any{"got": heldNumber[json.Number](raw)} },
	"text":    func(raw json.RawMessage) any { return map[string]any{"got": string(heldNumber[json.Number](raw))} },
	"printed": func(raw json.RawMessage) any { return map[string]any{"got": fmt.Sprint(heldNumber[float64](raw))} },
	"plain": func(raw json.RawMessage) any {
		return map[string]any{"got": fmt.Sprintf("%.0f", heldNumber[float64](raw))}
	},
	"quoted": func(raw json.RawMessage) any {
		return struct {
			Serial float64 `json:"serial,string"`
		}{heldNumber[float64](raw)}
	},
	"struct": func(raw json.RawMessage) any {
		var v struct{ Serial float64 }
		_ = json.Unmarshal(raw, &v)
		return []any{&v}
	},
	"key": func(raw json.RawMessage) any { return map[string]any{fmt.Sprint(heldNumber[json.Number](raw)): 1} },
}

func heldNumber[T any](raw json.RawMessage) T {
	var v struct{ Serial T }
	_ = json.Unmarshal(raw, &v)
	return v.Serial
}

// I62 (class guard): a secret number of every size, whole, with a fraction
// or an exponent, given as a number or as text × every spelling Go gives it
// when a handler decodes and prints it × every format. A number above 2^53
// decoded into a float64 printed with 16 of its digits.
func TestSecretNumberMaskedInEverySpelling(t *testing.T) {
	t.Parallel()
	l := knownList(t)
	for _, number := range []string{knownNumber, "481516", "9007199254740993", "98765432109876543210", "-918273645546372819", "3.14159265358979", "1234567.875", "918273645.0", "9.18273645e8", "1.23456789e30", `"918273645546372819"`} {
		digits := strings.Trim(strings.ReplaceAll(strings.Trim(number, `"-`), ".", ""), "0")[:6]
		for name, print := range heldSpellings {
			if number[0] == '"' && !slices.Contains([]string{"map", "exact", "text", "key"}, name) {
				continue // Go does not decode a text into a number
			}
			if (name == "whole" || name == "plain") && (strings.HasPrefix(number, "3.") || name == "whole" && (number == "98765432109876543210" || strings.Contains(number, "e"))) {
				continue // a 3 tells nothing, and an int64 does not hold the others
			}
			for _, f := range []string{"json", "yaml", "table"} {
				r := runModelApp(t, l, &modelServer{}, func(a *App) {
					for _, h := range []string{"spy", "insider"} {
						a.Hook(h, func(*HookCtx) error { return nil })
					}
					a.Handle("run", func(c *Ctx) error {
						res, err := c.Call("vault", nil)
						if err != nil {
							return err
						}
						return c.Print(print(res.Raw))
					})
				}, func(o *Options) {
					o.Send = vaultSays(number)
				}, "run", "-o", f)
				said := strings.ReplaceAll(r.stdout+r.stderr, ".", "")
				if strings.Contains(said, digits) || f != "table" && (r.code != 0 || !strings.Contains(r.stdout, "••••••")) {
					t.Errorf("%s, %s, %s: exit %d %q %s", number, name, f, r.code, r.stdout, r.stderr)
				}
			}
		}
	}
}

// A number near a secret one, or one the run holds in the open, is no
// spelling of it and prints.
func TestNumbersNearASecretStay(t *testing.T) {
	t.Parallel()
	const near = `{"a":918273645546372818,"b":918273645546372820,"c":918273645,"d":"1.1"}`
	r := runHeld(t, heldList(t, "Query.key", false), map[string]string{"key": strings.Replace(heldKey, "481516", knownNumber, 1)}, false, func(c *Ctx) error {
		if _, err := c.Call("key", nil); err != nil {
			return err
		}
		return c.Print(json.RawMessage(near))
	}, "-o", "json")
	if r.code != 0 || strings.TrimSpace(r.stdout) != near {
		t.Errorf("exit %d %q %s", r.code, r.stdout, r.stderr)
	}
}

// I39, I51 (class guard): a secret as a key, one or several, beside open
// keys, at the top, in a list and in a Go map in a struct × every place a
// secret stands in an answer × every format × masked, shown and the mask
// mode. The key is masked, each one apart, and the other keys and all the
// values stay.
func TestSecretKeysAreMasked(t *testing.T) {
	t.Parallel()
	shapes := map[string]func(k heldGo) any{
		"top":  func(k heldGo) any { return map[string]int{k.Token: 3, k.Owner.Mail: 4, "open": 5} },
		"list": func(k heldGo) any { return []any{map[string]int{k.Token: 3, k.Owner.Mail: 4, "open": 5}} },
		"struct": func(k heldGo) any {
			return struct{ Uses map[string]int }{map[string]int{k.Token: 3, k.Owner.Mail: 4, "open": 5}}
		},
		"nested": func(k heldGo) any {
			return map[string]any{k.Token: map[string]any{k.Owner.Mail: []int{3, 4}, "open": 5}}
		},
	}
	for _, p := range heldPlaces {
		l := heldList(t, p.secret, false)
		for name, shape := range shapes {
			for _, f := range []string{"json", "yaml", "table", "self", "dot", "gofmt"} {
				for _, mode := range []string{"", "--show-secrets", "mask mode"} {
					args := []string{"-o", f}
					if mode == "--show-secrets" {
						args = append(args, mode)
					}
					r := runHeld(t, l, map[string]string{p.cmd: p.answer}, mode == "mask mode", func(c *Ctx) error {
						res, err := c.Call(p.cmd, nil)
						if err != nil {
							return err
						}
						k, err := heldDecode(p, res)
						if err != nil {
							return err
						}
						return c.Print(shape(k))
					}, args...)
					label := fmt.Sprintf("%s, %s, %s %s", p.name, name, f, mode)
					shown := strings.Contains(r.stdout+r.stderr, "tk-") || strings.Contains(r.stdout+r.stderr, "@example.com")
					if f == "table" {
						if mode != "--show-secrets" && shown {
							t.Errorf("%s: %q %s", label, r.stdout, r.stderr)
						}
						continue // a key that is no plain name may not fit a column
					}
					kept := strings.Contains(r.stdout, "3") && strings.Contains(r.stdout, "4") && strings.Contains(r.stdout, "5") && strings.Contains(r.stdout, "open")
					if r.code != 0 || !kept || shown != (mode == "--show-secrets") {
						t.Errorf("%s: exit %d %q %s", label, r.code, r.stdout, r.stderr)
					}
				}
			}
		}
	}
}

// I65 (class guard): a secret list prints as a list with each item masked,
// whichever way a handler prints the answer: the Result, its bytes, a value
// decoded from it, in a value of its own × lists of texts, numbers, objects
// and lists, with nulls, short items and none × with an after hook.
func TestSecretListStaysAList(t *testing.T) {
	t.Parallel()
	const sdl = `
type Key { id: ID! token: String! }
type Contract { id: ID! codes: [String] pins: [Int!] keys: [Key!] grid: [[String!]!] }
type Query { contract: Contract! }`
	for _, hooked := range []bool{false, true} {
		l := decodeList(t, genListWith(t, sdl, commandgen.Config{}, hook(func(m *commandgen.Model) error {
			m.App.Name, m.Secrets.Fields = "acme", []string{"Contract.codes", "Contract.pins", "Contract.keys", "Contract.grid"}
			if hooked {
				m.Hooks.After = []commandspec.HookRef{{Hook: "adds", Commands: []string{"*"}}}
			}
			m.Add(runCommand(nil))
			return m.Select(m.Field("contract"), "id codes pins keys { id token } grid")
		})))
		for _, answer := range []string{
			`{"id":"c1","codes":["code-1a","code-2b"],"pins":[481516,234299],"keys":[{"id":"k1","token":"tk-1"}],"grid":[["g-1","g-2"],["g-3"]]}`,
			`{"id":"c1","codes":["a",null],"pins":[7],"keys":[],"grid":[]}`,
			`{"id":"c1","codes":[],"pins":null,"keys":null,"grid":[[]]}`,
		} {
			want := ""
			for _, way := range []string{"result", "raw", "decoded", "own"} {
				r := runModelApp(t, l, &modelServer{}, func(a *App) {
					if hooked {
						a.Hook("adds", func(h *HookCtx) error {
							h.Data = json.RawMessage(strings.Replace(string(h.Data), `"id":"c1"`, `"id":"c1","label":"new"`, 1))
							return nil
						}, AddsFields)
					}
					a.Handle("run", func(c *Ctx) error {
						res, err := c.Call("contract", nil)
						if err != nil {
							return err
						}
						switch way {
						case "result":
							return c.Print(res)
						case "raw":
							return c.Print(res.Raw)
						case "own":
							return c.Print([]any{res.Raw})
						}
						var v any
						if err := res.Decode(&v); err != nil {
							return err
						}
						return c.Print(v)
					})
				}, func(o *Options) {
					o.Send = func(context.Context, *cobra.Command, Request) (*Response, error) {
						return &Response{Data: json.RawMessage(`{"contract":` + answer + `}`)}, nil
					}
				}, "run", "-o", "json")
				got := strings.TrimSpace(r.stdout)
				if way == "own" {
					got = strings.TrimSuffix(strings.TrimPrefix(got, "["), "]")
				}
				var v any
				_ = json.Unmarshal([]byte(got), &v)
				b, _ := json.Marshal(v)
				if way == "result" {
					want = string(b)
				}
				if r.code != 0 || string(b) != want || !strings.Contains(want, `"codes":[`) {
					t.Errorf("hooked %v, %s: exit %d %s %s\nwant %s", hooked, way, r.code, b, r.stderr, want)
				}
			}
		}
	}
}

// A confirmation question hides a secret a value's lookup answered, under
// the value's own name too, as the dry run that shows the question does.
func TestQuestionHidesAKnownValue(t *testing.T) {
	t.Parallel()
	l := decodeList(t, genListWith(t, knownSDL, commandgen.Config{Scalars: map[string]string{"Map": commandspec.ArgJSON}}, hook(func(m *commandgen.Model) error {
		m.App.Name, m.Secrets.Fields = "acme", []string{"Key.token"}
		m.Values["kept"] = &commandspec.Value{Fallback: &commandspec.Fallback{Query: "query { key { id token } }", Pick: ".key.token"}}
		m.Field("echo").Arg("message").Source = &commandspec.ArgSource{Value: "kept"}
		m.Field("echo").Confirm = &commandspec.Confirm{Message: "Say {kept} as {message}?"}
		return nil
	})))
	var sent []Request
	r := runModelApp(t, l, &modelServer{}, nil, func(o *Options) {
		o.Send, o.Terminal = knownSend(false, &sent), &Terminal{In: true, Err: true}
	}, "echo")
	if r.code != commandspec.ExitConfirmationRequired || strings.Contains(r.stdout+r.stderr, knownText) || !strings.Contains(r.stderr, "Say ") {
		t.Errorf("exit %d %s%s", r.code, r.stdout, r.stderr)
	}
}
