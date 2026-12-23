package commands

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// round6LifeHook is the app that lives through a change of its schema.
func round6LifeHook(m *commandgen.Model) error {
	m.App.Name = "harbor"
	m.Values["harbor"] = &commandspec.Value{Flag: commandspec.Ptr("harbor")}
	m.Secrets.Fields = []string{"Person.pin", "Setting.value"}
	m.Secrets.When = map[string]string{"Setting.value": "secret"}
	return errors.Join(
		m.FillAll("harborId", "harbor"),
		round5Edit(m, "deleteVessel", func(c *commandspec.Command) { c.Confirm = &commandspec.Confirm{When: ".force"} }),
		m.Page(m.Field("vessels"), commandspec.PagingSpec{Style: commandspec.PagingRelay, Max: 2}),
		round5Edit(m, "vessels", func(c *commandspec.Command) {
			c.Arg("state").Default = "MOORED"
			c.Output = &commandspec.CommandOutput{Columns: commandspec.Columns("id", "label")}
		}),
		round5Edit(m, "setSetting", func(c *commandspec.Command) {
			c.Arg("mode").Bool = &commandspec.BoolMap{True: "replace", False: "merge"}
		}),
		m.Edit("vessel", func(c *commandspec.Command) error { return m.Positional(c, "id") }),
	)
}

// round6Life generates the app, changes its schema (pairs of old and new
// text), generates again over the first list, and reports the failure or
// what the summary says changed.
func round6Life(note string, pairs []string, want ...string) scenProbe {
	var cfg commandgen.Config
	return scenProbe{
		note: note, reports: want, builds: true,
		cfg: func(c *commandgen.Config) { cfg = *c },
		report: func(*commandgen.Result, error) string {
			text, err := round6Lived(cfg, pairs)
			if err != nil {
				return "error: " + err.Error()
			}
			return text
		},
	}
}

func round6Lived(cfg commandgen.Config, pairs []string) (string, error) {
	src, err := os.ReadFile(cfg.Schema[0])
	if err != nil {
		return "", err
	}
	dir := filepath.Join(filepath.Dir(cfg.Output), "life")
	if err := os.RemoveAll(dir); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	cfg.Schema, cfg.Output = []string{filepath.Join(dir, "schema.graphql")}, filepath.Join(dir, "cmdlist")
	generate := func(schema string) (*commandgen.Summary, error) {
		if err := os.WriteFile(cfg.Schema[0], []byte(schema), 0o600); err != nil {
			return nil, err
		}
		return commandgen.Generate(cfg, commandgen.Hook(round6LifeHook))
	}
	if _, err := generate(string(src)); err != nil {
		return "", fmt.Errorf("the first generation: %w", err)
	}
	changed := string(src)
	for i := 0; i < len(pairs); i += 2 {
		if !strings.Contains(changed, pairs[i]) {
			return "", fmt.Errorf("the schema has no %q", pairs[i])
		}
		changed = strings.Replace(changed, pairs[i], pairs[i+1], 1)
	}
	sum, err := generate(changed)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, c := range sum.Changes {
		fmt.Fprintf(&b, "%s: %s: %s\n", c.Kind, c.Command, c.Text)
	}
	return b.String() + fmt.Sprintf("%d changes\n", len(sum.Changes)), nil
}

// round6HarborProbes are the generator runs of the round: a year of schema
// changes, and the mistakes that already failed with a good message.
func round6HarborProbes() []scenProbe {
	return slices.Concat(round6LifeProbes(), round6MistakeProbes())
}

func round6LifeProbes() []scenProbe {
	const vesselType = "  label: String!\n  \"Access code"
	const asset = "interface Asset implements Node { id: ID! label: String!"
	return []scenProbe{
		round6Life("ok: nothing changed", nil, "0 changes"),
		round6Life("H1: the argument a question reads is renamed", []string{"force: Boolean = false", "hard: Boolean = false"}, "error: ", "Confirm.When", "force"),
		round6Life("H2: the enum value a default names is gone", []string{"AT_SEA MOORED DRY_DOCK", "AT_SEA DRY_DOCK", "state: VesselState = MOORED", "state: VesselState"}, "error: ", "MOORED"),
		round6Life("H4: a column's field is renamed", []string{vesselType, strings.Replace(vesselType, "label", "title", 1), asset, strings.Replace(asset, "label", "title", 1)}, "error: ", ".label"),
		round6Life("H4: a column's field is deprecated", []string{vesselType, "  label: String! @deprecated(reason: \"use title\")\n  title: String!\n  \"Access code"}, "error: ", ".label"),
		round6Life("H17: the value a switch sends is renamed", []string{"enum MergeMode { replace merge }", "enum MergeMode { overwrite merge }"}, "error: ", "replace"),
		round6Life("H10: a value's flag is gone from one command", []string{"settings(harborId: ID!)", "settings(portId: ID!)"}, "setting list: --harbor", "setting list: --port-id"),
		round6Life("H10: a new required field in a nested input", []string{"input ContactInput { name: String!", "input ContactInput { name: String! role: String!"}, "vessel create", "contact.role"),
		round6Life("H10: an argument's type", []string{"func(range: Int!", "func(range: String!", "ping(text: String)", "ping(text: Int)", "node(id: ID!)", "node(id: [ID!]!)"}, "func get: --range", "--text", "node get: --id"),
		round6Life("H10: an enum value is gone", []string{"{ AT_SEA MOORED DRY_DOCK", "{ MOORED DRY_DOCK"}, "vessel list: --state", "AT_SEA"),
		round6Life("H10: a default", []string{"limit: Int = 50", "limit: Int = 5"}, "notice list: --limit"),
		round6Life("H10: a field of the answer", []string{"  tags: [String!]!\n  meta: JSON\n  oldName", "  meta: JSON\n  oldName"}, "vessel get", "tags"),

		round6Life("ok: a new required argument and field", []string{"node(id: ID!)", "node(id: ID!, kind: String!)", "  type: String\n}\ninput VesselPatch", "  type: String\n  flag: String!\n}\ninput VesselPatch"}, "node get: --kind", "vessel create: --flag"),
		round6Life("ok: an optional argument is required", []string{"sort: SortDir = ASC", "sort: SortDir!"}, "vessel list: --sort"),
		round6Life("ok: a command is gone, a new one there", []string{"  version: String!\n", "  release: String!\n"}, "version get", "release get"),
		round6Life("ok: one object is a list", []string{"  asset(id: ID!): Asset\n", "  asset(id: ID!): [Asset!]!\n"}, "asset"),
		round6Life("ok: a secret field is renamed", []string{"email: String pin: String", "email: String pinCode: String"}, `error: `, `the schema has no output field "Person.pin"`),
		round6Life("ok: the field that says when is renamed", []string{"value: String! secret: Boolean!", "value: String! hidden: Boolean!"}, "error: ", "secret"),
		round6Life("ok: a page is no page any more", []string{"type PageInfo { hasNextPage: Boolean!", "type PageInfo { more: Boolean!"}, "error: ", "vessel list"),
		round6Life("ok: a word's argument is renamed", []string{"  vessel(id: ID!): Vessel\n", "  vessel(vid: ID!): Vessel\n"}, "error: ", "no argument id", "vid"),
		round6Life("ok: a new argument takes the runner's name", []string{"vessel(id: ID!): Vessel\n", "vessel(id: ID!, output: String): Vessel\n"}, "vessel get: --output"),
	}
}

// round6MistakeProbes are mistakes the round tried that fail generation,
// each with a word of the message it needs to name.
func round6MistakeProbes() []scenProbe {
	bad := func(note string, hook func(m *commandgen.Model) error, says string) scenProbe {
		return scenProbe{note: "ok: refused: " + note, opts: []commandgen.Option{commandgen.Hook(hook)}, fails: says}
	}
	arg := func(note, field, name string, f func(a *commandspec.Arg), says string) scenProbe {
		return bad(note, func(m *commandgen.Model) error {
			return round5Edit(m, field, func(c *commandspec.Command) { f(c.Arg(name)) })
		}, says)
	}
	confirm := func(note string, k commandspec.Confirm, says string) scenProbe {
		return bad(note, func(m *commandgen.Model) error {
			return round5Edit(m, "deleteVessel", func(c *commandspec.Command) { c.Confirm = &k })
		}, says)
	}
	list := func(note string, f func(m *commandgen.Model), says string) scenProbe {
		return bad(note, func(m *commandgen.Model) error { f(m); return nil }, says)
	}
	return []scenProbe{
		bad("Edit of no field", func(m *commandgen.Model) error { return round5Edit(m, "zork", func(*commandspec.Command) {}) }, "zork"),
		bad("Rename of no field", func(m *commandgen.Model) error { return m.Rename("zork", "x y") }, "zork"),
		bad("Fill of no argument", func(m *commandgen.Model) error { return m.Fill(m.Field("berth"), "zork", "harbor") }, "zork"),
		bad("a page style the answer does not have", func(m *commandgen.Model) error {
			return m.Page(m.Field("voyage"), commandspec.PagingSpec{Style: commandspec.PagingRelay})
		}, "voyage"),
		bad("a selection of no field", func(m *commandgen.Model) error { return m.Select(m.Field("me"), "zork") }, "zork"),
		arg("a bad flag name", "func", "range", func(a *commandspec.Arg) { a.Flag = "ra nge" }, "ra nge"),
		arg("one flag twice", "func", "range", func(a *commandspec.Arg) { a.Flag = "map" }, "map"),
		arg("-h", "func", "range", func(a *commandspec.Arg) { a.Short = "h" }, "-h"),
		arg("a secret number", "func", "range", func(a *commandspec.Arg) { a.Secret = true }, "range"),
		arg("a switch that is a map and inverted", "setSetting", "mode", func(a *commandspec.Arg) {
			a.Bool, a.Invert = &commandspec.BoolMap{Flag: "replace", True: "replace", False: "merge"}, &commandspec.Invert{Flag: "merge"}
		}, "Bool.Flag"),
		confirm("Match of no argument", commandspec.Confirm{Match: "zork"}, "zork"),
		confirm("Match of a Boolean", commandspec.Confirm{Match: "force"}, "force"),
		confirm("When that does not parse", commandspec.Confirm{When: ".force ="}, "Confirm.When"),
		confirm("a name in Message", commandspec.Confirm{Message: "Delete {idd}?"}, "idd"),
		list("an unknown kind of format", func(m *commandgen.Model) { m.Output.Formats["n"] = &commandspec.Format{Kind: "zork"} }, "zork"),
		list("a format's foreign setting", func(m *commandgen.Model) { m.Output.Formats["ids"].Key = "id" }, "Key"),
		list("a secret of no field", func(m *commandgen.Model) { m.Secrets.Fields = append(m.Secrets.Fields, "Person.pinn") }, "Person.pinn"),
		list("a secret of an input", func(m *commandgen.Model) { m.Secrets.Fields = append(m.Secrets.Fields, "LoginInput.knock") }, "LoginInput.knock"),
		list("a secret of a union", func(m *commandgen.Model) { m.Secrets.Fields = append(m.Secrets.Fields, "SearchHit.pin") }, "SearchHit"),
		list("a condition that is no Boolean", func(m *commandgen.Model) { m.Secrets.When["Setting.value"] = "note" }, "note"),
		list("a code with an exit nobody named", func(m *commandgen.Model) { m.Errors.Exact = map[string]int{"X": 75} }, "75"),
		list("a group setting of no group", func(m *commandgen.Model) { m.GroupSummaries = map[string]string{"zork": "z"} }, "zork"),
		list("a hook of no command", func(m *commandgen.Model) { m.Hooks.Before[0].Commands = []string{"zork *"} }, "zork"),
		list("NoFlags of no flag", func(m *commandgen.Model) { m.Field("me").NoFlags = []string{"zork"} }, "zork"),
		list("a lookup that is no document", func(m *commandgen.Model) { m.Values["harbor"].Fallback.Query = "{ me { zork } }" }, "zork"),
		list("a lookup of an unknown value", func(m *commandgen.Model) {
			m.Arguments = map[string]*commandspec.ListBinding{"berthId": {Resolve: &commandspec.Resolve{Uses: []string{"zork"}, Query: "query($zork: String!) { harborBySlug(slug: $zork) { id } }", Pick: ".harborBySlug.id"}}}
		}, "zork"),
		{note: "ok: refused: a template that does not parse", opts: []commandgen.Option{commandgen.Templates(`{{define "header"}}{{if}}{{end}}`)}, fails: "template"},
		{note: "ok: refused: no schema there", cfg: func(c *commandgen.Config) { c.Schema = []string{"nothing.graphql"} }, fails: "nothing.graphql"},
		{note: "ok: refused: a scalar of an unknown kind", cfg: func(c *commandgen.Config) { c.Scalars = map[string]string{"DateTime": "zork"} }, fails: "zork"},
	}
}
