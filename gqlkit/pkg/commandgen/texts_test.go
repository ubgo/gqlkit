package commandgen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const textsSDL = `
enum Mode { MERGE REPLACE }
type Query { things(limit: Int = 25, offset: Int): [Int!]! }
type Mutation {
  purge(dryRun: Boolean = true, mode: Mode = MERGE): Int!
  give(doses: [Dose!]!, box: Box): Int!
  paint(cells: [[Mode!]!]!, sizes: [[Int]]): Int!
}
input Dose { drug: String! mg: Float! note: String }
input Box { size: Int! lid: Lid }
input Lid { color: String! zip: Zip loose: [Loose!] }
scalar Zip
scalar Loose
`

// texts is a hook over textsSDL.
func texts(m *Model) error {
	m.App.Name = "acme"
	purge := m.Field("purge")
	purge.Arg("dryRun").Invert = &commandspec.Invert{Flag: "really"}
	purge.Arg("mode").Bool = &commandspec.BoolMap{Flag: "replace", True: "REPLACE", False: "MERGE"}
	return m.Page(m.Field("things"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset"})
}

// TestWhatTextsSay: what help and describe say of a flag holds for the flag, not
// for the argument behind it, and names what cannot be guessed.
func TestWhatTextsSay(t *testing.T) {
	t.Parallel()
	schema := filepath.Join(t.TempDir(), "schema.graphql")
	if err := os.WriteFile(schema, []byte(textsSDL), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := Build(Config{Schema: []string{schema}, Package: "list", Scalars: map[string]string{"Zip": commandspec.ArgString}, Naming: Naming{Command: func(op *Operation) string { return op.Name }}}, Hook(texts))
	if err != nil {
		t.Fatal(err)
	}
	var all strings.Builder
	for _, text := range res.Files {
		all.Write(text)
	}
	describe := strings.Join(strings.Fields(string(res.Files["describe.json"])), " ")
	for name, x := range map[string]struct {
		in, want string
		never    []string
	}{
		// "default": true would say that a run without --really purges.
		"an inverted switch's default": {describe, `"sends": { "true": false, "false": true }, "default": false`, nil},
		"a switch of two words":        {describe, `"sends": { "true": "REPLACE", "false": "MERGE" }, "default": false`, []string{`"default": "MERGE"`}},
		"a list of lists of an enum":   {all.String(), "the whole list as JSON, @file or - for stdin; each value one of MERGE|REPLACE", nil},
		"of numbers":                   {all.String(), "each value int", nil},
		"as described":                 {describe, `"items": { "type": "Mode", "kind": "enum", "choices": [ "MERGE", "REPLACE" ] }`, nil},
		"scalars of the schema":        {describe, `"zip": "Zip (string)", "loose": "[Loose!] (any JSON)"`, nil},
		"its help":                     {all.String(), "sends the opposite of dryRun (default false)", []string{"dryRun (default true)"}},
		"the fields of an item":        {all.String(), "a Dose or a list of them (must hold drug, mg): JSON", nil},
		"of an object below the flags": {all.String(), "the whole Lid (must hold color): JSON", []string{"the whole Box (must hold"}},
		"the server's page size":       {all.String(), "the first N items, following the pages; one page without it (default 25)", nil},
	} {
		if !strings.Contains(x.in, x.want) {
			t.Errorf("%s: nothing says %q", name, x.want)
		}
		for _, no := range x.never {
			if strings.Contains(x.in, no) {
				t.Errorf("%s: something says %q", name, no)
			}
		}
	}
}

// TestAUnionsColumns: rows of several types have no columns in common, so the
// table shows the fields each has.
func TestAUnionsColumns(t *testing.T) {
	t.Parallel()
	schema := filepath.Join(t.TempDir(), "schema.graphql")
	const sdl = `type A { id: ID! x: Int } type B { id: ID! y: Int } union Hit = A | B type Query { hits: [Hit!]! one: A }`
	if err := os.WriteFile(schema, []byte(sdl), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := Build(Config{Schema: []string{schema}, Package: "list"}, Hook(named))
	if err != nil {
		t.Fatal(err)
	}
	var code strings.Builder
	for _, text := range res.Files {
		code.Write(text)
	}
	if strings.Contains(code.String(), `commands.Col("TYPENAME"`) || strings.Count(code.String(), "commands.Table()") != 1 || !strings.Contains(code.String(), `commands.Col("X", ".x")`) {
		t.Error("a union's table names columns, or another's names none")
	}
}
