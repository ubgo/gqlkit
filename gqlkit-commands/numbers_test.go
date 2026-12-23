package commands

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const numbersSDL = `
scalar Int64
type Me { teamId: Int64! }
type Team { id: Int64! size: Int! name: String! }
type Query { me: Me! team(teamId: Int64!): Team! }
type Mutation { closeTeam(teamId: Int64!): Team! }
`

// TestNumbersPrintInFull (regression): a number read for jq, a table, a
// lookup or a template was a float64, so an id printed as 1.23456789e+08,
// and one above 2^53 was rounded to another id.
func TestNumbersPrintInFull(t *testing.T) {
	t.Parallel()
	list := genListWith(t, numbersSDL, commandgen.Config{Scalars: map[string]string{"Int64": commandspec.ArgInt}, Naming: commandgen.Naming{Command: commandgen.GroupVerb()}},
		commandgen.Hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			m.Output.Formats = map[string]*commandspec.Format{
				"line": {Kind: commandspec.FormatTemplate, Text: "{{.id}} {{.size}}\n"},
				"ids":  {Kind: commandspec.FormatLines, Path: ".id"},
				"env":  {Kind: commandspec.FormatKeyValue, Key: "name", Value: ".id"},
			}
			m.Field("closeTeam").Confirm = &commandspec.Confirm{Message: "Close {teamId}?"}
			m.Values = map[string]*commandspec.Value{"teamId": {Flag: commandspec.Ptr(""), Fallback: &commandspec.Fallback{Query: "{ me { teamId } }", Pick: ".me.teamId"}}}
			return m.FillAll("teamId", "teamId")
		}))
	for _, id := range []string{"7", "123456789", "9007199254740993", "9223372036854775807"} {
		e := newEnv(t, list)
		e.fake.on("me", `{"teamId":`+id+`}`)
		e.fake.on("team", `{"id":`+id+`,"size":123456789,"name":"a"}`)
		for args, want := range map[string]string{
			"-o json --jq .id": id + "\n",
			"-o table":         id,
			"-o yaml":          "id: " + id + "\n",
			"-o line":          id + " 123456789\n",
			"-o ids":           id + "\n",
			"-o env":           "a=" + id + "\n",
		} {
			r := e.run("", append([]string{"team", "get"}, strings.Fields(args)...)...)
			if r.code != 0 || !strings.Contains(r.stdout, want) {
				t.Errorf("%s of %s: exit %d %s%s", args, id, r.code, r.stdout, r.stderr)
			}
		}
		if r := e.run("", "close-team", "--dry-run"); r.code != 0 || !strings.Contains(r.stdout, `"teamId":"$fallback:teamId"`) {
			t.Errorf("dry run: exit %d %s%s", r.code, r.stdout, r.stderr)
		}
		for _, q := range e.fake.requests() {
			if v, ok := q.Variables["teamId"]; ok && !strings.Contains(q.Raw, `"teamId":`+id) {
				t.Errorf("sent teamId %v for %s: %s", v, id, q.Raw)
			}
		}
		e.tty = [3]bool{true, false, true}
		if r := e.run("n\n", "close-team"); !strings.Contains(r.stderr, "Close "+id+"?") {
			t.Errorf("asked %q, want the id %s", r.stderr, id)
		}
	}
}

// TestNumbersSentInFull (regression): a number inside a JSON argument or
// an "api graphql" variable was sent rounded to a float64. NaN is a float
// to Go and not to JSON, so it is refused as any other text.
func TestNumbersSentInFull(t *testing.T) {
	t.Parallel()
	list := genListWith(t, `
scalar JSON
type Query { find(filter: JSON, near: Float): Boolean! }
`, commandgen.Config{Scalars: map[string]string{"JSON": commandspec.ArgJSON}}, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		return nil
	}))
	const id = "9007199254740993"
	for _, args := range [][]string{
		{"find", "--filter", `{"id":` + id + `}`},
		{"api", "graphql", "--query", "query($id: JSON){find(filter: $id)}", "--var", "id=" + id},
	} {
		e := newEnv(t, list)
		e.fake.on("find", "true")
		if r := e.run("", args...); r.code != 0 || !strings.Contains(e.fake.requests()[0].Raw, `"id":`+id) {
			t.Errorf("%v: exit %d %s, sent %v", args, r.code, r.stderr, e.fake.requests())
		}
	}
	for _, v := range []string{"NaN", "Inf", "-Infinity"} {
		if r := newEnv(t, list).run("", "find", "--near="+v); r.code != 2 || !strings.Contains(r.stderr, "takes a number") {
			t.Errorf("--near=%s: exit %d %s", v, r.code, r.stderr)
		}
	}
}
