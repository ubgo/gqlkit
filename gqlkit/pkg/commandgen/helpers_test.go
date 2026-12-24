package commandgen

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vektah/gqlparser/v2/ast"
)

// gen is front with the names GroupVerb gives.
func gen(t *testing.T, sdl string, opts ...Option) (*Model, error) {
	t.Helper()
	return front(t, sdl, scalarless(), opts...)
}

// named names the app, as every list has it.
func named(m *Model) error { m.App.Name = "acme"; return nil }

func scalarless() Config { return Config{Naming: Naming{Command: GroupVerb()}} }

// built generates a schema, each command named as its field, with one scalar's
// kind.
func built(t *testing.T, sdl, scalar, kind string, hook func(*Model) error) *Result {
	t.Helper()
	schema := filepath.Join(t.TempDir(), "schema.graphql")
	if err := os.WriteFile(schema, []byte(sdl), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Schema: []string{schema}, Package: "list", Scalars: map[string]string{scalar: kind}, Naming: Naming{Command: func(op *Operation) string { return op.Name }}}
	res, err := Build(cfg, Hook(hook))
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// notNamed keeps every field but the ones of a name.
func notNamed(name string) func(*ast.Definition, *ast.FieldDefinition) bool {
	return func(_ *ast.Definition, f *ast.FieldDefinition) bool { return f.Name != name }
}
