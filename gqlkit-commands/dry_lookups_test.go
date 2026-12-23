package commands

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A dry run lists each lookup the real run sends, once: a replaced or
// wrapped command's own Call reuses the value the run's checks resolved
// (cached, as a real run caches it), so its dry run listed the resolver
// twice. Every operation with a target × every custom mode × a resolved
// and a hidden resolved argument. Found by the long matrix after blind
// test 3 (D2: replaced commands now pass the run's checks first).
func TestDryRunListsEachLookupOnce(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	sdl, file := filepath.Join(dir, "schema.graphql"), filepath.Join(dir, "text")
	for name, text := range map[string]string{sdl: matrixSDL, file: fromFile} {
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	schema := modelSchema(t, matrixSDL)
	n := 0
	for _, op := range matrixOps {
		if op.target == "" {
			continue
		}
		for _, custom := range []string{"none", "wrap", "replace"} {
			for _, arg := range []string{"resolved", "resolved-hidden"} {
				c := matrixCase{op: op, at: map[string]string{}, file: file}
				for _, d := range matrixDims {
					c.at[d.name] = d.values[0]
				}
				c.at["custom"], c.at["arg"], c.at["dry-run"] = custom, arg, "yes"
				if !slices.Contains(matrixDimValues("custom"), custom) {
					t.Fatalf("no custom mode %q", custom)
				}
				n++
				if _, err := c.run(t, schema, sdl); err != nil {
					t.Errorf("%s: %v", c, err)
				}
			}
		}
	}
	if n < 6 {
		t.Fatalf("only %d cases", n)
	}
}

// matrixDimValues are the values of one matrix dimension.
func matrixDimValues(name string) []string {
	for _, d := range matrixDims {
		if d.name == name {
			return d.values
		}
	}
	return nil
}
