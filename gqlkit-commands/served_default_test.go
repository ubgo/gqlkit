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

// TestADocumentsOwnDefault (blind test 9, K16): the default of an argument in
// the schema or none × in the document (left as generated, another, null,
// none) × of a hook (none, another) × each kind of argument: help, describe
// and llms.txt say the one a run without the flag uses, which the
// confirmation's question shows.
func TestADocumentsOwnDefault(t *testing.T) {
	t.Parallel()
	for _, k := range []struct {
		typ, schema, own, hook string // GraphQL literals
	}{
		{"Int", "3", "9", "5"}, {"Boolean", "true", "false", "false"}, {"Boolean", "false", "true", "true"},
		{"String", `"s"`, `"d"`, `"h"`}, {"ID", `"1"`, `"2"`, `"4"`}, {"Mode", "ASC", "DESC", "DESC"},
		{"[Int!]", "[1,2]", "[7]", "[8,9]"}, {"In", "{a:1}", "{a:2}", "{a:4}"},
	} {
		for _, schema := range []string{"", k.schema} {
			for _, doc := range []string{"as generated", "none", "null", k.own} {
				for _, hookDefault := range []string{"", k.hook} {
					at := fmt.Sprintf("%s: schema %q, document %s, hook %q", k.typ, schema, doc, hookDefault)
					def := func(s string) string {
						if s == "" || s == "none" {
							return ""
						}
						return " = " + s
					}
					list := genListWith(t, fmt.Sprintf("enum Mode { ASC DESC } input In { a: Int b: Int } type Query { ok: ID } type Mutation { rm(x: %s%s): ID }", k.typ, def(schema)), commandgen.Config{}, hook(func(m *commandgen.Model) error {
						m.App.Name = "acme"
						c := m.Field("rm")
						c.Confirm = &commandspec.Confirm{Message: "x is {x}?"}
						if doc != "as generated" {
							c.Document = fmt.Sprintf("mutation Rm($x: %s%s) { rm(x: $x) }", k.typ, def(doc))
						}
						if hookDefault != "" {
							wholeArg(c).Default = literalValue(t, hookDefault)
						}
						return nil
					}))
					used := schema
					switch {
					case hookDefault != "":
						used = hookDefault
					case doc == "null":
						used = ""
					case doc == k.own:
						used = doc
					}
					question := "none"
					var want any
					if used != "" {
						want = literalValue(t, used)
						question = strings.Trim(used, `"`)
					}
					e := newEnv(t, list)
					var dry struct{ Request, Confirm any }
					if err := json.Unmarshal([]byte(e.run("", "rm", "--dry-run").stdout), &dry); err != nil {
						t.Fatal(err)
					}
					if asks := fmt.Sprint(dry.Confirm); k.typ != "In" && k.typ[0] != '[' && !strings.Contains(asks, question) {
						t.Errorf("%s: the run asks %q, want %s", at, asks, question)
					}
					var d struct {
						Command struct {
							Flags []struct {
								Flag        string
								Default     any
								DefaultWhen any
							}
						}
					}
					if err := json.Unmarshal([]byte(e.run("", "describe", "--json", "rm").stdout), &d); err != nil {
						t.Fatal(err)
					}
					// The object's own flag, then those of its fields.
					for _, f := range d.Command.Flags {
						is := want
						if obj, isObject := want.(map[string]any); isObject && f.Flag == "a" {
							is = obj["a"]
						} else if f.Flag == "b" {
							is = nil
						}
						if anyJSON(f.Default) != anyJSON(is) {
							t.Errorf("%s: describe says default %s of --%s, a run uses %s", at, anyJSON(f.Default), f.Flag, anyJSON(is))
						}
					}
					help := e.run("", "rm", "--help").stdout
					section := llmsSection(e.run("", "describe", "--llms").stdout, "acme", "rm")
					for page, text := range map[string]string{"help": help, "llms.txt": section} {
						if says := strings.Contains(text, "default"); says != (want != nil) {
							t.Errorf("%s: %s says a default: %v, a run uses %s\n%s", at, page, says, anyJSON(want), text)
						}
						if scalar := k.typ != "In" && k.typ[0] != '['; scalar && want != nil && !strings.Contains(text, "default "+fmt.Sprint(want)) && !strings.Contains(text, "default "+anyJSON(want)) {
							t.Errorf("%s: %s does not say %v\n%s", at, page, want, text)
						}
					}
				}
			}
		}
	}
}

// TestADocumentsOwnDefaultByHand is the same for a list made by hand, whose
// Default is what its author copied from the schema: the document decides.
func TestADocumentsOwnDefaultByHand(t *testing.T) {
	t.Parallel()
	for own, want := range map[string]string{" = 9": "9", " = null": "", "": "3"} {
		l := decodeList(t, genListWith(t, `type Query { ok(n: Int = 3): ID }`, commandgen.Config{}, hook(func(m *commandgen.Model) error { m.App.Name = "acme"; return nil })))
		c := l.Commands[0]
		c.Document = "query ok($n: Int" + own + ") { ok(n: $n) }"
		list, err := json.Marshal(l)
		if err != nil {
			t.Fatal(err)
		}
		e := newEnv(t, list)
		for _, args := range [][]string{append(strings.Fields(c.Name), "--help"), {"describe", "--llms"}} {
			text := e.run("", args...).stdout
			if args[0] == "describe" {
				text = llmsSection(text, "acme", c.Name)
			}
			_, says, _ := strings.Cut(text, "default ")
			if got := strings.TrimSpace(says[:min(len(says), 1)]); got != want && !(want == "" && !strings.Contains(text, "default 3")) {
				t.Errorf("document%s: %v says default %q, a run uses %q\n%s", own, args, got, want, text)
			}
		}
	}
}

// anyJSON is a value as JSON.
func anyJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// literalValue is a GraphQL literal as plain JSON holds it.
func literalValue(t *testing.T, s string) any {
	t.Helper()
	var v any
	s = strings.NewReplacer("{a:", `{"a":`, "ASC", `"ASC"`, "DESC", `"DESC"`).Replace(s)
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatalf("%s: %v", s, err)
	}
	return v
}

// TestNoDefaultIsNotSent (blind test 9, K17): SendDefault on every argument
// sends the defaults there are; null, which clears a field, is none. The same
// in a list made by hand, and for a nil that has a type.
func TestNoDefaultIsNotSent(t *testing.T) {
	t.Parallel()
	const sdl = `scalar JSON input I { y: String z: Int sub: Sub } input Sub { q: ID } type Query { ok: ID }
type Mutation { set(n: Int = 3, s: String, l: [String!], b: Boolean, j: JSON, i: I): ID }`
	for name, none := range map[string]any{"nil": nil, "raw null": json.RawMessage("null"), "typed nil": (*int)(nil), "nil map": map[string]any(nil)} {
		list := genListWith(t, sdl, commandgen.Config{}, hook(func(m *commandgen.Model) error {
			for _, a := range m.Field("set").Args {
				if a.SendDefault = true; a.Default == nil {
					a.Default = none
				}
			}
			return nil
		}))
		checkBareSet(t, name, list)
	}
	byHand := decodeList(t, genListWith(t, sdl, commandgen.Config{}))
	for _, c := range byHand.Commands {
		for _, a := range c.Args {
			a.SendDefault = true
		}
	}
	list, err := json.Marshal(byHand)
	if err != nil {
		t.Fatal(err)
	}
	checkBareSet(t, "a list made by hand", list)
}

func checkBareSet(t *testing.T, at string, list []byte) {
	t.Helper()
	for _, a := range decodeList(t, list).Commands[slices.IndexFunc(decodeList(t, list).Commands, func(c *commandspec.Command) bool { return c.Field == "set" })].Args {
		if at != "a list made by hand" && a.SendDefault && a.Default == nil {
			t.Errorf("%s: the list says that %s sends a default it has not", at, a.Name)
		}
	}
	e := newEnv(t, list)
	e.fake.on("set", `"ok"`)
	r := e.run("", "set")
	if r.code != 0 {
		t.Fatalf("%s: exit %d: %s", at, r.code, r.stderr)
	}
	if got, _ := lastSent(t, e, r, false); sentJSON(got) != `{"n":3}` {
		t.Errorf("%s: sent %s, want the default of n alone", at, sentJSON(got))
	}
}

// TestRequiredTakenOff (blind test 9, K18): a hook takes Required off a
// non-null argument × each kind of argument × the generated document or the
// author's × what else gives it: where nothing does, generation says so, and
// where it passes no bare run is the server's error.
func TestRequiredTakenOff(t *testing.T) {
	t.Parallel()
	for _, typ := range []string{"Int!", "ID!", "Mode!", "[ID!]!", "In!", "[In!]!"} {
		for _, own := range []bool{false, true} {
			for _, gives := range []string{"", "default", "document", "value"} {
				if gives == "document" && !own {
					continue
				}
				at := fmt.Sprintf("%s, own document %v, given by %q", typ, own, gives)
				def := map[string]any{"Int!": 1, "ID!": "i", "Mode!": "ASC", "[ID!]!": []any{"i"}, "In!": map[string]any{"a": 1}, "[In!]!": []any{map[string]any{"a": 1}}}[typ]
				literal := map[string]string{"Int!": "1", "ID!": `"i"`, "Mode!": "ASC", "[ID!]!": `["i"]`, "In!": "{a:1}", "[In!]!": "[{a:1}]"}[typ]
				sdl := "enum Mode { ASC DESC } input In { a: Int } type Query { ok: ID } type Mutation { set(x: " + typ + "): ID }"
				opt := hook(func(m *commandgen.Model) error {
					c := m.Field("set")
					a := wholeArg(c)
					a.Required = false
					if own {
						c.Document = "mutation ($x: " + typ + ") { set(x: $x) }"
					}
					switch gives {
					case "default":
						a.Default, a.SendDefault = def, true
					case "document":
						c.Document = "mutation ($x: " + typ + " = " + literal + ") { set(x: $x) }"
					case "value":
						m.Values = map[string]*commandspec.Value{"v": {Default: commandspec.Ptr(anyJSON(def))}}
						if s, isText := def.(string); isText {
							m.Values["v"].Default = &s
						} else if typ == "[ID!]!" {
							m.Values["v"].Default = commandspec.Ptr("i")
						}
						a.Source = &commandspec.ArgSource{Value: "v"}
					}
					return nil
				})
				_, err := buildWith(t, sdl, commandgen.Config{}, opt)
				if gives == "" {
					if err == nil || !strings.Contains(err.Error(), "set the argument's Required: the API takes no call without it") {
						t.Errorf("%s: %v, want an error that names Required", at, err)
					}
					continue
				}
				if err != nil {
					t.Errorf("%s: %v", at, err)
					continue
				}
				e := newEnv(t, genListWith(t, sdl, commandgen.Config{}, opt))
				e.fake.on("set", `"ok"`)
				r := e.run("", "set")
				want := anyJSON(map[string]any{"x": def})
				if gives == "document" {
					want = "{}" // the server has it
				}
				if got, _ := lastSent(t, e, r, false); r.code != 0 || sentJSON(got) != want {
					t.Errorf("%s: exit %d, sent %s, want %s: %s", at, r.code, sentJSON(got), want, r.stderr)
				}
			}
		}
	}
}

// wholeArg is the argument x of a command itself, not a field of it.
func wholeArg(c *commandspec.Command) *commandspec.Arg {
	return c.Args[slices.IndexFunc(c.Args, func(a *commandspec.Arg) bool { return a.Field == "" })]
}
