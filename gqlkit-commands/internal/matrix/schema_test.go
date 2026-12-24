package matrix

import (
	"fmt"
	"strings"
)

// kind is one type of the argument under test. Its values are JSON text, so
// that the model needs no type of the library.
type kind struct {
	name, typ string
	// fixed is what Set and Default hold, filled what the app's function
	// gives, typed what a person's word means and inJSON what they write in the
	// JSON of the object.
	fixed, filled, typed, inJSON string
	// word is what a person types; "" is a switch.
	word string
	// schema is the schema's own default, "" for none.
	schema string
	// choices are what Choices allows; nil where the type takes none.
	choices []string
	// emptyWord says that an empty text is a value.
	emptyWord bool
}

func (k kind) required() bool { return strings.HasSuffix(k.typ, "!") }

func (k kind) is(typ string) bool {
	base, _, _ := strings.Cut(k.typ, " ")
	return strings.TrimSuffix(base, "!") == typ
}

var texts, levels = []string{"sv", "tv"}, []string{"PUBLIC", "PRIVATE"}

var kinds = []kind{
	{name: "s", typ: "String", fixed: `"sv"`, filled: `"FILL"`, typed: `"tv"`, inJSON: `"tv"`, word: "tv", choices: texts, emptyWord: true},
	{name: "sr", typ: "String!", fixed: `"sv"`, filled: `"FILL"`, typed: `"tv"`, inJSON: `"tv"`, word: "tv", choices: texts, emptyWord: true},
	{name: "sd", typ: `String = "sdl"`, fixed: `"sv"`, filled: `"FILL"`, typed: `"tv"`, inJSON: `"tv"`, word: "tv", schema: `"sdl"`, choices: texts, emptyWord: true},
	{name: "i", typ: "Int", fixed: `5`, filled: `42`, typed: `7`, inJSON: `7`, word: "7"},
	{name: "ir", typ: "Int!", fixed: `5`, filled: `42`, typed: `7`, inJSON: `7`, word: "7"},
	{name: "f", typ: "Float", fixed: `1.5`, filled: `4.25`, typed: `2.50`, inJSON: `2.50`, word: "2.50"},
	{name: "e", typ: "Level", fixed: `"PUBLIC"`, filled: `"TEAM"`, typed: `"PRIVATE"`, inJSON: `"PRIVATE"`, word: "private", choices: levels},
	{name: "er", typ: "Level!", fixed: `"PUBLIC"`, filled: `"TEAM"`, typed: `"PRIVATE"`, inJSON: `"PRIVATE"`, word: "private", choices: levels},
	{name: "ed", typ: "Level = TEAM", fixed: `"PUBLIC"`, filled: `"PUBLIC"`, typed: `"PRIVATE"`, inJSON: `"PRIVATE"`, word: "private", schema: `"TEAM"`, choices: levels},
	{name: "b", typ: "Boolean", fixed: `true`, filled: `true`, typed: `true`, inJSON: `false`},
	{name: "br", typ: "Boolean!", fixed: `true`, filled: `true`, typed: `true`, inJSON: `false`},
	{name: "bd", typ: "Boolean = true", fixed: `false`, filled: `false`, typed: `true`, inJSON: `false`, schema: `true`},
	{name: "l", typ: "[String!]", fixed: `["sv"]`, filled: `["FILL"]`, typed: `["tv"]`, inJSON: `["tv"]`, word: "tv", choices: texts, emptyWord: true},
	{name: "lr", typ: "[String!]!", fixed: `["sv"]`, filled: `["FILL"]`, typed: `["tv"]`, inJSON: `["tv"]`, word: "tv", choices: texts, emptyWord: true},
	{name: "le", typ: "[Level!]", fixed: `["PUBLIC"]`, filled: `["TEAM"]`, typed: `["PRIVATE"]`, inJSON: `["PRIVATE"]`, word: "private", choices: levels},
	{name: "t", typ: "DateTime", fixed: `"2026-01-01T00:00:00Z"`, filled: `"2020-01-01T00:00:00Z"`, typed: `"2026-02-02T00:00:00Z"`, inJSON: `"2026-02-02T00:00:00Z"`, word: "2026-02-02"},
	{name: "j", typ: "JSON", fixed: `{"a":1}`, filled: `"FILL"`, typed: `{"b":2}`, inJSON: `{"b":2}`, word: `{"b":2}`},
	{name: "o", typ: "Opaque", fixed: `"sv"`, filled: `"FILL"`, typed: `"tv"`, inJSON: `"tv"`, word: "tv"},
	// A scalar read as text is a Go type of its own.
	{name: "z", typ: "Zip", fixed: `"sv"`, filled: `"FILL"`, typed: `"tv"`, inJSON: `"tv"`, word: "tv", choices: texts, emptyWord: true},
	{name: "id", typ: "ID!", fixed: `"sv"`, filled: `"FILL"`, typed: `"tv"`, inJSON: `"tv"`, word: "tv"},
	{name: "p", typ: "[Part!]", fixed: `[{"code":"HIDDEN","name":"sv"}]`, filled: `[{"name":"FILL"}]`, typed: `[{"name":"tv"}]`, inJSON: `[{"name":"tv"}]`, word: `{"name":"tv"}`},
}

// impossible is a text that is no value of the type, though its Go type holds
// it; "" where every text is one.
func (k kind) impossible() string {
	switch {
	case k.name == "le":
		return `["PUBLIC","NOWHERE"]`
	case k.is("Level"):
		return `"NOWHERE"`
	case k.is("DateTime"):
		return `"next week"`
	}
	return ""
}

// outside is a value of the type, as JSON, that is none of the choices.
func (k kind) outside() string {
	v := `"neither"`
	if k.is("Level") {
		v = `"TEAM"`
	}
	if strings.HasPrefix(k.typ, "[") {
		return "[" + v + "]"
	}
	return v
}

// place is where the argument stands.
type place struct {
	name string
	// path is the argument's, outer the type of the object x.
	path string
}

var places = []place{{"top", "v"}, {"in", "x.v"}, {"ind", "x.v"}, {"inr", "x.v"}, {"deep", "x.d.v"}, {"deepr", "x.d.v"}}

func (p place) deep() bool     { return strings.HasPrefix(p.name, "deep") }
func (p place) object() bool   { return p.name != "top" }
func (p place) required() bool { return p.name == "inr" || p.name == "deepr" }

// switchesOn is whether an object the app makes brings a default nobody asked
// for: the schema's of the field n.
func (p place) switchesOn() bool { return p.name == "ind" }

// near is the default of n beside the argument: a question shows it exactly when
// the object is sent. In the place "in" n has none, so that the app may make
// the object.
func (p place) near() string {
	if p.name == "in" {
		return ""
	}
	return "3"
}

const scalars = `
scalar DateTime
scalar JSON
scalar Opaque
scalar Zip
enum Level { PUBLIC PRIVATE TEAM }
input Part { code: String name: String! }
type Query { q: Int }
`

func field(k kind, p place) string { return p.name + "_" + k.name }

// sdl is the schema of some kinds at some places; mark takes the type Part.
func sdl(ks []kind, ps []place) string {
	var ops, in strings.Builder
	for _, k := range ks {
		for _, p := range ps {
			switch bang := map[bool]string{true: "!"}[p.required()]; {
			case !p.object():
				fmt.Fprintf(&ops, "%s(v: %s, k: String): Boolean!\n", field(k, p), k.typ)
			case p.deep():
				fmt.Fprintf(&ops, "%s(x: Deep_%s%s, k: String): Boolean!\n", field(k, p), k.name, bang)
			case p.near() == "":
				fmt.Fprintf(&ops, "%s(x: Free_%s, k: String): Boolean!\n", field(k, p), k.name)
			default:
				fmt.Fprintf(&ops, "%s(x: In_%s%s, k: String): Boolean!\n", field(k, p), k.name, bang)
			}
		}
		fmt.Fprintf(&in, "input Free_%s { v: %s, n: Int }\ninput In_%s { v: %s, n: Int = 3 }\ninput Deep_%s { d: In_%s, m: Int }\n", k.name, k.typ, k.name, k.typ, k.name, k.name)
	}
	return scalars + "type Mutation {\n" + ops.String() + "mark(p: [Part!]): Boolean!\n}\n" + in.String()
}
