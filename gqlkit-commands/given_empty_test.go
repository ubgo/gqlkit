package commands

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const givenEmptySDL = `
type Item { id: ID! name: String }
type Query { items(ws: ID!): [Item!]! named(ws: String): [Item!]! tagged(ws: [String!]): [Item!]! kept(ws: ID!): [Item!]! own: ID }
type Mutation { drop(id: ID!, ws: ID!): Boolean }
`

// TestAFlagGivenEmptyIsNotLeftOut (blind test 7, I82): --workspace "$WS"
// with WS not set was read as no --workspace, and a delete ran in the
// workspace of the lookup. A value's flag given empty or blank × what the
// value fills (a required ID, an optional text, a list, a custom, a
// replaced and a wrapped command, a bare group) × what stands behind it (the
// app, a default, a lookup, nothing) × as one word and as two is exit 2
// naming the flag, with nothing asked of the app and nothing sent. The app's
// own answer "" (an environment variable set to nothing) goes on to the next
// source, as documented. -o, --jq and a format flag given empty are refused
// too.
func TestAFlagGivenEmptyIsNotLeftOut(t *testing.T) {
	t.Parallel()
	for behind, value := range map[string]*commandspec.Value{
		"the app": {}, "a default": {Default: commandspec.Ptr("main")}, "a lookup": {Fallback: &commandspec.Fallback{Query: "query { own }", Pick: ".own"}}, "nothing": {},
	} {
		list := genListWith(t, givenEmptySDL, commandgen.Config{Naming: commandgen.Naming{Command: commandgen.GroupVerb()}}, hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			v := *value
			v.Flag, v.Short = commandspec.Ptr("workspace"), "w"
			m.Values = map[string]*commandspec.Value{"ws": &v}
			probe := runCommand(nil)
			probe.Values = []string{"ws"}
			m.Add(probe)
			m.Field("kept").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeReplace}
			m.Field("named").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
			m.Field("items").Output = &commandspec.CommandOutput{FormatFlag: "format"}
			return do(m.FillAll("ws", "ws"), m.Positional(m.Field("drop"), "id"))
		}))
		e := newEnv(t, list)
		asked := 0
		e.setup = func(a *App) {
			show := func(c *Ctx) error {
				v, source, err := c.Value("ws")
				if err != nil {
					return err
				}
				return c.Print(v + " " + source)
			}
			a.Handle("run", show)
			a.Handle(nameOfField(t, list, "kept"), show)
			a.Wrap(nameOfField(t, list, "named"), func(_ *Ctx, next func() (*Result, error)) (*Result, error) { return next() })
		}
		for _, f := range []string{"items", "named", "tagged", "kept"} {
			e.fake.on(f, "[]")
		}
		e.fake.on("drop", "true")
		e.fake.on("own", `"key-ws"`)
		commands := [][]string{{"run"}, append(strings.Fields(nameOfField(t, list, "drop")), "3")}
		for _, f := range []string{"items", "named", "tagged", "kept"} {
			words := strings.Fields(nameOfField(t, list, f))
			commands = append(commands, words, words[:1])
		}
		refused := func(args []string, flag string) {
			t.Helper()
			asked = 0
			sent := len(e.fake.requests())
			r := e.run("", args...)
			if r.code != commandspec.ExitUsage || !strings.Contains(r.stderr, flag) || !strings.Contains(r.stderr, "is empty: give a value") || asked != 0 || len(e.fake.requests()) != sent {
				t.Errorf("%s behind it: %q: exit %d %s%s (asked the app %d times, sent %d)", behind, args, r.code, r.stdout, r.stderr, asked, len(e.fake.requests())-sent)
			}
		}
		e.value = func(_ context.Context, _ *cobra.Command, name string) (string, bool, error) {
			asked++
			if behind == "the app" {
				return "app-ws", true, nil
			}
			return "", true, nil // set to nothing: the next source
		}
		for _, words := range commands {
			for _, empty := range [][]string{{"--workspace", ""}, {"--workspace="}, {"-w", ""}, {"--workspace", " "}} {
				refused(slices.Concat(words, empty), "--workspace")
				refused(slices.Concat(words, empty, []string{"--dry-run", "--yes"})[:len(words)+len(empty)+1], "--workspace")
			}
			refused(slices.Concat(words, []string{"-o", ""}), "--output (-o)")
			refused(slices.Concat(words, []string{"--jq="}), "--jq")
		}
		refused(append(strings.Fields(nameOfField(t, list, "items")), "--format", ""), "--format")
		if behind == "nothing" {
			continue
		}
		want := map[string]string{"the app": "app-ws app", "a default": "main default", "a lookup": "key-ws fallback"}[behind]
		if r := e.run("", "run"); r.code != 0 || !strings.Contains(r.stdout, want) {
			t.Errorf("no flag, %s behind it: exit %d %s%s, want %s", behind, r.code, r.stdout, r.stderr, want)
		}
	}
}

// TestEveryTextFlagGivenEmptyIsRefused (class guard, blind test 8, J11): the
// output page said that --select "" restores the default selection; it was a
// refusal that spoke of a selection. Every flag of the runner's that takes a
// text or a number, given empty or blank, is refused naming it, nothing
// sent: --select "$FIELDS" with FIELDS not set is a mistake, as -o "" is.
func TestEveryTextFlagGivenEmptyIsRefused(t *testing.T) {
	t.Parallel()
	list := genListWith(t, `type Item { id: ID! name: String } type Page { rows: [Item!]! totalPages: Int! } type Query { rows(page: Int, limit: Int): Page! } type Mutation { drop(id: ID!): Boolean }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		if err := m.Page(m.Field("rows"), commandspec.PagingSpec{Style: "page", Page: "page", Limit: "limit", Items: ".rows", TotalPages: ".totalPages"}); err != nil {
			return err
		}
		m.Field("drop").Confirm = &commandspec.Confirm{Match: "id"}
		return do(m.Positional(m.Field("drop"), "id"))
	}))
	query := []string{"api", "graphql", "--query", "query($v: Int) { rows(page: $v) { totalPages } }"}
	for flag, cmd := range map[string][]string{
		"--select": {"rows"}, "--output": {"rows"}, "--jq": {"rows"}, "--limit": {"rows"}, "--confirm": {"drop", "3"},
		"--query": {"api", "graphql"}, "--file": {"api", "graphql"}, "--var": query, "--var-stdin": query,
	} {
		for _, empty := range []string{"", " "} {
			for _, more := range [][]string{nil, {"--dry-run"}} {
				for _, given := range [][]string{{flag, empty}, {flag + "=" + empty}} {
					e := newEnv(t, list)
					args := slices.Concat(cmd, given, more)
					r := e.run("5", args...)
					want := commandspec.ExitUsage
					if flag == "--confirm" {
						want = commandspec.ExitConfirmationRequired // as any value that does not match
					}
					if r.code != want || r.stdout != "" || len(e.fake.requests()) > 0 || !strings.Contains(r.stderr, flag) {
						t.Errorf("%q: exit %d %q %s", args, r.code, r.stdout, r.stderr)
					}
					if slices.Contains([]string{"--select", "--output", "--jq", "--query", "--file"}, flag) && !strings.Contains(r.stderr, "is empty: give a value, or leave the flag out") {
						t.Errorf("%q does not say that it is empty: %s", args, r.stderr)
					}
				}
			}
		}
	}
	// The other source of the document does not make up for it.
	e := newEnv(t, list)
	if r := e.run("query { rows { totalPages } }", "api", "graphql", "--query=", "--file", "-"); r.code != commandspec.ExitUsage || !strings.Contains(r.stderr, "--query is empty") {
		t.Errorf("--query= beside --file: exit %d %s", r.code, r.stderr)
	}
}

// nameOfField is the name of the list's command of a root field.
func nameOfField(t *testing.T, list []byte, field string) string {
	t.Helper()
	for _, c := range decodeList(t, list).Commands {
		if c.Field == field {
			return c.Name
		}
	}
	t.Fatalf("no command of %s", field)
	return ""
}
