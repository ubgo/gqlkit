package commandspec

import (
	"strings"
	"testing"
)

// Blind test 5, F7: a secret argument filled by a value with a flag took
// the secret on the command line (`--project-key K`), and nothing said
// so. A value with a flag is refused wherever it can fill a secret: as
// the Source of a secret argument, of a secret field, of a secret JSON or
// whole object, of a field of one; and as a variable that a resolver's or
// another value's lookup passes to a secret argument, at any depth and
// through a default or a fragment. The same list is taken when the value
// has no flag, and so is a flagged value that fills no secret.
func TestValueWithAFlagFillsNoSecret(t *testing.T) {
	t.Parallel()
	source := func(a Arg, more ...*Arg) func(*List) {
		return func(l *List) {
			a.Source = &ArgSource{Value: "key"}
			l.Commands = append(l.Commands, &Command{Name: "x", Field: "x", Kind: KindMutation, Args: append([]*Arg{&a}, more...)})
		}
	}
	resolver := func(doc string) func(*List) {
		return func(l *List) {
			l.Arguments = map[string]*ListBinding{"id": {Resolve: &Resolve{Query: doc, Pick: ".x"}}}
		}
	}
	fallback := func(doc string) func(*List) {
		return func(l *List) {
			l.Values["other"] = &Value{Flag: Ptr(""), Fallback: &Fallback{Query: doc, Pick: ".x"}}
		}
	}
	type tc struct {
		name string
		edit func(*List)
		want string // "" is a list that is taken with the flag
	}
	cases := []tc{
		{"secret argument", source(Arg{Name: "v", Kind: ArgString, Secret: true}), "argument v"},
		{"secret JSON", source(Arg{Name: "v", Kind: ArgJSON, Secret: true}), "argument v"},
		{"secret field", source(Arg{Name: "in.v", Var: "in", Field: "v", Kind: ArgString, Secret: true}), "argument in.v"},
		{"field of a secret object", source(Arg{Name: "in.v", Var: "in", Field: "v", Kind: ArgString}, &Arg{Name: "in", Var: "in", Kind: ArgObject, Secret: true}), "argument in.v"},
		{"plain argument", source(Arg{Name: "v", Kind: ArgString}), ""},
	}
	for name, doc := range map[string]string{
		"argument":      `query($key: String){ look(token: $key) { x } }`,
		"field":         `query($key: String){ look(in: {deep: {token: $key}}) { x } }`,
		"list":          `query($key: String){ look(in: [{deep: {token: $key}}]) { x } }`,
		"fragment":      `query($key: String){ ...F } fragment F on Query { look(token: $key) { x } }`,
		"secret object": `query($key: String){ look(box: {a: $key}) { x } }`,
	} {
		cases = append(cases, tc{"resolver, " + name, resolver(doc), `Arguments["id"].Resolve.Query`}, tc{"fallback, " + name, fallback(doc), `Values["other"].Fallback.Query`})
	}
	plain := `query($key: String){ look(slug: $key, in: {deep: {name: $key}}) { x } }`
	cases = append(cases, tc{"resolver, plain", resolver(plain), ""}, tc{"fallback, plain", fallback(plain), ""})
	for _, c := range cases {
		for _, flag := range []*string{nil, Ptr("api-key"), Ptr("")} {
			l := &List{Values: map[string]*Value{"key": {Flag: flag}}, Commands: []*Command{{
				Name: "look", Field: "look", Kind: KindQuery, Document: "query { look { x } }",
				Args: []*Arg{{Name: "token", Kind: ArgString, Secret: true}, {Name: "slug", Kind: ArgString}, {Name: "in.deep.token", Kind: ArgString, Secret: true}, {Name: "box", Kind: ArgObject, Secret: true}},
			}}}
			c.edit(l)
			FillList(l)
			err := ValidateList(l)
			name := *l.Values["key"].Flag
			if c.want == "" || name == "" {
				if err != nil {
					t.Errorf("%s, flag %q: %v; want it taken", c.name, name, err)
				}
				continue
			}
			for _, w := range []string{c.want, `"key"`, "--" + name, `commandspec.Ptr("")`} {
				if err == nil || !strings.Contains(err.Error(), w) {
					t.Errorf("%s, flag %q: %v; want it refused naming %s", c.name, name, err, w)
				}
			}
		}
	}
}
