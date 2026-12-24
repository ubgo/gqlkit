package harbor_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// harborProbes are generator runs: the round's settings that a changed schema
// breaks, and the mistakes that already failed with a good message.
func harborProbes(t *testing.T) []h.Probe {
	return slices.Concat(lifeProbes(t), mistakeProbes())
}

// lifeProbes generate the bench over a changed schema.
func lifeProbes(t *testing.T) []h.Probe {
	const vesselType = "  label: String!\n  \"Access code"
	const asset = "interface Asset implements Node { id: ID! label: String!"
	life := func(note, fails string, pairs ...string) h.Probe {
		return h.Probe{Note: note, Fails: fails, Change: func(c *commandgen.Config) { c.Schema = []string{changed(t, pairs)} }, Opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error {
			return errors.Join(m.Positional(m.Field("vessel"), "id"), hooks.Edit(m, "setSetting", func(c *commandspec.Command) {
				c.Arg("mode").Bool = &commandspec.BoolMap{Flag: "replace", True: "replace", False: "merge"}
			}))
		})}}
	}
	return []h.Probe{
		life("H2: the enum value a default names is gone", "moored", "AT_SEA MOORED DRY_DOCK", "AT_SEA DRY_DOCK", "state: VesselState = MOORED", "state: VesselState"),
		life("H4: a column's field is renamed", ".label", vesselType, strings.Replace(vesselType, "label", "title", 1), asset, strings.Replace(asset, "label", "title", 1)),
		life("H4: a column's field is deprecated", ".label", vesselType, "  label: String! @deprecated(reason: \"use title\")\n  title: String!\n  \"Access code"),
		life("H17: the value a switch sends is renamed", "replace", "enum MergeMode { replace merge }", "enum MergeMode { overwrite merge }"),
		life("ok: a secret field is renamed", "Person.pin", "email: String pin: String", "email: String pinCode: String"),
		life("ok: the field that says when is renamed", "secret", "value: String! secret: Boolean!", "value: String! hidden: Boolean!"),
		life("ok: a page is no page any more", "vessel list", "type PageInfo { hasNextPage: Boolean!", "type PageInfo { more: Boolean!"),
		life("ok: a word's argument is renamed", "vid", "  vessel(id: ID!): Vessel\n", "  vessel(vid: ID!): Vessel\n"),
	}
}

// changed is the schema's file with pairs of old and new text swapped.
func changed(t *testing.T, pairs []string) string {
	src, err := os.ReadFile("schema.graphql")
	if err != nil {
		t.Fatal(err)
	}
	text := string(src)
	for i := 0; i < len(pairs); i += 2 {
		if !strings.Contains(text, pairs[i]) {
			t.Fatalf("the schema has no %q", pairs[i])
		}
		text = strings.Replace(text, pairs[i], pairs[i+1], 1)
	}
	file := filepath.Join(t.TempDir(), "schema.graphql")
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

// mistakeProbes are mistakes the round tried that fail generation,
// each with a word of the message it needs to name.
func mistakeProbes() []h.Probe {
	bad := func(note string, hook func(m *commandgen.Model) error, says string) h.Probe {
		return h.Probe{Note: "ok: refused: " + note, Opts: []commandgen.Option{commandgen.Hook(hook)}, Fails: says}
	}
	arg := func(note, field, name string, f func(a *commandspec.Arg), says string) h.Probe {
		return bad(note, func(m *commandgen.Model) error {
			return hooks.Edit(m, field, func(c *commandspec.Command) { f(c.Arg(name)) })
		}, says)
	}
	confirm := func(note string, k commandspec.Confirm, says string) h.Probe {
		x := bad(note, func(m *commandgen.Model) error {
			return hooks.Edit(m, "deleteVessel", func(c *commandspec.Command) { c.Confirm, c.NoFlags = &k, []string{commandspec.FlagYes} })
		}, says)
		x.Alone = true
		return x
	}
	list := func(note string, f func(m *commandgen.Model), says string) h.Probe {
		return bad(note, func(m *commandgen.Model) error { f(m); return nil }, says)
	}
	return []h.Probe{
		bad("Edit of no field", func(m *commandgen.Model) error { return hooks.Edit(m, "zork", func(*commandspec.Command) {}) }, "zork"),
		bad("Rename of no field", func(m *commandgen.Model) error { return m.Rename("zork", "x y") }, "zork"),
		bad("Fill of no argument", func(m *commandgen.Model) error { return m.Fill(m.Field("berth"), "zork", "HarborID") }, "zork"),
		bad("a page style the answer does not have", func(m *commandgen.Model) error {
			return m.Page(m.Field("voyage"), commandspec.PagingSpec{Style: commandspec.PagingRelay, Limit: "first", Cursor: "after", Items: "edges.node"})
		}, "voyage"),
		bad("a selection of no field", func(m *commandgen.Model) error { return m.Select(m.Field("me"), "zork") }, "zork"),
		arg("a bad flag name", "func", "range", func(a *commandspec.Arg) { a.Flag = "ra nge" }, "ra nge"),
		arg("one flag twice", "func", "range", func(a *commandspec.Arg) { a.Flag = "map" }, "map"),
		arg("-h", "func", "range", func(a *commandspec.Arg) { a.Short = "h" }, "-h"),
		arg("a secret number", "func", "range", func(a *commandspec.Arg) { a.Secret = true }, "range"),
		arg("a switch that is a map and inverted", "setSetting", "mode", func(a *commandspec.Arg) {
			a.Bool, a.Invert = &commandspec.BoolMap{Flag: "replace", True: "replace", False: "merge"}, &commandspec.Invert{Flag: "merge"}
		}, "has both Bool and Invert"),
		confirm("a name in Message", commandspec.Confirm{Message: "Delete {idd}?"}, "idd"),
		bad("an unknown kind of format", func(m *commandgen.Model) error {
			return hooks.Define(m, "n", commandspec.Format{Kind: "zork"}, "vessels")
		}, "zork"),
		bad("a format's foreign setting", func(m *commandgen.Model) error {
			return hooks.Define(m, "n", commandspec.Format{Kind: commandspec.FormatTemplate, Text: "x", Key: "id"}, "vessels")
		}, "Key"),
		list("a secret of no field", func(m *commandgen.Model) { m.Secrets.Fields = append(m.Secrets.Fields, "Person.pinn") }, "Person.pinn"),
		list("a secret of an input", func(m *commandgen.Model) { m.Secrets.Fields = append(m.Secrets.Fields, "LoginInput.knock") }, "LoginInput.knock"),
		list("a secret of a union", func(m *commandgen.Model) { m.Secrets.Fields = append(m.Secrets.Fields, "SearchHit.pin") }, "SearchHit"),
		hooks.Alone("ok: refused: a condition that is no Boolean", "note", func(m *commandgen.Model) error {
			m.Secrets.Fields, m.Secrets.When = []string{"Setting.value"}, map[string]string{"Setting.value": "note"}
			return nil
		}),
		list("a code with an exit nobody named", func(m *commandgen.Model) { m.Errors.Exact = map[string]int{"X": 75} }, "75"),
		list("a group setting of no group", func(m *commandgen.Model) { m.GroupSummaries = map[string]string{"zork": "z"} }, "zork"),
		list("NoFlags of no flag", func(m *commandgen.Model) { m.Field("me").NoFlags = []string{"zork"} }, "zork"),
		arg("H3: choices of a whole number", "func", "range", func(a *commandspec.Arg) { a.Choices = []string{"1", "2"} }, "Choices are for texts and enum values"),
		arg("H3: choices of a time", "weather", "at", func(a *commandspec.Arg) { a.Choices = []string{"2026-01-01"} }, "Choices are for texts and enum values"),
		arg("H2: an age as a default", "weather", "at", func(a *commandspec.Arg) { a.Default = "7d" }, "another time in every run"),
		hooks.Alone("ok: refused: H4: a column the answer lacks", ".zork", func(m *commandgen.Model) error {
			return hooks.Edit(m, "vessels", func(c *commandspec.Command) {
				c.Output = &commandspec.CommandOutput{Columns: commandspec.Columns("id", "zork")}
			})
		}),
		confirm("a question nobody can answer", commandspec.Confirm{Message: "Sure?"}, "--yes"),
		{Note: "J74: the name the summary gives is the one a hook asks for", Opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error {
			if m.Command("describe-query") == nil || m.Command("ping-mutation") == nil {
				return errors.New("m.Command does not know a name that was taken")
			}
			if q, change := m.Query("ping"), m.Mutation("ping"); q == nil || change == nil || q == change {
				return errors.New("m.Query and m.Mutation do not tell two fields named ping apart")
			}
			return nil
		})}, Builds: true},
		{Note: "ok: refused: no schema there", Change: func(c *commandgen.Config) { c.Schema = []string{"nothing.graphql"} }, Fails: "nothing.graphql"},
		{Note: "ok: refused: a scalar of an unknown kind", Change: func(c *commandgen.Config) { c.Scalars = map[string]string{"DateTime": "zork"} }, Fails: "zork"},
	}
}
