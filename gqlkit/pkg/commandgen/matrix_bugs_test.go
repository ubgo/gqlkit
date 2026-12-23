package commandgen

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Members of a union that answer one field name with two types (String and
// String! are two) made a document no server accepts.
func TestUnionFieldTypesDiffer(t *testing.T) {
	t.Parallel()
	const sdl = `type A { id: ID! name: String! B_name: Int } type B { id: ID! name: String B_name: Int } type C { id: ID! name: [String] } union U = A | B | C type Query { find: [U!]! }`
	res, err := genWith(t, sdl, Config{})
	if err != nil {
		t.Fatal(err)
	}
	const want = "... on A { id name B_name } ... on B { id B_name_: name B_name } ... on C { id C_name: name }"
	if doc := res.Model.Field("find").Document; !strings.Contains(doc, want) {
		t.Errorf("document %s\nwant %s", doc, want)
	}
}

// A secret of one union member with a condition, and of another without,
// share a path: masked always.
func TestUnionSecretConditions(t *testing.T) {
	t.Parallel()
	const sdl = `type A { value: String secret: Boolean } type B { value: String secret: Boolean } union U = A | B type Query { find: [U!]! }`
	res, err := genWith(t, sdl, Config{}, Hook(func(m *Model) error {
		m.Secrets.Fields, m.Secrets.When = []string{"A.value", "B.value"}, map[string]string{"A.value": "secret"}
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c := res.Model.Field("find"); len(c.SecretPaths) != 1 || len(c.SecretWhen) != 0 {
		t.Errorf("paths %v, conditions %v", c.SecretPaths, c.SecretWhen)
	}
}

// An input argument named with underscores only gave its fields flags that
// start with a hyphen.
func TestUnderscoreInputFlags(t *testing.T) {
	t.Parallel()
	const sdl = `input I { a: Int token: String } type Query { do(_: I, a: Int): Int }`
	res, err := genWith(t, sdl, Config{InputObjects: InputObjects{Prefix: true}})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range res.Model.Commands[0].Args {
		if strings.HasPrefix(a.Flag, "-") || a.Flag == "" {
			t.Errorf("%s has the flag %q", a.Name, a.Flag)
		}
	}
}

// A hidden flag that shares its name with another argument's is renamed
// with a note; it was dropped, so the argument could not be given.
func TestHiddenFlagIsKept(t *testing.T) {
	t.Parallel()
	res, err := genWith(t, `type Query { user(user_id: ID, userId: ID): Int }`, Config{}, Hook(func(m *Model) error {
		return m.Edit("user", func(c *commandspec.Command) error { c.Arg("userId").HiddenFlag = true; return nil })
	}))
	if err != nil {
		t.Fatal(err)
	}
	if a := res.Model.Commands[0].Arg("userId"); a.Flag == "" || !a.HiddenFlag {
		t.Errorf("flag %q, hidden %v", a.Flag, a.HiddenFlag)
	}
}

// A paging path the document does not select ended every listing after its
// first page.
func TestPagingPathsAreSelected(t *testing.T) {
	t.Parallel()
	const sdl = `type T { id: ID! } type Info { more: Boolean } type P { rows: [T!]! more: Boolean! info: Info } type Query { list(page: Int, size: Int): P! }`
	spec := commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Limit: "size", Items: ".rows"}
	for path, want := range map[string]string{".more": "", ".info.more": "", ".hasMore": `does not select "hasMore"`, ".info.next": `does not select "next"`, ".rows | length > 0": ""} {
		_, err := genWith(t, sdl, Config{}, Hook(func(m *Model) error {
			s := spec
			s.HasNext = path
			return page(m, "list", s)
		}))
		if got := err != nil; got != (want != "") || got && !strings.Contains(err.Error(), want) {
			t.Errorf("HasNext %s: %v, want %q", path, err, want)
		}
	}
}

// A paged command's default selection holds the page's single objects
// with their scalars (a page { total }), beside the items, so a script can
// read the total. Before, only the page's own scalars were selected:
// --jq .page was null and --select could not add it (it replaces the
// item selection).
func TestPageTotalIsSelected(t *testing.T) {
	t.Parallel()
	const sdl = `type T { id: ID! } type PageInfo { total: Int! limit: Int! offset: Int! } type P { rows: [T!]! page: PageInfo! } type Query { list(limit: Int, offset: Int): P! }`
	res, err := genWith(t, sdl, Config{}, Hook(func(m *Model) error {
		return page(m, "list", commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: ".rows"})
	}))
	if err != nil {
		t.Fatal(err)
	}
	doc := res.Model.Commands[0].Document
	if !strings.Contains(doc, "page { total limit offset }") {
		t.Errorf("the document does not select the page's total:\n%s", doc)
	}
}
