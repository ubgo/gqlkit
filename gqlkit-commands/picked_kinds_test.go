package commands

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// pickedTypes are the types a lookup may find, each with answers of it.
var pickedTypes = map[string][]string{
	"String":  {`"12"`, `"1.5"`, `"true"`, `"BIG"`, `"small"`, `"plain words"`, `"2026-12-01T00:00:00Z"`, `"{\"a\":1}"`, `""`},
	"Int":     {`12`, `1`, `0`},
	"Float":   {`1.5`, `3`, `1`, `0`},
	"Boolean": {`true`, `false`},
	"ID":      {`"7"`, `"true"`, `"BIG"`, `7`, `"2026-12-01"`, `"{\"a\":1}"`},
	"Size":    {`"BIG"`, `"SMALL"`},
	"Tone":    {`"LOUD"`},
	"Obj":     {`{"a":1}`},
	"Row":     {`["a"]`, `["7"]`, `["2026-12-01"]`, `[]`},
	"Any":     {`"12"`, `12`, `true`, `{"a":1}`, `[1]`},
}

// filledTypes are the types of the arguments filled, each with whether a
// GraphQL server takes a JSON value for it, by the specification.
var filledTypes = map[string]func(v any) bool{
	"String":  func(v any) bool { _, ok := v.(string); return ok },
	"Int":     func(v any) bool { n, ok := v.(float64); return ok && n == float64(int32(n)) },
	"Float":   func(v any) bool { _, ok := v.(float64); return ok },
	"Boolean": func(v any) bool { _, ok := v.(bool); return ok },
	"ID":      func(v any) bool { _, ok := v.(string); return ok },
	"Size":    func(v any) bool { return v == "BIG" || v == "SMALL" },
	"When":    func(v any) bool { s, _ := v.(string); _, err := time.Parse(time.RFC3339, s); return err == nil },
	"Day":     func(v any) bool { s, _ := v.(string); _, err := time.Parse(time.DateOnly, s); return err == nil },
	"Any":     func(any) bool { return true },
	"Other":   func(any) bool { return true },
	"In":      func(v any) bool { _, ok := v.(map[string]any); return ok },
}

// Blind test 8 (J62, J31): what a list lookup found was sent as it came, so a
// String picked for an Int, a Boolean or an enum went out as text and a
// number for a String as a number, which no server takes; a value's
// fallback and a field of an input object were read. Every type picked ×
// every type of argument × a lookup and a fallback × an argument, a field
// and a list: what is sent is of the type, what is not is refused before
// it is sent, and generation refuses exactly the pairs no answer fits.
func TestWhatALookupFindsIsReadAsTheArgument(t *testing.T) {
	t.Parallel()
	for typ, takes := range filledTypes {
		for _, by := range []string{"a lookup", "a fallback"} {
			t.Run(typ+" by "+by, func(t *testing.T) {
				matrix(t)
				t.Parallel()
				for _, place := range []string{"arg", "field", "list"} {
					if typ == "In" && (place == "field" || place == "list" && by == "a fallback") {
						continue // its fields' arguments; and a list of JSON is one text
					}
					// What a run does with an answer is asked of a list whose
					// lookup finds a scalar the generator knows nothing of.
					open, err := pickedList(t, "Any", typ, place, by)
					if err != nil {
						t.Fatal(err)
					}
					for picked, answers := range pickedTypes {
						at := fmt.Sprintf("%s picked for %s%s by %s", picked, place, typ, by)
						fits := false
						for _, answer := range answers {
							if checkPicked(t, open, at, place, by, answer, takes) {
								fits = true
							}
						}
						_, err := pickedList(t, picked, typ, place, by)
						switch {
						case err != nil && !strings.Contains(err.Error(), "Pick"):
							t.Errorf("%s: %v", at, err)
						case err != nil && fits:
							t.Errorf("%s: generation refuses a pair an answer fits: %v", at, err)
						case err == nil && !fits && picked != "Any": // which may hold anything
							t.Errorf("%s: no answer of the type is ever sent, and generation says nothing", at)
						}
					}
				}
			})
		}
	}
}

// pickedList is a list whose command "fill" takes v of type typ (an
// argument, the field of an object or the item of a list) from a field of
// type picked that a lookup or a value's fallback finds.
func pickedList(t *testing.T, picked, typ, place, by string) ([]byte, error) {
	t.Helper()
	var facts strings.Builder
	for p := range pickedTypes {
		of := p
		if p == "Row" {
			of = "[String!]"
		}
		fmt.Fprintf(&facts, " as%s: %s", p, of)
	}
	sdl := "scalar When scalar Day scalar Any scalar Other enum Size { BIG SMALL } enum Tone { LOUD } input In { a: Int } input W { v: " + typ + "! }\n" +
		"type Obj { a: Int } type Facts {" + facts.String() + " } type Query { facts: Facts } type Mutation { fill(" +
		map[string]string{"arg": "v: " + typ + "!", "field": "v: W!", "list": "v: [" + typ + "!]!"}[place] + "): Int }"
	cfg := commandgen.Config{Scalars: map[string]string{"When": commandspec.ArgTime, "Day": commandspec.ArgDate, "Any": commandspec.ArgJSON}}
	res, err := buildWith(t, sdl, cfg, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		c, name := m.Field("fill"), "v"
		if place == "field" {
			name = "v.v"
		}
		if typ == "In" && place == "arg" { // filled whole: none of its fields has a flag
			c.Args = slices.DeleteFunc(c.Args, func(a *commandspec.Arg) bool { return a.Field != "" })
		}
		query, pick := "{ facts { as"+picked+" } }", ".facts.as"+picked
		if picked == "Obj" {
			query = "{ facts { asObj { a } } }"
		}
		if by == "a fallback" {
			m.Values["x"] = &commandspec.Value{Flag: commandspec.Ptr(""), Fallback: &commandspec.Fallback{Query: query, Pick: pick}}
			return m.Fill(c, name, "x")
		}
		if place == "list" {
			pick = "[" + pick + "]"
		}
		a := argOf(c, name)
		a.Source, a.Flag = &commandspec.ArgSource{Resolve: "found"}, ""
		m.Arguments = map[string]*commandspec.ListBinding{"found": {Resolve: &commandspec.Resolve{Query: query, Pick: pick}}}
		return nil
	}))
	if err != nil {
		return nil, err
	}
	return listJSON(t, res.Model.List), nil
}

// checkPicked runs "fill" of a list that picks asAny, with the answer
// there, and reports whether it was sent.
func checkPicked(t *testing.T, list []byte, at, place, by, answer string, takes func(any) bool) bool {
	t.Helper()
	e := newEnv(t, list)
	e.fake.on("facts", `{"asAny":`+answer+`}`)
	e.fake.on("fill", "1")
	r := e.run("", "fill")
	for _, req := range e.fake.requests() {
		v, sent := req.Variables["v"]
		if !sent {
			continue
		}
		if obj, ok := v.(map[string]any); ok && place == "field" {
			v = obj["v"]
		}
		if l, ok := v.([]any); ok && place == "list" && len(l) > 0 {
			v = l[0]
		}
		if !takes(v) {
			t.Errorf("%s: answered %s, sent %#v", at, answer, v)
		}
		if !sameValue(answer, v) {
			t.Errorf("%s: answered %s, sent %#v", at, answer, v)
		}
		return true
	}
	switch {
	case r.code != commandspec.ExitUsage:
		t.Errorf("%s: answered %s, want exit 2 and nothing sent: %d %s", at, answer, r.code, r.stderr)
	case by == "a lookup" && !strings.Contains(r.stderr, "from the lookup found") && !strings.Contains(r.stderr, "an input object"): // which names its place
		t.Errorf("%s: the error does not say where it came from: %s", at, r.stderr)
	case len(answer) > 6 && strings.Contains(r.stderr, strings.Trim(answer, `"`)):
		t.Errorf("%s: the error shows the answer: %s", at, r.stderr)
	}
	return false
}

// sameValue reports whether v, sent for an answer, is its value in the
// argument's type (7 for "7", BIG for "big"). A time, which is
// written anew, a list and an object are not compared.
func sameValue(answer string, v any) bool {
	was, now := strings.Trim(answer, `"`), fmt.Sprint(v)
	if _, isObj := v.(map[string]any); isObj || strings.ContainsAny(was, "-{[") || strings.Contains(now, "-") {
		return true
	}
	return strings.EqualFold(was, now) || v == true && was == "1" || v == false && was == "0"
}
