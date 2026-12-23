package commands

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// emptyKinds are the kinds of a list's items: the GraphQL type, the Choices a
// hook sets, and two values. The first three take any text.
var emptyKinds = map[string]struct {
	typ     string
	choices []string
	values  [2]string
}{
	"text": {"String", nil, [2]string{"a", "b"}}, "ID": {"ID", nil, [2]string{"a", "b"}}, "scalar": {"Tint", nil, [2]string{"a", "b"}},
	"enum": {"Level", nil, [2]string{"LOW", "HIGH"}}, "choice": {"String", []string{"a", "b"}, [2]string{"a", "b"}},
	"int": {"Int", nil, [2]string{"1", "2"}}, "float": {"Float", nil, [2]string{"1.5", "2.5"}}, "bool": {"Boolean", nil, [2]string{"true", "false"}},
	"time": {"DateTime", nil, [2]string{"2026-12-01", "7d"}}, "date": {"Date", nil, [2]string{"2026-12-01", "7d"}},
}

// TestAnEmptyItemIsNeverDropped (class guard, blind test 8, J52): an enum
// list's flag given "$UNSET" sent [], so a mutation ran with no filter, and
// "a,,b" lost its middle. Every kind of item × every comma setting × an
// empty item alone, blank, first, in the middle and last × every way in. An
// empty item is exit 2 where the list splits at commas or takes no plain
// text; where a word is one item of text it is that text; "[]" alone is the
// empty list, but where it is itself a text.
func TestAnEmptyItemIsNeverDropped(t *testing.T) {
	matrix(t)
	t.Parallel()
	for name := range emptyKinds {
		for _, comma := range commandspec.CommaValues {
			t.Run(name+" comma "+comma, func(t *testing.T) {
				t.Parallel()
				emptyItemCase(t, name, comma)
			})
		}
	}
}

func emptyItemCase(t *testing.T, name, comma string) {
	k := emptyKinds[name]
	anyText := name == "text" || name == "ID" || name == "scalar"
	splits := comma == commandspec.CommaAll || comma == commandspec.CommaEnums && name == "enum"
	a, b := k.values[0], k.values[1]
	sdl := strings.ReplaceAll(`enum Level { LOW HIGH } scalar Tint scalar DateTime scalar Date input In { v: [T!] }
type Query { a: Int } type Mutation { set(v: [T!]): Boolean word(v: [T!]): Boolean obj(in: In): Boolean fill(v: [T!]): Boolean preset(v: [T!]): Boolean }`, "T!", k.typ+"!")
	build := func(edit func(m *commandgen.Model) error) (*env, error) {
		res, err := buildWith(t, sdl, waysConfigOf("DateTime", "Date"), hook(func(m *commandgen.Model) error {
			m.App.Name, m.Flags.Lists.Comma = "acme", comma
			if k.choices != nil {
				for _, f := range []string{"set", "word", "fill", "preset"} {
					m.Field(f).Arg("v").Choices = k.choices
				}
				m.Field("obj").Arg("in.v").Choices = k.choices
			}
			m.Values = map[string]*commandspec.Value{"pv": {Flag: commandspec.Ptr("pv")}}
			own := runCommand(map[string]*commandspec.CustomFlag{"some": {Type: commandspec.CustomFlagList, Doc: "some", Choices: k.choices}})
			m.Add(own)
			return do(m.Positional(m.Field("word"), "v..."), m.Fill(m.Field("fill"), "v", "pv"), edit(m))
		}))
		if err != nil {
			return nil, err
		}
		e := newEnv(t, listJSON(t, res.Model.List))
		e.setup = func(app *App) {
			app.Handle("run", func(c *Ctx) error { return c.Print(map[string]any{"v": c.Flags.Strings("some")}) })
		}
		for _, f := range []string{"set", "word", "obj", "fill", "preset"} {
			e.fake.on(f, "true")
		}
		return e, nil
	}
	plain, err := build(func(*commandgen.Model) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	// items is how many items a run sent or its handler read; -1: refused.
	items := func(e *env, args ...string) int {
		before := len(e.fake.requests())
		r := e.run("", args...)
		var vars map[string]any
		reqs := e.fake.requests()[before:]
		switch {
		case r.code == commandspec.ExitUsage && len(reqs) == 0:
			return -1
		case r.code != 0:
			t.Errorf("%q: exit %d %s", args, r.code, r.stderr)
			return -2
		case len(reqs) > 0:
			vars = reqs[0].Variables
		default:
			_ = json.Unmarshal([]byte(r.stdout), &vars)
		}
		if in, ok := vars["in"].(map[string]any); ok {
			vars = in
		}
		l, ok := vars["v"].([]any)
		if !ok {
			t.Errorf("%q: sent %v, no list", args, vars)
		}
		return len(l)
	}
	for text, want := range map[string]int{
		"": oneIf(!splits && anyText), " ": oneIf(!splits && anyText),
		a + ",," + b: oneIf(!splits && anyText), "," + a: oneIf(!splits && anyText), a + ",": oneIf(!splits && anyText), ",": oneIf(!splits && anyText), a + ", ," + b: oneIf(!splits && anyText),
		"[]": map[bool]int{true: 1, false: 0}[!splits && anyText],
		a:    1,
	} {
		blank := strings.TrimSpace(text) == ""
		if blank && name == "ID" {
			want = -1 // an ID the type requires is never empty
		}
		if got := items(plain, "word", a, text, b); got != 3 && (want == 1 || got != -1) {
			t.Errorf("the word %q between two: %d items", text, got)
		}
		valued := want
		if blank {
			valued = -1 // a value's flag given empty names nothing
		}
		for way, w := range map[string]struct {
			want int
			args []string
		}{
			"a flag":         {want, []string{"set", "--v=" + text}},
			"a word":         {want, []string{"word", text}},
			"a field's flag": {want, []string{"obj", "--v=" + text}},
			"a value's flag": {valued, []string{"fill", "--pv=" + text}},
		} {
			if got := items(plain, w.args...); got != w.want {
				t.Errorf("%s given %q: %d items, want %d", way, text, got, w.want)
			}
		}
		if name == "text" || name == "choice" { // a custom flag's kinds
			splitsOwn := comma == commandspec.CommaAll || comma == commandspec.CommaEnums && name == "choice"
			own := want
			if splitsOwn && text != a {
				own = map[bool]int{true: 0, false: -1}[text == commandspec.EmptyList]
			}
			if got := items(plain, "run", "--some="+text); got != own {
				t.Errorf("a custom flag given %q: %d items, want %d", text, got, own)
			}
		}
		for way, edit := range map[string]func(m *commandgen.Model) error{
			"a hook's default": func(m *commandgen.Model) error { m.Field("preset").Arg("v").Default = text; return nil },
			"a value's default": func(m *commandgen.Model) error {
				m.Values["pv"].Default = &text
				return m.Fill(m.Field("preset"), "v", "pv")
			},
		} {
			e, err := build(edit)
			got := -1
			if err == nil {
				got = items(e, "preset")
			}
			if got != want && (!blank || way != "a value's default" || got != -1) {
				t.Errorf("%s %q: %d items, want %d (%v)", way, text, got, want, err)
			}
		}
	}
	// Two values stay two, and [] beside another item is an item.
	for _, args := range [][]string{{"set", "--v", a, "--v", b}, {"word", a, b}} {
		if got := items(plain, args...); got != 2 {
			t.Errorf("%q: %d items", args, got)
		}
	}
	if got := items(plain, "word", a, "[]"); got != map[bool]int{true: 2, false: -1}[anyText] {
		t.Errorf("[] beside another item: %d items", got)
	}
	if r := plain.run("", "set", "--v="); !anyText && !strings.Contains(r.stderr, "--v has an empty item: take it out, or give [] alone for an empty list") {
		t.Errorf("the error says %s", r.stderr)
	}
}

// oneIf is one item where it is text, else a refusal.
func oneIf(isText bool) int {
	if isText {
		return 1
	}
	return -1
}

// waysConfigOf is waysConfig for a schema that has only these scalars.
func waysConfigOf(names ...string) commandgen.Config {
	c := commandgen.Config{Scalars: map[string]string{}}
	for name, kind := range waysConfig.Scalars {
		if slices.Contains(names, name) {
			c.Scalars[name] = kind
		}
	}
	return c
}
