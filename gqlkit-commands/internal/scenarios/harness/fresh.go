package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
)

// Fresh fails when a generated package is not what the generator writes now:
// a file differs, is missing, or is one it no longer writes. Play checks a
// scenario's own list; the test calls this for one only a step mounts.
func (l List) Fresh(t *testing.T) {
	t.Helper()
	l.fresh(t)
}

func (l List) fresh(t *testing.T) *commandgen.Result {
	t.Helper()
	cfg := l.Filled()
	res, err := commandgen.Build(cfg, l.Opts...)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	for _, problem := range staleFiles(cfg.Output, res.Files) {
		t.Errorf("%s: run go run ./internal/scenarios/regen", problem)
	}
	return res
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
