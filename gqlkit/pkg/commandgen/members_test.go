package commandgen

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// unionSDL is a union in an answer, a list and a page's item, with some fields
// of its members.
func unionSDL(members, app, user, bot string) string {
	return "type App { id: ID! " + app + " } type User { id: ID! " + user + " } type Bot { id: ID! " + bot + " } union Actor = " + members +
		" type Box { actor: Actor } type Query { actors(limit: Int, offset: Int): [Actor!]! box: Box }"
}

// P26: a name that two members of a union give different types stands for none of
// them, whatever stands first, so a setting that reads it fails.
func TestMembersThatShareAName(t *testing.T) {
	t.Parallel()
	columns := func(path string) func(*Model) error {
		return func(m *Model) error {
			m.Field("actors").Output = &commandspec.CommandOutput{Columns: []commandspec.Column{{Title: "Owner", Path: path}}}
			return nil
		}
	}
	for _, members := range []string{"App | User | Bot", "User | App | Bot"} {
		sdl := unionSDL(members, "owner: String!", "owner: String same: Int", "same: Int")
		m, err := front(t, sdl, Config{}, Hook(columns(".User_owner")))
		if err != nil {
			t.Fatal(err)
		}
		for _, field := range []string{"actors", "box"} {
			for _, want := range []string{"... on App { id App_owner: owner }", "... on User { id User_owner: owner same }", "... on Bot { id same }"} {
				if doc := m.Field(field).Document; !strings.Contains(doc, want) {
					t.Errorf("%s: %s lacks %q", members, doc, want)
				}
			}
		}
		notes := strings.Join(m.g.makeSummary().Notes, "\n")
		if want := "owner has different types in App and User, so an answer calls it App_owner and User_owner (m.Select can name them): actors, box"; strings.Count(notes, want) != 1 {
			t.Errorf("nothing says %q in\n%s", want, notes)
		}
		if _, err := front(t, sdl, Config{}, Hook(columns(".owner"))); err == nil || !strings.Contains(err.Error(), "Output.Columns: Owner reads .owner, which the selection does not ask for") {
			t.Errorf("%s: a column of the plain name: %v", members, err)
		}
	}
	// A member with a field of the made name.
	m, err := front(t, unionSDL("App | User | Bot", "owner: String!", "owner: String", "App_owner: Int"), Config{})
	if err != nil {
		t.Fatal(err)
	}
	if doc := m.Field("actors").Document; !strings.Contains(doc, "App_owner_: owner") {
		t.Error(doc)
	}
}

// Where the last files show that an answer called a field something else, the
// next generation fails until a hook names it.
func TestAnAnswersNameStays(t *testing.T) {
	t.Parallel()
	own := func(m *Model) error {
		return steps(m.Select(m.Field("actors"), "... on User { owner } ... on App { app: owner }"), m.Select(m.Field("box"), "actor { ... on User { owner } }"))
	}
	paged := func(m *Model) error {
		return m.Page(m.Field("actors"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset"})
	}
	before := unionSDL("User | Bot", "owner: String!", "owner: String", "")
	for name, tc := range map[string]struct {
		after string
		hook  func(*Model) error
		want  string
	}{
		"the same":            {before, noHook, ""},
		"a new member":        {unionSDL("App | User | Bot", "owner: String!", "owner: String", ""), noHook, "command actor list: the answer's owner of User was called owner and would be User_owner"},
		"behind the old one":  {unionSDL("User | Bot | App", "owner: String!", "owner: String", ""), noHook, "command box get: the answer's owner of User was called owner and would be User_owner"},
		"a new field":         {unionSDL("User | Bot", "", "owner: String", "owner: Int"), noHook, "was called owner and would be User_owner"},
		"another type":        {unionSDL("User | Bot", "", "owner: String!", ""), noHook, ""},
		"paged, a new member": {unionSDL("App | User | Bot", "owner: String!", "owner: String", ""), paged, "command actor list: the answer's owner of User"},
		"settled":             {unionSDL("App | User | Bot", "owner: String!", "owner: String", ""), own, ""},
		"a member without it": {unionSDL("App | User | Bot", "", "owner: String", ""), noHook, ""},
	} {
		later := tc.hook
		first := noHook
		if name == "paged, a new member" {
			first = paged
		}
		err := regenerate(t, before, tc.after, first, later)
		if (err != nil) != (tc.want != "") || err != nil && (!strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "m.Select") || !strings.Contains(err.Error(), "describe.json")) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
	}
	// And back: the clash is gone, and with it the made names.
	if err := regenerate(t, unionSDL("App | User | Bot", "owner: String!", "owner: String", ""), before, noHook, noHook); err == nil || !strings.Contains(err.Error(), "was called User_owner and would be owner") {
		t.Errorf("the plain name back: %v", err)
	}
}

const whenSDL = `type Query { vars(limit: Int, offset: Int): [V!]! page(limit: Int, offset: Int): Page! hits: [Hit!]! }
type Page { rows: [V!]! total: Int } type V { key: String! value: String secret: Boolean! } type W { secret: Boolean value: String } union Hit = V | W`

func whenHook(m *Model) error {
	m.Secrets.Fields, m.Secrets.When = []string{"V.value", "W.value"}, map[string]string{"V.value": "secret", "W.value": "secret"}
	return m.Page(m.Field("page"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: "rows"})
}

// P30: the field that says whether a value is secret is asked for, also when the
// API marks it deprecated.
func TestTheFieldThatDecidesIsAskedFor(t *testing.T) {
	t.Parallel()
	sdl := strings.Replace(whenSDL, "secret: Boolean!", "secret: Boolean! @deprecated", 1)
	m, err := front(t, sdl, Config{}, Hook(whenHook))
	if err != nil {
		t.Fatal(err)
	}
	for field, want := range map[string]string{"vars": "vars(limit: $limit, offset: $offset) { key value secret }", "page": "rows { key value secret }", "hits": "... on V { key value V_secret: secret } ... on W { W_secret: secret value }"} {
		if doc := m.Field(field).Document; !strings.Contains(doc, want) {
			t.Errorf("%s lacks %q", doc, want)
		}
	}
	for field, when := range map[string]string{"vars": "secret", "hits": ""} {
		got := m.g.secretPaths(m.g.rootOf(m.Field(field)))
		if len(got) != 1 || got[0].when != when {
			t.Errorf("%s: %+v", field, got)
		}
	}
	if notes := strings.Join(m.g.makeSummary().Notes, "\n"); strings.Contains(notes, "deprecated") {
		t.Errorf("told as left out:\n%s", notes)
	}
	plain, err := front(t, sdl, Config{})
	if err != nil || strings.Contains(plain.Field("vars").Document, "secret") {
		t.Errorf("without the setting it is left out: %v, %v", plain, err)
	}
	_, err = front(t, strings.Replace(whenSDL, "secret: Boolean!", "secret(at: Int!): Boolean!", 1), Config{}, Hook(whenHook))
	if err == nil || !strings.Contains(err.Error(), `Secrets.When["V.value"]: V.secret needs its argument at, so no command can ask for it`) {
		t.Errorf("one that needs an argument: %v", err)
	}
	_, err = front(t, whenSDL, Config{}, FilterFields(notNamed("secret")), Hook(whenHook))
	if err == nil || !strings.Contains(err.Error(), `Secrets.When["V.value"]: FilterFields drops V.secret`) {
		t.Errorf("one that is filtered out: %v", err)
	}
}

// P27: FillAll is for every command, a copy made after it too, and the summary
// says which commands it does not reach.
func TestFillAllReachesEveryCommand(t *testing.T) {
	t.Parallel()
	const sdl = `type Query { items(tenant: ID, first: Int): Int docs(filter: F): Int ping: Int } input F { tenant: ID } type Mutation { add(tenant: ID!): Int }`
	fill := func(m *Model) error { return m.FillAll("tenant", "Tenant") }
	copied := func(m *Model) error { _, err := m.Copy(m.Field("items"), "twice"); return err }
	own := func(m *Model) error {
		return m.Fill(m.Command("twice"), "tenant", "Other")
	}
	for name, hook := range map[string]func(*Model) error{"before": both(fill, copied), "after": both(copied, fill), "and another": both(fill, copied, own), "none": fill} {
		m, err := front(t, sdl, Config{}, Hook(hook))
		if err != nil {
			t.Fatal(err)
		}
		want := "FillAll(\"tenant\", \"Tenant\") fills add, items, twice; not docs, ping"
		if c := m.Command("twice"); c != nil {
			code := "Tenant"
			if name == "and another" {
				code, want = "Other", "FillAll(\"tenant\", \"Tenant\") fills add, items; not docs, ping, twice"
			}
			if a := c.Arg("tenant"); a.Fill == nil || a.Fill.Code != code || a.Flag != "" {
				t.Errorf("%s: the copy's tenant is %+v", name, a)
			}
		} else {
			want = "FillAll(\"tenant\", \"Tenant\") fills add, items; not docs, ping"
		}
		if notes := m.g.makeSummary().Notes; !strings.Contains("\n"+strings.Join(notes, "\n")+"\n", "\n"+want+"\n") {
			t.Errorf("%s: %q is not in %q", name, want, notes)
		}
	}
	if _, err := front(t, sdl, Config{}, Hook(fill), Hook(copied), Hook(own)); err != nil {
		t.Errorf("a copy in a later hook, filled in another: %v", err)
	}
}

// P19: an argument, or a field of an input, that has the name of a secret one is
// told, since its flag shows the value.
func TestANamesakeOfASecretIsTold(t *testing.T) {
	t.Parallel()
	const sdl = `type Query { a: Int } type Mutation { login(pin: String!): Int unlock(pin: String!, l: L, box: Pin): Int safe(l: M): Int } input L { pin: String } input M { pin: String deep: N } input N { pin: Int } input Pin { x: Int }`
	hook := func(m *Model) error {
		m.Field("login").Arg("pin").Secret, m.Field("safe").Arg("l.pin").Secret = true, true
		return nil
	}
	m, err := front(t, sdl, Config{}, Hook(hook))
	if err != nil {
		t.Fatal(err)
	}
	notes := strings.Join(m.g.makeSummary().Notes, "\n")
	if want := "pin is secret in M and mutation login, and not in L, N and mutation unlock: a value there is typed and shown; mark it Secret (or SecretFields) if it is one"; !strings.Contains(notes, want) {
		t.Errorf("nothing says %q in\n%s", want, notes)
	}
	m, err = front(t, sdl, Config{}, Hook(noHook))
	if err != nil || strings.Contains(strings.Join(m.g.makeSummary().Notes, "\n"), "secret") {
		t.Errorf("without a secret: %v", err)
	}
}
