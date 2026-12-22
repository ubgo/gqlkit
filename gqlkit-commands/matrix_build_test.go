package commands

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestMatrixCodeBuilds compiles the code generated for a part of the
// matrix (every row of the pairs with GQLKIT_MATRIX set) and compares the
// list each package builds with the generator's own: the Go code must lose
// nothing.
func TestMatrixCodeBuilds(t *testing.T) {
	t.Parallel()
	step := 8
	if os.Getenv("GQLKIT_MATRIX") != "" {
		step = 1
	}
	gqlkit, err := filepath.Abs("../gqlkit")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name, text string) {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("schema/schema.graphql", matrixSDL)
	write("schema/text", fromFile)
	write("go.mod", "module example.com/matrix\n\ngo 1.25.5\n\nrequire github.com/ubgo/gqlkit/gqlkit v0.0.0\n\nreplace github.com/ubgo/gqlkit/gqlkit => "+gqlkit+"\n")
	sum, err := os.ReadFile(filepath.Join(gqlkit, "go.sum"))
	if err != nil {
		t.Fatal(err)
	}
	write("go.sum", string(sum))

	schema := modelSchema(t, matrixSDL)
	want := map[string]any{}
	names := map[string]string{}
	var imports, prints strings.Builder
	rows := matrixRows(0)
	for i := 0; i < len(rows); i += step {
		c := matrixCaseOf(rows[i], filepath.Join(dir, "schema", "text"))
		res, err := c.run(t, schema, filepath.Join(dir, "schema", "schema.graphql"))
		if err != nil || res == nil {
			continue // TestCombinationMatrix reports it; RequireHelp refused it
		}
		pkg := fmt.Sprintf("list%d", i)
		for name, src := range res.Files {
			write(filepath.Join(pkg, name), string(src))
		}
		fmt.Fprintf(&imports, "\t%s %q\n", pkg, "example.com/matrix/"+pkg)
		fmt.Fprintf(&prints, "\t\t%q: %s.List(),\n", pkg, pkg)
		want[pkg], names[pkg] = asJSON(t, res.Model.List), c.String()
	}
	if len(want) < 20 {
		t.Fatalf("only %d packages", len(want))
	}
	write("main.go", "package main\n\nimport (\n\t\"encoding/json\"\n\t\"os\"\n\n"+imports.String()+")\n\nfunc main() {\n\tif err := json.NewEncoder(os.Stdout).Encode(map[string]any{\n"+prints.String()+"\t}); err != nil {\n\t\tpanic(err)\n\t}\n}\n")
	cmd := exec.Command("go", "run", "-p", "4", ".")
	cmd.Dir, cmd.Env = dir, append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "GOPROXY=off")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("the generated code does not build: %v\n%s", err, stderr.String())
	}
	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	for pkg := range want {
		if !reflect.DeepEqual(got[pkg], want[pkg]) {
			t.Errorf("%s: the compiled list differs from the model", names[pkg])
		}
	}
	t.Logf("%d packages compiled", len(want))
}
