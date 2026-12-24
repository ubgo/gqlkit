package commands

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Blind test 7, I7: a hook's Default `{"by":"cli"}` on a JSON argument was
// sent as that text, a JSON string, although the guide says a default is
// read as the flag's text. For every kind of argument, as text and as Go
// data, optional and required, with and without SendDefault, on an argument
// and on an input field: what a run without the flag sends, what --dry-run
// prints, and what the flag sends when it is given the default that help
// and describe show are one value; text the flag refuses fails generation.
func TestHookDefaultIsReadAsTheFlagsText(t *testing.T) {
	matrix(t)
	t.Parallel()
	const refused = ""
	cases := map[string]map[string]any{ // by GraphQL type, by the JSON sent: the defaults a hook may write
		"JSON": {
			`{"by":"cli"}`: `{"by":"cli"}`,
			`{"by":"map"}`: map[string]any{"by": "map"},
			`{"by":"struct"}`: struct {
				By string `json:"by"`
			}{"struct"},
			`{"by":"text in Go"}`:            map[string]string{"by": "text in Go"},
			`[1,"two",null]`:                 ` [1, "two", null] `,
			`[3]`:                            []int{3},
			`"draft"`:                        `"draft"`,
			`"{}"`:                           `"{}"`,
			`5`:                              `5`,
			`6`:                              6,
			`true`:                           `true`,
			`9007199254740993`:               `9007199254740993`,
			`{"n":9007199254740993}`:         `{"n":9007199254740993}`,
			`[99999999999999999999]`:         `[99999999999999999999]`,
			`{"n":0.1000000000000000055511}`: `{"n":0.1000000000000000055511}`,
			refused + "text":                 `draft`,
			refused + "broken":               `{"by":`,
			refused + "two values":           `{} {}`,
			refused + "no null":              `null`,
			refused + "a file":               `@meta.json`,
			refused + "standard input":       `-`,
			refused + "an empty string":      ``,
		},
		"[JSON!]":   {`[{"a":1}]`: `{"a":1}`, `[{"a":1},"b"]`: []string{`{"a":1}`, `"b"`}, `[{"a":2}]`: []any{map[string]any{"a": 2}}, `[]`: []any{}, refused + "text": []string{"b"}},
		"[[Int!]]":  {`[[1,2]]`: `[1,2]`, `[[1],[2]]`: []string{"[1]", "[2]"}, `[[3]]`: [][]int{{3}}, refused + "text": []string{"x"}, refused + "a decimal": "5.0"},
		"[[Float]]": {`[[123456789012345678]]`: "123456789012345678", `[[0.1000000000000000055511,2]]`: `[0.1000000000000000055511, 2.0]`},
		"Opt":       {`{"n":1}`: `{"n":1}`, `{"g":"FICTION","n":2}`: map[string]any{"n": 2, "g": "fiction"}, refused + "text": `n`, refused + "a list": `[1]`, refused + "a field": `{"x":1}`, refused + "a decimal": `{"n":5.0}`},
		"[Opt!]":    {`[{"n":1}]`: `{"n":1}`, `[{"g":"HISTORY"}]`: []any{map[string]any{"g": "history"}}, refused + "text": `n`},
		"Int":       {`5`: "5", `6`: 6, `0`: 0, refused + "text": "x", refused + "a decimal": "5.0"},
		"BigInt":    {`9007199254740993`: "9007199254740993", `99999999999999999999`: "99999999999999999999"},
		"Float":     {`1.5`: "1.5", `2`: 2, `0.12345678901234567890123`: "0.12345678901234567890123", `9007199254740993`: "9007199254740993", `123456789012345678`: int64(123456789012345678), `99999999999999999999`: json.Number("99999999999999999999"), refused + "text": "x"},
		"Boolean":   {`true`: "true", `false`: false, refused + "text": "maybe"},
		"Genre":     {`"FICTION"`: "fiction", `"HISTORY"`: "HISTORY", refused + "text": "poetry"},
		"[Genre!]":  {`["FICTION","HISTORY"]`: []string{"fiction", "HISTORY"}, `["HISTORY"]`: "history"},
		"String":    {`"5"`: "5", `"{\"by\":\"cli\"}"`: `{"by":"cli"}`, `""`: "", refused + "a number": 5},
		"ID":        {`"7"`: 7, `"a"`: "a"},
		"DateTime":  {`"2026-12-12T12:00:00Z"`: "7d", `"2026-12-01T00:00:00Z"`: "2026-12-01"},
	}
	for typ, defaults := range cases {
		for want, def := range defaults {
			for _, required := range []bool{false, true} {
				for _, field := range []bool{false, true} {
					if field && strings.Contains(typ, "Opt") {
						continue // an input object in another has no flag of its own at this level
					}
					for _, send := range []bool{false, true} {
						hookDefaultCase(t, typ, want, def, required, field, send, json.Valid([]byte(want)))
					}
				}
			}
		}
	}
}

func hookDefaultCase(t *testing.T, typ, want string, def any, required, field, send, good bool) {
	t.Helper()
	at := fmt.Sprintf("%s = %#v, required %v, a field %v, SendDefault %v", typ, def, required, field, send)
	if required {
		typ += "!"
	}
	arg, name := "v: "+typ, "v"
	if field {
		arg, name = "input: In!", "input.v"
	}
	res, err := buildWith(t, `scalar JSON scalar BigInt scalar DateTime enum Genre { FICTION HISTORY }
input Opt { n: Int g: Genre } input In { v: `+typ+` name: String }
type Query { a: Int } type Mutation { put(`+arg+`): Boolean }`, commandgen.Config{Scalars: map[string]string{"JSON": commandspec.ArgJSON, "BigInt": commandspec.ArgInt, "DateTime": commandspec.ArgTime}}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		c := m.Field("put")
		a := c.Arg(name)
		if a == nil {
			a = c.Whole(name)
		}
		a.Default, a.SendDefault = def, send
		return nil
	}))
	if !good {
		if err == nil || !strings.Contains(err.Error(), "Default") {
			t.Errorf("%s: generation says %v; want a refusal that names Default", at, err)
		}
		return
	}
	if err != nil {
		t.Errorf("%s: %v", at, err)
		return
	}
	app := func() *env {
		e := newEnv(t, listJSON(t, res.Model.List))
		// The list itself, as the generated Go code holds it: JSON rounds.
		e.edit = func(l *commandspec.List) { *l = *res.Model.List }
		return e
	}
	run := func(args ...string) string {
		e := app()
		e.fake.on("put", `true`)
		args = append([]string{"put"}, args...)
		if r := e.run("", args...); r.code != 0 {
			return r.stderr
		} else if len(e.fake.requests()) == 0 {
			var dry struct{ Variables json.RawMessage }
			_ = json.Unmarshal([]byte(r.stdout), &dry)
			return valueAt(dry.Variables, field)
		}
		var body struct{ Variables json.RawMessage }
		_ = json.Unmarshal([]byte(e.fake.requests()[0].Raw), &body)
		return valueAt(body.Variables, field)
	}
	if got := run(); got != want {
		t.Errorf("%s: sent %s, want %s", at, got, want)
	}
	if got := run("--dry-run"); got != want {
		t.Errorf("%s: --dry-run shows %s, want %s", at, got, want)
	}
	// Help and describe show the default as the flag takes it.
	e := app()
	var d struct {
		Command struct {
			Flags []struct {
				Flag, Kind, Arg string
				List            bool
				Default         json.RawMessage
			}
		}
	}
	if err := json.Unmarshal([]byte(e.run("", "describe", "--json", "put").stdout), &d); err != nil {
		t.Fatal(err)
	}
	shown, flag := false, ""
	for _, f := range d.Command.Flags {
		if f.Arg != name {
			continue
		}
		shown, flag = true, "--"+f.Flag
		items := []json.RawMessage{f.Default}
		var list []json.RawMessage
		if f.List && json.Unmarshal(f.Default, &list) == nil {
			items = list
		}
		var args []string
		for _, it := range items {
			word := string(it)
			var s string
			if f.Kind != commandspec.ArgJSON && f.Kind != commandspec.ArgObject && json.Unmarshal(it, &s) == nil {
				word = s
			}
			args = append(args, flag+"="+word)
		}
		if len(args) > 0 {
			if got := run(args...); got != want {
				t.Errorf("%s: describe shows the default %s; given to the flag it sends %s, want %s", at, f.Default, got, want)
			}
		}
		help := e.run("", "put", "--help").stdout
		var plain any
		_ = json.Unmarshal(f.Default, &plain)
		if s, ok := plain.(string); ok && f.Kind != commandspec.ArgJSON && s != "" && !strings.ContainsAny(s, `" {`) {
			if !strings.Contains(help, "default "+s) {
				t.Errorf("%s: help does not show the default %s:\n%s", at, s, help)
			}
		} else if !strings.Contains(help, "default "+string(f.Default)) {
			t.Errorf("%s: help does not show the default %s:\n%s", at, f.Default, help)
		}
	}
	if !shown {
		t.Errorf("%s: describe does not list %s", at, name)
	}
}

// valueAt is the variable v, or the field v of the variable input, as sent.
func valueAt(vars json.RawMessage, field bool) string {
	m := map[string]json.RawMessage{}
	_ = json.Unmarshal(vars, &m)
	if field {
		in := m["input"]
		clear(m)
		_ = json.Unmarshal(in, &m)
	}
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	var v any
	dec := json.NewDecoder(strings.NewReader(string(m["v"])))
	dec.UseNumber()
	_ = dec.Decode(&v)
	_ = enc.Encode(v)
	return strings.TrimSpace(b.String())
}
