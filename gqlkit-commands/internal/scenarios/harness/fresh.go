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

// Same fails when some generations in a row do not all write the same files: a
// hook, or the generator, that ranges over a map shows here.
func (l List) Same(t *testing.T, times int) {
	t.Helper()
	first := l.files(t)
	for range times - 1 {
		SameFiles(t, first, l.files(t))
	}
}

func (l List) files(t *testing.T) map[string][]byte {
	t.Helper()
	res, err := commandgen.Build(l.Filled(), l.Opts...)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	return res.Files
}

// SameFiles fails for every file of two generations that differs.
func SameFiles(t *testing.T, one, two map[string][]byte) {
	t.Helper()
	for name, text := range one {
		if diff := firstDiff(string(text), string(two[name])); diff != "" {
			t.Errorf("%s is written in two ways: %s", name, strings.TrimSpace(diff))
		}
	}
	for name := range two {
		if _, ok := one[name]; !ok {
			t.Errorf("%s is written only sometimes", name)
		}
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
