package commands

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// F52: --jq with several results and -o yaml printed one mapping with
// repeated keys, which a parser reads as the last row alone. Every way a
// run prints more than one value gives one document each, and one value
// none of the marks between them.
func TestSeveralYAMLValuesAreSeveralDocuments(t *testing.T) {
	t.Parallel()
	list := genList(t, `type W { id: ID! name: String } type Query { widgets: [W!]! }`, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Add(&commandspec.Command{Name: "twice", Kind: commandspec.KindCustom, Summary: "Print two values", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		return nil
	}))
	for _, tc := range []struct {
		args []string
		want int
	}{
		{[]string{"widget", "list", "-o", "yaml", "--jq", ".[]"}, 2},
		{[]string{"widget", "list", "-o", "yaml", "--jq", ".[] | .id, .name"}, 4},
		{[]string{"widget", "list", "-o", "yaml", "--jq", ".[0]"}, 1},
		{[]string{"widget", "list", "-o", "yaml"}, 1},
		{[]string{"twice", "-o", "yaml"}, 2},
	} {
		e := newEnv(t, list)
		e.fake.on("widgets", `[{"id":"1","name":"a\r\nb"},{"id":"2","name":"---"}]`)
		e.setup = func(a *App) {
			a.Handle("twice", func(c *Ctx) error {
				if err := c.Print(map[string]any{"id": 1}); err != nil {
					return err
				}
				return c.Print(map[string]any{"id": 2})
			})
		}
		r := e.run("", tc.args...)
		docs, d := 0, yaml.NewDecoder(strings.NewReader(r.stdout))
		for {
			var v any
			err := d.Decode(&v)
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Fatalf("%q: %v: %s", tc.args, err, r.stdout)
			}
			docs++
		}
		if r.code != 0 || docs != tc.want {
			t.Errorf("%q: exit %d, %d documents, want %d: %s%s", tc.args, r.code, docs, tc.want, r.stdout, r.stderr)
		}
	}
}
