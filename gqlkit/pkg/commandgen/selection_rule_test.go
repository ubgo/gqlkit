package commandgen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const selectionRuleSDL = `
type Chain { id: ID! name: String! next: Chain }
type Owner { name: String! pets: [Pet!]! }
type Pet { name: String! owner: Owner! }
type D { leaf: String! }
type C { name: String! d: D! }
type B { name: String! c: C! }
type A { id: ID! b: B! old: String @deprecated wide(n: Int!): String narrow(n: Int = 1): String }
type Query { chain: Chain! pet: Pet! a: A! }
`

// TestDefaultSelectionFollowsTheDocumentedRule (E15 of blind test 4): the
// default selection is what getting-started.md and output.md say it is:
// every scalar and enum field, object fields down two levels, and no
// object of a type already on the way down (a chain's next, a pet's
// owner's pets), no field that needs an argument and no deprecated one.
// getting-started.md said "object fields two levels deep" only, and an
// agent looked for chain { next { ... } }.
func TestDefaultSelectionFollowsTheDocumentedRule(t *testing.T) {
	t.Parallel()
	res, err := gen(t, selectionRuleSDL, Hook(named))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"chain": "id name",                         // next is a Chain: on the way down
		"pet":   "name owner { name }",             // owner's pets are Pets: on the way down
		"a":     "id b { name c { name } } narrow", // two levels: c's d is the third
	}
	for field, sel := range want {
		c := res.Model.Field(field)
		if c == nil {
			t.Fatalf("no command for %s", field)
		}
		if c.SelectPlaceholder != sel {
			t.Errorf("%s: default selection %q, want %q", field, c.SelectPlaceholder, sel)
		}
	}
	for _, page := range []string{"getting-started.md", "output.md"} {
		b, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "commands", page))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), "no type twice on the way down") {
			t.Errorf("%s does not state the default selection's rule (no type twice on the way down)", page)
		}
	}
}
