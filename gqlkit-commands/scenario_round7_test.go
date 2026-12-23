package commands

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Blind test 7 (2026-12-23), two testers. Tester A (the app author,
// findings I1 to I50) built three apps: relay, a shop with Relay pages; db,
// a database API with filters that hold themselves; hand, a hosting API
// written by hand; repro holds the small schemas that show most findings
// of A. Tester B (combinations, state and size, I51 to I85) built orchard.
// Reports: docsi/reviews/2026-12-23-blind-test-7-a.md and -7-b.md (private).
//
// I5, I11 to I14, I18, I35, I44, I50, I52, I56, I57, I71, I72 and I85 have
// no line: only generation, a signal, a raw socket, an endless input or the
// time a run takes can show them. REGRESSIONS.md names the test of each.
//
// Beside its golden, every finding's line says what the report expects of
// it, as in round 5. A "checked and right" line starts with "ok".
func round7Scenarios() []*scenario {
	return slices.Concat(round7RelayScenarios(), round7DBScenarios(), round7HandScenarios(), round7ReproScenarios(), round7OrchardScenarios())
}

// round7Fake answers any field of a round's schema with made-up values of
// the right type, as tester A's fake server does: two items a list, the nth
// value of an enum and the nth type of a union for the nth item, no next
// page. secrets are the values of the fields named Type.field. Beside
// round6Raw's its mode "data JSON" gives the root field's value.
func round7Fake(folder string, secrets map[string]string) func(c *scenCall) any {
	name := filepath.Join("testdata", "scenarios", folder, "schema.graphql")
	src, err := os.ReadFile(name)
	if err != nil {
		panic(err)
	}
	f := &round7Faker{schema: gqlparser.MustLoadSchema(&ast.Source{Name: name, Input: string(src)}), secrets: secrets}
	return func(c *scenCall) any {
		if raw, ok := round6Raw(c); ok {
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
		for _, root := range []*ast.Definition{f.schema.Query, f.schema.Mutation} {
			if def := root.Fields.ForName(c.Field); def != nil {
				return f.value(def.Type, root.Name, c.Field, 1, 0)
			}
		}
		return nil
	}
}

type round7Faker struct {
	schema  *ast.Schema
	secrets map[string]string
}

// value is the nth value of a field, down to five objects deep.
func (f *round7Faker) value(t *ast.Type, parent, field string, n, depth int) any {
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
		return round7Scalar(def.Name, field, n)
	}
	if depth == 5 {
		return nil
	}
	if types := f.schema.PossibleTypes[def.Name]; def.Kind != ast.Object && len(types) > 0 {
		def = types[(n-1)%len(types)]
	}
	out := obj{"__typename": def.Name}
	for _, x := range def.Fields {
		out[x.Name] = f.value(x.Type, def.Name, x.Name, n, depth+1)
	}
	return out
}

func round7Scalar(kind, field string, n int) any {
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
		return obj{"k": n}
	}
	return fmt.Sprintf("%s-%d", field, n)
}

// round7Config groups commands by resource, as each of tester A's apps does.
func round7Config(depth int, scalars map[string]string) commandgen.Config {
	return commandgen.Config{
		Naming:       commandgen.Naming{Command: commandgen.GroupVerb()},
		Scalars:      scalars,
		InputObjects: commandgen.InputObjects{Flatten: commandspec.Ptr(depth)},
	}
}

func round7Renames(m *commandgen.Model, names map[string]string) []error {
	var errs []error
	for field, name := range names {
		errs = append(errs, m.Rename(field, name))
	}
	return errs
}

// keyValueFormats are formats over rows with a key and a value, by name and
// style.
func keyValueFormats(styles map[string]string) map[string]*commandspec.Format {
	formats := map[string]*commandspec.Format{}
	for name, style := range styles {
		formats[name] = &commandspec.Format{Kind: commandspec.FormatKeyValue, Key: "key", Value: "value", Style: style}
	}
	return formats
}

// round7AsksWhen makes a command ask when the condition is true.
func round7AsksWhen(command, when string) func(*commandspec.List) {
	return round7Asks(command, commandspec.Confirm{When: when})
}

// round7Asked are lines that ask and send nothing, then one that does not
// ask.
func round7Asked(runs step, asked ...string) []step {
	var steps []step
	for _, line := range asked {
		steps = append(steps, v(line).exits(10).sends())
	}
	return append(steps, runs)
}
