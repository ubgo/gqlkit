package commands

import (
	"os/exec"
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
