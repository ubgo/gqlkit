package commandgen

import (
	"fmt"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/ubgo/gqlkit/gqlkit/pkg/schemagql"
	"github.com/vektah/gqlparser/v2/ast"
)

// loadSchema reads the SDL files the globs match. A glob that matches no
// file fails, naming it, so a moved schema never yields an empty app.
func loadSchema(globs []string) (*ast.Schema, error) {
	for _, g := range globs {
		m, err := doublestar.FilepathGlob(g)
		if err != nil {
			return nil, fmt.Errorf("schema glob %s: %w", g, err)
		}
		if len(m) == 0 {
			return nil, fmt.Errorf("schema glob %s matches no file", g)
		}
	}
	return schemagql.GetSchema(globs)
}
