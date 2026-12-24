package matrix

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const outputSDL = `
type Key { id: ID! name: String! token: String! note: String }
type Var { key: String! value: String! hidden: Boolean! }
type Owner { name: String! keys: [Key!]! }
interface Named { name: String! }
type Robot implements Named { name: String! code: String! }
type Human implements Named { name: String! age: Int }
union Any = Robot | Human
type KeyPage { rows: [Key!]! next: String }
type Query {
  key: Key!
  keys: [Key!]!
  vars: [Var!]!
  owner: Owner!
  named: [Named!]!
  any: [Any!]!
  page(size: Int, token: String): KeyPage!
}
type Mutation {
  roll(id: ID!): String!
  export: [Key!]!
  save(key: String!, id: ID): Key!
}
`

// The marked values: every secret holds secretMark, so one search finds them
// all, and every public one publicMark.
const (
	secretMark = "SECRETMARK/+?"
	publicMark = "PUBLICMARK"
)

// printed is a command that prints secrets.
type printed struct {
	field, answer string
	// formats are the ones it has; "" is no -o.
	formats []string
	// public says that it asks for no secret without --select.
	public bool
	// wrap puts a row of a selection into the answer; "" takes it as it is.
	wrap string
	// shows says that it hands secrets over on purpose.
	shows bool
	// selects are for --select: some ask for the secret, under its own name or
	// another's.
	selects []selection
	args    []string
	apply   func(*commandgen.Model, *commandspec.Command) error
}

type selection struct {
	text   string
	secret bool // asks for one
	// answer is a row, or the whole answer, as a server gives it for this.
	answer string
}

var (
	builtins = []string{"", "json", "yaml", "table"}
	keyLine  = `{"id":"k1","name":"PUBLICMARK","token":"SECRETMARK/+?","note":null}`
	ofKey    = []selection{
		{"name", false, `{"name":"PUBLICMARK"}`},
		{"name token", true, `{"name":"PUBLICMARK","token":"SECRETMARK/+?"}`},
		{"name alias: token", true, `{"name":"PUBLICMARK","alias":"SECRETMARK/+?"}`},
		{"name: token", true, `{"name":"SECRETMARK/+?"}`},
		{"note: name ...on Key { token }", true, `{"note":"PUBLICMARK","token":"SECRETMARK/+?"}`},
	}
	keyValues = map[string]*commandspec.Format{
		"card":  {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{.name}} {{.token}}\n{{end}}"},
		"typed": {Kind: commandspec.FormatGo, Code: "KeysTyped"},
	}
)

func init() {
	for _, style := range []string{commandspec.KVDotenv, commandspec.KVPlain, commandspec.KVJSON, commandspec.KVYAML, commandspec.KVShell} {
		keyValues["kv-"+style] = &commandspec.Format{Kind: commandspec.FormatKeyValue, Style: style, Key: "name", Value: "token"}
	}
}

func define(_ *commandgen.Model, c *commandspec.Command) error {
	c.Output = &commandspec.CommandOutput{Define: map[string]*commandspec.Format{}}
	for name, f := range keyValues {
		one := *f
		if one.Code != "" {
			one.Code = strings.ToUpper(c.Name[:1]) + c.Name[1:] + "Typed"
		}
		c.Output.Define[name] = &one
	}
	return nil
}

var outputs = []printed{
	{field: "key", answer: keyLine, formats: builtins, selects: ofKey},
	{field: "keys", wrap: "[%s]", answer: "[" + keyLine + "]", formats: append(sorted(keyValues), builtins...), selects: ofKey, apply: define},
	{field: "export", wrap: "[%s]", answer: "[" + keyLine + "]", formats: append(sorted(keyValues), builtins...), shows: true, selects: ofKey, apply: func(m *commandgen.Model, c *commandspec.Command) error {
		c.Secrets = commandspec.SecretsShow
		return define(m, c)
	}},
	{field: "vars", answer: `[{"key":"a","value":"PUBLICMARK","hidden":false},{"key":"b","value":"SECRETMARK/+?","hidden":true}]`, formats: builtins, selects: []selection{
		{"key: value hidden", true, `[{"key":"PUBLICMARK","hidden":false},{"key":"SECRETMARK/+?","hidden":true}]`},
		{"key value hidden", true, `[{"key":"a","value":"PUBLICMARK","hidden":false},{"key":"b","value":"SECRETMARK/+?","hidden":true}]`},
	}},
	{field: "owner", answer: `{"name":"PUBLICMARK","keys":[` + keyLine + `]}`, formats: builtins, selects: []selection{
		{"name keys { name }", false, `{"name":"PUBLICMARK","keys":[{"name":"b"}]}`},
		{"name keys { x: token }", true, `{"name":"PUBLICMARK","keys":[{"x":"SECRETMARK/+?"}]}`},
	}},
	// An interface is asked for its own fields, and none of them is secret.
	{field: "named", public: true, answer: `[{"__typename":"Human","name":"PUBLICMARK"},{"__typename":"Robot","name":"r"}]`, formats: builtins, selects: []selection{
		{"name ... on Robot { code }", true, `[{"name":"PUBLICMARK"},{"name":"r","code":"SECRETMARK/+?"}]`},
	}},
	{field: "any", answer: `[{"__typename":"Human","name":"PUBLICMARK","age":3},{"__typename":"Robot","name":"r","code":"SECRETMARK/+?"}]`, formats: builtins, selects: []selection{
		{"... on Robot { other: code } ... on Human { name }", true, `[{"name":"PUBLICMARK"},{"other":"SECRETMARK/+?"}]`},
	}},
	{field: "page", wrap: `{"rows":[%s],"next":null}`, answer: `{"rows":[` + keyLine + `],"next":null}`, formats: builtins, selects: ofKey, args: []string{"--all"}, apply: func(m *commandgen.Model, c *commandspec.Command) error {
		return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "size", Cursor: "token", Next: "next", Items: "rows"})
	}},
	{field: "roll", answer: `"SECRETMARK/+?"`, formats: []string{"", "json", "yaml"}, args: []string{"--id", "k1"}},
}

func outputApp(m *commandgen.Model) error {
	m.Secrets.Fields = []string{"Key.token", "Var.value", "Robot.code", "Mutation.roll"}
	m.Secrets.When = map[string]string{"Var.value": "hidden"}
	return nil
}

// filters are jq programs that would carry a secret past a mask put on after
// them.
var filters = []string{"", ".", "tojson", "tojson|@base64", "tojson|explode|implode", "[..|strings]"}

// leaked is the form of a secret that a text holds, or "".
func leaked(text string) string {
	raw := secretMark
	quoted, _ := json.Marshal(raw)
	for name, form := range map[string]string{
		"as it is": raw, "in JSON": strings.Trim(string(quoted), `"`), "in a URL": url.QueryEscape(raw), "in a path": url.PathEscape(raw),
		"in base64": base64.StdEncoding.EncodeToString([]byte(raw)), "in base64 for URLs": base64.RawURLEncoding.EncodeToString([]byte(raw)),
		"in hex": hex.EncodeToString([]byte(raw)), "in part": "SECRETMARK",
	} {
		if strings.Contains(text, form) {
			return name
		}
	}
	// A longer text in base64 holds it at one of three offsets.
	for _, word := range strings.FieldsFunc(text, func(r rune) bool { return !strings.ContainsRune(base64Letters, r) }) {
		if plain, err := base64.StdEncoding.DecodeString(word); err == nil && strings.Contains(string(plain), "SECRETMARK") {
			return "in base64"
		}
	}
	return ""
}

const base64Letters = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/="

// viewing is one run and what may be seen.
type viewing struct {
	run     run
	hook    string
	visible bool // the secret must be printed; else it must not
	refused bool // exit 2, nothing sent
	quiet   bool // the output need not hold the public value
	fails   bool // it may end with any exit, and its errors hold no secret
}

// viewings are a command by formats by flags.
func (o printed) viewings() []viewing {
	var out []viewing
	for _, format := range o.formats {
		for _, sel := range append([]selection{{"", !o.public, ""}}, o.selects...) {
			answer := o.answer
			if sel.text != "" {
				answer = sel.answer
				if o.wrap != "" {
					answer = fmt.Sprintf(o.wrap, answer)
				}
			}
			data := json.RawMessage(`{"Data":{"` + o.field + `":` + answer + `}}`)
			for _, filter := range filters {
				for flags := range 16 {
					show, mask, bare, compact := flags&1 > 0, flags&2 > 0, flags&4 > 0, flags&8 > 0
					if bare && format != "table" || compact && format != "" || o.field == "roll" && sel.text != "" {
						continue
					}
					args := append([]string{}, o.args...)
					add := func(when bool, more ...string) {
						if when {
							args = append(args, more...)
						}
					}
					add(format != "", "-o", format)
					add(sel.text != "", "--select", sel.text)
					add(filter != "", "--jq", filter)
					add(show, "--show-secrets")
					add(bare, "--no-headers")
					add(compact, "--json")
					own := format != "" && !contains(builtins, format)
					table := format == "table"
					v := viewing{
						run:  run{App: "output", Command: o.field, Args: args, Answers: []json.RawMessage{data}, Mask: mask},
						hook: o.field, refused: own && (sel.text != "" || filter != ""),
						visible: sel.secret && !mask && (show || o.shows && !table),
						quiet:   o.field == "roll" || !strings.Contains(answer, publicMark) || table || filter != "" || format == "typed",
					}
					// A Go format gets a Secret, which it must open itself; a table
					// has room for plain fields only.
					if format == "typed" {
						v.visible = false
					}
					out = append(out, v)
				}
			}
		}
	}
	return out
}

func contains(list []string, s string) bool {
	for _, one := range list {
		if one == s {
			return true
		}
	}
	return false
}

func (v viewing) check(s seen) string {
	form := leaked(s.Out + s.Err)
	switch {
	case s.Panic != "":
		return "a panic"
	case leaked(s.Err) != "":
		return "shows a secret in an error, " + leaked(s.Err)
	case v.refused:
		if s.Exit != exitUsage || len(s.Sent) > 0 {
			return "not refused before it is sent"
		}
	case form != "" && !v.visible:
		return "shows a secret " + form
	case v.fails:
		if s.Exit == 0 && !contains(v.run.Args, "--dry-run") {
			return "exit 0 though the server gave an error"
		}
	case s.Exit != 0:
		return "fails"
	case strings.TrimSpace(s.Out) == "":
		return "prints nothing"
	case form == "" && v.visible && !v.flat():
		return "hides a secret that was asked for"
	case !v.quiet && !strings.Contains(s.Out, publicMark):
		return "hides a public value"
	}
	return ""
}

// flat says that a table may leave the field out: it stands deeper than a
// row, or jq made another shape of it.
func (v viewing) flat() bool {
	table := contains(v.run.Args, "table")
	return table && (v.run.Command == "owner" || contains(v.run.Args, "--jq"))
}

// TestOutputAndSecrets prints marked secrets in every format with every flag,
// in and out of the mask mode, and fails with them.
func TestOutputAndSecrets(t *testing.T) {
	t.Parallel()
	report := newReport(t)
	a := app{name: "output", sdl: outputSDL, hook: outputApp}
	var all []viewing
	for _, o := range outputs {
		a.recipes = append(a.recipes, recipe{o.field, o.field, func(m *commandgen.Model, c *commandspec.Command) error {
			if o.apply == nil {
				return nil
			}
			return o.apply(m, c)
		}})
		all = append(all, o.viewings()...)
		all = append(all, o.failures()...)
	}
	a.recipes = append(a.recipes, recipe{"save", "save", func(_ *commandgen.Model, c *commandspec.Command) error {
		c.Arg("key").Secret = true
		return nil
	}})
	all = append(all, typedSecrets()...)
	program := compile(t, []app{a}, func(name, why string) { t.Errorf("%s does not compile: %s", name, why) })
	runs := make([]run, len(all))
	for i, v := range all {
		runs[i] = v.run
	}
	program.play(t, runs, func(i int, s seen) {
		v := all[i]
		if wrong := v.check(s); wrong != "" {
			mask := map[bool]string{true: " (mask mode)"}[v.run.Mask]
			report.add(v.run.Command+" | "+wrong, fmt.Sprintf("hook      %s\n$ %s%s\ngot       exit %d %s %s\nexpected  secret shown %t, refused %t", v.hook, v.run.line(), mask, s.Exit, strings.TrimSpace(s.Out), s.fault(), v.visible, v.refused))
		}
	})
	t.Logf("%d command lines", len(runs))
}
