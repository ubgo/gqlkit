package cligen

import (
	"fmt"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ubgo/gqlkit/gqlkit/pkg/schemagql"
	"github.com/vektah/gqlparser/v2"
)

func graphOf(t *testing.T, sdl string) *Graph {
	t.Helper()
	file := filepath.Join(t.TempDir(), "schema.graphql")
	if err := os.WriteFile(file, []byte(sdl), 0o600); err != nil {
		t.Fatal(err)
	}
	schema, err := schemagql.GetSchema([]string{file})
	if err != nil {
		t.Fatal(err)
	}
	return newGraph(schema, "p")
}

func TestCommandNames(t *testing.T) {
	g := graphOf(t, `
type Box { id: ID! }
type Query { ping: String! viewer: Box box(id: ID!): Box boxes: [Box!]! openBox: Box category(id: ID!): Box }
type Mutation { ping: String! createBox: Box deleteOldBoxes: Int archiveCategory: Box }`)
	want := map[string]string{
		"ping": "ping", "viewer": "viewer", "box": "boxes get", "boxes": "boxes list", "openBox": "open-boxes get", "category": "categories get",
		"createBox": "boxes create", "deleteOldBoxes": "old-boxes delete", "archiveCategory": "categories archive",
	}
	for _, op := range g.Operations {
		if op.Command != want[op.Name] {
			t.Errorf("%s: %q, want %q", op.Name, op.Command, want[op.Name])
		}
	}
}

// TestDefaultFields: the scalars; where there are none, those of the objects,
// and no deeper; a type that only holds itself, and a union, still give a
// valid query.
func TestDefaultFields(t *testing.T) {
	g := graphOf(t, `
type Box { id: ID! made(zone: String!): String lid: Lid }
type Lid { box: Box }
type Loop { loop: Loop }
type Deep { a: Loop b: Lid }
union Any = Box | Lid
type Query { count: Int box: Box lid: Lid loop: Loop deep: Deep any: Any }`)
	want := map[string]string{"count": "", "box": "id", "lid": "box { id }", "loop": "loop { __typename }", "deep": "a { __typename } b { __typename }", "any": "__typename"}
	for _, op := range g.Operations {
		if got := defaultFields(g.Schema, op.Def.Type); got != want[op.Name] {
			t.Errorf("%s: %q, want %q", op.Name, got, want[op.Name])
		}
		if _, err := gqlparser.LoadQueryWithRules(g.Schema, op.Query, nil); err != nil {
			t.Error(err)
		}
	}
}

func TestArgTypes(t *testing.T) {
	g := graphOf(t, `
scalar Time scalar JSON scalar Money
enum Kind { A B }
input In { x: Int }
type Query { f(a: String b: ID! c: Int = 3 d: Float! = 1.5 e: Boolean g: Kind h: [Kind!] i: [Int!]! j: In k: [In!] l: JSON m: Time n: Money o: [[Int]] p: [Money]): Int }`)
	want := map[string]string{"a": "string", "b": "string", "c": "int", "d": "float64", "e": "bool", "g": "string", "h": "[]string", "i": "[]int",
		"j": GoJSON, "k": GoJSON, "l": GoJSON, "m": "string", "n": "string", "o": GoJSON, "p": "[]string"}
	for _, a := range g.Op("f").Args {
		required := a.Name == "b" || a.Name == "i"
		if a.GoType != want[a.Name] || a.Required != required {
			t.Errorf("%s: %s, required %v", a.Name, a.GoType, a.Required)
		}
	}
	if a := g.Op("f").Arg("j"); a.Flag != "j-json" {
		t.Errorf("--%s", a.Flag)
	}
}

// TestDefaultNotSent: a default stays with the server. The query has none of
// it: a variable that may be left out has no ! of its own, which GraphQL
// allows where the argument has a default. The help has it as the schema does.
func TestDefaultNotSent(t *testing.T) {
	defaults := []string{
		`String! = "\u001f"`, `String! = "\uD83D\uDE00"`, `String = "a\tb \"q\" é"`, "String! = \"\"\"Dear all,\n    see below\"\"\"", `[Kind!]! = [ A ,B ]`, `[[Int]] = [[], [1,2]]`,
		`In! = { x: 1, d: 12345678.123456789012345, l: [] }`, `In = {}`, `Money! = 12345678901234567890`, `Money = 1e400`, `ID! = 7`, `Boolean! = true`, `Kind = B`, `Int = null`, `[Int!] = 5`,
	}
	for _, text := range defaults {
		typ, value, _ := strings.Cut(text, " = ")
		g := graphOf(t, "scalar Money enum Kind { A B } input In { x: Int! = 3 d: Float l: [Int] }\n\"é😀\" type Query { f(before: Int = 1, a: "+text+" @deprecated, after: Int = 2): Int }")
		op, a := g.Op("f"), g.Op("f").Arg("a")
		if a.Default != value || a.Required || !strings.Contains(a.FlagHelp(), "(left out: "+value+")") {
			t.Errorf("%s: %q %q", text, a.Default, a.FlagHelp())
		}
		if !strings.Contains(op.Query, "$a: "+strings.TrimSuffix(typ, "!")+",") && !strings.Contains(op.Query, "$a: "+strings.TrimSuffix(typ, "!")+")") || strings.Contains(op.Query, "=") {
			t.Errorf("%s:\n%s", text, op.Query)
		}
		if _, err := gqlparser.LoadQueryWithRules(g.Schema, op.Query, nil); err != nil {
			t.Errorf("%s: %v", text, err)
		}
	}
	if query := graphOf(t, `type Query { f(a: Int!): Int }`).Op("f").Query; !strings.Contains(query, "$a: Int!") {
		t.Error(query)
	}
}

// TestNamesOfWords: single letters, words that end in the verb, and names in
// other shapes (blind 2, 39).
func TestNamesOfWords(t *testing.T) {
	for name, want := range map[string]string{
		"updateX": "xes update", "planB": "plan-bs get", "planBName": "plan-b-names get", "userCreate": "users create", "tagsAdd": "tags add",
		"deleteUserIDs": "user-ids delete", "HTTPServerStart": "http-servers start", "user_create": "users create", "createUpdate": "updates create", "login": "login",
	} {
		kind := "Mutation"
		if strings.HasPrefix(name, "plan") {
			kind = "Query"
		}
		g := graphOf(t, "type Query { x: Int } type Mutation { x: Int } type Box { id: ID! } extend type "+kind+" { "+name+": Box }")
		if got := g.Op(name).Command; got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	for name, want := range map[string]string{"sizeX": "size-x", "x": "x", "userIDs": "user-ids", "xAxis": "x-axis", "URL": "url", "planBName": "plan-b-name", "APIKey": "api-key"} {
		if got := kebab(name); got != want {
			t.Errorf("--%s, want --%s", got, want)
		}
	}
}

// TestBackquotes: pflag takes a word in backquotes for the name of the value,
// so none reach the help, from a description or from a default.
func TestBackquotes(t *testing.T) {
	a := &Arg{Help: "Text", Default: "\"a `t` b\""}
	if help := a.FlagHelp(); strings.Contains(help, "`") || !strings.Contains(help, "'t'") {
		t.Error(help)
	}
}

// TestManyLinkedTypes: types that all point at each other take no time: the
// fields of an object are asked for only where they are needed.
func TestManyLinkedTypes(t *testing.T) {
	var sdl strings.Builder
	sdl.WriteString("type Query { t0: T0 }\n")
	for i := range 40 {
		fmt.Fprintf(&sdl, "type T%d { id: ID!", i)
		for j := range 40 {
			fmt.Fprintf(&sdl, " t%d: T%d", j, j)
		}
		sdl.WriteString(" }\n")
	}
	done := make(chan string, 1)
	go func() { done <- graphOf(t, sdl.String()).Op("t0").Query }()
	select {
	case query := <-done:
		if strings.Join(strings.Fields(query), " ") != "query T0 { t0 { id } }" {
			t.Error(query)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still at it")
	}
}

// TestLayersWithoutFields: types without a plain field, in layers or all
// pointing at each other, give a short query at once.
func TestLayersWithoutFields(t *testing.T) {
	layers, mesh := "type Query { t0: T0 }\n", "type Query { t0: T0 }\n"
	for i := range 40 {
		layers += fmt.Sprintf("type T%d { left: T%d right: T%d }\n", i, i+1, i+1)
		mesh += fmt.Sprintf("type T%d {", i)
		for j := range 40 {
			mesh += fmt.Sprintf(" t%d: T%d", j, j)
		}
		mesh += " }\n"
	}
	for name, sdl := range map[string]string{"layers": layers + "type T40 { id: ID! }", "mesh": mesh} {
		done := make(chan string, 1)
		go func() { done <- graphOf(t, sdl).Op("t0").Query }()
		select {
		case query := <-done:
			if len(query) > 2000 {
				t.Errorf("%s: %d bytes", name, len(query))
			}
		case <-time.After(5 * time.Second):
			t.Errorf("%s: still at it", name)
		}
	}
}

// TestOddNames: a name that starts with a digit behind its _, and _ itself,
// give names that GraphQL, Go and a shell can read.
func TestOddNames(t *testing.T) {
	g := graphOf(t, `type Query { _2fa: Int _: Int } type Mutation { _9(_: Int _9: Int): Int }`)
	for _, op := range g.Operations {
		if !token.IsIdentifier(op.GoName()) || op.Command == "" || strings.HasPrefix(op.Command, " ") {
			t.Errorf("%s: %q %q", op.Name, op.GoName(), op.Command)
		}
		if _, err := gqlparser.LoadQueryWithRules(g.Schema, op.Query, nil); err != nil {
			t.Errorf("%s: %v\n%s", op.Name, err, op.Query)
		}
		for _, a := range op.Args {
			if a.Flag == "" || !token.IsIdentifier(a.GoName()) {
				t.Errorf("%s: --%s %s", a.Name, a.Flag, a.GoName())
			}
		}
	}
}

// TestFunctions: the functions of a template take an empty text and an empty
// list, and any letter.
func TestFunctions(t *testing.T) {
	var out strings.Builder
	tmpl := NewTemplate("t")
	if _, err := tmpl.Parse(`{{ camel "" }}|{{ last (fields "") }}|{{ camel "Éa" }}|{{ camelCase "" }}{{ pascalCase "" }}|{{ camel "ID" }}|{{ camelCase "_" }}|{{ pascalCase "_" }}|{{ camelCase "_2fa" }}|{{ camelCase "project_id" }}|{{ camelCase "ID" }}{{ upper (camelCase " -") }}`); err != nil {
		t.Fatal(err)
	}
	if err := tmpl.Execute(&out, nil); err != nil || out.String() != "||éa||iD|x|X|x2fa|projectID|iDX" {
		t.Errorf("%v %q", err, out.String())
	}
}
