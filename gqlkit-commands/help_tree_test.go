package commands

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// helpTreeSDL has two groups: widget (list, get) and gadget (list).
const helpTreeSDL = `type Widget { id: ID! name: String! }
type Gadget { id: ID! name: String! }
type Query { widgets: [Widget!]! widget(id: ID!): Widget gadgets: [Gadget!]! }`

// hide hides the commands of the root fields.
func hide(fields ...string) commandgen.Option {
	return hook(func(m *commandgen.Model) error {
		for _, f := range fields {
			m.Field(f).Hidden = true
		}
		return nil
	})
}

// commandLines are the names help lists under "Available Commands:".
func commandLines(help string) []string {
	_, rest, _ := strings.Cut(help, "Available Commands:\n")
	rest, _, _ = strings.Cut(rest, "\n\n")
	var out []string
	for _, l := range strings.Split(rest, "\n") {
		if f := strings.Fields(l); len(f) > 0 {
			out = append(out, f[0])
		}
	}
	return out
}

// G13: a group whose every command is hidden was still listed in help.
// It is hidden too; its commands still run. A group with one visible
// command stays.
func TestGroupOfHiddenCommandsIsHidden(t *testing.T) {
	t.Parallel()
	e := newEnv(t, genList(t, helpTreeSDL, hide("widgets", "widget")))
	e.fake.on("widgets", `[{"id":"w1","name":"Sprocket"}]`)
	r := e.run("", "--help")
	got := commandLines(r.stdout)
	if r.code != 0 || strings.Contains(" "+strings.Join(got, " ")+" ", " widget ") {
		t.Errorf("root help lists the hidden group: exit %d, %v", r.code, got)
	}
	if !strings.Contains(" "+strings.Join(got, " ")+" ", " gadget ") {
		t.Errorf("root help lost the visible group: %v", got)
	}
	if r := e.run("", "widget", "list", "--json"); r.code != 0 || !strings.Contains(r.stdout, "Sprocket") {
		t.Errorf("a hidden command still runs: exit %d %q %s", r.code, r.stdout, r.stderr)
	}
	e = newEnv(t, genList(t, helpTreeSDL, hide("widget")))
	if got := commandLines(e.run("", "--help").stdout); !strings.Contains(" "+strings.Join(got, " ")+" ", " widget ") {
		t.Errorf("a group with a visible command is hidden: %v", got)
	}
}

// G19: help of an unknown topic printed "Unknown help topic" and exited 0,
// though every failure is one JSON line on stderr. It is a usage error,
// and the word is not echoed (it may be a pasted secret).
func TestHelpOfAnUnknownTopic(t *testing.T) {
	t.Parallel()
	e := newEnv(t, genList(t, helpTreeSDL))
	for _, args := range [][]string{{"help", "s3cr3t-nope"}, {"help", "widget", "s3cr3t-nope"}} {
		r := e.run("", args...)
		if r.code != commandspec.ExitUsage {
			t.Errorf("%v: exit %d, want %d: %q", args, r.code, commandspec.ExitUsage, r.stdout)
			continue
		}
		if el := r.errLine(t); el.Code != commandspec.CodeUsage || !strings.Contains(el.Message, "help") {
			t.Errorf("%v: error %+v", args, el)
		}
		if strings.Contains(r.stdout+r.stderr, "s3cr3t") {
			t.Errorf("%v: the word is echoed: %q %q", args, r.stdout, r.stderr)
		}
	}
	for _, args := range [][]string{{"help"}, {"help", "widget"}, {"help", "widget", "list"}, {"help", "login"}} {
		if r := e.run("", args...); r.code != 0 || !strings.Contains(r.stdout, "Usage:") {
			t.Errorf("%v: exit %d %q %s", args, r.code, r.stdout, r.stderr)
		}
	}
}
