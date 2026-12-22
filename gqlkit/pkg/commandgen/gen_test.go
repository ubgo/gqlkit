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
	"github.com/vektah/gqlparser/v2/ast"
)

// update rewrites the golden files: go test ./pkg/commandgen -update
var update = flag.Bool("update", false, "rewrite golden files")

// TestGolden pins the generated Go code, llms.txt and summary of every
// fixture.
func TestGolden(t *testing.T) {
	for _, fx := range fixtures {
		t.Run(fx.name, func(t *testing.T) {
			res, err := Build(Config{Schema: []string{fx.schema}, Output: t.TempDir(), Package: "cmdlist", Scalars: fx.scalars, Naming: Naming{Command: GroupVerb()}}, fx.opts...)
			if err != nil {
				t.Fatal(err)
			}
			summary, err := json.MarshalIndent(res.Summary, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			files := maps.Clone(res.Files)
			files["summary.json"] = append(summary, '\n')
			for name, got := range files {
				golden := filepath.Join("testdata", fx.name, name+".golden")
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
			if !bytes.HasPrefix(res.Files["commands_gen.go"], []byte(GeneratedHeader+"\n")) {
				t.Error("commands_gen.go does not start with the generated-code line")
			}
		})
	}
}

// gen runs the generator on inline SDL with GroupVerb names, as the
// fixtures do.
func gen(t *testing.T, sdl string, opts ...Option) (*Result, error) {
	t.Helper()
	return genWith(t, sdl, Config{Naming: Naming{Command: GroupVerb()}}, opts...)
}

// genWith is gen with a Config (Schema, Output and Package are filled).
func genWith(t *testing.T, sdl string, cfg Config, opts ...Option) (*Result, error) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "s.graphql"), []byte(sdl), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg.Schema = []string{filepath.Join(dir, "s.graphql")}
	cfg.Output = filepath.Join(dir, "cmdlist")
	if cfg.Package == "" {
		cfg.Package = "cmdlist"
	}
	return Build(cfg, opts...)
}

// named is a hook that names the app, which every test list needs for
// llms.txt.
func named(m *Model) error { m.App.Name = "a"; return nil }

func TestGenerateErrors(t *testing.T) {
	t.Parallel()
	const sdl = `type T { id: ID! } type Query { things: [T!]! thing(id: ID!): T } type Mutation { frobnicate(id: ID!): T  createThing(id: ID!): T  thingCreate(id: ID!): T }`
	only := func(names ...string) Option {
		return Filter(func(op *Operation) bool {
			return len(names) == 0 || strings.Contains(" "+strings.Join(names, " ")+" ", " "+op.Name+" ")
		})
	}
	for _, tc := range []struct {
		name string
		opts []Option
		want string
	}{
		{"collision of hook names", []Option{Hook(func(m *Model) error {
			return steps(m.Rename("createThing", "x y"), m.Rename("thingCreate", "x y"))
		})}, `"x y" is given by both`},
		{"paging style alone, wrong shape", []Option{Hook(func(m *Model) error {
			return page(m, "things", commandspec.PagingSpec{Style: commandspec.PagingRelay})
		})}, `does not have the relay shape`},
		{"page style without an end", []Option{Hook(func(m *Model) error {
			return page(m, "thing", commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "id"})
		})}, `needs hasNext, totalPages or limit`},
		{"bad select", []Option{only("things"), Hook(func(m *Model) error { return m.Select(m.Field("things"), "nope") })}, `invalid document`},
		{"secret positional", []Option{only("thing"), Hook(func(m *Model) error {
			c := m.Field("thing")
			c.Arg("id").Secret = true
			return m.Positional(c, "id")
		})}, `cannot be positional`},
		{"hook error", []Option{Hook(func(m *Model) error { return os.ErrNotExist })}, `hook: file does not exist`},
		{"dropping a required argument", []Option{FilterArgs(func(op *Operation, a *ast.ArgumentDefinition) bool { return a.Name != "id" })}, `drops id, which is required`},
		{"unnamed command", []Option{Hook(func(m *Model) error { return m.Rename("things", " ") })}, `has no name`},
		{"bad scalar kind", nil, `Config.Scalars`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := Config{Naming: Naming{Command: GroupVerb()}}
			if tc.name == "bad scalar kind" {
				cfg.Scalars = map[string]string{"Time": "date"}
			}
			_, err := genWith(t, sdl, cfg, append([]Option{Hook(named)}, tc.opts...)...)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if !strings.HasPrefix(err.Error(), "commandgen: ") || strings.Count(err.Error(), "commandgen: ") != 1 {
				t.Errorf("%q does not start with the package's name, once", err)
			}
		})
	}
}

func TestNaming(t *testing.T) {
	t.Parallel()
	const sdl = `type T { id: ID! } type Query { variables: [T!]! project: T entries: [T!]! itemsConnection(first: Int, after: String): C! } type C { nodes: [T!]! pageInfo: P! } type P { hasNextPage: Boolean! endCursor: String } type Mutation { setVariable(id: ID!): T messageSend(id: ID!): T completeAll: T }`
	for _, tc := range []struct {
		name   string
		naming Naming
		want   []string
	}{
		{"default kebab", Naming{}, []string{"complete-all", "entries", "items-connection", "message-send", "project", "set-variable", "variables"}},
		{"group verb", Naming{Command: GroupVerb()}, []string{"complete-all", "entry list", "item list", "message send", "project get", "variable list", "variable set"}},
		{"own function", Naming{Command: func(op *Operation) string { return op.Kind + " " + op.Name }}, []string{"mutation completeAll", "mutation messageSend", "mutation setVariable", "query entries", "query itemsConnection", "query project", "query variables"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			res, err := genWith(t, sdl, Config{Naming: tc.naming}, Hook(named))
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, c := range res.Model.Commands {
				got = append(got, c.Name)
			}
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Fatalf("names = %v, want %v", got, tc.want)
			}
		})
	}
	// Naming.Flag names every flag.
	res, err := genWith(t, `type T { id: ID! } type Query { t(userId: ID!): T }`, Config{Naming: Naming{Flag: strings.ToUpper}}, Hook(named))
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Model.Commands[0].Args[0].Flag; got != "USERID" {
		t.Fatalf("flag = %q, want USERID", got)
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

// TestOutputCheckedFirst: a missing Config.Output is reported before the
// schema is read and the hooks run.
func TestOutputCheckedFirst(t *testing.T) {
	t.Parallel()
	_, err := Generate(Config{Schema: []string{"missing.graphql"}, Package: "cmdlist"}, Hook(func(*Model) error {
		t.Error("a hook ran")
		return nil
	}))
	if err == nil || err.Error() != "commandgen: Config.Output is required" {
		t.Fatalf("err = %v", err)
	}
}
