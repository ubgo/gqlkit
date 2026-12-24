package commandgen

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const neverSDL = `scalar T scalar J scalar X enum Level { LOW MID HIGH } enum Size { S L } enum Tone { mid high }
input Deep { label: String! }
input In { s: String i: Int f: Float b: Boolean e: Level z: Size t: T id: ID j: J x: X l: [String!] o: Deep }
type Query { ping: Boolean }
type Mutation { save(s: String, i: Int, f: Float, b: Boolean, e: Level, z: Size, t: T, id: ID, j: J, x: X, l: [String!], o: Deep, in: In, ins: [In!], must: Boolean!, tone: Tone!): Boolean! }`

// never generates neverSDL with the condition.
func never(t *testing.T, when string) error {
	t.Helper()
	flatten := 0
	_, err := genWith(t, neverSDL, Config{Scalars: map[string]string{"T": commandspec.ArgTime, "J": commandspec.ArgJSON}, InputObjects: InputObjects{Flatten: &flatten}}, Hook(named), Hook(func(m *Model) error {
		m.Field("save").Confirm = &commandspec.Confirm{When: when}
		return nil
	}))
	return err
}

// TestConfirmWhenComparesTwoKinds (blind test 8, J78): `.note == .n`, a text
// and a number, generated and was never true, so the mutation ran unasked; a
// comparison was checked against a literal alone, and only for a value with a
// name. Every kind × every kind × each operator, for an argument, a field, an
// item of a list and what a function gives.
func TestConfirmWhenComparesTwoKinds(t *testing.T) {
	t.Parallel()
	// The kind of each expression; "" is one no reading knows.
	kinds := map[string]string{
		".s": "text", ".e": "text", ".t": "text", ".id": "text", ".i": "number", ".f": "number", ".b": "bool", ".l": "list", ".o": "object", ".j": "", ".x": "",
		".in.s": "text", ".in.i": "number", ".in.b": "bool", ".in.e": "text", ".in.l": "list", ".in.o": "object", ".in.x": "",
		".l[0]": "text", ".l[]": "text", ".ins[0].i": "number", ".ins[].b": "bool", ".in.o.label": "text",
		"(.i | tostring)": "text", "(.l | length)": "number", "(.s | tonumber)": "number", "(.b | not)": "bool", "(.s | test(\"a\"))": "bool", "(.l | join(\",\"))": "text",
		"(.i + 1)": "number", "(.s | ltrimstr(\"a\"))": "text", "([.i])": "list", "(.x | fromjson)": "", "(.s // \"none\")": "text", "(.s // .i)": "",
	}
	for a, ka := range kinds {
		t.Run(a, func(t *testing.T) {
			t.Parallel()
			for b, kb := range kinds {
				if ka != kb && a > b { // one kind: each order is the other's twin
					continue
				}
				for _, op := range []string{"==", "!=", "<", "<=", ">", ">="} {
					when := a + " " + op + " " + b
					err := never(t, when)
					if want := ka != "" && kb != "" && ka != kb; want != (err != nil) || want && !strings.Contains(err.Error(), "command save: Confirm.When "+when) {
						t.Errorf("%s: %v, want refused %v", when, err, want)
					}
				}
			}
		})
	}
}

// TestConfirmWhenThatNeverHolds (J78): a condition that is false or null for
// every value the command can send never asks, and is refused by name; one
// that holds for a single value is not, whatever an enum, a value left out or
// a scalar of no known kind may be. Any argument may be left out here, a
// required one too, and a bare `false` says itself that nothing is asked.
func TestConfirmWhenThatNeverHolds(t *testing.T) {
	t.Parallel()
	const dead, kind = "for every value the command can send", "compare"
	for when, want := range map[string]string{
		// what the report found
		`.s == .i`: kind, `.l | length > "3"`: kind, `.e == .i`: kind, `(.l | length) == "0"`: kind, `.i | tostring == 5`: kind,
		`.b | not == "x"`: kind, `(.s | tonumber) == "5"`: kind, `.e | ascii_downcase == "LOW"`: dead, `.tone | test("MID")`: dead,
		// an enum's and a boolean's values are known
		`.e | test("MID")`: "", `.e | ascii_downcase == "low"`: "", `.tone | ascii_upcase == "MID"`: "", `.e | test("mid"; "i")`: "", `.e | startswith("X")`: dead, `.e | length > 4`: dead, `.e | length > 3`: "",
		`.e == .z`: "no value in common", `.e == .tone`: "no value in common", `.z == .in.z`: "", `.e < .z`: "", `.e | ltrimstr("L") == "OW"`: "", `.e[0:1] == "M"`: "", `.in.e | test("X")`: dead,
		// and, or, not
		`false`: "", `false and .b`: dead, `null`: dead, `true`: "", `.s`: "", `.b`: "", `.b and false`: dead, `.b or false`: "", `false or null`: dead, `(.must | not) and .must`: "", `.must == null`: "", `.b == null`: "", `.i | not`: "", `(.i // 0) | not`: "",
		`.b and (.e | test("X"))`: dead, `.b or (.e | test("X"))`: "", `(.e | test("X")) or (.tone | test("X"))`: dead, `(.tone | test("X")) | not`: "", `.tone | not`: "", `if .b then false else null end`: dead, `if .b then .b else false end`: "",
		// what may be anything
		`.j == .s`: "", `.x | test("MID")`: "", `.x == .i`: "", `.in == null`: "", `.l == []`: "", `[.l[]? | select(. == "a")] | length > 0`: "", `any(.l[]?; . == "a")`: "", `.s == .t`: "", `.id == .s`: "", `.id == .i`: "compared with",
		`now > 0`: "", `.s | . as $x | $x == "a"`: "", `(.id | tonumber) > .i`: "", `[.b, .must] | any`: "", `.in | has("s")`: "", `[2, 1] | sort == [1, 2]`: "", `.e | IN("LOW", "MID")`: "", `[] | .[0]`: dead, `empty`: dead, `.s | error`: "",
	} {
		t.Run(when, func(t *testing.T) {
			t.Parallel()
			err := never(t, when)
			if (want == "") != (err == nil) || err != nil && (!strings.Contains(err.Error(), "command save: Confirm.When "+when+": ") || !strings.Contains(err.Error(), want)) {
				t.Errorf("%s: %v, want %q", when, err, want)
			}
		})
	}
}
