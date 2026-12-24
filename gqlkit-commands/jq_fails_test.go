package commands

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const jqFailsSDL = `
enum Color { RED BLUE }
interface Thing { id: ID! }
type Owner { title: String! }
type Item implements Thing { id: ID! name: String title: String! b: Int count: Int! ok: Boolean color: Color! owner: Owner! boss: Owner tags: [String!]! }
type Box implements Thing { id: ID! size: Int! label: String! }
type Query { item(id: ID!): Item }
type Mutation { rename(id: ID!, name: String!): Item! put(id: ID!): Thing! undo(id: ID!): Boolean }`

// TestAJQThatAlwaysFailsIsNotSent (blind test 8, J69, J70): a --jq that
// fails over every answer the change can give went out: the change ran, and
// its answer was lost to exit 12. Now it is exit 2, nothing sent, and the
// line says what is wrong; one that works on an answer the schema allows (a
// field that may be null among them) is sent.
func TestAJQThatAlwaysFailsIsNotSent(t *testing.T) {
	t.Parallel()
	refused := map[string]string{ // --jq, and what the line says
		".name | @tvs": "--jq: format not defined", ". | @csv": "@csv does not take an object", ".name | @csv": "@csv does not take text", ".name | @tsv": "@tsv does not take text", ".owner | @sh": "@sh does not take an object",
		`.name - "a"`: "do not go together with -", "-.name": "text cannot be negated", "1/0": "divides by zero", ".count % 0": "divides by zero", `.count + "a"`: "do not go together with +", ".owner * .count": "do not go together with *",
		".name | todate": "todate does not take text", ".title | nth(1; 2; 3)": "function not defined", ".count | nth(0)": "nth does not take a number", ".tags | getpath(1)": "getpath does not take its argument (a number)",
		".name | contains(1)": "contains does not take", "[range(\"a\")]": "range does not take its argument (text)", ".color | floor": "floor does not take text", ".ok | keys": "keys does not take a boolean", ".owner | implode": "implode does not take an object", ".count | sub(\"a\"; \"b\"; \"g\")": "sub does not take a number",
		".count | .[0]": "it reads an item of a number", ".title | .[\"a\"]": "it reads a field of text", ".tags | .[\"a\"]": "it reads a field of a list", ".tags[] | keys": "keys does not take text",
		`.name | test("(")`: "the pattern of test is not a regular expression: missing closing )", `.name | match("a"; "z")`: "the flags of match are not of g, i and m", `.name | sub("["; "x")`: "the pattern of sub is not a regular expression: missing closing ]",
		`.name | splits(1)`: "the pattern of splits is a number, not text", `.name | split("a"; 1)`: "the flags of split are a number, not text", `.name | ltrimstr(1)`: "ltrimstr does not take its argument (a number)", `.name | split(1)`: "split does not take its argument (a number)",
		`select(.ok) | .name | test("*")`: "the pattern of test is not a regular expression: missing argument to repetition operator", `del("name")`: "del takes a path, such as .name, not a value",
	}
	sent := []string{ // some answer of the types prints
		".b | length", ".ok | length", ".name | length", ".b + \"x\"", ".name + 1", ".b | tostring", ".name | tojson | @base64", ".count | @json", ".count | @sh", ".tags | @csv", "[.id, .name, .b] | @tsv", ".id | tonumber", "-(.id | tonumber)", "-.b",
		".name | has(\"a\")", ".boss | length", ".boss | has(\"title\")", ".boss.title | length", ".boss.title | has(\"a\")", ".title | fromdate", ".title | tonumber | todate", ".title | .[0:1]", ".name | .[0]", ".tags | nth(0)", ".tags | first | length", ".tags | contains([\"a\"])", ".title | contains(\"a\")", ".tags - [\"a\"]", ".b | not",
		`.name | test("(") ? // 1`, `try (.name | test("(")) catch "none"`, ".name | sub(\"(?<x>a)\"; .x + \"b\")", `if .ok then .name else null end | length`, `if .b == null then "none" else (.b | todate) end`,
	}
	list := genListWith(t, jqFailsSDL, commandgen.Config{})
	run := func(jq string, args ...string) (result, int) {
		e := newEnv(t, list)
		e.sendErrFor = func(Request) error { return Exit(70, "sent", "it was sent") }
		r := e.run("", append(args, "--jq", jq)...)
		return r, r.code
	}
	for jq, says := range refused {
		r, code := run(jq, "rename", "--id", "i1", "--name", "x")
		if code != commandspec.ExitUsage || r.stdout != "" || !strings.Contains(r.stderr, says) {
			t.Errorf("--jq %s: exit %d %s%s; want exit 2 that says %q", jq, code, r.stdout, r.stderr, says)
		}
	}
	for _, jq := range sent {
		if r, code := run(strings.ReplaceAll(jq, ") ? //", ")? //"), "rename", "--id", "i1", "--name", "x"); code != 70 {
			t.Errorf("--jq %s: exit %d %s; want it sent", jq, code, r.stderr)
		}
	}
	// A field of one of the types an interface may be is null for the others,
	// one a variable decides may be left out, and a root may be null.
	for _, jq := range []string{".id | length", ". | length"} {
		if r, code := run(jq, "undo", "--id", "i1"); jq == ". | length" && code != 70 || jq != ". | length" && code != 2 {
			t.Errorf("undo --jq %s: exit %d %s", jq, code, r.stderr)
		}
	}
	for doc, jqs := range map[string]map[string]int{
		`mutation($id: ID!) { put(id: $id) { id ... on Box { size } } }`:                                      {".size | length": 70, ".size | has(\"a\")": 70, ".size | keys": 2, ".id | keys": 2},
		`mutation($id: ID!) { put(id: $id) { ...F } } fragment F on Thing { id }`:                             {".id | length": 70, ".id | has(\"a\")": 2},
		`mutation($id: ID!) { put(id: $id) { id @include(if: true) n: id @skip(if: false) } }`:                {".n | has(\"a\")": 2},
		`mutation($id: ID!, $x: Boolean = true) { put(id: $id) { id n: id @include(if: $x) } }`:               {".n | has(\"a\")": 70, ".n | keys": 2, ".id | has(\"a\")": 2},
		`mutation($id: ID!) { put(id: $id) { __typename ... on Item { v: title } ... on Box { v: label } } }`: {".v | has(\"a\")": 70, ".__typename | todate": 2},
	} {
		own := genListWith(t, jqFailsSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
			c := m.Field("put")
			c.Document, c.SelectPlaceholder = doc, ""
			return nil
		}))
		for jq, want := range jqs {
			e := newEnv(t, own)
			e.sendErrFor = func(Request) error { return Exit(70, "sent", "it was sent") }
			if r := e.run("", "put", "--id", "i1", "--jq", jq); r.code != want {
				t.Errorf("%s --jq %s: exit %d %s; want %d", doc, jq, r.code, r.stderr, want)
			}
		}
	}
}
