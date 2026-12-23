package commands

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// servedKinds are a field of each kind with a default, and the value the
// server acts on where the field is left out: a single value of a list type
// is a list of it, an ID written as a number is text, and an object has its
// own fields' defaults.
var servedKinds = map[string]struct{ typ, def, served, other string }{
	"s": {"String", `"x"`, `"x"`, `"y"`},
	"e": {"String", `""`, `""`, `"y"`},
	"i": {"Int!", `5`, `5`, `6`},
	"z": {"Int", `0`, `0`, `6`},
	"f": {"Float", `1.5`, `1.5`, `2.5`},
	"b": {"Boolean!", `true`, `true`, `false`},
	"n": {"Boolean", `false`, `false`, `true`},
	"g": {"Genre!", `FICTION`, `"FICTION"`, `"HISTORY"`},
	"d": {"ID!", `7`, `"7"`, `"8"`},
	"w": {"BigInt", `9007199254740993`, `9007199254740993`, `1`},
	"j": {"JSON", `{a: [1, {b: null}]}`, `{"a":[1,{"b":null}]}`, `{}`},
	"l": {"[String!]!", `[]`, `[]`, `["y"]`},
	"o": {"[String!]", `"solo"`, `["solo"]`, `["y"]`},
	"m": {"[[Int!]!]", `[[], [1]]`, `[[],[1]]`, `[[2]]`},
	"q": {"Deep", `{}`, `{"hard":true,"ids":["1"]}`, `{"hard":false,"ids":[]}`},
	"r": {"[Deep!]", `[{hard: false}, {}]`, `[{"hard":false,"ids":["1"]},{"hard":true,"ids":["1"]}]`, `[]`},
}

// Blind test 7, I3: a confirmation's condition read a nested input field, or
// a field of a list's item, that was left out as null, although the server
// applies its default: `.input.opts.force == true` never asked with
// `force: Boolean = true`. What the condition reads is what the server acts
// on, for every kind of default, at every depth, by every way in; a value
// given (null too) stays, and an object not sent gets nothing.
func TestConfirmConditionSeesEveryDefault(t *testing.T) {
	matrix(t)
	t.Parallel()
	var fields, args strings.Builder
	for _, k := range slices.Sorted(maps.Keys(servedKinds)) {
		fmt.Fprintf(&fields, " %s: %s = %s", k, servedKinds[k].typ, servedKinds[k].def)
		fmt.Fprintf(&args, ", %s: %s = %s", k, servedKinds[k].typ, servedKinds[k].def)
	}
	sdl := `scalar BigInt scalar JSON enum Genre { FICTION HISTORY }
input Deep { hard: Boolean! = true ids: [ID!] = 1 }
input Leaf { name: String` + fields.String() + ` }
input Mid { name: String leaf: Leaf leaves: [Leaf!] grid: [[Leaf!]!] }
input Top { name: String` + fields.String() + ` leaf: Leaf leaves: [Leaf!] mid: Mid mids: [Mid!] self: Top }
type Query { a: Int }
type Mutation { plain(id: ID` + args.String() + `): Boolean nested(input: Top, tops: [Top!]): Boolean
whole(input: Top = {name: "w", leaves: {}, mid: {leaf: {}}}): Boolean }`
	seen := map[string]any{}
	e := newEnv(t, genListWith(t, sdl, commandgen.Config{Scalars: map[string]string{"BigInt": commandspec.ArgInt, "JSON": commandspec.ArgJSON}}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		return nil
	})))
	for _, f := range []string{"plain", "nested", "whole"} {
		e.fake.on(f, `true`)
	}
	when := ""
	e.edit = func(l *commandspec.List) {
		for _, c := range l.Commands {
			c.Confirm = &commandspec.Confirm{When: when}
			if when == "" {
				c.Confirm.If = func(vars map[string]any) bool { maps.Copy(seen, vars); return false }
			}
		}
	}
	// check runs args and compares what the condition saw at a jq path with
	// want, by Confirm.If (Go) and by Confirm.When (jq).
	check := func(what, path, want, stdin string, args ...string) {
		t.Helper()
		when = ""
		clear(seen)
		if r := e.run(stdin, args...); r.code != 0 {
			t.Fatalf("%s: exit %d %s", what, r.code, r.stderr)
		}
		b, _ := json.Marshal(seen)
		when = path + " == " + want
		if r := e.run(stdin, args...); r.code != commandspec.ExitConfirmationRequired {
			t.Errorf("%s: When %s: exit %d; the condition saw %s %s", what, when, r.code, b, r.stderr)
		}
	}
	for k, v := range servedKinds {
		check(k+" as an argument", "."+k, v.served, "", "plain", "--id=1")
		given := []string{"plain", "--id=1", "--" + k + "=" + strings.Trim(v.other, `"`)}
		switch k {
		case "l", "o":
			given[2] = "--" + k + "=y"
		case "m":
			given[2] = "--m=[2]"
		case "q":
			given[2] = "--q-json=" + v.other
		case "r":
			given = nil
		}
		if given != nil {
			check(k+" given", "."+k, v.other, "", given...)
		}
		for path, obj := range map[string]string{ // the path below input, and an input that reaches it
			"":                                `{"name":"a"}`,
			".leaf":                           `{"leaf":{}}`,
			".leaves[1]":                      `{"leaves":[{"name":"a"},{"name":"b"}]}`,
			".mid.leaf":                       `{"mid":{"leaf":{"name":"a"}}}`,
			".mids[0].leaves[0]":              `{"mids":[{"leaves":[{}]}]}`,
			".mid.grid[1][0]":                 `{"mid":{"grid":[[],[{}]]}}`,
			".self.self.mid.leaf":             `{"self":{"self":{"mid":{"leaf":{}}}}}`,
			".self.mids[0].grid[0][0]":        `{"self":{"mids":[{"grid":[[{}]]}]}}`,
			".self.self.self.self.leaves[-1]": `{"self":{"self":{"self":{"self":{"leaves":[{}]}}}}}`,
		} {
			at := fmt.Sprintf("%s at input%s", k, path)
			check(at+", inline", ".input"+path+"."+k, v.served, "", "nested", "--input-json="+obj)
			check(at+", stdin", ".input"+path+"."+k, v.served, obj, "nested", "--input-json=-")
			check(at+", in a list argument", ".tops[1]"+path+"."+k, v.served, "", "nested", "--tops={}", "--tops="+obj)
		}
		check(k+" beside a field flag", ".input."+k, v.served, "", "nested", "--name=a")
		check(k+" beside a nested field flag", ".input.leaf."+k, v.served, "", "nested", "--input-json={\"leaf\":{}}", "--name=a")
		for _, path := range []string{"", ".leaves[0]", ".mid.leaf"} {
			check(k+" in the argument's own default"+path, ".input"+path+"."+k, v.served, "", "whole")
		}
		b := fmt.Sprintf(`{"leaf":{%q:%s},"leaves":[{%q:%s}]}`, k, v.other, k, v.other)
		check(k+" given in JSON", "[.input.leaf, .input.leaves[0] | ."+k+"]", "["+v.other+","+v.other+"]", "", "nested", "--input-json="+b)
		if !strings.HasSuffix(v.typ, "!") {
			check(k+" null", ".input.leaf | [has(\""+k+"\"), ."+k+"]", "[true,null]", "", "nested", "--input-json={\"leaf\":{\""+k+"\":null}}")
		}
	}
	check("nothing sent", ".", "{}", "", "nested")
	check("an object not sent", ".input | [has(\"leaf\"), has(\"mid\"), has(\"leaves\")]", "[false,false,false]", "", "nested", "--name=a")
	check("an object given null", ".input.leaf", "null", "", "nested", `--input-json={"leaf":null}`)

	// The request itself stays as given: the server
	// applies its defaults.
	when = "false"
	before := len(e.fake.requests())
	if r := e.run("", "nested", `--input-json={"leaf":{}}`); r.code != 0 {
		t.Fatal(r.stderr)
	}
	if got, _ := json.Marshal(e.fake.requests()[before].Variables); string(got) != `{"input":{"leaf":{}}}` {
		t.Errorf("the request holds the server's defaults: %s", got)
	}
}

// A document a hook wrote may give a variable its own default, which the
// server takes before the argument's; an input object whose default holds
// itself ends; a hook that took the whole object's flag away hides no
// default of its fields.
func TestConfirmConditionSeesTheDocumentsDefaults(t *testing.T) {
	t.Parallel()
	const sdl = `input Loop { hard: Boolean = true next: Loop = {} }
input In { name: String opts: Loop }
type Query { a: Int } type Mutation { wipe(force: Boolean = false, input: In): Boolean loop(input: Loop): Boolean }`
	for name, tc := range map[string]struct {
		field, when string
		edit        func(c *commandspec.Command)
		args        []string
	}{
		"variable default": {"wipe", ".force", func(c *commandspec.Command) {
			c.Document = strings.Replace(c.Document, "$force: Boolean = false", "$force: Boolean = true", 1)
		}, nil},
		"object variable default": {"wipe", ".input.opts.hard", func(c *commandspec.Command) {
			c.Document = strings.Replace(c.Document, "$input: In", "$input: In = {opts: {}}", 1)
		}, nil},
		"a default that holds itself": {"loop", ".input.next.hard", nil, []string{"--input-json={}"}},
		"no whole flag": {"loop", ".input | has(\"next\")", func(c *commandspec.Command) {
			c.Args = slices.DeleteFunc(c.Args, func(a *commandspec.Arg) bool { return a.Kind == commandspec.ArgObject })
		}, []string{"--hard=false"}},
	} {
		e := newEnv(t, genListWith(t, sdl, commandgen.Config{}, hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			c := m.Field(tc.field)
			c.Confirm = &commandspec.Confirm{When: tc.when}
			if tc.edit != nil {
				tc.edit(c)
			}
			return nil
		})))
		e.fake.on(tc.field, `true`)
		if r := e.run("", append([]string{tc.field}, tc.args...)...); r.code != commandspec.ExitConfirmationRequired || len(e.fake.requests()) > 0 {
			t.Errorf("%s: exit %d, %d sent; want the question: %s", name, r.code, len(e.fake.requests()), r.stderr)
		}
	}
}
