package commands

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// entriesSDL has a command of each kind a flag's scope line can be wrong
// about: a query with a secret answer field and one without, a delete
// that confirms, one that asks for a value typed back, an input object
// with a secret field; the test adds a custom command and turns on api
// graphql.
const entriesSDL = `
input SignUp { user: String! password: String }
type Token { id: ID! name: String! secret: String }
type Team { slug: String! name: String! }
type Query { tokens: [Token!]! team(slug: String!): Team }
type Mutation {
  removeToken(id: ID!): Boolean!
  deleteTeam(slug: String!): Boolean!
  signUp(input: SignUp!): Token!
}
`

// llmsEntry is a command's section of llms.txt: from its heading to the
// next one.
func llmsEntry(page, name string) string {
	i := strings.Index(page, "### `"+name)
	if i < 0 {
		return ""
	}
	rest := page[i+4:]
	if j := strings.Index(rest, "\n#"); j >= 0 {
		rest = rest[:j]
	}
	return rest
}

// TestLlmsEntriesMatchTheirFlags (B16): llms.txt never contradicts a
// command's own flags. Its intro names the typed-back confirmation
// (--confirm VALUE, which --yes does not skip) when a command has one;
// each entry names the scoped runner flags (--select, --all, --limit,
// --yes, --confirm, --show-secrets, --no-headers) the command takes, as
// describe --json lists them, and no scoped flag it does not take;
// api graphql has an entry; an --input-json whose object has a secret
// field says inline JSON may not hold it. describe --llms is the
// generated page. The blind test read "pass --yes for commands that
// ask" beside "--yes does not skip it", and found no entry saying which
// commands take --show-secrets.
func TestLlmsEntriesMatchTheirFlags(t *testing.T) {
	t.Parallel()
	e := newEnv(t, genList(t, entriesSDL, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Agents.RawAPI = commandspec.Ptr(true)
		m.Secrets.Fields = []string{"Token.secret"}
		m.Field("removeToken").Confirm = &commandspec.Confirm{Message: "Remove token {id}?"}
		m.Field("deleteTeam").Confirm = &commandspec.Confirm{Message: "Delete team {slug}?", Match: "slug"}
		m.Field("signUp").Arg("input.password").Secret = true
		m.Add(&commandspec.Command{Name: "token stats", Kind: commandspec.KindCustom, Summary: "Count tokens",
			Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		return nil
	})))
	e.setup = func(a *App) { a.Handle("token stats", func(*Ctx) error { return nil }) }
	page := e.run("", "describe", "--llms").stdout
	if commandspec.Llms(decodeList(t, e.list)) != page {
		t.Error("llms.txt and describe --llms differ")
	}

	intro := lineWith(page, "never prompt")
	if !strings.Contains(intro, "--confirm VALUE") || !strings.Contains(intro, "--yes does not skip") {
		t.Errorf("the intro leaves out the typed-back confirmation: %q", intro)
	}

	var all struct {
		Commands []struct {
			Name string `json:"name"`
		} `json:"commands"`
	}
	if err := json.Unmarshal([]byte(e.run("", "describe", "--json").stdout), &all); err != nil {
		t.Fatal(err)
	}
	names := []string{commandspec.BuiltinAPIGraphQL}
	for _, c := range all.Commands {
		names = append(names, c.Name)
	}
	scoped := map[string]bool{commandspec.FlagSelect: true, commandspec.FlagAll: true, commandspec.FlagLimit: true, commandspec.FlagYes: true,
		commandspec.FlagConfirm: true, commandspec.FlagShowSecrets: true, commandspec.FlagNoHeaders: true}
	for _, name := range names {
		var d struct {
			Command struct {
				RunnerFlags []struct {
					Key  string `json:"key"`
					Flag string `json:"flag"`
				} `json:"runnerFlags"`
			} `json:"command"`
		}
		if err := json.Unmarshal([]byte(e.run("", append([]string{"describe", "--json"}, strings.Fields(name)...)...).stdout), &d); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		entry := llmsEntry(page, "acme "+name)
		if entry == "" {
			t.Errorf("llms.txt has no entry for %s", name)
			continue
		}
		takes := map[string]bool{}
		for _, f := range d.Command.RunnerFlags {
			takes[f.Key] = true
			if scoped[f.Key] && !strings.Contains(entry, "--"+f.Flag) {
				t.Errorf("%s takes --%s; its entry does not say so:\n%s", name, f.Flag, entry)
			}
		}
		for key := range scoped {
			if !takes[key] && strings.Contains(entry, "--"+key) {
				t.Errorf("%s does not take --%s; its entry names it:\n%s", name, key, entry)
			}
		}
	}

	if line := lineWith(llmsEntry(page, "acme sign-up"), "`--input-json`"); !strings.Contains(line, "inline JSON may not hold password") {
		t.Errorf("--input-json does not say inline JSON may not hold the secret: %q", line)
	}
	if line := lineWith(page, "`--input-json`"); strings.Count(page, "inline JSON may not hold") != 1 {
		t.Errorf("the secret note is not on exactly one flag: %q", line)
	}
}
