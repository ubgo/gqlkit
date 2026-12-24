package commands

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// thingSDL: a create whose input has required fields that are objects and
// lists of objects (no flag of their own), and an update whose required
// input has no required field.
const thingSDL = `
input PartInput { sku: String! qty: Int! }
input OwnerInput { name: String! }
input NewThing { name: String! parts: [PartInput!]! owner: OwnerInput! note: String }
input ThingPatch { name: String note: String }
type Thing { id: ID! name: String! }
type Query { thing(id: ID!): Thing }
type Mutation { createThing(input: NewThing!): Thing! updateThing(id: ID!, input: ThingPatch!): Thing! }
`

// thingEnv is the thing app with the whole-object flags flattened to
// levels levels (0: one JSON flag per input).
func thingEnv(t *testing.T, levels int) *env {
	t.Helper()
	cfg := commandgen.Config{Naming: commandgen.Naming{Command: commandgen.GroupVerb()}, InputObjects: commandgen.InputObjects{Flatten: &levels}}
	e := newEnv(t, genListWith(t, thingSDL, cfg, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		return nil
	})))
	e.fake.on("createThing", `{"id":"1","name":"a"}`)
	e.fake.on("updateThing", `{"id":"1","name":"b"}`)
	return e
}

// TestRequiredObjectFieldsChecked (G2): a required input field that is an
// object or a list of objects has no flag of its own; a call that leaves
// it out is refused with exit 2 before anything is sent, naming the field
// and the flag that gives it. A required input object no flag gave is
// refused the same way. v0.1.2 sent the call and the server's answer
// ended as exit 9.
func TestRequiredObjectFieldsChecked(t *testing.T) {
	t.Parallel()
	full := `{"parts":[{"sku":"x","qty":1}],"owner":{"name":"alice"}}`
	for _, tc := range []struct {
		name  string
		args  []string
		want  []string // in the error; nil: the call runs
		level int
	}{
		{"no parts, no owner", []string{"thing", "create", "--name", "a"}, []string{"needs input.owner, input.parts: give them in --input-json"}, 1},
		{"no owner", []string{"thing", "create", "--name", "a", "--input-json", `{"parts":[{"sku":"x","qty":1}]}`}, []string{"input.owner", "--input-json"}, 1},
		{"owner null", []string{"thing", "create", "--name", "a", "--input-json", `{"parts":[],"owner":null}`}, []string{"input.owner"}, 1},
		{"owner without its name", []string{"thing", "create", "--name", "a", "--input-json", `{"parts":[],"owner":{}}`}, []string{"input.owner.name"}, 1},
		{"everything", []string{"thing", "create", "--name", "a", "--input-json", full}, nil, 1},
		{"update with no input", []string{"thing", "update", "--id", "1"}, []string{"input", "--input-json"}, 1},
		{"update with a field flag", []string{"thing", "update", "--id", "1", "--name", "b"}, nil, 1},
		{"update with the whole flag", []string{"thing", "update", "--id", "1", "--input-json", `{}`}, nil, 1},
		{"one JSON flag: no parts", []string{"thing", "create", "--input-json", `{"name":"a","owner":{"name":"b"}}`}, []string{"input.parts", "--input-json"}, 0},
		{"one JSON flag: no name", []string{"thing", "create", "--input-json", `{"parts":[],"owner":{"name":"b"}}`}, []string{"input.name", "--input-json"}, 0},
		{"one JSON flag: everything", []string{"thing", "create", "--input-json", `{"name":"a","parts":[],"owner":{"name":"b"}}`}, nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := thingEnv(t, tc.level)
			r := e.run("", tc.args...)
			if tc.want == nil {
				if r.code != 0 {
					t.Fatalf("exit %d %s", r.code, r.stderr)
				}
				return
			}
			if r.code != commandspec.ExitUsage || e.sent != 0 {
				t.Fatalf("exit %d, sent %d: %s", r.code, e.sent, r.stderr)
			}
			for _, w := range tc.want {
				if !strings.Contains(r.errLine(t).Message, w) {
					t.Errorf("error %q does not name %s", r.errLine(t).Message, w)
				}
			}
		})
	}
}

// TestRequiredObjectFieldsDescribed (G2): help, describe --json and
// llms.txt say which fields only the whole-object flag gives, and that a
// required input object with no required field flag must be given.
func TestRequiredObjectFieldsDescribed(t *testing.T) {
	t.Parallel()
	e := thingEnv(t, 1)
	help := e.run("", "thing", "create", "--help").stdout
	if !strings.Contains(help, "must hold owner, owner.name, parts, parts[].qty, parts[].sku") {
		t.Errorf("help of create does not name the fields --input-json must hold:\n%s", help)
	}
	if help = e.run("", "thing", "update", "--help").stdout; !strings.Contains(help, "required: this flag or its field flags") {
		t.Errorf("help of update does not say the input is required:\n%s", help)
	}
	js := e.run("", "describe", "--json").stdout
	if !strings.Contains(js, `"needs":["owner","owner.name","parts","parts[].qty","parts[].sku"]`) {
		t.Errorf("describe --json lacks the needed fields:\n%s", js)
	}
	page := e.run("", "describe", "--llms").stdout
	if s := llmsSection(page, "acme", "thing create"); !strings.Contains(s, "must hold owner, owner.name, parts, parts[].qty, parts[].sku") {
		t.Errorf("llms.txt section of create does not name them:\n%s", s)
	}
	if s := llmsSection(page, "acme", "thing update"); !strings.Contains(s, "required: this flag or its field flags") {
		t.Errorf("llms.txt section of update does not say the input is required:\n%s", s)
	}
}

// layer is one level between an input object and the field below it: a
// required or optional object, a required or optional list of objects,
// or a required list of lists.
type layer struct {
	kind     string
	sdl      string // the field's type around %s
	brackets string // its path notation
	required bool
	lists    int
}

var layers = []layer{
	{"obj", "%s!", "", true, 0},
	{"opt", "%s", "", false, 0},
	{"list", "[%s!]!", "[]", true, 1},
	{"optlist", "[%s!]", "[]", false, 1},
	{"grid", "[[%s!]!]!", "[][]", true, 2},
}

// shape is a path of layers from the argument down to a leaf input
// object { v: String! }.
type shape []layer

func (s shape) name() string {
	var parts []string
	for _, l := range s {
		parts = append(parts, l.kind)
	}
	return strings.Join(parts, "/")
}

// needs is the Arg.Needs the generator should give the argument: each
// required layer's path, and the leaf's v.
func (s shape) needs() []string {
	var out []string
	p := ""
	for i, l := range s {
		if p != "" {
			p += "."
		}
		p += fmt.Sprintf("f%d", i+1)
		if l.required {
			out = append(out, p)
		}
		p += l.brackets
	}
	out = append(out, p+".v")
	slices.Sort(out)
	return out
}

// value builds the argument's JSON down to layer stop (exclusive; the
// layer at stop is left out, or given as an empty list when empty is
// set), with leaf as the innermost object; it returns the JSON and the
// concrete path the runner names (f1[0].f2...).
func (s shape) value(stop int, empty bool, leaf string) (string, string) {
	inner, at := leaf, ""
	if stop < len(s) {
		inner = "{}"
		if empty {
			inner = fmt.Sprintf(`{"f%d":[]}`, stop+1)
		}
	}
	for i := min(stop, len(s)) - 1; i >= 0; i-- {
		v := inner
		for range s[i].lists {
			v = "[" + v + "]"
		}
		inner = fmt.Sprintf(`{"f%d":%s}`, i+1, v)
	}
	for i := range min(stop+1, len(s)) {
		if at != "" {
			at += "."
		}
		at += fmt.Sprintf("f%d", i+1)
		if i < stop {
			at += strings.Repeat("[0]", s[i].lists)
		}
	}
	if stop >= len(s) {
		at += ".v"
	}
	return inner, at
}

// shapes are every path of one to three layers.
func shapes() []shape {
	var out []shape
	var walk func(s shape)
	walk = func(s shape) {
		if len(s) > 0 {
			out = append(out, slices.Clone(s))
		}
		if len(s) == 3 {
			return
		}
		for _, l := range layers {
			walk(append(s, l))
		}
	}
	walk(nil)
	return out
}

// TestRequiredFieldsAtEveryDepth (G2, B4): a required field of an input
// object is listed in Arg.Needs and checked before sending at every depth
// and through every shape: required and optional objects, lists of
// objects, a list inside a list item, lists of lists. A field under an
// optional object or a list is checked wherever its parent is sent (each
// item of a list). A required field inside a list item was sent unchecked
// and the server refused it (exit 9 or 1 instead of 2).
func TestRequiredFieldsAtEveryDepth(t *testing.T) {
	matrix(t)
	t.Parallel()
	all := shapes()
	var sdl strings.Builder
	for i, s := range all {
		for j, l := range s {
			fmt.Fprintf(&sdl, "input S%dL%d { f%d: %s }\n", i, j, j+1, fmt.Sprintf(l.sdl, fmt.Sprintf("S%dL%d", i, j+1)))
		}
		fmt.Fprintf(&sdl, "input S%dL%d { v: String! }\n", i, len(s))
	}
	sdl.WriteString("type Query { ping: Boolean }\ntype Mutation {\n")
	for i := range all {
		fmt.Fprintf(&sdl, "  makeS%d(input: S%dL0!): Boolean\n", i, i)
	}
	sdl.WriteString("}\n")
	list := genListWith(t, sdl.String(), commandgen.Config{}, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		return nil
	}))
	cmds := map[string]*commandspec.Command{}
	for _, c := range decodeList(t, list).Commands {
		cmds[c.Field] = c
	}
	e := newEnv(t, list)
	for i, s := range all {
		field := fmt.Sprintf("makeS%d", i)
		e.fake.on(field, "true")
		c := cmds[field]
		if c == nil {
			t.Fatalf("no command for %s", field)
		}
		var whole *commandspec.Arg
		for _, a := range c.Args {
			if a.Name == "input" && a.Field == "" {
				whole = a
			}
		}
		if !slices.Equal(whole.Needs, s.needs()) {
			t.Errorf("%s: needs %v, want %v", s.name(), whole.Needs, s.needs())
		}
		args := append(strings.Fields(c.Name), "--"+whole.Flag)
		run := func(js string) result {
			e.sent = 0
			return e.run("", append(args, js)...)
		}
		// The whole value: it runs.
		full, _ := s.value(len(s), false, `{"v":"x"}`)
		if r := run(full); r.code != 0 || e.sent != 1 {
			t.Errorf("%s: %s: exit %d, sent %d: %s", s.name(), full, r.code, e.sent, r.stderr)
		}
		// Each layer left out (and each list layer given empty): refused
		// naming its path when it is required, sent when it is optional or
		// a list with no items; the leaf without v is refused.
		for stop := range len(s) + 1 {
			for _, empty := range []bool{false, true} {
				if empty && (stop == len(s) || s[stop].lists == 0) {
					continue
				}
				js, at := s.value(stop, empty, `{}`)
				r := run(js)
				refused := stop == len(s) || s[stop].required && !empty
				switch {
				case refused && (r.code != commandspec.ExitUsage || e.sent != 0):
					t.Errorf("%s: %s: exit %d, sent %d, want exit 2 naming input.%s: %s", s.name(), js, r.code, e.sent, at, r.stderr)
				case refused && !strings.Contains(r.errLine(t).Message, "input."+at+":") && !strings.Contains(r.errLine(t).Message, "input."+at+",") && !strings.HasSuffix(r.errLine(t).Message, "input."+at):
					t.Errorf("%s: %s: error %q does not name input.%s", s.name(), js, r.errLine(t).Message, at)
				case !refused && (r.code != 0 || e.sent != 1):
					t.Errorf("%s: %s: exit %d, sent %d, want it sent: %s", s.name(), js, r.code, e.sent, r.stderr)
				}
			}
		}
	}
}

// TestRequiredFieldsInItemsNamed (B4): help, describe --json and llms.txt
// name a required field of list items as phones[].number, and an error
// names the item that lacks it.
func TestRequiredFieldsInItemsNamed(t *testing.T) {
	t.Parallel()
	const sdl = `
input TagInput { label: String! }
input PhoneInput { number: String! kind: String tags: [TagInput!] }
input NewUser { name: String! phones: [PhoneInput!]! }
type User { id: ID! }
type Query { user(id: ID!): User }
type Mutation { createUser(input: NewUser!): User! }
`
	e := newEnv(t, genListWith(t, sdl, commandgen.Config{Naming: commandgen.Naming{Command: commandgen.GroupVerb()}}, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		return nil
	})))
	e.fake.on("createUser", `{"id":"1"}`)
	const want = "must hold phones, phones[].number"
	if help := e.run("", "user", "create", "--help").stdout; !strings.Contains(help, want) {
		t.Errorf("help does not say %q:\n%s", want, help)
	}
	if js := e.run("", "describe", "--json", "user", "create").stdout; !strings.Contains(js, `"needs":["phones","phones[].number"],"needsWhen":[{"field":"phones[].tags[].label","when":"input.phones[].tags"}]`) {
		t.Errorf("describe --json lacks the item fields:\n%s", js)
	}
	if s := llmsSection(e.run("", "describe", "--llms").stdout, "acme", "user create"); !strings.Contains(s, want) {
		t.Errorf("llms.txt does not say %q:\n%s", want, s)
	}
	r := e.run("", "user", "create", "--name", "a", "--input-json", `{"phones":[{"number":"1"},{"kind":"home","tags":[{"label":"x"},{}]}]}`)
	if r.code != commandspec.ExitUsage || e.sent != 0 {
		t.Fatalf("exit %d, sent %d: %s", r.code, e.sent, r.stderr)
	}
	if msg := r.errLine(t).Message; !strings.Contains(msg, "needs input.phones[1].number, input.phones[1].tags[1].label: give them in --input-json") {
		t.Errorf("error %q does not name the items", msg)
	}
}

// TestRequiredFieldUnderOptionalObject (B4): a required field of an
// optional input object that has a flag of its own (flattened) is checked
// when the object is sent, by its flags or its JSON, and the error names
// that flag too; leaving the object out runs.
func TestRequiredFieldUnderOptionalObject(t *testing.T) {
	t.Parallel()
	const sdl = `
input SizeInput { width: Int! height: Int! }
input WidgetInput { name: String! size: SizeInput }
type Widget { id: ID! }
type Query { widget(id: ID!): Widget }
type Mutation { createWidget(input: WidgetInput!): Widget! }
`
	two := 2
	e := newEnv(t, genListWith(t, sdl, commandgen.Config{Naming: commandgen.Naming{Command: commandgen.GroupVerb()}, InputObjects: commandgen.InputObjects{Flatten: &two}}, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		return nil
	})))
	e.fake.on("createWidget", `{"id":"1"}`)
	for _, tc := range []struct {
		args []string
		want string // "" runs
	}{
		{[]string{"--name", "a"}, ""},
		{[]string{"--name", "a", "--width", "3", "--height", "4"}, ""},
		{[]string{"--name", "a", "--width", "3"}, "needs input.size.height: give it in --height or --input-json"},
		{[]string{"--name", "a", "--input-json", `{"size":{}}`}, "needs input.size.height, input.size.width: give them in --height or --width or --input-json"},
	} {
		e.sent = 0
		r := e.run("", append([]string{"widget", "create"}, tc.args...)...)
		switch {
		case tc.want == "" && (r.code != 0 || e.sent != 1):
			t.Errorf("%v: exit %d, sent %d: %s", tc.args, r.code, e.sent, r.stderr)
		case tc.want != "" && (r.code != commandspec.ExitUsage || e.sent != 0):
			t.Errorf("%v: exit %d, sent %d, want exit 2: %s", tc.args, r.code, e.sent, r.stderr)
		case tc.want != "" && !strings.Contains(r.errLine(t).Message, tc.want):
			t.Errorf("%v: error %q, want %q", tc.args, r.errLine(t).Message, tc.want)
		}
	}
}

// TestListArgumentSaysWhatItsItemsNeed (blind test 5, F11, F55): an
// argument that is a list of input objects, or a list of lists of them,
// says in help, describe --json and llms.txt which fields each item must
// hold, at every depth, and a call without one is exit 2 with nothing
// sent, naming the item and the flag. Needs stopped at a single input
// object: `--inputs '{}'` was sent and the server refused it (exit 9).
func TestListArgumentSaysWhatItsItemsNeed(t *testing.T) {
	t.Parallel()
	const sdl = `
input TagInput { label: String! }
input SizeInput { w: Int! h: Int! = 1 tags: [TagInput!] }
type Query { ping: String }
type Mutation { putMany(inputs: [SizeInput!]!): Boolean putMatrix(m: [[SizeInput!]!]): Boolean }
`
	e := newEnv(t, genListWith(t, sdl, commandgen.Config{}, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		return nil
	})))
	e.fake.on("putMany", "true")
	e.fake.on("putMatrix", "true")
	for _, tc := range []struct {
		command string
		needs   []string
		js      string
	}{
		{"put-many", []string{"must hold [].w", "must hold [].tags[].label when inputs[].tags is given"}, `"needs":["[].w"],"needsWhen":[{"field":"[].tags[].label","when":"inputs[].tags"}]`},
		{"put-matrix", []string{"must hold [][].w", "must hold [][].tags[].label when m[][].tags is given"}, `"needs":["[][].w"],"needsWhen":[{"field":"[][].tags[].label","when":"m[][].tags"}]`},
	} {
		help, page := e.run("", tc.command, "--help").stdout, llmsSection(e.run("", "describe", "--llms").stdout, "acme", tc.command)
		for _, need := range tc.needs {
			if !strings.Contains(help, need) {
				t.Errorf("help of %s does not say %q:\n%s", tc.command, need, help)
			}
			if !strings.Contains(page, need) {
				t.Errorf("llms.txt of %s does not say %q:\n%s", tc.command, need, page)
			}
		}
		if js := e.run("", "describe", "--json", tc.command).stdout; !strings.Contains(js, tc.js) {
			t.Errorf("describe --json of %s lacks %s:\n%s", tc.command, tc.js, js)
		}
	}
	for _, tc := range []struct {
		args []string
		want string // "" is sent
	}{
		{[]string{"put-many", "--inputs", `{"w":1}`}, ""},
		{[]string{"put-many", "--inputs", `{"w":1}`, "--inputs", `{}`}, "needs inputs[1].w: give it in --inputs"},
		{[]string{"put-many", "--inputs", `{"w":1,"tags":[{}]}`}, "needs inputs[0].tags[0].label: give it in --inputs"},
		{[]string{"put-many", "--inputs", `null`}, "inputs[0] is null, and its list takes no null items; it came from --inputs"},
		{[]string{"put-many", "--inputs", `{"w":1,"h":null}`}, "inputs[0].h is null, and it takes no null; it came from --inputs"},
		{[]string{"put-matrix", "--m", `[{}]`}, "needs m[0][0].w: give it in --m"},
		{[]string{"put-matrix", "--m", `[null]`}, "m[0][0] is null"},
	} {
		e.sent = 0
		r := e.run("", tc.args...)
		if tc.want == "" {
			if r.code != 0 || e.sent != 1 {
				t.Errorf("%v: exit %d, sent %d: %s", tc.args, r.code, e.sent, r.stderr)
			}
			continue
		}
		if r.code != commandspec.ExitUsage || e.sent != 0 || !strings.Contains(r.errLine(t).Message, tc.want) {
			t.Errorf("%v: exit %d, sent %d, want exit 2 saying %q: %s", tc.args, r.code, e.sent, tc.want, r.stderr)
		}
	}
}
