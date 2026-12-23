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

// sentSamples are a value of every field a call of sentSDL may need, as
// JSON, by its path in the input.
var sentSamples = map[string]any{
	"title": "t", "tags": []any{"a"}, "grid": []any{[]any{1}}, "token": "s3cret", "box": map[string]any{"w": 1},
	"owner.name": "alice", "owner.pin": 7, "owner.box": map[string]any{"w": 1},
}

// objectSenders make an optional object sent on every run, or do not: setting
// is what a hook does, always the paths ("" the input itself) sent then.
var objectSenders = []struct {
	name   string
	always []string
	set    func(m *commandgen.Model, c *commandspec.Command) error
}{
	{"nothing", nil, func(*commandgen.Model, *commandspec.Command) error { return nil }},
	{"a default", []string{""}, func(_ *commandgen.Model, c *commandspec.Command) error { return setDefault(c, "input.size", 5) }},
	{"a value with a default", []string{""}, func(m *commandgen.Model, c *commandspec.Command) error {
		m.Values = map[string]*commandspec.Value{"size": {Default: commandspec.Ptr("5")}}
		return m.Fill(c, "input.size", "size")
	}},
	{"a value that may be unset", nil, func(m *commandgen.Model, c *commandspec.Command) error {
		m.Values = map[string]*commandspec.Value{"size": {}}
		return m.Fill(c, "input.size", "size")
	}},
	{"a lookup", []string{""}, func(m *commandgen.Model, c *commandspec.Command) error {
		m.Values = map[string]*commandspec.Value{"by": {Default: commandspec.Ptr("a")}}
		return sentLookup(m, c, "by")
	}},
	{"a lookup of nothing", []string{""}, func(m *commandgen.Model, c *commandspec.Command) error { return sentLookup(m, c) }},
	{"a lookup of an unset value", nil, func(m *commandgen.Model, c *commandspec.Command) error {
		m.Values = map[string]*commandspec.Value{"by": {}}
		return sentLookup(m, c, "by")
	}},
	{"a default of the object", []string{""}, func(_ *commandgen.Model, c *commandspec.Command) error {
		return setDefault(c, "input", map[string]any{"size": 5})
	}},
	{"a default that holds some", []string{""}, func(_ *commandgen.Model, c *commandspec.Command) error {
		return setDefault(c, "input", map[string]any{"title": "x", "box": map[string]any{"w": 1}})
	}},
	{"a default that holds all", []string{"", "owner"}, func(_ *commandgen.Model, c *commandspec.Command) error {
		in := map[string]any{}
		for path, v := range sentSamples {
			setVar(in, &commandspec.Arg{Var: "input", Field: path}, v)
		}
		return setDefault(c, "input", in["input"])
	}},
	{"a default two levels down", []string{"", "owner"}, func(_ *commandgen.Model, c *commandspec.Command) error {
		if c.Arg("input.owner.age") == nil {
			return setDefault(c, "input", map[string]any{"owner": map[string]any{"age": 5}})
		}
		return setDefault(c, "input.owner.age", 5)
	}},
}

func setDefault(c *commandspec.Command, arg string, v any) error {
	a := c.Arg(arg)
	if a == nil { // no flag of its own: the object's default says it
		a = c.Whole("input")
		if field, ok := strings.CutPrefix(arg, "input."); ok {
			v = map[string]any{field: v}
		}
	}
	a.Default = v
	return nil
}

func sentLookup(m *commandgen.Model, c *commandspec.Command, uses ...string) error {
	query := "query { size }"
	if uses != nil {
		query = "query($by: String) { size(by: $by) }"
	}
	m.Arguments["size"] = &commandspec.ListBinding{Resolve: &commandspec.Resolve{Uses: uses, Query: query, Pick: ".size"}}
	if a := c.Arg("input.size"); a != nil {
		a.Source = &commandspec.ArgSource{Resolve: "size"}
	}
	c.Values = append(c.Values, uses...)
	return nil
}

// sentSDL is a create whose input (%s: In, In! or with a default) has
// required fields of every kind, and an optional object with some.
const sentSDL = `
input Box { w: Int! }
input Owner { name: String! pin: Int! age: Int nick: String! = "n" box: Box! }
input In { title: String! tags: [String!]! grid: [[Int!]!]! token: String! box: Box! kind: String! = "k" size: Int owner: Owner }
type Query { size(by: String): Int }
type Mutation { save(input: %s): Int }
`

// TestWhatEveryRunNeedsIsCalledRequired (blind test 7, I41): where a hook's
// default, a value or a lookup of a field sends an optional object on every
// run, its required fields are needed on every run: describe --json, --help
// and llms.txt call them required, not "required when input is given". The
// run is the judge: with all they call required it goes, and without any
// one of those it is exit 2.
func TestWhatEveryRunNeedsIsCalledRequired(t *testing.T) {
	t.Parallel()
	matrix(t)
	for _, way := range objectSenders {
		for _, typ := range []string{"In", "In!"} {
			for levels := range 3 {
				t.Run(fmt.Sprintf("%s/%s/%d", way.name, typ, levels), func(t *testing.T) {
					t.Parallel()
					if levels == 0 && (strings.Contains(way.name, "lookup") || strings.Contains(way.name, "value")) {
						t.Skip("no argument of its own to fill")
					}
					list := genListWith(t, fmt.Sprintf(sentSDL, typ), commandgen.Config{InputObjects: commandgen.InputObjects{Flatten: &levels}}, hook(func(m *commandgen.Model) error {
						m.App.Name = "acme"
						c := m.Field("save")
						if a := c.Arg("input.token"); a != nil {
							a.Secret = true
						}
						if a := c.Arg("input.title"); a != nil {
							a.Positional = 1
						}
						return way.set(m, c)
					}))
					always := way.always
					if typ == "In!" && !slices.Contains(always, "") {
						always = append(always, "")
					}
					checkSentNeeds(t, list, always)
				})
			}
		}
	}
}

// checkSentNeeds compares what the three pages of a save command call
// required with what its runs need; always are the objects every run sends.
func checkSentNeeds(t *testing.T, list []byte, always []string) {
	e := newEnv(t, list)
	e.fake.on("save", "1")
	e.fake.on("size", "3")
	var page struct {
		Command struct {
			Flags []struct {
				Flag, Arg, RequiredWhen           string
				Required, RequiredWithoutTerminal bool
				Needs                             []string
			}
		}
	}
	if err := json.Unmarshal([]byte(e.run("", "describe", "--json", "save").stdout), &page); err != nil {
		t.Fatal(err)
	}
	help, llms := e.run("", "save", "--help").stdout, commandspec.Llms(decodeList(t, list))
	var needed []string
	for _, f := range page.Command.Flags {
		path := strings.TrimPrefix(strings.TrimPrefix(f.Arg, "input"), ".")
		req := f.Required || f.RequiredWithoutTerminal
		if req && path != "" {
			needed = append(needed, path)
		}
		needed = append(needed, f.Needs...)
		for where, text := range map[string]string{"help": help, "llms.txt": llms} {
			line := lineOf(text, "--"+f.Flag)
			said := strings.Contains(line, "required") && !strings.Contains(line, "required when")
			if said != req || strings.Contains(line, "required when") != (f.RequiredWhen != "") {
				t.Errorf("--%s: describe says required %v, when %q; %s: %s", f.Flag, req, f.RequiredWhen, where, line)
			}
		}
	}
	// A box that must be there is one need, however it is spelled.
	for i, p := range needed {
		needed[i] = strings.TrimSuffix(p, ".w")
	}
	slices.Sort(needed)
	needed = slices.Compact(needed)
	// A field the object's own default holds is needed only in JSON given
	// in its place.
	whole := decodeList(t, list).Command("save").Whole("input")
	var want, given []string
	for _, path := range slices.Sorted(maps.Keys(sentSamples)) {
		parent := ""
		if strings.HasPrefix(path, "owner.") {
			parent = "owner"
		}
		_, held := getVar(map[string]any{"input": whole.Default}, &commandspec.Arg{Var: "input", Field: path})
		if held {
			given = append(given, path)
		} else if slices.Contains(always, parent) {
			want = append(want, path)
		}
	}
	if !slices.Equal(needed, want) {
		t.Errorf("called required: %v, want %v", needed, want)
	}
	run := func(without string) result {
		in := map[string]any{}
		for _, path := range slices.Concat(want, given) {
			if path != without {
				setVar(in, &commandspec.Arg{Var: "input", Field: path}, sentSamples[path])
			}
		}
		if len(in) == 0 {
			return e.run("", "save")
		}
		b, _ := json.Marshal(in["input"])
		return e.run(string(b), "save", "--input-json", "-")
	}
	if r := run(""); r.code != 0 {
		t.Errorf("with all it calls required: exit %d: %s", r.code, r.stderr)
	}
	for _, path := range want {
		if r := run(path); r.code != commandspec.ExitUsage {
			t.Errorf("without %s: exit %d, want 2", path, r.code)
		}
	}
	if r := e.run("", "save"); (r.code == commandspec.ExitUsage) != (len(want) > 0) {
		t.Errorf("save alone: exit %d, and it needs %v: %s", r.code, want, r.stderr)
	}
}

// lineOf is the first line of a page that starts with a flag.
func lineOf(page, flag string) string {
	for _, l := range strings.Split(page, "\n") {
		if words := strings.Fields(strings.NewReplacer("`", " ", ",", " ").Replace(l)); slices.Contains(words[:min(len(words), 8)], flag) || slices.Contains(words[:min(len(words), 8)], flag+"-stdin") {
			return l
		}
	}
	return ""
}

// TestASecretEveryRunNeedsIsAskedFor (I41): the secret of an optional
// object a default always sends is asked for on a terminal, as any
// required one; not where the person gives the object as null.
func TestASecretEveryRunNeedsIsAskedFor(t *testing.T) {
	t.Parallel()
	e := newEnv(t, genListWith(t, "input In { token: String! size: Int } type Query { ok: Int } type Mutation { save(input: In): Int }", commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Field("save").Arg("input.token").Secret = true
		return setDefault(m.Field("save"), "input.size", 5)
	})))
	e.fake.on("save", "1")
	if r := e.run("", "save"); r.code != commandspec.ExitUsage {
		t.Errorf("no terminal: exit %d: %s", r.code, r.stderr)
	}
	e.tty = [3]bool{true, true, true}
	if r := e.run("s3cret\n", "save"); r.code != 0 || !strings.Contains(r.stderr, "token:") {
		t.Errorf("terminal: exit %d: %s", r.code, r.stderr)
	}
	if r := e.run("", "save", "--input-json", "null"); r.code != 0 || strings.Contains(r.stderr, "token:") {
		t.Errorf("null given: exit %d: %s", r.code, r.stderr)
	}
}
