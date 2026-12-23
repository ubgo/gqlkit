package commands

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// followedFlag is a flag as `describe --json` gives it, read as an agent
// reads it: nothing here looks at the list.
type followedFlag struct {
	Flag       string         `json:"flag"`
	Arg        string         `json:"arg"`
	Kind       string         `json:"kind"`
	ValueKind  string         `json:"valueKind"`
	List       bool           `json:"list"`
	Secret     bool           `json:"secret"`
	File       bool           `json:"file"`
	Hidden     bool           `json:"hidden"`
	Required   bool           `json:"required"`
	Choices    []string       `json:"choices"`
	Default    any            `json:"default"`
	ArgDefault any            `json:"argDefault"`
	Sends      map[string]any `json:"sends"`
	FalseForm  string         `json:"falseForm"`
	Positional int            `json:"positional"`
}

// followKind is one GraphQL type of the walk: a schema default in SDL and
// as the variable it means, and a value typed and sent.
type followKind struct {
	name, typ, def string
	defValue       any
	word           string
	sent           any
}

var followKinds = []followKind{
	{"string", "String", `"dog"`, "dog", "w1", "w1"},
	{"id", "ID", `"d1"`, "d1", "w1", "w1"},
	{"int", "Int", "25", 25.0, "7", 7.0},
	{"float", "Float", "2.5", 2.5, "1.5", 1.5},
	{"boolean", "Boolean", "true", true, "true", true},
	{"booleanoff", "Boolean", "false", false, "true", true},
	{"enum", "Color", "RED", "RED", "GREEN", "GREEN"},
	{"date", "Date", `"2026-01-02"`, "2026-01-02", "2026-03-04", "2026-03-04"},
	{"json", "JSON", `"j"`, "j", `{"a":1}`, map[string]any{"a": 1.0}},
	{"list", "[String!]", `["x", "y"]`, []any{"x", "y"}, "w1", []any{"w1"}},
	{"enums", "[Color!]", "[RED]", []any{"RED"}, "GREEN", []any{"GREEN"}},
}

// followSetting is a hook's setting of the argument; fits says which kinds
// it is for. tru and fls are what a switch it makes sends.
type followSetting struct {
	name string
	fits func(k followKind) bool
	set  func(m *commandgen.Model, c *commandspec.Command, a *commandspec.Arg) error
	tru  any
	fls  any
}

func anyKind(followKind) bool { return true }

func kindIn(names ...string) func(followKind) bool {
	return func(k followKind) bool { return strings.Contains(" "+strings.Join(names, " ")+" ", " "+k.name+" ") }
}

func followSettings() []followSetting {
	type cmd = commandspec.Command
	type arg = commandspec.Arg
	single := func(k followKind) bool { return !strings.HasPrefix(k.typ, "[") }
	return []followSetting{
		{"plain", anyKind, func(*commandgen.Model, *cmd, *arg) error { return nil }, nil, nil},
		{"short", anyKind, func(_ *commandgen.Model, _ *cmd, a *arg) error { a.Short = "s"; return nil }, nil, nil},
		{"hidden", anyKind, func(_ *commandgen.Model, _ *cmd, a *arg) error { a.HiddenFlag = true; return nil }, nil, nil},
		{"positional", anyKind, func(m *commandgen.Model, c *cmd, a *arg) error { return m.Positional(c, a.Name) }, nil, nil},
		{"invert", kindIn("boolean", "booleanoff"), func(_ *commandgen.Model, _ *cmd, a *arg) error {
			a.Invert = &commandspec.Invert{Flag: "really"}
			return nil
		}, false, true},
		{"boolmap", kindIn("string", "enum"), func(_ *commandgen.Model, _ *cmd, a *arg) error {
			a.Bool = &commandspec.BoolMap{Flag: "really", True: "GREEN", False: "RED"}
			return nil
		}, "GREEN", "RED"},
		{"boolmap-spaces", kindIn("string"), func(_ *commandgen.Model, _ *cmd, a *arg) error {
			a.Bool = &commandspec.BoolMap{Flag: "really", True: "dog", False: "no dog"}
			return nil
		}, "dog", "no dog"},
		{"boolmap-positional", kindIn("string", "enum"), func(m *commandgen.Model, c *cmd, a *arg) error {
			a.Bool = &commandspec.BoolMap{Flag: "really", True: "GREEN", False: "RED"}
			return m.Positional(c, a.Name)
		}, "GREEN", "RED"},
		{"secret", kindIn("string", "id", "json"), func(_ *commandgen.Model, _ *cmd, a *arg) error { a.Secret = true; return nil }, nil, nil},
		{"file", kindIn("string", "id"), func(_ *commandgen.Model, _ *cmd, a *arg) error { a.File = true; return nil }, nil, nil},
		{"choices", kindIn("string"), func(_ *commandgen.Model, _ *cmd, a *arg) error { a.Choices = []string{"w1", "dog"}; return nil }, nil, nil},
		{"default", func(k followKind) bool { return single(k) && k.name != "json" }, func(_ *commandgen.Model, _ *cmd, a *arg) error {
			a.Default = map[string]any{"Int": 3, "Float": 0.5, "Boolean": true, "Date": "2026-05-06"}[strings.TrimSuffix(a.Type, "!")]
			if a.Default == nil {
				a.Default = "GREEN"
			}
			return nil
		}, nil, nil},
		{"value", kindIn("string", "id"), func(m *commandgen.Model, c *cmd, a *arg) error {
			m.Values["team"] = &commandspec.Value{Flag: commandspec.Ptr("team"), Doc: "the team"}
			return m.Fill(c, a.Name, "team")
		}, nil, nil},
	}
}

// followCase is one argument: a kind, a nullability and a setting.
type followCase struct {
	field, command string
	k              followKind
	s              followSetting
	null           string // "optional", "required", "default"
	object         bool   // the argument is a field of an input object
}

func followCases(kinds ...followKind) (string, []followCase) {
	var sdl, inputs strings.Builder
	var cases []followCase
	for _, k := range kinds {
		for _, null := range []string{"optional", "required", "default"} {
			for _, s := range followSettings() {
				if !s.fits(k) {
					continue
				}
				typ := k.typ + map[string]string{"optional": "", "required": "!", "default": " = " + k.def}[null]
				for _, object := range []bool{false, true} {
					n := len(cases)
					field := fmt.Sprintf("op%03d", n)
					if object {
						fmt.Fprintf(&inputs, "input In%d { v: %s }\n", n, typ)
						fmt.Fprintf(&sdl, "  %s(in: In%d!): Boolean\n", field, n)
					} else {
						fmt.Fprintf(&sdl, "  %s(v: %s): Boolean\n", field, typ)
					}
					cases = append(cases, followCase{field: field, command: "op " + field, k: k, s: s, null: null, object: object})
				}
			}
		}
	}
	return "scalar Date\nscalar JSON\nenum Color { RED GREEN }\n" + inputs.String() + "type Query { ping: Boolean }\ntype Mutation {\n" + sdl.String() + "}\n", cases
}

// attempt is one command line that a page's words lead to, and the
// variable they say it sends.
type attempt struct {
	args  []string
	stdin string
	want  any
}

// fromDescribe reads a described flag literally: a bool is a switch whose
// sends says the value, falseForm is how false is given; a secret comes on
// stdin; anything else is the flag and a value.
func fromDescribe(f followedFlag, k followKind, file string) []attempt {
	flag := "--" + f.Flag
	switch {
	case f.Secret:
		return []attempt{{[]string{flag}, k.word, k.sent}}
	case f.Kind == commandspec.ArgBool && !f.List:
		on, off := any(true), any(false)
		if f.Sends != nil {
			on, off = f.Sends["true"], f.Sends["false"]
		}
		out := []attempt{{[]string{flag}, "", on}}
		if f.FalseForm != "" {
			out = append(out, attempt{[]string{f.FalseForm}, "", off})
		}
		if f.Positional > 0 {
			out = append(out, attempt{[]string{"true"}, "", on}, attempt{[]string{"false"}, "", off})
		}
		return out
	}
	word, want := k.word, k.sent
	if f.File {
		word, want = file, "in the file\n"
	}
	out := []attempt{{[]string{flag, word}, "", want}}
	if f.Positional > 0 {
		out = append(out, attempt{[]string{word}, "", want})
	}
	return out
}

// llmsSwitch reads the words llms.txt and help use for what a mapped
// switch sends.
var llmsSwitch = regexp.MustCompile(`(--[a-z]+) sends ("[^"]*"|\S+) and (--[a-z]+=false) sends ("[^"]*"|\S+?)[,;:)]*(?:\s|$)`)

// llmsFalse reads how a plain switch gives false.
var llmsFalse = regexp.MustCompile(`(--[a-z-]+=false) for false`)

// fromText reads the flag's line of llms.txt, or its help, literally.
// Only a switch reads otherwise than describe's answer.
func fromText(line string) []attempt {
	value := func(s string) any {
		var v any
		if json.Unmarshal([]byte(s), &v) == nil {
			return v
		}
		return s
	}
	if m := llmsSwitch.FindStringSubmatch(line); m != nil {
		return []attempt{{[]string{m[1]}, "", value(m[2])}, {[]string{m[3]}, "", value(m[4])}}
	}
	if m := llmsFalse.FindStringSubmatch(line); m != nil {
		return []attempt{{[]string{m[1]}, "", false}}
	}
	return nil
}

// TestDescriptionsFollowedLiterally (blind test 5, F5, F9, F16): every
// argument kind × optional, required, with a schema default × each hook
// setting that changes how it is given × argument and input field, is
// given as describe --json, llms.txt and help say, word for word, and the
// request holds what they say it sends; the default they show is what a
// run without the flag means.
//
// v0.1.x described a BoolMap flag as a required string (an agent that
// wrote `--replace merge` sent "replace"), an Invert flag with its
// argument's default, and left schema defaults out of help and llms.txt.
func TestDescriptionsFollowedLiterally(t *testing.T) {
	matrix(t)
	t.Parallel()
	for _, k := range followKinds {
		t.Run(k.name, func(t *testing.T) {
			t.Parallel()
			followLiterally(t, k)
		})
	}
}

// followLiterally is TestDescriptionsFollowedLiterally for one kind.
func followLiterally(t *testing.T, k followKind) {
	sdl, cases := followCases(k)
	list := genListWith(t, sdl, commandgen.Config{
		Scalars: map[string]string{"Date": commandspec.ArgDate, "JSON": commandspec.ArgJSON},
		Naming:  commandgen.Naming{Command: func(op *commandgen.Operation) string { return "op " + op.Name }},
	}, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		for _, tc := range cases {
			c := m.Field(tc.field)
			name := "v"
			if tc.object {
				name = "in.v"
			}
			if err := tc.s.set(m, c, c.Arg(name)); err != nil {
				return fmt.Errorf("%s %s: %w", tc.k.name, tc.s.name, err)
			}
		}
		return nil
	}))
	file := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(file, []byte("in the file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, list)
	e.appValues["team"] = "t-app"
	page := e.run("", "describe", "--llms").stdout
	switches, defaults := 0, 0
	for _, tc := range cases {
		id := fmt.Sprintf("%s %s %s object=%v", tc.k.name, tc.null, tc.s.name, tc.object)
		var d struct {
			Command struct {
				Flags  []followedFlag `json:"flags"`
				Values []struct {
					Flag string `json:"flag"`
				} `json:"values"`
			} `json:"command"`
		}
		r := e.run("", append([]string{"describe", "--json"}, strings.Fields(tc.command)...)...)
		if err := json.Unmarshal([]byte(r.stdout), &d); err != nil {
			t.Fatalf("%s: %v %s", id, err, r.stderr)
		}
		arg := "v"
		if tc.object {
			arg = "in.v"
		}
		sent := func(at attempt) (any, bool) {
			run := e.run(at.stdin, append(append(strings.Fields(tc.command), at.args...), "--dry-run", "--show-secrets")...)
			if strings.Contains(run.stderr, "show-secrets") {
				run = e.run(at.stdin, append(append(strings.Fields(tc.command), at.args...), "--dry-run")...)
			}
			var req struct {
				Variables map[string]any `json:"variables"`
			}
			if run.code != 0 || json.Unmarshal([]byte(run.stdout), &req) != nil {
				t.Errorf("%s: %v: exit %d %s", id, at.args, run.code, run.stderr)
				return nil, false
			}
			vars := req.Variables
			if tc.object {
				vars, _ = vars["in"].(map[string]any)
			}
			v, ok := vars["v"]
			return v, ok
		}
		check := func(where string, at attempt, secret bool) {
			got, _ := sent(at)
			if secret && got == "[redacted]" {
				return
			}
			if l, ok := at.want.([]any); ok && len(l) == 1 && reflect.DeepEqual(got, l[0]) {
				return // GraphQL reads one value where a list goes as that list
			}
			if !reflect.DeepEqual(got, at.want) {
				t.Errorf("%s: %s says %v sends %#v; it sends %#v", id, where, at.args, at.want, got)
			}
		}
		if tc.s.name == "value" {
			if len(d.Command.Values) != 1 {
				t.Errorf("%s: describe names %v for the value", id, d.Command.Values)
				continue
			}
			check("describe", attempt{[]string{"--" + d.Command.Values[0].Flag, tc.k.word}, "", tc.k.sent}, false)
			continue
		}
		var f *followedFlag
		for i := range d.Command.Flags {
			if d.Command.Flags[i].Arg == arg {
				f = &d.Command.Flags[i]
			}
		}
		if f == nil {
			t.Errorf("%s: describe has no flag for %s", id, arg)
			continue
		}
		for _, at := range fromDescribe(*f, tc.k, file) {
			check("describe", at, f.Secret)
		}
		if tc.s.tru != nil {
			switches++
			if f.Kind != commandspec.ArgBool || f.Choices != nil || f.Sends["true"] != tc.s.tru || f.Sends["false"] != tc.s.fls {
				t.Errorf("%s: describe gives the switch as %+v; it sends %v and %v", id, *f, tc.s.tru, tc.s.fls)
			}
		}
		line := ""
		for _, l := range strings.Split(llmsSection(page, "acme", tc.command), "\n") {
			if strings.HasPrefix(l, "- ") && strings.Contains(l, "`--"+f.Flag+"`") {
				line = l
			}
		}
		help := ""
		for _, l := range strings.Split(e.run("", append(strings.Fields(tc.command), "--help")...).stdout, "\n") {
			if strings.Contains(l, " --"+f.Flag+" ") {
				help = l
			}
		}
		if f.Hidden {
			if line != "" || help != "" {
				t.Errorf("%s: a hidden flag shows: %q %q", id, line, help)
			}
			continue
		}
		for where, text := range map[string]string{"llms.txt": line, "help": help} {
			ways := fromText(text)
			if f.Sends != nil && len(ways) != 2 || f.Sends == nil && f.FalseForm != "" && len(ways) != 1 {
				t.Errorf("%s: %s does not say how each value is given: %q", id, where, text)
			}
			for _, at := range ways {
				check(where, at, false)
			}
			if tc.s.name == "invert" && !strings.Contains(text, "the opposite of "+arg+":") {
				t.Errorf("%s: %s does not say the flag is the opposite of %s: %q", id, where, arg, text)
			}
			if f.Kind == commandspec.ArgBool && !f.Secret && where == "llms.txt" && !strings.Contains(text, "bool") {
				t.Errorf("%s: llms.txt does not call the switch bool: %q", id, text)
			}
			if f.Default != nil && !f.Secret && !strings.Contains(text, "default "+shownDefault(f.Default, f.Kind)) {
				t.Errorf("%s: %s does not show the default %v: %q", id, where, f.Default, text)
			}
			if f.ArgDefault != nil && !strings.Contains(text, shownDefault(f.ArgDefault, "")+" when left out") {
				t.Errorf("%s: %s does not show what is sent without the flag, %v: %q", id, where, f.ArgDefault, text)
			}
		}
		// What is sent, or applied by the server, with nothing given.
		if tc.object || f.Required || f.Secret {
			continue
		}
		want := any(nil)
		if tc.null == "default" {
			want = tc.k.defValue
		}
		if got, ok := sent(attempt{}); ok {
			want = got
		}
		says := f.Default
		if b, ok := says.(bool); ok && f.Sends != nil {
			says = f.Sends[fmt.Sprint(b)]
		}
		if f.ArgDefault != nil {
			says = f.ArgDefault
		}
		if want != nil {
			defaults++
		}
		if !reflect.DeepEqual(says, want) {
			t.Errorf("%s: describe says %#v without the flag; it means %#v", id, says, want)
		}
	}
	if mapped := kindIn("string", "boolean", "booleanoff", "enum")(k); mapped != (switches > 0) || defaults == 0 {
		t.Fatalf("walked %d mapped switches and %d defaults", switches, defaults)
	}
}

// shownDefault is a default as help and llms.txt print it.
func shownDefault(v any, kind string) string {
	if s, ok := v.(string); ok && kind != commandspec.ArgJSON && s != "" && !strings.ContainsAny(s, " \t\n\",;()") {
		return s
	}
	b, _ := json.Marshal(v)
	return string(b)
}
