package commandgen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestADefaultKeepsItsDigitsInTheFile (blind test 9, K53): a number of a
// default that no Go number holds is in the generated file as it was
// written, and the next run, which reads that file back, finds no change.
func TestADefaultKeepsItsDigitsInTheFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	schema := filepath.Join(dir, "s.graphql")
	if err := os.WriteFile(schema, []byte(`scalar JSON type Query { a: Int } type Mutation { put(j: JSON, f: [[Float!]!]): Boolean }`), 0o600); err != nil {
		t.Fatal(err)
	}
	for run := range 2 {
		sum, err := Generate(Config{Schema: []string{schema}, Output: filepath.Join(dir, "cmdlist"), Package: "cmdlist", Scalars: map[string]string{"JSON": commandspec.ArgJSON}}, Hook(func(m *Model) error {
			m.App.Name = "acme"
			c := m.Field("put")
			c.Arg("j").Default = `{"id":99999999999999999999,"n":0.1000000000000000055511,"ok":0.5}`
			c.Arg("f").Default = `[0.1000000000000000055511]`
			return nil
		}))
		if err != nil {
			t.Fatal(err)
		}
		if run == 1 && len(sum.Changes) > 0 {
			t.Errorf("a second run changes %v", sum.Changes)
		}
	}
	src, err := os.ReadFile(filepath.Join(dir, "cmdlist", "commands_gen.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`map[string]any{"id": commandspec.Number("99999999999999999999"), "n": commandspec.Number("0.1000000000000000055511"), "ok": float64(0.5)}`,
		`[]any{[]any{commandspec.Number("0.1000000000000000055511")}}`,
	} {
		if !strings.Contains(string(src), want) {
			t.Errorf("the file does not hold %s:\n%s", want, src)
		}
	}
}

// TestAValuesDefaultFitsTheListItFills (blind test 9, K51): the JSON of a
// value's default is checked over the type of the list it fills, as a run
// checks it.
func TestAValuesDefaultFitsTheListItFills(t *testing.T) {
	t.Parallel()
	for text, says := range map[string]string{
		`[[1,2],[3]]`: "", `[1]`: "", `[]`: "",
		`[["x"]]`:   `[0] [0] "x" is not a whole number`,
		`[[1,5.0]]`: `[0] [1] 5.0 is not a whole number`,
		`[[null]]`:  `[0] [0] is null`,
		`[[1]`:      `is not JSON`,
	} {
		_, err := genWith(t, `type Query { a: Int } type Mutation { put(f: [[Int!]!]): Boolean }`, Config{}, Hook(func(m *Model) error {
			m.App.Name = "acme"
			m.Values = map[string]*commandspec.Value{"v": {Default: &text}}
			return m.Fill(m.Field("put"), "f", "v")
		}))
		if (err == nil) != (says == "") || err != nil && !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v, want %q", text, err, says)
		}
	}
}
