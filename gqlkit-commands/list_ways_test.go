package commands

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// listLeaves are the innermost types of a list given as JSON: a value taken
// (JSON) and what it sends, and values refused.
var listLeaves = map[string]struct {
	good, sent string
	bad        []string
}{
	"Int":      {`5`, `5`, []string{`"x"`, `1.5`, `5.0`, `true`, `3000000000`, `{}`}},
	"Big":      {`99999999999999999999`, `99999999999999999999`, []string{`"x"`, `1.5`}},
	"Float":    {`0.1000000000000000055511`, `0.1000000000000000055511`, []string{`"x"`, `true`}},
	"Boolean":  {`true`, `true`, []string{`"maybe"`, `1`}},
	"Genre":    {`"fiction"`, `"FICTION"`, []string{`"poetry"`, `1`}},
	"DateTime": {`"7d"`, `"2026-12-12T12:00:00Z"`, []string{`"x"`, `5`}},
	"String":   {`"a,b"`, `"a,b"`, []string{`5`, `{}`}},
	"ID":       {`7`, `"7"`, []string{`true`, `1.5`}},
	"JSON":     {`{"a":[1,null]}`, `{"a":[1,null]}`, nil},
	"In":       {`{"n":5,"g":"history"}`, `{"g":"HISTORY","n":5}`, []string{`{"n":"x"}`, `{"y":1}`, `5`}},
}

// TestAListGivenWholeIsCheckedByEveryWay (blind test 9, K51): a list given as
// one JSON text or value is read over its type, whichever way it comes in,
// and a number keeps its digits (K53). Each type inside × one value, a list, a list of lists and a list of those × null items
// taken or not × a value taken, one refused, a null × the argument's flag, a
// value's flag, the app's value, a value's default and lookup, an argument's
// lookup and default, stdin, an input object's JSON, api graphql, Ctx.Call:
// the same variable is sent, or nothing.
func TestAListGivenWholeIsCheckedByEveryWay(t *testing.T) {
	t.Parallel()
	matrix(t)
	for leaf, values := range listLeaves {
		for depth := 0; depth <= 3; depth++ {
			switch {
			case depth == 0 && !slices.Contains([]string{"Int", "Big", "Float", "JSON"}, leaf):
				continue // a word that is no JSON, or an object with flags of its own
			case depth == 1 && leaf != "JSON" && leaf != "In":
				continue // its flag takes words, not JSON
			}
			for _, bang := range []string{"!", ""} {
				typ := strings.Repeat("[", depth) + leaf + bang + strings.Repeat("]", depth)
				if depth == 0 {
					typ = leaf
				}
				t.Run(typ, func(t *testing.T) {
					t.Parallel()
					nest := func(s string) string { return strings.Repeat("[", depth) + s + strings.Repeat("]", depth) }
					w := newListWays(t, typ)
					w.check(t, nest(values.good), nest(values.sent))
					for _, bad := range values.bad {
						w.check(t, nest(bad), "")
					}
					if depth == 0 {
						return
					}
					w.check(t, nest(values.good+","+values.good), nest(values.sent+","+values.sent))
					for _, bad := range values.bad {
						w.check(t, nest(values.good+","+bad), "")
					}
					if bang == "" {
						w.check(t, nest(values.good+",null"), nest(values.sent+",null"))
					} else {
						w.check(t, nest(values.good+",null"), "")
					}
				})
			}
		}
	}
}

// listWays is an app with an argument f of one list type, filled every way.
type listWays struct {
	typ  string
	list []byte
}

func listWaysSDL(typ string) string {
	return `scalar DateTime scalar JSON scalar Big enum Genre { FICTION HISTORY } input In { n: Int g: Genre } input Obj { f: ` + typ + ` name: String }
type Query { hint: String found: JSON }
type Mutation { set(f: ` + typ + `): String fill(f: ` + typ + `): String look(f: ` + typ + `): String secret(f: ` + typ + `): String obj(input: Obj): String }`
}

var listWaysConfig = commandgen.Config{Scalars: map[string]string{"DateTime": commandspec.ArgTime, "JSON": commandspec.ArgJSON, "Big": commandspec.ArgInt}}

// build is the app's list, further edited by a hook.
func (w *listWays) build(t *testing.T, edit func(m *commandgen.Model)) (*commandgen.Result, error) {
	return buildWith(t, listWaysSDL(w.typ), listWaysConfig, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Add(&commandspec.Command{Name: "probe call", Kind: commandspec.KindCustom, Summary: "Call", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		m.Values = map[string]*commandspec.Value{"v": {Flag: commandspec.Ptr("v"), Fallback: &commandspec.Fallback{Query: "{ hint }", Pick: ".hint"}}}
		m.Arguments = map[string]*commandspec.ListBinding{"found": {Resolve: &commandspec.Resolve{Query: "{ found }", Pick: ".found"}}}
		m.Field("look").Arg("f").Source = &commandspec.ArgSource{Resolve: "found"}
		if commandspec.NamedType(w.typ) == "In" {
			m.Field("secret").Arg("f").Secret = true // the one list that may be secret
		}
		if err := m.Fill(m.Field("fill"), "f", "v"); err != nil {
			return err
		}
		edit(m)
		return nil
	}))
}

func newListWays(t *testing.T, typ string) *listWays {
	t.Helper()
	w := &listWays{typ: typ}
	res, err := w.build(t, func(*commandgen.Model) {})
	if err != nil {
		t.Fatal(err)
	}
	w.list = listJSON(t, res.Model.List)
	return w
}

// check gives the whole list text by every way: want is the variable sent,
// "" where each refuses it before the mutation is sent.
func (w *listWays) check(t *testing.T, text, want string) {
	t.Helper()
	var items []json.RawMessage
	if !strings.HasPrefix(w.typ, "[") {
		items = []json.RawMessage{json.RawMessage(text)}
	} else if err := json.Unmarshal([]byte(text), &items); err != nil {
		t.Fatal(err)
	}
	flags := []string{"set"}
	for _, it := range items {
		flags = append(flags, "--f="+string(it))
	}
	got := func(way string, edit func(e *env), stdin string, args ...string) {
		t.Helper()
		e := newEnv(t, w.list)
		e.setup = func(a *App) { a.Handle("probe call", func(*Ctx) error { return nil }) }
		if edit != nil {
			edit(e)
		}
		for _, f := range []string{"set", "fill", "look", "secret", "obj"} {
			e.fake.on(f, `"ok"`)
		}
		r := e.run(stdin, args...)
		sent := ""
		for _, req := range e.fake.requests() {
			if strings.HasPrefix(req.Query, "mutation") {
				var body struct{ Variables json.RawMessage }
				_ = json.Unmarshal([]byte(req.Raw), &body)
				sent = fSent(body.Variables)
			}
		}
		// What a lookup found is no mistake of the person's.
		if refused := r.code == commandspec.ExitUsage && sent == ""; sent != want || refused != (want == "") {
			t.Errorf("%s = %s by %s: exit %d, sent %s, want %q: %s", w.typ, text, way, r.code, sent, want, r.stderr)
		}
	}
	got("the flag", nil, "", flags...)
	got("the value's flag", nil, "", "fill", "--v="+text)
	got("the app's value", func(e *env) { e.appValues["v"] = text }, "", "fill")
	got("the value's lookup", func(e *env) { e.fake.on("hint", strconv.Quote(text)) }, "", "fill")
	if !strings.Contains(text, "5.0") { // a server may write a whole number so: it is 5
		got("the argument's lookup", func(e *env) { e.fake.on("found", text) }, "", "look")
	}
	if commandspec.NamedType(w.typ) == "In" {
		got("stdin", nil, text, "secret", "--f-stdin")
	}
	got("an object's JSON", nil, "", "obj", "--input-json", `{"f":`+text+`}`)
	got("--var", nil, "", "api", "graphql", "--query", "mutation($f: "+w.typ+") { set(f: $f) }", "--var", "f="+text)
	got("--var-stdin", nil, text, "api", "graphql", "--query", "mutation($f: "+w.typ+") { set(f: $f) }", "--var-stdin", "f")
	for way, call := range map[string]struct {
		command string
		vars    map[string]any
	}{
		"Ctx.Call":              {"set", map[string]any{"f": json.RawMessage(text)}},
		"Ctx.Call of an object": {"obj", map[string]any{"input": map[string]any{"f": json.RawMessage(text)}}},
	} {
		got(way, func(e *env) {
			e.setup = func(a *App) {
				a.Handle("probe call", func(c *Ctx) error { _, err := c.Call(call.command, call.vars); return err })
			}
		}, "", "probe", "call")
	}
	for way, edit := range map[string]func(m *commandgen.Model){
		"a value's default": func(m *commandgen.Model) { m.Values["v"].Default, m.Values["v"].Fallback = &text, nil },
		"a hook's default": func(m *commandgen.Model) {
			a, words := m.Field("fill").Arg("f"), make([]string, len(items))
			for i := range items {
				words[i] = string(items[i])
			}
			if a.Source, a.Default = nil, words; !a.List {
				a.Default = words[0]
			}
		},
	} {
		res, err := w.build(t, edit)
		if way == "a hook's default" && slices.ContainsFunc(items, func(it json.RawMessage) bool { return string(it) == "null" }) {
			if err == nil || !strings.Contains(err.Error(), "is null, which is no default") {
				t.Errorf("%s = %s by %s: generation says %v", w.typ, text, way, err)
			}
			continue // a text that is null alone is one left out
		}
		if want == "" {
			if err == nil || !strings.Contains(err.Error(), "Default") {
				t.Errorf("%s = %s by %s: generation says %v", w.typ, text, way, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s = %s by %s: %v", w.typ, text, way, err)
			continue
		}
		got(way, func(e *env) { e.edit = func(l *commandspec.List) { *l = *res.Model.List } }, "", "fill")
	}
}

// fSent is the list sent as f, or as the field f of input.
func fSent(vars json.RawMessage) string {
	var m struct {
		F     json.RawMessage
		Input struct{ F json.RawMessage }
	}
	if err := json.Unmarshal(vars, &m); err != nil {
		return fmt.Sprint(err)
	}
	if m.F == nil {
		return string(m.Input.F)
	}
	return string(m.F)
}
