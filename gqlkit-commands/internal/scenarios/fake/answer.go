package fake

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

// Answer answers any field of the app's schema.graphql with made-up values
// of the right type: two items a list, the nth value of an enum and the nth
// type of a union for the nth item, no next page. secrets are the values of
// the fields named Type.field. Beside harness.RawMode's, its mode "data JSON"
// gives the root field's value.
func Answer(secrets map[string]string) func(c *harness.Call) any {
	// Read at the first request: gen.go is also run from other folders.
	load := sync.OnceValue(func() *faker {
		src, err := os.ReadFile("schema.graphql")
		if err != nil {
			panic(err)
		}
		return &faker{schema: gqlparser.MustLoadSchema(&ast.Source{Name: "schema.graphql", Input: string(src)}), secrets: secrets}
	})
	return func(c *harness.Call) any {
		if raw, ok := harness.RawMode(c); ok {
			return raw
		}
		if data, ok := strings.CutPrefix(c.Mode, "data "); ok {
			d := json.NewDecoder(strings.NewReader(data))
			d.UseNumber()
			var v any
			if err := d.Decode(&v); err != nil {
				panic(err)
			}
			return v
		}
		f := load()
		for _, root := range []*ast.Definition{f.schema.Query, f.schema.Mutation} {
			if root == nil {
				continue
			}
			if def := root.Fields.ForName(c.Field); def != nil {
				return f.value(def.Type, root.Name, c.Field, 1, 0)
			}
		}
		return nil
	}
}

// faker makes the values.
type faker struct {
	schema  *ast.Schema
	secrets map[string]string
}

// value is the nth value of a field, down to five objects deep.
func (f *faker) value(t *ast.Type, parent, field string, n, depth int) any {
	if t.Elem != nil {
		return []any{f.value(t.Elem, parent, field, 1, depth), f.value(t.Elem, parent, field, 2, depth)}
	}
	if s, ok := f.secrets[parent+"."+field]; ok {
		return s
	}
	def := f.schema.Types[t.NamedType]
	switch def.Kind {
	case ast.Enum:
		return def.EnumValues[(n-1)%len(def.EnumValues)].Name
	case ast.Scalar:
		return scalar(def.Name, field, n)
	}
	if depth == 5 {
		return nil
	}
	if types := f.schema.PossibleTypes[def.Name]; def.Kind != ast.Object && len(types) > 0 {
		def = types[(n-1)%len(types)]
	}
	out := harness.Obj{"__typename": def.Name}
	for _, x := range def.Fields {
		out[x.Name] = f.value(x.Type, def.Name, x.Name, n, depth+1)
	}
	return out
}

func scalar(kind, field string, n int) any {
	switch kind {
	case "Int", "UnsignedInt64":
		return n
	case "Float":
		return 1.5 * float64(n)
	case "Boolean":
		return field != "hasNextPage" && field != "hasPreviousPage" && n == 1
	case "ID", "uuid":
		return fmt.Sprintf("id-%d", n)
	case "DateTime", "Time", "timestamptz":
		return fmt.Sprintf("2026-12-0%dT10:00:00Z", n)
	case "Date", "Day", "date":
		return fmt.Sprintf("2026-12-0%d", n)
	case "bigint":
		return json.Number(fmt.Sprintf("900719925474099%d", n))
	case "numeric":
		return json.Number(fmt.Sprintf("12345678901234.560%d", n))
	case "JSON", "jsonb", "Labels":
		return harness.Obj{"k": n}
	}
	return fmt.Sprintf("%s-%d", field, n)
}
