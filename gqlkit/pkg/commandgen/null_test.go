package commandgen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const nullSDL = `
scalar JSON
type Thing { id: ID! }
type Query {
  one: Thing
  things: [Thing!]
  names: [String!]!
  text: String
  raw: JSON
  hard: JSON!
  grid: [[Int!]!]!
  odd: [JSON!]!
  put(j: JSON!): Int!
  may(j: JSON): Int!
}
`

// TestWhatNullMeans: null is "no such thing" only for one object, an answer for
// a list or JSON that may be null, and refused for JSON the API needs. Rows that are
// lists make no table on a terminal.
func TestWhatNullMeans(t *testing.T) {
	t.Parallel()
	schema := filepath.Join(t.TempDir(), "schema.graphql")
	if err := os.WriteFile(schema, []byte(nullSDL), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := Build(Config{Schema: []string{schema}, Package: "list", Scalars: map[string]string{"JSON": commandspec.ArgJSON}, Naming: Naming{Command: func(op *Operation) string { return op.Name }}}, Hook(named))
	if err != nil {
		t.Fatal(err)
	}
	marks := []string{"Nullable: true", "NullAnswer: true", ".NotNull()", "Terminal: "}
	// The commands without a group are in one file, each a request and a function.
	parts := map[string]string{}
	for _, part := range strings.Split(string(res.Files["root_gen.go"]), " is the request of `acme ")[1:] {
		name, _, _ := strings.Cut(part, "`")
		parts[name] = strings.Join(strings.Fields(part), " ")
	}
	for name, want := range map[string]string{
		"one": marks[0], "things": marks[1] + marks[3], "names": marks[3], "text": "", "raw": marks[1], "hard": "", "grid": "", "odd": "", "put": marks[2], "may": "",
	} {
		text, ok := parts[name]
		if !ok {
			t.Fatalf("no command %s among %d", name, len(parts))
		}
		got := ""
		for _, mark := range marks {
			if strings.Contains(text, mark) {
				got += mark
			}
		}
		if got != want {
			t.Errorf("%s has %q, want %q", name, got, want)
		}
	}
}
