package commandgen

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestALookupReadsWhatItUses (K28 of blind test 9): a value in a lookup's Uses
// that its query, its Pick and its NotFound do not read fails generation by
// name: the flag typed for it would change nothing.
func TestALookupReadsWhatItUses(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ query, pick, notFound, want string }{
		{`{ org(slug: "a") { id } }`, ".org.id", "", "slug is read by nothing"},
		{`{ org(slug: "a") { id } }`, ".org.id", "no org", "slug is read by nothing"},
		{`{ org(slug: "a") { id } }`, `.org.id | select($slugs != "")`, "", "slug"},
		{"query($slug: String) { org(slug: $slug) { id } }", ".org.id", "", ""},
		{`{ org(slug: "a") { id } }`, `.org | select(.id == $slug) | .id`, "", ""},
		{`{ org(slug: "a") { id } }`, ".org.id", "no org {slug}", ""},
	} {
		_, err := gen(t, `type O { id: ID } type Query { org(slug: String): O w(id: ID, org: ID): O }`, Hook(func(m *Model) error {
			m.App.Name = "acme"
			m.Values = map[string]*commandspec.Value{"slug": {Flag: commandspec.Ptr("slug")}}
			m.Arguments = map[string]*commandspec.ListBinding{"org": {Resolve: &commandspec.Resolve{Uses: []string{"slug"}, Query: tc.query, Pick: tc.pick, NotFound: tc.notFound}}}
			m.Field("w").Arg("org").Source = &commandspec.ArgSource{Resolve: "org"}
			return nil
		}))
		got := ""
		if err != nil {
			got = err.Error()
		}
		if tc.want == "" && got != "" || !strings.Contains(got, tc.want) {
			t.Errorf("%s, pick %s, %q: %q, want %q", tc.query, tc.pick, tc.notFound, got, tc.want)
		}
	}
}
