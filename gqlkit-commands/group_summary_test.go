package commands

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
)

// A group's summary is set in the list (GroupSummaries) and reaches help,
// describe --json (the group and the whole list) and llms.txt alike; a
// group without one says "Commands for <word>" everywhere. v0.1.2 had no
// such setting: every group said "Commands for <word>", apps patched the
// cobra commands after Mount, and describe and llms.txt never saw it.
func TestGroupSummaryEverywhere(t *testing.T) {
	t.Parallel()
	list := genList(t, `type Item { id: ID! } type Tag { id: ID! } type Query { items: [Item!]! tags: [Tag!]! }`,
		commandgen.Hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			m.GroupSummaries = map[string]string{"item": "Work with items"}
			m.Groups = map[string][]string{"item": {"i"}}
			return nil
		}))
	e := newEnv(t, list)
	want := map[string]string{"item": "Work with items", "tag": "Commands for tag"}

	help := e.run("", "--help")
	for g, s := range want {
		if !strings.Contains(help.stdout, s) {
			t.Errorf("help does not show group %s as %q:\n%s", g, s, help.stdout)
		}
	}

	for g, s := range want {
		r := e.run("", "describe", "--json", g)
		var one struct {
			Command struct {
				Summary string `json:"summary"`
			} `json:"command"`
		}
		if err := json.Unmarshal([]byte(r.stdout), &one); err != nil || one.Command.Summary != s {
			t.Errorf("describe --json %s: summary %q, want %q (exit %d %s %s)", g, one.Command.Summary, s, r.code, r.stdout, r.stderr)
		}
	}

	var all struct {
		Groups []struct {
			Name    string   `json:"name"`
			Summary string   `json:"summary"`
			Aliases []string `json:"aliases"`
		} `json:"groups"`
	}
	r := e.run("", "describe", "--json")
	if err := json.Unmarshal([]byte(r.stdout), &all); err != nil {
		t.Fatalf("describe --json: %v", err)
	}
	got := map[string]string{}
	for _, g := range all.Groups {
		got[g.Name] = g.Summary
		if g.Name == "item" && (len(g.Aliases) != 1 || g.Aliases[0] != "i") {
			t.Errorf("describe --json: group item aliases %q, want [i]", g.Aliases)
		}
	}
	if len(got) != len(want) || got["item"] != want["item"] || got["tag"] != want["tag"] {
		t.Errorf("describe --json groups %v, want %v", got, want)
	}

	llms := e.run("", "describe", "--llms").stdout
	for _, line := range []string{"- `acme item` (also `i`): Work with items", "- `acme tag`: Commands for tag"} {
		if !strings.Contains(llms, line) {
			t.Errorf("llms.txt has no line %q:\n%s", line, llms)
		}
	}
}
