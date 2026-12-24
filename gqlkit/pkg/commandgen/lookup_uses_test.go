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

// TestAValueIsReadOneWay (K22 of blind test 9): a value whose flag names a
// file for one argument of a command and is the text of another is refused,
// naming both; one no person types, and two of one kind, are not.
func TestAValueIsReadOneWay(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		flag         string
		files, other []string
		want         string
	}{
		{"text", []string{"body"}, []string{"title"}, "--text gives body, which reads a file, and title, which does not"},
		{"text", []string{"body", "title"}, nil, ""},
		{"text", nil, []string{"body", "title"}, ""},
		{"", []string{"body"}, []string{"title"}, ""},
	} {
		_, err := gen(t, `type Query { w(id: ID, body: String, title: String): ID }`, Hook(func(m *Model) error {
			m.App.Name = "acme"
			m.Values = map[string]*commandspec.Value{"text": {Flag: commandspec.Ptr(tc.flag)}}
			for _, name := range append(tc.files, tc.other...) {
				if err := m.Fill(m.Field("w"), name, "text"); err != nil {
					return err
				}
			}
			for _, name := range tc.files {
				m.Field("w").Arg(name).File = true
			}
			return nil
		}))
		got := ""
		if err != nil {
			got = err.Error()
		}
		if tc.want == "" && got != "" || !strings.Contains(got, tc.want) {
			t.Errorf("%+v: %q", tc, got)
		}
	}
}
