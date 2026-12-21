package commandspec

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// staleWording matches names from the removed JSON config ("commands.<field>.name",
// "paging.maxItems", the "app" section), a --no-input flag that does not exist,
// and spec tags (S3) with no document behind them. The list is Go now: messages
// and comments name Go fields and generator hooks.
var staleWording = regexp.MustCompile(`commands\.<field>|commands\.[a-z]+\.(name|summary)|paging\.maxItems|errors\.http|"[a-z]+" section|no-input|\bS[0-9]+:|\(S[0-9]+\)`)

func TestNoStaleWording(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	more, _ := filepath.Glob("internal/*/*.go")
	for _, f := range append(files, more...) {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			if m := staleWording.FindString(line); m != "" {
				t.Errorf("%s:%d: stale wording %q", f, i+1, m)
			}
		}
	}
}
