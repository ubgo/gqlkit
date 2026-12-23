package commands

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// fuzzToken is the token every fuzz run sends; it must never be printed.
const fuzzToken = "tok_fuzz_never_printed"

// FuzzArgs feeds arbitrary command lines and stdin to the shop app (flags,
// positionals, values, @files, --jq, -o, --select): whatever the input, the
// app returns (no panic, no hang), exits with a documented code, ends a
// failure with one JSON error line naming that exit, and never prints the
// token. A short run is part of the suite (the seeds below); run longer
// with: go test -run '^$' -fuzz FuzzArgs -fuzztime 2m
func FuzzArgs(f *testing.F) {
	list := genList(f, shopSDL, shop...)
	for _, seed := range []string{
		"order list", "order list --all --limit 2 -o table", "order get 1", "order cancel 1 --yes",
		"var list -p shop -e dev", "var set K --value-stdin -p shop", "var set K --value x",
		"export --format json -p shop", "import - --replace --yes -p shop", "import @/nonexistent -p shop",
		"product create --title a --price-cents x", "product create --input-json {", "--jq .[ order list",
		"order list --select id{", "-o nope order list", "--host :// order list",
		"describe --json", "describe nope", "api graphql --query {", "api graphql --var a", "login",
		"--", "-", "--=x", "-pp", "order", "var", "vars list --project=", "order list --limit -5",
	} {
		f.Add(seed, "A=1\n")
	}
	documented := map[int]bool{}
	for code := range commandspec.ExitNames {
		documented[code] = true
	}
	f.Fuzz(func(t *testing.T, line, stdin string) {
		args := strings.Fields(line)
		e := newEnv(t, list)
		e.token = fuzzToken
		e.fake.on("orders", `{"edges":[{"node":{"id":"o1","number":"1","status":"NEW","total":1,"customer":{"id":"c","email":"a@example.com","name":"A"},"createdAt":"2026-01-01T00:00:00Z"},"cursor":"c1"}],"pageInfo":{"hasNextPage":false,"endCursor":null}}`)
		r := e.run(stdin, args...)
		if !documented[r.code] {
			t.Fatalf("%q: exit %d is not documented", line, r.code)
		}
		if !strings.Contains(line+stdin, fuzzToken) && (strings.Contains(r.stdout, fuzzToken) || strings.Contains(r.stderr, fuzzToken)) {
			t.Fatalf("%q: the token was printed", line)
		}
		if r.code == 0 {
			return
		}
		lines := strings.Split(strings.TrimSpace(r.stderr), "\n")
		var el Error
		if err := json.Unmarshal([]byte(lines[len(lines)-1]), &el); err != nil || el.Exit != r.code || el.Code == "" {
			t.Fatalf("%q: exit %d without a JSON error line: %q", line, r.code, r.stderr)
		}
	})
}

// FuzzValues builds a random schema and runs each of its commands with
// random values against the model server. text is what string arguments
// take, so any string a person can type is tried. Whatever the values: the
// schema accepts the request, the server gets the very values given, and
// the output is the very answer.
func FuzzValues(f *testing.F) {
	for i, text := range []string{"x", "", "-", "--all", "@file", "a,b", "{", "null", "1e3", "é\n\t\"", "[1]", "$x", "true", " a "} {
		f.Add(int64(i), text)
		f.Add(int64(100+i), text)
	}
	f.Fuzz(func(t *testing.T, seed int64, text string) {
		if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
			return // argv and JSON cannot carry it
		}
		r := rand.New(rand.NewSource(seed))
		sdl := randomSchema(r, true)
		schema := modelSchema(t, sdl)
		p := filepath.Join(t.TempDir(), "schema.graphql")
		if err := os.WriteFile(p, []byte(sdl), 0o600); err != nil {
			t.Fatal(err)
		}
		naming := []string{"default", "group-verb"}[r.Intn(2)]
		list := listJSON(t, generate(t, []string{p}, commandgen.Naming(namings[naming])).Model.List)
		for i, c := range decodeList(t, list).Commands {
			args, want := fuzzValues(r, schema, c, text)
			s := &modelServer{schema: schema}
			got := runModel(t, decodeList(t, list), s, append(strings.Fields(c.Name), args...)...)
			problem := ""
			var printed any
			switch {
			case got.code != 0:
				problem = "it failed"
			case !reflect.DeepEqual(asJSON(t, s.requests[0].Variables), asJSON(t, want)):
				problem = fmt.Sprintf("sent %v, want %v", s.requests[0].Variables, want)
			case json.Unmarshal([]byte(got.stdout), &printed) != nil || !reflect.DeepEqual(printed, asJSON(t, s.last)):
				problem = fmt.Sprintf("printed another answer than %v", s.last)
			}
			if problem != "" {
				t.Fatalf("command %d, %s %q: %s\nexit %d\nstdout %s\nstderr %s\nrefused %v\nschema:\n%s", i, c.Name, args, problem, got.code, got.stdout, got.stderr, s.refused, sdl)
			}
		}
	})
}

// fuzzValues are random arguments for a command, and the variables they
// make: every required argument and about half of the others.
func fuzzValues(r *rand.Rand, schema *ast.Schema, c *commandspec.Command, text string) ([]string, map[string]any) {
	root := schema.Query
	if c.Kind == commandspec.KindMutation {
		root = schema.Mutation
	}
	var args []string
	want := map[string]any{}
	flagFor := func(name string) *commandspec.Arg {
		i := slices.IndexFunc(c.Args, func(a *commandspec.Arg) bool { return a.Name == name })
		if i < 0 {
			return nil
		}
		return c.Args[i]
	}
	give := func(a *commandspec.Arg, v any) {
		one := func(v any) {
			s, isText := v.(string)
			if !isText || a.Kind == commandspec.ArgJSON || a.Kind == commandspec.ArgObject {
				b, _ := json.Marshal(v)
				s = string(b)
			}
			args = append(args, "--"+a.Flag+"="+s)
		}
		if items, ok := v.([]any); ok && a.List {
			for _, x := range items {
				one(x)
			}
			return
		}
		one(v)
	}
	for _, a := range root.Fields.ForName(c.Field).Arguments {
		must := a.Type.NonNull && a.DefaultValue == nil
		if !must && r.Intn(2) == 0 {
			continue
		}
		v := fuzzValue(r, schema, a.Type, text, 0)
		want[a.Name] = v
		def := schema.Types[a.Type.Name()]
		fields, isObject := v.(map[string]any)
		if !isObject || def.Kind != ast.InputObject {
			give(flagFor(a.Name), v)
			continue
		}
		// One flag per field when every field given has one, or the whole
		// object as JSON.
		flat := len(fields) > 0 && r.Intn(2) == 0
		for name := range fields {
			flat = flat && flagFor(a.Name+"."+name) != nil
		}
		if !flat {
			whole := slices.IndexFunc(c.Args, func(x *commandspec.Arg) bool { return x.Name == a.Name && x.Kind == commandspec.ArgObject })
			give(c.Args[whole], v)
			continue
		}
		for _, name := range sortedKeys(fields) {
			give(flagFor(a.Name+"."+name), fields[name])
		}
	}
	return args, want
}

// fuzzValue is a random value of an input type.
func fuzzValue(r *rand.Rand, schema *ast.Schema, typ *ast.Type, text string, depth int) any {
	if typ.Elem != nil {
		out := []any{}
		for range 1 + r.Intn(3) {
			out = append(out, fuzzValue(r, schema, typ.Elem, text, depth))
		}
		return out
	}
	switch typ.NamedType {
	case "Int":
		return r.Intn(1<<31) - 1<<30
	case "Float":
		return r.NormFloat64() * 1e6
	case "Boolean":
		return r.Intn(2) == 0
	}
	def := schema.Types[typ.NamedType]
	switch def.Kind {
	case ast.Enum:
		return def.EnumValues[r.Intn(len(def.EnumValues))].Name
	case ast.InputObject:
		out := map[string]any{}
		for _, f := range def.Fields {
			if must := f.Type.NonNull && f.DefaultValue == nil; must || depth < 3 && r.Intn(2) == 0 {
				out[f.Name] = fuzzValue(r, schema, f.Type, text, depth+1)
			}
		}
		return out
	}
	if typ.NonNull && typ.NamedType == "ID" && strings.TrimSpace(text) == "" {
		// A blank required ID is refused by design (exit 2, blind test 3
		// D23), so the run would not reach the server.
		return []string{"x", text + "y"}[r.Intn(2)]
	}
	return []string{text, "x", text + "y"}[r.Intn(3)]
}
