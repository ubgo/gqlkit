package commandspec

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestScalarKindsDocumented (B6): the generator reference's Config table
// names every kind Config.Scalars takes. It left out ArgDate, so a Date
// scalar was mapped to ArgTime and every call sent a timestamp the server
// refused.
func TestScalarKindsDocumented(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "commands", "generator.md"))
	if os.IsNotExist(err) {
		t.Skip("the docs are not beside the module")
	}
	if err != nil {
		t.Fatal(err)
	}
	var row string
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "| `Scalars` |") {
			row = l
		}
	}
	if row == "" {
		t.Fatal("generator.md has no Scalars row")
	}
	names := map[string]string{ArgString: "ArgString", ArgInt: "ArgInt", ArgFloat: "ArgFloat", ArgBool: "ArgBool", ArgTime: "ArgTime", ArgDate: "ArgDate", ArgJSON: "ArgJSON"}
	for _, k := range ScalarKinds {
		name, ok := names[k]
		if !ok {
			t.Errorf("kind %q has no name here: add it", k)
			continue
		}
		if !strings.Contains(row, "`"+name+"`") {
			t.Errorf("the Scalars row of generator.md does not name %s", name)
		}
	}
}
