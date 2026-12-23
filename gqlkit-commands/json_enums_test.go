package commands

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// jsonEnumSDL has an enum at every place a flag's JSON can hold one: a
// field, a list of them, in an object, a required one, a list of objects,
// a type used twice, a type that holds itself, a list argument, a list of
// lists, two arguments that share a type, one a flag names, one with a
// default, one with more values than a note names.
var jsonEnumSDL = `scalar Stamp
enum Color { RED BLUE } enum Tone { WARM COLD } enum Cut { ROUND FLAT } enum Join { AND OR }
enum Many { ` + strings.Join(manyValues(), " ") + ` }
input Style { color: Color! = RED tones: [Tone!] trim: Trim at: Stamp size: Int! }
input Trim { cut: Cut! many: Many }
input Where { join: Join any: [Where!] style: Style }
input New { name: String! style: Style! other: Style lines: [Trim!]! where: Where grid: [[Color!]!] }
type W { id: ID! }
type Query { widgets(where: Where, tone: Tone): [W!]! gadgets(style: [Style!]!, cut: [[Trim!]!]): [W!]! plains(where: String): [W!]! }
type Mutation { createWidget(input: New!, also: Trim): W updateWidget(input: New!, color: Color): W }`

func manyValues() []string {
	var out []string
	for i := range commandspec.MaxChoicesShown + 3 {
		out = append(out, fmt.Sprintf("MANY_%d", i))
	}
	return out
}

// describedInputs is what describe --json says of input types.
type describedInputs struct {
	Inputs     map[string]map[string]string
	InputsMore int
	Enums      map[string][]string
	Command    struct {
		Flags []struct{ Flag, Arg, Type, Kind string }
	}
}

// valueFrom builds a value of a type from describe's inputs and enums
// alone, every field given, an object inside itself left out.
func (d describedInputs) valueFrom(t *testing.T, text string, within ...string) any {
	t.Helper()
	typ, _, _ := strings.Cut(text, " ")
	typ = strings.TrimSuffix(typ, "!")
	if inner, ok := strings.CutPrefix(typ, "["); ok {
		return []any{d.valueFrom(t, strings.TrimSuffix(inner, "]"), within...)}
	}
	if fields := d.Inputs[typ]; fields != nil {
		o := map[string]any{}
		for f, ft := range fields {
			if !slices.Contains(within, commandspec.NamedType(strings.Fields(ft)[0])) {
				o[f] = d.valueFrom(t, ft, append(within, typ)...)
			}
		}
		return o
	}
	if values := d.Enums[typ]; len(values) > 0 {
		return values[len(values)-1]
	}
	switch {
	case strings.Contains(text, "(time)"):
		return "2026-01-02T03:04:05Z"
	case typ == "Int":
		return 7
	case typ == "String":
		return "alice"
	}
	t.Fatalf("describe does not say what a value of %q is", text)
	return nil
}

// TestEnumsInsideJSONAreTold (blind test 7, I21 follow-up): the values of
// an enum field that no flag gives are told by help, describe --json and
// llms.txt, on the command and on the bare group that runs it, however
// the input objects are flattened, and each enum's values once a command.
// What describe says is enough to write the JSON: a dry run takes it.
func TestEnumsInsideJSONAreTold(t *testing.T) {
	t.Parallel()
	enums := map[string]string{"Color": "RED|BLUE", "Tone": "WARM|COLD", "Cut": "ROUND|FLAT", "Join": "AND|OR", "Many": "MANY_11|... (3 more; shell completion or describe --json lists them all)"}
	for levels := range 3 {
		for _, secret := range []bool{false, true} {
			list := genListWith(t, jsonEnumSDL, commandgen.Config{Scalars: map[string]string{"Stamp": commandspec.ArgTime},
				InputObjects: commandgen.InputObjects{Flatten: &levels}, Naming: commandgen.Naming{Command: commandgen.GroupVerb()}},
				commandgen.Hook(func(m *commandgen.Model) error {
					m.App.Name = "acme"
					if secret {
						m.Field("createWidget").Whole("also").Secret = true
					}
					return nil
				}))
			e := newEnv(t, list)
			page := e.run("", "describe", "--llms").stdout
			// The enums each command's JSON holds.
			for path, want := range map[string][]string{
				"widget list": {"Color", "Tone", "Cut", "Many", "Join"}, "widget": {"Color", "Tone", "Cut", "Many", "Join"},
				"gadget list": {"Color", "Tone", "Cut", "Many"}, "widget create": {"Color", "Tone", "Cut", "Many", "Join"},
				"widget update": {"Color", "Tone", "Cut", "Many", "Join"}, "plain list": nil,
			} {
				words := strings.Fields(path)
				where := fmt.Sprintf("flatten %d, secret %v: %s", levels, secret, path)
				pages := map[string]string{"--help": e.run("", append(slices.Clone(words), "--help")...).stdout, "help": e.run("", append([]string{"help"}, words...)...).stdout}
				if len(words) > 1 {
					pages["llms.txt"] = llmsSection(page, "acme", path)
				}
				for name, text := range pages {
					for enum, values := range enums {
						n := strings.Count(text, values)
						if inside := slices.Contains(want, enum); inside != (n > 0) || levels == 0 && n > 1 || strings.Contains(text, enum+" at ") && !inside {
							t.Errorf("%s: %s names %s %d times:\n%s", where, name, values, n, text)
						}
					}
					for _, line := range strings.Split(text, "\n") {
						_, notes, _ := strings.Cut(line, " at ")
						if _, to, ok := strings.Cut(notes, ": as --"); ok {
							to = strings.FieldsFunc(to, func(r rune) bool { return strings.ContainsRune(";,) ", r) })[0]
							if l := lineWith(text, "--"+to+" ") + lineWith(text, "--"+to+"`"); !strings.Contains(l, "one of ") {
								t.Errorf("%s: %s points to --%s, which names no values: %s", where, name, to, line)
							}
						}
					}
				}
				r := e.run("", append([]string{"describe", "--json"}, words...)...)
				var d describedInputs
				if err := json.Unmarshal([]byte(r.stdout), &d); err != nil {
					t.Fatalf("%s: %v", where, err)
				}
				var got []string
				for enum := range d.Enums {
					got = append(got, enum)
				}
				if !sameSet(got, want) || len(want) > 0 && len(d.Enums["Many"]) != len(manyValues()) {
					t.Errorf("%s: describe gives the enums %v, want %v", where, d.Enums, want)
				}
				args := slices.Clone(words)
				for _, f := range d.Command.Flags {
					if d.Inputs[commandspec.NamedType(f.Type)] == nil || strings.Contains(f.Arg, ".") || strings.HasSuffix(f.Flag, "-stdin") {
						continue
					}
					v := d.valueFrom(t, f.Type)
					items := []any{v}
					if strings.HasPrefix(f.Type, "[") {
						items = v.([]any)
					}
					for _, v := range items {
						b, _ := json.Marshal(v)
						args = append(args, "--"+f.Flag, string(b))
					}
				}
				if len(args) == len(words) && len(want) > 0 {
					t.Errorf("%s: describe names no JSON flag", where)
				}
				if r := e.run("", append(args, "--dry-run")...); r.code != 0 {
					t.Errorf("%s: %v: exit %d: %s", where, args, r.code, r.stderr)
				}
			}
		}
	}
}

// Many enums, places and types are counted, not all named; describe of
// every command has them all.
func TestEnumsInsideJSONAreCapped(t *testing.T) {
	t.Parallel()
	var sdl, fields strings.Builder
	for i := range 60 {
		fmt.Fprintf(&sdl, "enum E%d { A%d }\ninput I%d { a: E%d b: E%d c: E%d d: E%d e: E%d }\n", i, i, i, i, i, i, i, i)
		fmt.Fprintf(&fields, " i%d: I%d", i, i)
	}
	fmt.Fprintf(&sdl, "input All {%s }\ntype W { id: ID! }\ntype Query { widgets(where: All): [W!]! }", fields.String())
	e := newEnv(t, genListWith(t, sdl.String(), commandgen.Config{InputObjects: commandgen.InputObjects{Flatten: commandspec.Ptr(0)}, Naming: commandgen.Naming{Command: commandgen.GroupVerb()}}, hook(func(m *commandgen.Model) error { m.App.Name = "acme"; return nil })))
	line := lineWith(e.run("", "widget", "list", "--help").stdout, "--where-json ")
	for _, want := range []string{"E0 at i0.a, i0.b, i0.c and 2 more: one of A0;", "; 52 more enums; describe --json lists them all)"} {
		if !strings.Contains(line, want) {
			t.Errorf("help lacks %q: %s", want, line)
		}
	}
	var one, all describedInputs
	for d, args := range map[*describedInputs][]string{&one: {"describe", "--json", "widget", "list"}, &all: {"describe", "--json"}} {
		if err := json.Unmarshal([]byte(e.run("", args...).stdout), d); err != nil {
			t.Fatal(err)
		}
	}
	if len(one.Inputs) != maxTypesShown || one.InputsMore != 61-maxTypesShown || one.Inputs["All"] == nil {
		t.Errorf("one command: %d types and %d more", len(one.Inputs), one.InputsMore)
	}
	if len(all.Inputs) != 61 || all.InputsMore != 0 || len(all.Enums) != 60 {
		t.Errorf("every command: %d types, %d more, %d enums", len(all.Inputs), all.InputsMore, len(all.Enums))
	}
}
