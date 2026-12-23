package commands

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The runner is linked into every app binary; the generator (templates,
// schema loading, globbing, the gqlparser validator) is build-time only.
// The shared contract lives in commandspec so the runner never needs it.
func TestRunnerDoesNotLinkTheGenerator(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	for _, dep := range strings.Fields(string(out)) {
		for _, banned := range []string{"/pkg/commandgen", "/pkg/templater", "/pkg/schemagql", "/pkg/util", "doublestar", "google/uuid", "ubgo/goutil", "gqlparser/v2/validator"} {
			if strings.Contains(dep, banned) {
				t.Errorf("the runner links %s", dep)
			}
		}
	}
}

// maxFileLines is the most lines a source file of the command packages may
// have: past it a file holds more than one subject and is split by subject.
const maxFileLines = 600

func TestSourceFilesStaySmall(t *testing.T) {
	seen := 0
	for _, dir := range []string{".", "internal/jqx", "internal/output", "../gqlkit/pkg/commandspec", "../gqlkit/pkg/jqshape", "../gqlkit/pkg/commandgen"} {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("no Go files in %s (%v)", dir, err)
		}
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			seen++
			if n := strings.Count(string(b), "\n"); n > maxFileLines {
				t.Errorf("%s has %d lines, the most is %d: split it by subject", f, n, maxFileLines)
			}
		}
	}
	if seen < 30 {
		t.Errorf("only %d source files found", seen)
	}
}
