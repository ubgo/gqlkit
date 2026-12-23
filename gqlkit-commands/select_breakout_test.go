package commands

import (
	"strings"
	"testing"
)

// D22 (blind test 3): --select was checked by parsing "{ " + it + " }" as
// a document, so `id } mutation { cancel(id: "s9") ` parsed (two
// operations) and was sent with the item's braces closed and a mutation
// after them. --select is one selection set's contents or nothing is
// sent: every breakout (closing braces, a second operation, a fragment
// definition or spread, a comment that hides the document's braces, a
// directive or string trick) is exit 2, and selections that only look
// odd (braces in strings, inline fragments, aliases, arguments,
// directives on a field) still run.
func TestSelectCannotBreakOut(t *testing.T) {
	t.Parallel()
	refused := []string{
		`id } mutation { cancelOrder(id: "o_9") { id } `,
		`id } mutation { cancelOrder(id: "o_9") { id } } query { order(id: "o_1") { id `,
		`id } query Q { me { id } `,
		`id } fragment F on Order { id } `,
		`id } } {`,
		`}{`,
		`id }`,
		`{ id`,
		`id # }`,
		"id\n# } mutation { cancelOrder(id: \"o_9\") { id } }",
		`id } @include(if: true) {`,
		`id } subscription { me { id } `,
		`...F`,
		`customer { ...F }`,
		`id } { me { id } `,
		`id "}" } mutation { x `,
		`id(x: "\"}") } mutation { x `,
		``,
		`   `,
	}
	for _, sel := range refused {
		e := shopEnv(t)
		e.fake.on("order", `{"id":"o_1"}`)
		r := e.run("", "order", "get", "o_1", "--select", sel)
		if r.code != 2 || e.sent != 0 || len(e.fake.requests()) != 0 {
			t.Errorf("--select %q: exit %d, sent %d; want exit 2, nothing sent: %s", sel, r.code, e.sent, r.stderr)
			continue
		}
		if !strings.Contains(r.stderr, "--select is not a GraphQL selection") {
			t.Errorf("--select %q: %s", sel, r.stderr)
		}
	}
	for _, sel := range []string{
		`id`,
		`id number customer { id name }`,
		`n: number`,
		`id status @include(if: true)`,
		`... on Order { id }`,
		`customer { id } total`,
	} {
		e := shopEnv(t)
		e.fake.on("order", `{"id":"o_1"}`)
		r := e.run("", "order", "get", "o_1", "--select", sel)
		reqs := e.fake.requests()
		if r.code != 0 || len(reqs) != 1 || !strings.Contains(reqs[0].Query, "{ "+sel+" }") {
			t.Errorf("--select %q: exit %d, %d requests: %s", sel, r.code, len(reqs), r.stderr)
		}
	}
}

// TestSelectSaysWhy (blind test 7, I26): a refused --select names the
// fault, and never the text, which may be a secret pasted by mistake.
func TestSelectSaysWhy(t *testing.T) {
	t.Parallel()
	for sel, want := range map[string]string{
		`{ number }`:                     string(selectOuter),
		`{number customer { name }}`:     string(selectOuter),
		" \n{ number,\n total } ":        string(selectOuter),
		`{ number`:                       string(selectBraces),
		`number }`:                       string(selectBraces),
		`number } {`:                     string(selectBraces),
		`{ number } { total }`:           string(selectParse),
		`customer { }`:                   string(selectParse),
		`number: `:                       string(selectParse),
		`"number"`:                       string(selectParse),
		`.number`:                        string(selectParse),
		`number # total`:                 string(selectComment),
		`{ number } # total`:             string(selectComment),
		`...number`:                      string(selectFragment),
		`customer { ... on X { ...F } }`: string(selectFragment),
		``:                               string(selectEmpty),
		" \t":                            string(selectEmpty),
		`,`:                              string(selectEmpty),
	} {
		e := shopEnv(t)
		r := e.run("", "order", "get", "o_1", "--select", sel)
		if r.code != 2 || len(e.fake.requests()) != 0 || !strings.Contains(r.stderr, "--select is not a GraphQL selection: "+want+" (text not shown)") {
			t.Errorf("--select %q: exit %d, want %q: %s", sel, r.code, want, r.stderr)
		}
		if strings.Contains(r.stderr, "number") {
			t.Errorf("--select %q is shown: %s", sel, r.stderr)
		}
	}
}
