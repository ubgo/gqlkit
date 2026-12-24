package commandgen

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestEveryHintFitsItsTypes (blind test 8, J73): the hint for an offset or
// a limit of type String gave a line that generation refuses, as every
// schema of the hints' test had page arguments of the usual types. Each
// part of a page, each argument named like a secret, of every type, as an
// argument and in an input object: a line generates, and where there is
// none the paging it names is refused for the reason given.
func TestEveryHintFitsItsTypes(t *testing.T) {
	t.Parallel()
	types := []string{"Int", "Int!", "String", "String!", "ID", "Float", "Boolean", "Big", "Mode", "[Int!]", "[String!]", "[[String!]!]", "In", "[In!]"}
	const own = " type T { id: ID! owner: O } type O { id: ID! } scalar Big enum Mode { A B } input In { token: String n: Int }"
	schemas := map[string]string{}
	add := func(name, args, answer string) {
		schemas[name] = "type Query { x(" + args + "): " + answer + " }" + own
		schemas[name+", in an object"] = "input P { " + args + " } type Query { x(page: P): " + answer + " }" + own
	}
	for _, typ := range types {
		add("offset "+typ, "offset: "+typ+", limit: Int", "[T!]!")
		add("limit "+typ+" beside an offset", "offset: Int, limit: "+typ, "[T!]!")
		add("cursor "+typ, "limit: Int, cursor: "+typ, "C! } type C { items: [T!]! nextCursor: String")
		add("limit "+typ+" beside a cursor", "limit: "+typ+", cursor: String", "C! } type C { items: [T!]! nextCursor: String")
		add("after "+typ, "first: Int, after: "+typ, "R! } type R { nodes: [T!]! pageInfo: I! } type I { hasNextPage: Boolean! endCursor: String")
		add("first "+typ, "first: "+typ+", after: String", "R! } type R { nodes: [T!]! pageInfo: I! } type I { hasNextPage: Boolean! endCursor: String")
		add("token "+typ, "token: "+typ, "T")
		if !strings.Contains(typ, "In") || strings.Contains(typ, "Int") {
			add("next "+typ, "limit: Int, cursor: String", "C! } type C { items: [T!]! nextCursor: "+typ)
			add("end "+typ, "first: Int, after: String", "R! } type R { nodes: [T!]! pageInfo: I! } type I { hasNextPage: Boolean! endCursor: "+typ)
			add("has next "+typ, "first: Int, after: String", "R! } type R { nodes: [T!]! pageInfo: I! } type I { endCursor: String hasNextPage: "+typ)
		}
	}
	lines, refused := 0, 0
	for _, name := range sortedKeys(schemas) {
		res, err := genWith(t, schemas[name], Config{})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, h := range res.Summary.Hints {
			at, line := name+": "+h.Text, hintLine(h)
			if line != "" {
				lines++
				if _, err := genWith(t, schemas[name], Config{}, Hook(hintHook(h.Command, line))); err != nil {
					t.Errorf("%s: %v", at, err)
				}
				continue
			}
			_, why, cannot := strings.Cut(h.Text, "a hook cannot page it as it is: ")
			if h.Kind != HintPaging || !cannot {
				continue
			}
			refused++
			_, style, _ := strings.Cut(h.Text, "looks like ")
			style, _, _ = strings.Cut(style, " paging")
			_, err := genWith(t, schemas[name], Config{}, Hook(func(m *Model) error { return m.Page(m.Field("x"), commandspec.PagingSpec{Style: style}) }))
			if err == nil || !strings.Contains(err.Error(), why) {
				t.Errorf("%s: generation says %v", at, err)
			}
		}
	}
	if lines < 100 || refused < 20 {
		t.Errorf("only %d lines and %d refusals tried", lines, refused)
	}
}

// hintHook does what a hint's line of Go does to a command.
func hintHook(command, line string) func(m *Model) error {
	return func(m *Model) error {
		for _, l := range hintLines {
			if s := l.form.FindStringSubmatch(line); s != nil {
				return l.run(m, m.Command(command), s)
			}
		}
		return fmt.Errorf("a line of no known form: %s", line)
	}
}
