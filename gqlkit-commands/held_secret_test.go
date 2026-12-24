package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const heldSDL = `
type Key { id: ID! token: String! pin: Int! seq: Int! live: Boolean! state: String! owner: Owner! }
type Owner { id: ID! mail: String! }
type Account { id: ID! title: String! key: Key! keys: [Key!]! }
type Edge { node: Key! locked: Boolean! }
type Conn { edges: [Edge!]! totalPages: Int! }
type Query {
  key: Key! keys: [Key!]! word: String! words: [String!]! number: Int! flag: Boolean!
  account: Account!
  conn(page: Int, perPage: Int): Conn!
}
type Mutation { newkey(name: String): Key! }`

// The secret values of heldKey: a text, a number of six digits or more,
// short ones, and the ones of an object in it.
const (
	heldKey     = `{"id":"k7","token":"tk-Zq81x","pin":481516,"seq":42,"live":true,"state":"ACTIVE","owner":{"id":"o9","mail":"alice@example.com"}}`
	heldKey2    = `{"id":"k8","token":"tk-Yw92v","pin":234299,"seq":43,"live":false,"state":"PAUSED","owner":{"id":"o8","mail":"bob@example.com"}}`
	heldAccount = `{"id":"a1","title":"Main","key":` + heldKey + `,"keys":[` + heldKey2 + `]}`
)

var heldSecretTexts = []string{"tk-Zq81x", "tk-Yw92v", "481516", "234299", "alice@example.com", "bob@example.com", `"k7"`, `"k8"`, `"o9"`, `"o8"`, `:42`, `:43`, "wordy-9"}

// heldGo is a Go type an answer is decoded into: fewer fields, its own
// spelling of the names, one renamed.
type heldGo struct {
	ID    string
	Token string
	Pin   int
	Seq   int
	Mail  string `json:"-"`
	Owner struct {
		ID   string
		Mail string
	}
}

type heldPlace struct {
	name, cmd, secret, answer string
	// at leads from the answer to a secret key, "" when it is one.
	at func(v any) any
}

func heldSelf(v any) any { return v }

var heldPlaces = []heldPlace{
	{"root object", "key", "Query.key", heldKey, heldSelf},
	{"mutation root", "newkey", "Mutation.newkey", heldKey, heldSelf},
	{"root list", "keys", "Query.keys", "[" + heldKey + "," + heldKey2 + "]", func(v any) any { return v.([]any)[0] }},
	{"nested object", "account", "Account.key", heldAccount, func(v any) any { return v.(map[string]any)["key"] }},
	{"nested list", "account", "Account.keys", heldAccount, func(v any) any { return v.(map[string]any)["keys"].([]any)[0] }},
	{"parent", "account", "Query.account", heldAccount, func(v any) any { return v.(map[string]any)["key"] }},
}

// heldPrints are the ways a handler prints an answer or a part of it.
var heldPrints = map[string]func(p heldPlace, res *Result) (any, error){
	"raw": func(_ heldPlace, res *Result) (any, error) { return res.Raw, nil },
	"map": func(_ heldPlace, res *Result) (v any, err error) { return v, res.Decode(&v) },
	"part": func(p heldPlace, res *Result) (v any, err error) {
		err = res.Decode(&v)
		return p.at(v), err
	},
	"struct": func(p heldPlace, res *Result) (any, error) {
		k, err := heldDecode(p, res)
		return k, err
	},
	"pointer list": func(p heldPlace, res *Result) (any, error) {
		k, err := heldDecode(p, res)
		return []*heldGo{&k}, err
	},
	"own struct": func(p heldPlace, res *Result) (any, error) {
		k, err := heldDecode(p, res)
		return struct {
			Made string `json:"made"`
			Item heldGo `json:"item"`
		}{"now", k}, err
	},
	"raw in own struct": func(p heldPlace, res *Result) (any, error) {
		return map[string]any{"made": "now", "item": res.Raw}, nil
	},
	"renamed fields": func(p heldPlace, res *Result) (any, error) {
		k, err := heldDecode(p, res)
		return map[string]any{"made": "now", "login": k.Token, "number": k.Pin, "contact": k.Owner.Mail}, err
	},
	"one field": func(p heldPlace, res *Result) (any, error) {
		k, err := heldDecode(p, res)
		return k.Token, err
	},
	"one number": func(p heldPlace, res *Result) (any, error) {
		k, err := heldDecode(p, res)
		return k.Pin, err
	},
	"fields in a list": func(p heldPlace, res *Result) (any, error) {
		k, err := heldDecode(p, res)
		return []string{k.Token, k.Owner.Mail}, err
	},
}

func heldDecode(p heldPlace, res *Result) (k heldGo, err error) {
	var v any
	if err = res.Decode(&v); err != nil {
		return k, err
	}
	b, err := json.Marshal(p.at(v))
	if err != nil {
		return k, err
	}
	return k, json.Unmarshal(b, &k)
}

func heldList(t *testing.T, secret string, show bool) *commandspec.List {
	t.Helper()
	return decodeList(t, genListWith(t, heldSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name, m.Secrets.Fields = "acme", []string{secret}
		m.Output.Formats = map[string]*commandspec.Format{
			"self":  {Kind: commandspec.FormatLines, Path: "."},
			"dot":   {Kind: commandspec.FormatTemplate, Text: "{{.}}\n"},
			"gofmt": {Kind: commandspec.FormatGo},
		}
		c := &commandspec.Command{Name: "print", Kind: commandspec.KindCustom, Summary: "Print a part of an answer", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{"note": {Type: commandspec.CustomFlagString, Doc: "a word"}}}}
		if show {
			c.Secrets = commandspec.SecretsShow
		}
		m.Add(c)
		return m.Select(m.Field("account"), "id title key { id token pin seq live state owner { id mail } } keys { id token pin seq live state owner { id mail } }")
	})))
}

func runHeld(t *testing.T, l *commandspec.List, answers map[string]string, maskMode bool, handler Handler, args ...string) result {
	t.Helper()
	s := &modelServer{schema: modelSchema(t, heldSDL)}
	s.fail = func(_ int, req Request, _ *Response) (*Response, error) {
		first, at := "", len(req.Document) // the root field stands before those in it
		for field := range answers {
			for _, end := range []string{" ", "("} {
				if i := strings.Index(req.Document, " "+field+end); i >= 0 && i < at {
					first, at = field, i
				}
			}
		}
		if first == "" {
			return nil, fmt.Errorf("no answer for %s", req.Document)
		}
		return &Response{Data: json.RawMessage(`{"` + first + `":` + answers[first] + `}`)}, nil
	}
	return runModelApp(t, l, s, func(a *App) {
		a.Handle("print", handler)
		a.Format("gofmt", func(w io.Writer, data any) error { return json.NewEncoder(w).Encode(data) })
	}, func(o *Options) { o.MaskSecrets = func() bool { return maskMode } }, append([]string{"print"}, args...)...)
}

// TestHandlerPrintsNoSecretPart (class guard): a handler that calls a
// command whose answer is secret whole, or in an object or a list, and
// prints the answer's bytes, the value decoded from it, a Go type of the
// app's, one part or one field, under its own names too × every format ×
// masked, --show-secrets, SecretsShow and the mask mode over both. The
// name of what is printed no longer says it is secret; c.Print masked by
// name alone and printed it.
func TestHandlerPrintsNoSecretPart(t *testing.T) {
	matrix(t)
	t.Parallel()
	for _, p := range heldPlaces {
		for _, show := range []bool{false, true} {
			l := heldList(t, p.secret, show)
			for name, print := range heldPrints {
				for _, f := range []string{"json", "yaml", "table", "self", "dot", "gofmt"} {
					for _, flag := range []bool{false, true} {
						for _, maskMode := range []bool{false, true} {
							args := []string{"-o", f}
							if flag {
								args = append(args, "--show-secrets")
							}
							r := runHeld(t, l, map[string]string{p.cmd: p.answer}, maskMode, func(c *Ctx) error {
								res, err := c.Call(p.cmd, nil)
								if err != nil {
									return err
								}
								v, err := print(p, res)
								if err != nil {
									return err
								}
								return c.Print(v)
							}, args...)
							label := fmt.Sprintf("%s, %s, SecretsShow %v, mask mode %v: %q", p.name, name, show, maskMode, args)
							if r.code != 0 {
								if f != "table" || !strings.Contains(r.stderr, "no plain fields") {
									t.Errorf("%s: exit %d %s", label, r.code, r.stderr)
								}
								continue
							}
							checkHeld(t, label, p, !maskMode && (flag || show && f != "table"), r)
						}
					}
				}
			}
		}
	}
}

func checkHeld(t *testing.T, label string, p heldPlace, shown bool, r result) {
	t.Helper()
	// The other part of an account is not secret where one part is.
	open := map[string]string{"Account.key": heldKey2, "Account.keys": heldKey}[p.secret]
	found := ""
	for _, s := range heldSecretTexts {
		if strings.Contains(r.stdout, s) && !strings.Contains(open, s) {
			found = s
		}
	}
	switch {
	case !shown && found != "":
		t.Errorf("%s: printed %s: %q", label, found, r.stdout)
	case strings.Contains(label, "own struct") && strings.Contains(label, `"table"`):
		// A table has no column for the object the secret is in.
	case p.name == "nested object" && strings.Contains(label, `"table"`) && strings.Contains(label, ", raw,"):
		// Nor for an object the document asks for.
	case p.name == "nested list" && strings.Contains(label, `"table"`) && (strings.Contains(label, ", raw,") || strings.Contains(label, ", map,")):
		// Nor one for a list in a row, as when it prints the Result.
	case !shown && !strings.Contains(r.stdout, "••••••"):
		t.Errorf("%s: no mask: %q", label, r.stdout)
	case shown && strings.Contains(r.stdout, "••••••"):
		t.Errorf("%s: masked: %q", label, r.stdout)
	}
	if strings.Contains(label, "own struct") && !strings.Contains(r.stdout, "now") {
		t.Errorf("%s: the app's own word is gone: %q", label, r.stdout)
	}
}

// TestHandlerPrintsScalarSecret: a secret answer that is a plain value or
// a list of them, whatever its length, printed as it is.
func TestHandlerPrintsScalarSecret(t *testing.T) {
	t.Parallel()
	for field, answers := range map[string][]string{"word": {`"wordy-9"`, `"ab"`}, "words": {`["wordy-9","ab"]`}, "number": {`7`, `481516`}, "flag": {`true`}} {
		l := heldList(t, "Query."+field, false)
		for _, answer := range answers {
			for _, raw := range []bool{true, false} {
				if field == "flag" && !raw {
					continue // a true of the app's own is no secret
				}
				r := runHeld(t, l, map[string]string{field: answer}, false, func(c *Ctx) error {
					res, err := c.Call(field, nil)
					if err != nil {
						return err
					}
					if raw {
						return c.Print(res.Raw)
					}
					var v any
					if err := res.Decode(&v); err != nil {
						return err
					}
					return c.Print(v)
				}, "-o", "json")
				want := `"••••••"` + "\n"
				if field == "words" {
					want = `["••••••","••••••"]` + "\n"
				}
				if r.code != 0 || r.stdout != want {
					t.Errorf("%s %s, raw %v: exit %d %q %s", field, answer, raw, r.code, r.stdout, r.stderr)
				}
			}
		}
	}
}

// TestHandlerOwnValuesStay: what a handler prints of its own beside a
// secret answer stays: words, flags and small numbers the secret happens to
// hold too, what the person typed, and what another answer, or an open row
// of the same one, shows.
func TestHandlerOwnValuesStay(t *testing.T) {
	t.Parallel()
	l := heldList(t, "Query.key", false)
	own := map[string]any{
		"status": "ACTIVE", "count": 42, "ok": true, "typed": "tk-Zq81x-not", "name": "main", "mail": "carol@example.com",
		"rows": []any{map[string]any{"id": "x1", "ready": true}, map[string]any{"ready": true}}, "none": nil, "empty": "",
	}
	want, _ := json.Marshal(own)
	r := runHeld(t, l, map[string]string{"key": heldKey}, false, func(c *Ctx) error {
		if _, err := c.Call("key", nil); err != nil {
			return err
		}
		return c.Print(own)
	}, "-o", "json")
	if r.code != 0 || strings.TrimSpace(r.stdout) != string(want) {
		t.Errorf("exit %d %q, want %s", r.code, r.stdout, want)
	}
	// k7 is an open id of another answer, and tk-Zq81x a word of the line.
	r = runHeld(t, l, map[string]string{"key": heldKey, "keys": `[{"id":"k7","token":"other-1","pin":1,"seq":1,"live":true,"state":"NEW","owner":{"id":"o1","mail":"m"}}]`}, false, func(c *Ctx) error {
		if _, err := c.Call("key", nil); err != nil {
			return err
		}
		if _, err := c.Call("keys", nil); err != nil {
			return err
		}
		return c.Print(map[string]any{"id": "k7", "note": c.Flags.String("note")})
	}, "-o", "json", "--note", "tk-Zq81x")
	if r.code != 0 || r.stdout != `{"id":"k7","note":"tk-Zq81x"}`+"\n" {
		t.Errorf("values the run holds in the open: exit %d %q", r.code, r.stdout)
	}
	// c.Query: by the names in its document, decoded past the secret name.
	r = runHeld(t, l, map[string]string{"key": heldKey}, false, func(c *Ctx) error {
		var out struct{ Key map[string]any }
		if err := c.Query("{ key { id token pin } }", nil, &out); err != nil {
			return err
		}
		return c.Print(out.Key)
	}, "-o", "json")
	if r.code != 0 || strings.Contains(r.stdout, "tk-") || !strings.Contains(r.stdout, "••••••") {
		t.Errorf("c.Query past the name: exit %d %q", r.code, r.stdout)
	}
}

// TestMaskedPartNeverFailsAfterSending (class guard): a format that reads
// a key, or a field of something, that is or may be masked (a row, an
// object in it, the key itself; always or by a condition that holds for
// this answer or not) × key-value in every style, lines, table columns,
// templates that reach the field directly, by with, range, a variable or
// index × masked and --show-secrets × with an after hook that adds fields.
// The run prints and exits 0, or is refused with exit 2 before sending.
func TestMaskedPartNeverFailsAfterSending(t *testing.T) {
	matrix(t)
	t.Parallel()
	formats := map[string]*commandspec.Format{
		"lines":  {Kind: commandspec.FormatLines, Path: ".owner.mail"},
		"cols":   {Kind: commandspec.FormatTable, Columns: commandspec.Columns("id", "MAIL=.owner.mail", "BOTH=[.owner.id, .owner.mail] | join(\"/\")")},
		"direct": {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{.owner.mail}}\n{{end}}"},
		"with":   {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{with .owner}}{{.mail}}{{end}}\n{{end}}"},
		"var":    {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{$o := .owner}}{{$o.mail}}\n{{end}}"},
		"index":  {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{index .owner \"mail\"}}\n{{end}}"},
		"paren":  {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{(.owner).mail}}\n{{end}}"},
		"rowvar": {Kind: commandspec.FormatTemplate, Text: "{{range $i, $r := .}}{{$r.id}}\n{{end}}"},
		"typed":  {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{if gt .pin 5}}{{index .tags 1}}{{end}}{{range .tags}}{{.}}{{end}}{{slice .id 0 2}}\n{{end}}"},
		"jq":     {Kind: commandspec.FormatLines, Path: ".pin + 1, (.tags | length)"},
		"object": {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{.owner}}\n{{end}}"},
	}
	for _, style := range commandspec.KVStyleValues {
		formats["kv"+style] = &commandspec.Format{Kind: commandspec.FormatKeyValue, Key: "id", Value: ".owner.mail", Style: style}
		formats["kj"+style] = &commandspec.Format{Kind: commandspec.FormatKeyValue, Key: `.id // "none"`, Value: "state", Style: style}
	}
	const sdl = `
type Key { id: ID! state: String! pin: Int! tags: [String!]! locked: Boolean! owner: Owner! }
type Owner { id: ID! mail: String! }
type Edge { node: Key! locked: Boolean! }
type Conn { edges: [Edge!]! totalPages: Int! }
type Query { conn(page: Int, perPage: Int): Conn! keys: [Key!]! }
type Mutation { rotate: [Key!]! }`
	formats["fromjq"] = &commandspec.Format{Kind: commandspec.FormatTable, From: "map(select(.state != null))", Columns: commandspec.Columns("id", "state")}
	formats["kvfromjq"] = &commandspec.Format{Kind: commandspec.FormatKeyValue, From: "map(select(.owner.mail != null))", Key: "id", Value: "state", Style: commandspec.KVJSON}
	for _, secret := range []string{"Key.owner", "Key.id", "Key.pin", "Key.tags", "Edge.node", "Query.keys", "Mutation.rotate"} {
		for _, when := range []bool{false, true} {
			if when && !strings.HasPrefix(secret, "Key.") && secret != "Edge.node" {
				continue // a root field has no field beside it
			}
			l := decodeList(t, genListWith(t, sdl, commandgen.Config{}, hook(func(m *commandgen.Model) error {
				m.App.Name, m.Secrets.Fields, m.Output.Formats = "acme", []string{secret}, formats
				if when {
					m.Secrets.When = map[string]string{secret: "locked"}
				}
				if err := m.Select(m.Field("conn"), "edges { locked node { id state pin tags locked owner { id mail } } } totalPages"); err != nil {
					return err
				}
				m.Hooks.After = []commandspec.HookRef{{Hook: "adds", Commands: []string{"*"}}}
				return m.Page(m.Field("conn"), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Limit: "perPage", Items: "[.edges[].node]", TotalPages: ".totalPages"})
			})))
			for _, locked := range []bool{true, false} {
				key := func(id string) string {
					return fmt.Sprintf(`{"id":%q,"state":"S","pin":7,"tags":["a","b"],"locked":%v,"owner":{"id":"o","mail":"m-%s"}}`, id, locked, id)
				}
				rows := "[" + key("A1") + "," + key("B2") + "]"
				answers := map[string]string{"keys": rows, "rotate": rows, "conn": fmt.Sprintf(`{"edges":[{"locked":%v,"node":%s},{"locked":false,"node":%s}],"totalPages":1}`, locked, key("A1"), key("B2"))}
				for cmd, answer := range answers {
					for f := range formats {
						for _, flag := range []bool{false, true} {
							for _, adds := range []bool{false, true} {
								args := []string{cmd, "-o", f}
								if flag && slices.ContainsFunc(l.Commands, func(c *commandspec.Command) bool { return c.Name == cmd && len(c.SecretPaths) > 0 }) {
									args = append(args, "--show-secrets")
								}
								s := &modelServer{schema: modelSchema(t, sdl)}
								s.fail = func(int, Request, *Response) (*Response, error) {
									return &Response{Data: json.RawMessage(`{"` + cmd + `":` + answer + `}`)}, nil
								}
								r := runModelApp(t, l, s, func(a *App) {
									var opts []HookOption
									if adds {
										opts = append(opts, AddsFields)
									}
									a.Hook("adds", func(*HookCtx) error { return nil }, opts...)
								}, nil, args...)
								label := fmt.Sprintf("%s secret (when %v, locked %v), AddsFields %v: %q", secret, when, locked, adds, args)
								if r.code != 0 && (r.code != commandspec.ExitUsage || len(s.requests) > 0) {
									t.Errorf("%s: exit %d after %d requests: %s", label, r.code, len(s.requests), r.stderr)
								}
								if len(args) == 4 && r.code != 0 {
									t.Errorf("%s: refused though nothing is masked: %s", label, r.stderr)
								}
							}
						}
					}
				}
			}
		}
	}
}

// TestMaskedKeyByName: where secrets are masked by name (api graphql, a
// --select of one's own, aliases followed), a key-value format whose key
// is one is refused before sending too; one that reads other names is not.
func TestMaskedKeyByName(t *testing.T) {
	t.Parallel()
	const sdl = `
type Key { id: ID! state: String! }
type Query { keys: [Key!]! }
type Mutation { rotate: [Key!]! }`
	l := decodeList(t, genListWith(t, sdl, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name, m.Secrets.Fields = "acme", []string{"Key.id"}
		m.Output.Formats = map[string]*commandspec.Format{
			"root": {Kind: commandspec.FormatKeyValue, From: ".rotate", Key: "id", Value: "state"},
			"kv":   {Kind: commandspec.FormatKeyValue, Key: "id", Value: "state"},
			"swap": {Kind: commandspec.FormatKeyValue, Key: "state", Value: "id"},
		}
		return nil
	})))
	for _, tc := range []struct {
		args []string
		code int
	}{
		{[]string{"api", "graphql", "--query", "mutation { rotate { id state } }", "-o", "root"}, commandspec.ExitUsage},
		{[]string{"api", "graphql", "--query", "mutation { rotate { id: state state: id } }", "-o", "root"}, commandspec.ExitUsage},
		{[]string{"api", "graphql", "--query", "mutation { rotate { id state } }", "-o", "root", "--show-secrets"}, 0},
		{[]string{"rotate", "--select", "id state", "-o", "kv"}, commandspec.ExitUsage},
		{[]string{"rotate", "--select", "id: state state: id", "-o", "swap"}, commandspec.ExitUsage},
		{[]string{"rotate", "--select", "id state", "-o", "swap"}, 0},
		{[]string{"rotate", "-o", "swap"}, 0},
	} {
		s := &modelServer{schema: modelSchema(t, sdl)}
		s.fail = func(int, Request, *Response) (*Response, error) {
			return &Response{Data: json.RawMessage(`{"rotate":[{"id":"k1","state":"S1"},{"id":"k2","state":"S2"}]}`)}, nil
		}
		r := runModelApp(t, l, s, nil, nil, tc.args...)
		if r.code != tc.code || tc.code != 0 && len(s.requests) > 0 {
			t.Errorf("%q: exit %d after %d requests, want %d: %q %s", tc.args, r.code, len(s.requests), tc.code, r.stdout, r.stderr)
		}
	}
}

// TestRawPrintsAsItsResult: an answer's own bytes print as c.Print of the
// Result does, whatever secrets another type has under the same names, and
// the real secrets stay hidden: c.Print(res.Raw) masked an open field that
// shares its name with one. Every place of a secret × a second answer in
// the run × each format.
func TestRawPrintsAsItsResult(t *testing.T) {
	t.Parallel()
	answers := map[string]string{"key": heldKey, "keys": "[" + heldKey + "," + heldKey2 + "]", "account": heldAccount}
	for _, secret := range []string{"Key.id", "Owner.id", "Account.id", "Account.title", "Key.token", "Account.key", "Query.key", "Query.keys"} {
		l := heldList(t, secret, false)
		for cmd := range answers {
			for _, first := range []string{"", "key", "account"} {
				for _, f := range []string{"json", "yaml", "table", "self", "dot"} {
					if f == "table" && secret == "Query."+cmd {
						continue // a masked list has no columns, which the Result names
					}
					var got [2]result
					for i, raw := range []bool{false, true} {
						got[i] = runHeld(t, l, answers, false, func(c *Ctx) error {
							if first != "" {
								if _, err := c.Call(first, nil); err != nil {
									return err
								}
							}
							res, err := c.Call(cmd, nil)
							if err != nil {
								return err
							}
							if raw {
								return c.Print(res.Raw)
							}
							return c.Print(res)
						}, "-o", f)
					}
					if got[0].code != got[1].code || got[0].stdout != got[1].stdout {
						t.Errorf("%s secret, %s after %q, -o %s: raw %d %q, the Result %d %q", secret, cmd, first, f, got[1].code, got[1].stdout, got[0].code, got[0].stdout)
					}
				}
			}
		}
	}
}
