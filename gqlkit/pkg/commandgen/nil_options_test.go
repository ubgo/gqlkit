package commandgen

import (
	"strings"
	"testing"

	"github.com/vektah/gqlparser/v2/ast"
)

// TestNilOptions gives every option that takes a function a nil one, alone
// and beside good ones: generation fails with its name and place, and never
// panics.
func TestNilOptions(t *testing.T) {
	t.Parallel()
	const sdl = `type Query { widget(id: ID): Widget } type Widget { id: ID name: String }`
	for _, tc := range []struct {
		name     string
		good, no Option
	}{
		{"Filter", Filter(func(*Operation) bool { return true }), Filter(nil)},
		{"FilterArgs", FilterArgs(func(*Operation, *ast.ArgumentDefinition) bool { return true }), FilterArgs(nil)},
		{"FilterFields", FilterFields(func(*ast.Definition, *ast.FieldDefinition) bool { return true }), FilterFields(nil)},
		{"Hook", Hook(named), Hook(nil)},
	} {
		for want, opts := range map[string][]Option{
			tc.name + " 1 is given nil, not a function": {tc.no},
			tc.name + " 2 is given nil, not a function": {tc.good, tc.no, tc.good},
			"option 2 is nil": {tc.good, nil},
		} {
			_, err := gen(t, sdl, opts...)
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("%s: %v, want %q", tc.name, err, want)
			}
		}
		if _, err := gen(t, sdl, tc.good, Hook(named)); err != nil {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
}
