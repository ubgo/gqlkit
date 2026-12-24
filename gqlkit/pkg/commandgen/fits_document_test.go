package commandgen

import (
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestADocumentIsOneOperation (blind test 8, J35): a request carries no
// operation name, so a document with two operations can only be refused by
// the server: a command's, a value's and a lookup's fail generation, where
// the first operation alone was read.
func TestADocumentIsOneOperation(t *testing.T) {
	t.Parallel()
	const two = "query A { me { id } } query B { me { name } }"
	const says = "it holds 2 operations (A, B), and a request names none: keep one"
	command := func(doc string) func(m *Model) error {
		return edit("me", func(c *commandspec.Command) { c.Document, c.SelectPlaceholder = doc, "" })
	}
	hooked := func(m *Model) error {
		m.Hooks.Before = append(m.Hooks.Before, commandspec.HookRef{Hook: "h", Commands: []string{"*"}})
		return command(two)(m)
	}
	fallback := func(query string) func(m *Model) error {
		return func(m *Model) error {
			m.Values = map[string]*commandspec.Value{"slug": {Fallback: &commandspec.Fallback{Query: query, Pick: ".me.id"}}}
			return m.Fill(m.Field("org"), "slug", "slug")
		}
	}
	resolve := func(query string) func(m *Model) error {
		return func(m *Model) error {
			m.Arguments = map[string]*commandspec.ListBinding{"slug": {Resolve: &commandspec.Resolve{Query: query, Pick: ".me.id"}}}
			m.Field("org").Arg("slug").Source = &commandspec.ArgSource{Resolve: "slug"}
			return nil
		}
	}
	cases := []fitCase{
		{"a command's", command(two), "command me get: Document: " + says, ""},
		{"a command's, one", command("query A { me { ...F } } fragment F on W { id }"), "", ""},
		{"one a before hook may change", hooked, "", says},
		{"a value's", fallback(two), `Values["slug"].Fallback.Query: ` + says, ""},
		{"a value's, one", fallback("query A { me { id } }"), "", ""},
		{"a lookup's", resolve(two), `Arguments["slug"].Resolve.Query: ` + says, ""},
		{"a lookup's, one", resolve("{ me { id } }"), "", ""},
	}
	// A lookup only reads (J48): one that changes ran before the
	// confirmation, and said to be a query.
	for _, op := range []string{"mutation { other { id } }", "subscription { tick { id } }"} {
		for _, doc := range []string{op, "# { me { id } }\n" + op, "\ufeff" + op, "fragment F on W { id } " + strings.Replace(op, "{ id }", "{ ...F }", 1)} {
			says := "it holds a " + strings.Fields(op)[0] + ", and a lookup only reads"
			cases = append(cases, fitCase{doc, fallback(doc), `Values["slug"].Fallback.Query: ` + says, ""}, fitCase{doc, resolve(doc), `Arguments["slug"].Resolve.Query: ` + says, ""})
		}
	}
	runFits(t, fitsSDL+" type Subscription { tick: W }", cases)
}

// TestADocumentNeedsWhatTheCommandSends (blind test 8, J35): a variable the
// document requires is one every run sends. Each way an argument may or may
// not be sent × the variable required, optional and with a default of its
// own; the check asked only that some argument could give it.
func TestADocumentNeedsWhatTheCommandSends(t *testing.T) {
	t.Parallel()
	const sdl = `input In { text: String need: String! } type W { id: ID! }
type Page { items: [W!]! next: String }
type Query { ping: Boolean q(n: Int, in: In): W pages(limit: Int, offset: Int, page: Int, after: String): Page! list(limit: Int, offset: Int): [W!]! must(in: Opt!): W }
input Opt { text: String }`
	doc := func(field, text string, set func(m *Model, c *commandspec.Command) error) func(m *Model) error {
		return func(m *Model) error {
			c := m.Field(field)
			c.Document, c.SelectPlaceholder = text, ""
			return set(m, c)
		}
	}
	none := func(*Model, *commandspec.Command) error { return nil }
	n := func(f func(m *Model, c *commandspec.Command, a *commandspec.Arg)) func(m *Model, c *commandspec.Command) error {
		return func(m *Model, c *commandspec.Command) error { f(m, c, c.Arg("n")); return nil }
	}
	const needsN, onlyN = "query($n: Int!, $in: In) { q(n: $n, in: $in) { id } }", "Document: it needs $n (Int!), and a run without --n sends none"
	const needsIn = "query($n: Int, $in: In!) { q(n: $n, in: $in) { id } }"
	runFits(t, sdl, []fitCase{
		{"optional in both", doc("q", "query($n: Int, $in: In) { q(n: $n, in: $in) { id } }", none), "", ""},
		{"required by the document only", doc("q", needsN, none), onlyN, ""},
		{"with a default of its own", doc("q", "query($n: Int! = 3, $in: In) { q(n: $n, in: $in) { id } }", none), "", ""},
		{"required by the command too", doc("q", needsN, n(func(_ *Model, _ *commandspec.Command, a *commandspec.Arg) { a.Required = true })), "", ""},
		{"a default that is sent", doc("q", needsN, n(func(_ *Model, _ *commandspec.Command, a *commandspec.Arg) { a.Default = 3 })), "", ""},
		{"filled by a value", doc("q", needsN, func(m *Model, c *commandspec.Command) error { return m.Fill(c, "n", "n") }), "", ""},
		{"a before hook may give it", doc("q", needsN, n(func(m *Model, c *commandspec.Command, _ *commandspec.Arg) {
			m.Hooks.Before = append(m.Hooks.Before, commandspec.HookRef{Hook: "h", Commands: []string{c.Name}})
		})), "", onlyN},
		{"a handler may give it", doc("q", needsN, n(func(_ *Model, c *commandspec.Command, _ *commandspec.Arg) {
			c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeReplace}
		})), "", onlyN},
		{"Go code gives it to a hidden command", doc("q", needsN, n(func(_ *Model, c *commandspec.Command, _ *commandspec.Arg) { c.Hidden = true })), "", onlyN},
		{"an object no run needs", doc("q", needsIn, none), "Document: it needs $in (In!), and a run without --in-json sends none", ""},
		{"an object the command requires", doc("q", needsIn, func(_ *Model, c *commandspec.Command) error { c.Whole("in").Required = true; return nil }), "", ""},
		{"an object with a field always sent", doc("q", needsIn, func(_ *Model, c *commandspec.Command) error { c.Arg("in.need").Default = "x"; return nil }), "", ""},
		{"an object with a required field", doc("q", needsIn, func(_ *Model, c *commandspec.Command) error { c.Arg("in.text").Required = true; return nil }), "", ""},
		{"an object the schema requires, left to its field flags", edit("must", func(c *commandspec.Command) {
			c.Args = slices.DeleteFunc(c.Args, func(a *commandspec.Arg) bool { return a.Kind == commandspec.ArgObject })
		}), "", ""},
		{"what the paging sends", doc("list", "query($limit: Int!, $offset: Int!) { list(limit: $limit, offset: $offset) { id } }", func(m *Model, c *commandspec.Command) error {
			c.Paging = &commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: "."}
			return nil
		}), "", ""},
		{"the first page's cursor", doc("pages", "query($limit: Int, $after: String!) { pages(limit: $limit, after: $after) { items { id } next } }", func(m *Model, c *commandspec.Command) error {
			c.Paging = &commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "limit", Cursor: "after", Next: ".next", Items: ".items"}
			c.Args = []*commandspec.Arg{c.Arg("limit"), c.Arg("after")}
			return nil
		}), "Document: it needs $after (String!), and a run without --after sends none", ""},
	})
}
