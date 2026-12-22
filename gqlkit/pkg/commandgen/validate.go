package commandgen

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

// validateDocuments checks every command, resolver and fallback document
// against the schema, and finds the secret fields of each command's real selection.
func (g *generator) validateDocuments() error {
	var errs []string
	check := func(where, doc string) *ast.QueryDocument {
		q, list := gqlparser.LoadQueryWithRules(g.schema, doc, nil)
		if len(list) > 0 {
			errs = append(errs, fmt.Sprintf("%s: invalid document: %v\n  %s", where, list, doc))
			return nil
		}
		return q
	}
	for _, c := range g.list.Commands {
		c.SecretPaths, c.SecretWhen, c.SelectSecrets = nil, nil, nil
		if c.Document == "" {
			continue
		}
		if q := check("command "+c.Name, c.Document); q != nil && len(q.Operations) > 0 {
			g.findSecrets(c, q.Operations[0])
		}
	}
	for _, key := range slices.Sorted(maps.Keys(g.list.Arguments)) {
		if r := g.list.Arguments[key].Resolve; r != nil {
			check("resolver "+key, r.Query)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(g.list.Values)) {
		if fb := g.list.Values[name].Fallback; fb != nil {
			check("value "+name+" fallback", fb.Query)
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "\n"))
	}
	return nil
}

// plainValue turns a default into the plain JSON types (string, float64,
// bool, []any, map[string]any, nil) the runner reads and the generated
// code can spell.
func plainValue(v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return out, nil
}
