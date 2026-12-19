package commandgen

import (
	"bytes"
	"encoding/json"
	"flag"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/ubgo/gqlkit/gqlkit/pkg/schemagql"
)

// update rewrites the golden files: go test ./pkg/commandgen -update
var update = flag.Bool("update", false, "rewrite golden files")

// goldenCases are the schemas with golden command lists.
var goldenCases = []struct {
	name, schema string
}{
	{"acme-shop", "testdata/acme-shop/schema.graphql"},
	{"notes", "testdata/notes/schema.graphql"},
	{"mockapi", "../../../mockapi/graph/schema.graphqls"},
	{"shapes", "testdata/shapes/schema.graphql"},
	{"catalog", "testdata/catalog/schema.graphql"},
	{"catalog-bare", "testdata/catalog/schema.graphql"},
}

func TestGolden(t *testing.T) {
	for _, tc := range goldenCases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := FromFiles(filepath.Join("testdata", tc.name, commandspec.DefaultConfigFile), []string{tc.schema}, "test")
			if err != nil {
				t.Fatal(err)
			}
			summary, err := json.MarshalIndent(out.Summary, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			files := maps.Clone(out.Files)
			files["summary.json"] = append(summary, '\n')
			for name, got := range files {
				golden := filepath.Join("testdata", tc.name, name+".golden")
				if *update {
					if err := os.WriteFile(golden, got, 0o644); err != nil {
						t.Fatal(err)
					}
					continue
				}
				want, err := os.ReadFile(golden)
				if err != nil {
					t.Fatalf("%v (run with -update)", err)
				}
				if !bytes.Equal(got, want) {
					t.Errorf("%s differs from %s (run with -update and review the diff)", name, golden)
				}
			}
			if _, err := commandspec.ParseList(out.Files[commandspec.ListFile]); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// gen runs the generator on inline SDL and config.
func gen(t *testing.T, sdl, config string) (*Output, error) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "s.graphql"), []byte(sdl), 0o600); err != nil {
		t.Fatal(err)
	}
	schema, err := schemagql.GetSchema([]string{filepath.Join(dir, "s.graphql")})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := commandspec.ParseConfig([]byte(config))
	if err != nil {
		return nil, err
	}
	return Generate(Input{Schema: schema, SchemaText: []byte(sdl), Config: cfg, ConfigText: []byte(config), Generator: "test"})
}

func TestGenerateErrors(t *testing.T) {
	t.Parallel()
	const sdl = `type T { id: ID! } type Query { things: [T!]! thing(id: ID!): T } type Mutation { frobnicate(id: ID!): T  createThing(id: ID!): T  thingCreate(id: ID!): T }`
	for _, tc := range []struct {
		name, config, want string
	}{
		{"collision of config names", `{"app":{"name":"a"},"commands":{"createThing":{"name":"x y"},"thingCreate":{"name":"x y"}}}`, `"x y" is given by both`},
		{"paging style alone, wrong shape", `{"app":{"name":"a"},"commands":{"things":{"paging":{"style":"relay"}}}}`, `does not have the relay shape`},
		{"paging without style", `{"app":{"name":"a"},"commands":{"things":{"paging":{"limit":"x"}}}}`, `needs a style`},
		{"page style without an end", `{"app":{"name":"a"},"commands":{"thing":{"paging":{"style":"page","page":"id"}}}}`, `needs hasNext, totalPages or limit`},
		{"unknown key", `{"app":{"name":"a"},"comands":{}}`, `unknown key "comands"`},
		{"unknown field", `{"app":{"name":"a"},"commands":{"nope":{}}}`, `nope is not a Query or Mutation field`},
		{"bad select", `{"app":{"name":"a"},"operations":{"include":["things"]},"commands":{"things":{"select":"nope"}}}`, `invalid document`},
		{"secret positional", `{"app":{"name":"a"},"operations":{"include":["thing"]},"commands":{"thing":{"positional":["id"],"args":{"id":{"secret":true}}}}}`, `cannot be positional`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := gen(t, sdl, tc.config)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestNaming(t *testing.T) {
	t.Parallel()
	const sdl = `type T { id: ID! } type Query { variables: [T!]! project: T statuses: [T!]! itemsConnection(first: Int, after: String): C! } type C { nodes: [T!]! pageInfo: P! } type P { hasNextPage: Boolean! endCursor: String } type Mutation { setVariable(id: ID!): T messageSend(id: ID!): T }`
	for _, tc := range []struct {
		name, config string
		want         []string
	}{
		{"noun-verb", `{"app":{"name":"a"},"naming":{"singular":{"statuses":"status"}}}`, []string{"item list", "message send", "project get", "status list", "variable list", "variable set"}},
		{"flat", `{"app":{"name":"a"},"naming":{"style":"flat","singular":{"statuses":"status"}}}`, []string{"get-project", "list-item", "list-status", "list-variable", "send-message", "set-variable"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			out, err := gen(t, sdl, tc.config)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, c := range out.List.Commands {
				got = append(got, c.Name)
			}
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Fatalf("names = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestDepluralise(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"todos": "todo", "entries": "entry", "boxes": "box", "classes": "class", "status": "status", "users": "user", "news": "new", "ids": "ids"} {
		if got := depluralise(in); got != want {
			t.Errorf("depluralise(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSecretArgGlob(t *testing.T) {
	t.Parallel()
	const sdl = `type T { id: ID! } type Query { t: T } type Mutation { rollKey(id: ID!, seed: String!, n: Int): T }`
	out, err := gen(t, sdl, `{"app":{"name":"a"},"secrets":{"args":["*.seed","*.n"]}}`)
	if err != nil {
		t.Fatal(err)
	}
	c := out.List.Command("key roll")
	if c == nil {
		t.Fatal("no key roll")
	}
	for _, a := range c.Args {
		want := a.Name == "seed" // n is an int: a glob never makes a non-string secret
		if a.Secret != want {
			t.Errorf("%s secret = %v, want %v", a.Name, a.Secret, want)
		}
	}
}
