package commands

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

// selectTypesSDL has a field "value" on several types, reached plainly, through an
// interface and through a union.
const selectTypesSDL = `
interface Item { id: ID! value: String }
interface Named { id: ID! value: String }
type Variable implements Item & Named { id: ID! value: String }
type Mix implements Item { id: ID! value: String vars: [Variable!] one: Variable item: Item items: [Item!] any: [Any!] self: Mix }
type Metric { id: ID! value: String }
union Any = Variable | Mix | Metric
type Query { mix: Mix mixes: [Mix!]! item: Item items: [Item!]! any: [Any!]! metric: Metric variable: Variable }`

// answerOf answers a document from a schema as a server does: the text of a
// field is "Type.field" of the object it is of, and an interface or a union
// gives one object of each type in a list, the first in a single field.
type answerOf struct {
	schema *ast.Schema
	first  int
	// at are the texts there may be at each path.
	at map[string]map[string]bool
}

func (a *answerOf) field(typ *ast.Type, def *ast.Definition, f *ast.Field, path string) any {
	of := a.schema.Types[typ.Name()]
	if of.Kind == ast.Scalar {
		text := def.Name + "." + f.Name
		if a.at[path] == nil {
			a.at[path] = map[string]bool{}
		}
		a.at[path][text] = true
		return text
	}
	types := []*ast.Definition{of}
	if of.Kind != ast.Object {
		types = a.schema.GetPossibleTypes(of)
	}
	if typ.Elem == nil {
		return a.object(types[a.first%len(types)], f.SelectionSet, path)
	}
	var out []any
	for _, t := range types {
		out = append(out, a.object(t, f.SelectionSet, path))
	}
	return out
}

func (a *answerOf) object(def *ast.Definition, set ast.SelectionSet, path string) map[string]any {
	out := map[string]any{}
	var walk func(set ast.SelectionSet)
	walk = func(set ast.SelectionSet) {
		for _, s := range set {
			switch v := s.(type) {
			case *ast.InlineFragment:
				is := v.TypeCondition == "" || v.TypeCondition == def.Name || slices.Contains(def.Interfaces, v.TypeCondition) ||
					slices.Contains(a.schema.GetPossibleTypes(a.schema.Types[v.TypeCondition]), def)
				if is && askedBy(v.Directives) != askedNever {
					walk(v.SelectionSet)
				}
			case *ast.Field:
				switch {
				case askedBy(v.Directives) == askedNever:
					a.field(v.Definition.Type, def, v, path+"."+v.Alias) // its text stays possible at the path
				case v.Name == "__typename":
					out[v.Alias] = def.Name
				default:
					got := a.field(v.Definition.Type, def, v, path+"."+v.Alias)
					if was, ok := out[v.Alias].(map[string]any); ok {
						for k, x := range got.(map[string]any) {
							was[k] = x
						}
						continue
					}
					out[v.Alias] = got
				}
			}
		}
	}
	walk(set)
	return out
}

// TestSelectMasksByTypeAndField (class guard, blind test 8, J43): --select
// masked every field with the name of a secret one, so `mix list --select
// 'id value'` hid a public value that the same command prints without it.
// The secret on one type, on another, on two, on an interface, on a third
// type × every root (an object, a list, an interface, a union, a type that
// reaches no secret) × every way to write the field (alias, another field
// under its name, fragments on the type, an interface, none, one in another,
// directives, __typename) × every way down to it × formats. No secret ever
// prints; a public value does, unless a secret one may stand at its path.
func TestSelectMasksByTypeAndField(t *testing.T) {
	t.Parallel()
	schema := gqlparser.MustLoadSchema(&ast.Source{Input: selectTypesSDL})
	fields := []string{
		"value", "v: value", "value: id", "id value v: value", "__typename value", "value: __typename",
		"value @include(if: true)", "id value @skip(if: true)", "id: value",
	}
	wraps := []string{"%s", "... { %s }", "... @include(if: true) { %s }", "... on Item { %s }", "... on Named { %s }", "... on Mix { %s }", "... on Variable { %s }", "... on Metric { %s }",
		"... on Mix { %s } ... on Metric { value }", "... on Variable { id } ... on Mix { %s }", "... on Item { ... on Mix { %s } }", "... on Mix { ... on Item { %s } }", "... on Named { ... on Item { ... { %s } } }"}
	downs := []string{"%s", "id self { %s }", "value vars { %s }", "x: one { %s } value", "item { %s }", "items { %s } id", "any { %s }", "self { value: one { %s } }", "any { ... on Mix { value: self { %s } } }"}
	ran := 0
	for name, tc := range map[string]struct{ secret []string }{
		"another type": {[]string{"Variable.value"}}, "this type": {[]string{"Mix.value"}}, "both": {[]string{"Variable.value", "Mix.value"}},
		"an interface": {[]string{"Named.value"}}, "every item": {[]string{"Item.value"}}, "a type apart": {[]string{"Metric.value"}}, "a list": {[]string{"Mix.vars"}},
	} {
		list := genList(t, selectTypesSDL, commandgen.Hook(func(m *commandgen.Model) error {
			m.App.Name, m.Secrets.Mask, m.Secrets.Fields = "acme", "****", tc.secret
			for _, f := range []string{"mix", "mixes", "item", "items", "any", "metric", "variable"} {
				if err := m.Rename(f, f); err != nil {
					return err
				}
			}
			return nil
		}))
		isSecret := func(text string) bool {
			typ, field, _ := strings.Cut(text, ".")
			return slices.ContainsFunc(append([]string{typ}, schema.Types[typ].Interfaces...), func(t string) bool { return slices.Contains(tc.secret, t+"."+field) })
		}
		for _, root := range []string{"mix", "mixes", "item", "items", "any", "metric", "variable"} {
			ran++
			t.Run(name+"/"+root, func(t *testing.T) {
				t.Parallel()
				e := newEnv(t, list)
				for i, field := range fields {
					for j, wrap := range wraps {
						for k, down := range downs {
							if testing.Short() && (i+j+k)%5 != 0 {
								continue
							}
							selection := fmt.Sprintf(down, fmt.Sprintf(wrap, field))
							doc, errs := gqlparser.LoadQueryWithRules(schema, "{ "+root+" { "+selection+" } }", nil)
							if len(errs) > 0 {
								continue // a server refuses it
							}
							a := &answerOf{schema: schema, first: i + j + k, at: map[string]map[string]bool{}}
							f := doc.Operations[0].SelectionSet[0].(*ast.Field)
							for range 3 { // whichever type a single object is of
								a.first++
								a.field(f.Definition.Type, schema.Query, f, "")
							}
							b, err := json.Marshal(a.field(f.Definition.Type, schema.Query, f, ""))
							if err != nil {
								t.Fatal(err)
							}
							e.fake.on(root, string(b))
							format := []string{"json", "yaml", "json", "jq"}[(i+j+k)%4]
							args := []string{root, "--select", selection, "-o", format}
							if format == "jq" {
								args = []string{root, "--select", selection, "--jq", "tojson"}
							}
							r := e.run("", args...)
							if r.code != 0 {
								t.Fatalf("%s %q: exit %d %s", root, selection, r.code, r.stderr)
							}
							for path, texts := range a.at {
								mayBeSecret := strings.Contains(path+".", ".vars.") && tc.secret[0] == "Mix.vars"
								for text := range texts {
									mayBeSecret = mayBeSecret || isSecret(text)
								}
								for text := range texts {
									shown := strings.Contains(r.stdout, text)
									if isSecret(text) && shown {
										t.Errorf("%v: %s --select %q prints %s:\n%s", tc.secret, root, selection, text, r.stdout)
									}
									if !mayBeSecret && !shown && strings.Contains(string(b), text) {
										t.Errorf("%v: %s --select %q masks the public %s at %s:\n%s", tc.secret, root, selection, text, path, r.stdout)
									}
								}
							}
						}
					}
				}
			})
		}
	}
	if ran == 0 {
		t.Fatal("nothing ran")
	}
}

// TestSelectOfAnUnknownTypeMasksByName: a field the list does not know (the
// server got it since), a list generated before Secrets.Types and one whose
// Secrets.Fields Go code added to say nothing of a type, so the name masks.
func TestSelectOfAnUnknownTypeMasksByName(t *testing.T) {
	t.Parallel()
	list := genList(t, selectTypesSDL, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name, m.Secrets.Mask, m.Secrets.Fields = "acme", "****", []string{"Variable.value"}
		m.Field("mix").Name = "mix"
		m.Field("mixes").Name = "mixes"
		return nil
	}))
	older := func(l *commandspec.List) { l.Secrets.Types = nil }
	added := func(l *commandspec.List) { l.Secrets.Fields = append(l.Secrets.Fields, "Mix.value") }
	for _, tc := range []struct {
		name, selection, answer string
		edit                    func(*commandspec.List)
	}{
		{"a new field", "fresh { v: value }", `{"fresh":{"v":"hunter2"}}`, nil},
		{"a new list", "fresh { a: value deep { value } }", `{"fresh":[{"a":"hunter2","deep":[[{"value":"hunter2"}]]}]}`, nil},
		{"a new type", "any { ... on Fresh { value } }", `{"any":[{"value":"hunter2"}]}`, nil},
		{"a new field below a known one", "vars { fresh { VALUE } }", `{"vars":[{"fresh":{"VALUE":"hunter2"}}]}`, nil},
		{"a list from before", "v: value", `{"v":"hunter2"}`, older},
		{"a secret added at run time", "v: value", `{"v":"hunter2"}`, added},
	} {
		e := newEnv(t, list)
		e.edit = tc.edit
		e.fake.on("mix", tc.answer)
		masked(t, e, "mix", "--select", tc.selection)
	}
}
