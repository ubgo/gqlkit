package commandgen

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestHookOrder: a hook that ranges over a map adds and sets things in another
// order each time; what is written is the same.
func TestHookOrder(t *testing.T) {
	t.Parallel()
	schema := filepath.Join(t.TempDir(), "schema.graphql")
	if err := os.WriteFile(schema, []byte(frontSDL), 0o600); err != nil {
		t.Fatal(err)
	}
	steps := []func(m *Model) error{
		func(m *Model) error { return m.Document("Alpha", "{ names }") },
		func(m *Model) error {
			return m.Document("Beta", "query($id: ID!) { widget(id: $id, workspaceId: \"w\") { name } }")
		},
		func(m *Model) error { return m.FillAll("workspaceId", "WorkspaceID") },
		func(m *Model) error {
			m.Add(&commandspec.Command{Name: "init", Kind: commandspec.KindCustom, Summary: "Start", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
			return nil
		},
		func(m *Model) error {
			m.Add(&commandspec.Command{Name: "again", Kind: commandspec.KindCustom, Summary: "Again", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
			return nil
		},
		func(m *Model) error { return m.Rename("deleteWidget", "widget drop") },
	}
	files := func(backwards bool) map[string][]byte {
		cfg := scalars()
		cfg.Schema, cfg.Output, cfg.Package = []string{schema}, "cmdlist", "cmdlist"
		res, err := Build(cfg, Hook(func(m *Model) error {
			for i := range steps {
				if backwards {
					i = len(steps) - 1 - i
				}
				if err := steps[i](m); err != nil {
					return err
				}
			}
			return nil
		}))
		if err != nil {
			t.Fatal(err)
		}
		return res.Files
	}
	one, two := files(false), files(true)
	for name, b := range one {
		if !bytes.Equal(b, two[name]) {
			t.Errorf("%s depends on the order in the hook", name)
		}
	}
}
