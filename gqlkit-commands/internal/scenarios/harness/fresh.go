package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
)

// Fresh fails when a generated package is not what the generator writes now:
// a file differs, is missing, or is one the generator no longer writes.
// cfg.Output is the package's folder, seen from the app's.
func Fresh(t *testing.T, cfg commandgen.Config, opts ...commandgen.Option) {
	t.Helper()
	res, err := commandgen.Build(cfg, opts...)
	if err != nil {
		t.Fatal(err)
	}
	for _, problem := range staleFiles(cfg.Output, res.Files) {
		t.Errorf("%s: generate again", problem)
	}
}

// staleFiles compares a folder with the files that belong in it.
func staleFiles(dir string, want map[string][]byte) []string {
	var out []string
	for name, text := range want {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			out = append(out, err.Error())
			continue
		}
		if diff := firstDiff(string(got), string(text)); diff != "" {
			out = append(out, filepath.Join(dir, name)+" is stale: "+strings.TrimSpace(diff))
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return append(out, err.Error())
	}
	for _, e := range entries {
		if _, ok := want[e.Name()]; !ok {
			out = append(out, filepath.Join(dir, e.Name())+" is not written by the generator")
		}
	}
	return out
}
