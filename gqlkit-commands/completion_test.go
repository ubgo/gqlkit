package commands

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
)

// Shell completion offers an enum flag's values and -o's formats. v0.1.2
// offered nothing (cobra's hidden __complete printed only the directive).
func TestCompletionOffersChoicesAndFormats(t *testing.T) {
	t.Parallel()
	list := genList(t, `enum Color { RED GREEN } type W { id: ID! } type Query { widgets(color: Color): [W!]! }`,
		commandgen.Hook(func(m *commandgen.Model) error { m.App.Name = "acme"; return nil }))
	e := newEnv(t, list)
	r := e.run("", "__complete", "widget", "list", "--color", "")
	if !strings.Contains(r.stdout, "RED\n") || !strings.Contains(r.stdout, "GREEN\n") {
		t.Errorf("completion of --color: %q", r.stdout)
	}
	r = e.run("", "__complete", "widget", "list", "-o", "")
	for _, f := range []string{"json\n", "table\n"} {
		if !strings.Contains(r.stdout, f) {
			t.Errorf("completion of -o lacks %q: %q", f, r.stdout)
		}
	}
}
