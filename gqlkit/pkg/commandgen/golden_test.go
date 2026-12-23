package commandgen

import (
	"bytes"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// update rewrites testdata/: go test -update, then review the diff.
var update = flag.Bool("update", false, "rewrite the golden files in testdata/")

// golden compares got with testdata/name and prints the difference, or
// rewrites the file with -update.
func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update)", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s is not what the code writes now (-update accepts it):\n%s", path, diff(path, got))
	}
}

// diff is a unified diff of a file and new content; the content itself
// where there is no diff program.
func diff(path string, got []byte) []byte {
	cmd := exec.Command("diff", "-u", path, "-")
	cmd.Stdin = bytes.NewReader(got)
	// diff exits 1 when the two differ, which they do.
	if out, _ := cmd.Output(); len(out) > 0 {
		return out
	}
	return got
}
