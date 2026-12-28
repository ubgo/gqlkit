package clientgents

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/util"
	"github.com/vektah/gqlparser/v2/ast"
)

// TypedIDsConfig gives ids their own TypeScript types. GraphQL has one ID
// scalar, so every id in the SDK is a plain string and passing a user's id
// where a todo's belongs compiles. Each entry of Types declares one type (a
// string only its own constructor or the API's answers produce) and the
// positions that carry it.
//
// A position is a key in one of three forms:
//
//	"todoId"         every field, argument and input field of scalar ID with that name
//	"Todo.id"        one field of an object, interface or input type
//	"Query.todo.id"  one argument of a field
//
// A key with a type name beats a bare name, and may also name a scalar other
// than ID that is typed string or number (an id declared as String). Nothing
// is derived from names on its own: `id` says nothing about whose id it is
// on an argument, and a wrong guess would be a wrong type.
type TypedIDsConfig struct {
	// Types maps the TypeScript type name ("TodoId") to its positions.
	Types map[string][]string `json:"types"`
	// Untyped lists positions that stay the plain scalar on purpose. It
	// takes a position out of a bare name, and out of Strict's report.
	Untyped []string `json:"untyped,omitempty"`
	// Strict fails generation while a position of scalar ID is in neither
	// list, so an id added to the schema later cannot stay a plain string
	// unnoticed.
	Strict bool `json:"strict,omitempty"`
}

// TSTypedID is one id type declared in scalars/index.ts.
type TSTypedID struct {
	Name string // e.g. "TodoId"
	Base string // the scalar's TS type it extends: "string" or "number"
}

// TSScalarsData is the template data of scalars/index.ts.
type TSScalarsData struct {
	Scalars  []TSScalar
	TypedIDs []TSTypedID // empty without a typedIds config
}

// gqlIDScalar is GraphQL's built-in ID scalar.
const gqlIDScalar = "ID"

// typedIDBases are the TS types an id type can extend. A brand on anything
// else (an imported class, a union, an object) would not describe the value.
var typedIDBases = []string{"string", "number"}

// reservedTypeNames are names an id type cannot take because generated files
// use them for something else: globals, and the generics of the builders.
var reservedTypeNames = []string{"Array", "Error", "GqlString", "Promise", "Record", "T", "TResult", "U"}

// typedIDs is a TypedIDsConfig resolved against the schema.
type typedIDs struct {
	declared []TSTypedID
	// byLeaf holds the id type of a position, keyed by the named (unwrapped)
	// type node of that position. The parser builds one node per position,
	// so everything that renders or imports a type from its *ast.Type sees
	// the id type without being told where it stands.
	byLeaf map[*ast.Type]string
}

// idPosition is one place of the schema that renders a scalar.
type idPosition struct {
	key  string // "Todo.id" or "Query.todo.id"
	name string // the last part, which a bare key matches
	leaf *ast.Type
}

// leafType unwraps the lists of t down to its named type node.
func leafType(t *ast.Type) *ast.Type {
	for t != nil && t.Elem != nil {
		t = t.Elem
	}
	return t
}

// typedID returns the id type of the position t stands at, or "".
func (g *Generator) typedID(t *ast.Type) string {
	return g.typedIDs.byLeaf[leafType(t)]
}

// resolveTypedIDs checks cfg against the schema and assigns every position
// its type. All mistakes are reported together, since a config is usually
// written for the whole schema at once.
func (g *Generator) resolveTypedIDs(cfg *TypedIDsConfig) error {
	g.typedIDs = typedIDs{byLeaf: map[*ast.Type]string{}}
	if cfg == nil {
		return nil
	}
	positions := g.scalarPositions()
	byKey := make(map[string]idPosition, len(positions))
	bareNames := map[string]bool{}
	for _, p := range positions {
		byKey[p.key] = p
		if p.leaf.NamedType == gqlIDScalar {
			bareNames[p.name] = true
		}
	}

	var problems []error
	fail := func(sentinel error, format string, args ...any) {
		problems = append(problems, fmt.Errorf(`"typedIds" %s: %w`, fmt.Sprintf(format, args...), sentinel))
	}

	// owner maps a key to the type that lists it; "" is the untyped list.
	owner := map[string]string{}
	claim := func(key, typeName string) {
		if other, taken := owner[key]; taken {
			fail(ErrTypedIDDuplicate, "%q is listed under %s and %s", key, typedIDListName(other), typedIDListName(typeName))
			return
		}
		known := bareNames[key]
		if strings.Contains(key, fieldKeySep) {
			_, known = byKey[key]
		}
		if !known {
			fail(ErrTypedIDUnknown, "%s: %q", typedIDListName(typeName), key)
			return
		}
		owner[key] = typeName
	}

	names := make([]string, 0, len(cfg.Types))
	for name := range cfg.Types {
		names = append(names, name)
	}
	sort.Strings(names)
	taken := g.exportedTypeNames()
	for _, name := range names {
		if !tsIdentifier.MatchString(name) || name[0] < 'A' || name[0] > 'Z' {
			fail(ErrTypedIDNameInvalid, "%q", name)
		} else if taken[name] {
			fail(ErrTypedIDNameTaken, "%q", name)
		}
		if len(cfg.Types[name]) == 0 {
			fail(ErrTypedIDUnused, "%q", name)
		}
		for _, key := range cfg.Types[name] {
			claim(key, name)
		}
	}
	for _, key := range cfg.Untyped {
		claim(key, "")
	}

	bases := map[string]string{}
	used := map[string]bool{}
	for _, p := range positions {
		key := p.key
		name, listed := owner[key]
		if !listed && p.leaf.NamedType == gqlIDScalar {
			key = p.name
			name, listed = owner[key]
		}
		if !listed {
			if cfg.Strict && p.leaf.NamedType == gqlIDScalar {
				fail(ErrTypedIDMissing, "%s", p.key)
			}
			continue
		}
		used[key] = true
		if name == "" {
			continue
		}
		base := g.tsTypeMap.Get(p.leaf.NamedType)
		if !slices.Contains(typedIDBases, base) || g.hasCodec(p.leaf.NamedType) {
			fail(ErrTypedIDBase, "%s: %s is a %s", name, p.key, p.leaf.NamedType)
			continue
		}
		if first, ok := bases[name]; ok && first != base {
			fail(ErrTypedIDBase, "%s: %s is a %s, its other positions are a %s", name, p.key, base, first)
			continue
		}
		bases[name] = base
		g.typedIDs.byLeaf[p.leaf] = name
	}

	// A bare name whose every position has a key of its own changes nothing.
	for _, key := range sortedMapKeys(owner) {
		if !used[key] {
			fail(ErrTypedIDUnused, "%s: %q", typedIDListName(owner[key]), key)
		}
	}
	if len(problems) > 0 {
		return errors.Join(problems...)
	}
	for _, name := range names {
		g.typedIDs.declared = append(g.typedIDs.declared, TSTypedID{Name: name, Base: bases[name]})
	}
	return nil
}

// typedIDListName names the list a key stands in, for an error.
func typedIDListName(typeName string) string {
	if typeName == "" {
		return `"untyped"`
	}
	return typeName
}

// scalarPositions lists every place the SDK renders a scalar: the fields of
// objects, interfaces and inputs, the fields of the operation roots and
// their arguments. Arguments of other fields are left out, because the SDK
// has no setter for them. Sorted by type name, then in schema order.
func (g *Generator) scalarPositions() []idPosition {
	var out []idPosition
	add := func(key, name string, t *ast.Type) {
		leaf := leafType(t)
		if def := g.schema.Types[leaf.NamedType]; def != nil && def.Kind == ast.Scalar {
			out = append(out, idPosition{key: key, name: name, leaf: leaf})
		}
	}
	defs := g.generatedDefs(ast.Object, ast.Interface, ast.InputObject)
	for _, root := range []*ast.Definition{g.schema.Query, g.schema.Mutation} {
		if root != nil && !slices.Contains(defs, root) {
			defs = append(defs, root)
		}
	}
	for _, def := range defs {
		isRoot := def == g.schema.Query || def == g.schema.Mutation
		for _, f := range emittedFields(def) {
			key := def.Name + fieldKeySep + f.Name
			add(key, f.Name, f.Type)
			if !isRoot {
				continue
			}
			for _, a := range f.Arguments {
				add(key+fieldKeySep+a.Name, a.Name, a.Type)
			}
		}
	}
	return out
}

// exportedTypeNames returns every type name an id type would clash with in a
// generated file: the schema's types, the classes built from them, the
// runtime's exports and reservedTypeNames.
func (g *Generator) exportedTypeNames() map[string]bool {
	names := map[string]bool{}
	for _, n := range slices.Concat(reservedTypeNames, []string{
		tsBaseBuilder, tsGraphQLClient, tsSelectionRequired, tsRequestOptions,
		tsArgEncoder, tsInputEncodePlan, tsGraphQLErrors, "FieldSelection",
	}) {
		names[n] = true
	}
	for name := range g.schema.Types {
		names[name] = true
		names[name+selectorSuffix] = true
		names[g.encodePlanName(name)] = true
	}
	for kind, root := range map[opKind]*ast.Definition{opQuery: g.schema.Query, opMutation: g.schema.Mutation} {
		names[opKindSpecs[kind].rootClass] = true
		if root == nil {
			continue
		}
		for _, f := range root.Fields {
			names[util.ToPascalCase(f.Name)+opKindSpecs[kind].builderSuffix] = true
		}
	}
	return names
}

// hasCodec reports whether scalar name is converted at runtime.
func (g *Generator) hasCodec(name string) bool {
	_, ok := g.scalarCodec(name)
	return ok
}

// sortedMapKeys returns the keys of m in order, for deterministic errors.
func sortedMapKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
