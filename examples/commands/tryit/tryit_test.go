package tryit

import (
	"os"
	"path/filepath"
	"testing"
)

// TestRuns reads one tagged and one untagged transcript with each bit of
// shell the guides use.
func TestRuns(t *testing.T) {
	page := "```console\n" +
		"$ A=1 app list | cat\nrow\n" +
		"$ echo hi there | app read\nok\n" +
		"$ app ls < /dev/null | head -n 2\na\nb\n" +
		"```\n\n<!-- tryit: other -->\n\n```console\n$ other x\n```\n"
	runs, err := Runs(page, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 3 {
		t.Fatalf("got %d runs, want 3", len(runs))
	}
	if r := runs[0]; r.Env[0] != "A=1" || !r.Pipe || r.Want != "row\n" {
		t.Errorf("run 1: %+v", r)
	}
	if r := runs[1]; r.Stdin == nil || *r.Stdin != "hi there\n" || r.Args[1] != "read" {
		t.Errorf("run 2: %+v", r)
	}
	if r := runs[2]; r.Stdin == nil || *r.Stdin != "" || r.Head != 2 || r.Shown("a\nb\nc\n") != "a\nb\n" {
		t.Errorf("run 3: %+v", r)
	}
	if _, err := runs[0].AppArgs("app"); err == nil {
		t.Error("AppArgs accepted a piped command")
	}
	tagged, err := Runs(page, "other")
	if err != nil || len(tagged) != 1 {
		t.Fatalf("tagged: %v %v", tagged, err)
	}
	if args, err := tagged[0].AppArgs("other"); err != nil || len(args) != 1 || args[0] != "x" {
		t.Errorf("AppArgs: %v %v", args, err)
	}
}

// TestSameOutput lets a fresh time differ.
func TestSameOutput(t *testing.T) {
	fresh := func(s string) bool { return s == "2026-01-02T03:04:05Z" }
	if !SameOutput("at 2020-01-01T00:00:00Z\n", "at 2026-01-02T03:04:05Z\n", fresh) {
		t.Error("a fresh time made the outputs differ")
	}
	if SameOutput("at 2020-01-01T00:00:00Z\n", "at 2021-01-01T00:00:00Z\n", fresh) {
		t.Error("an old time was taken as fresh")
	}
}

// TestUpdate writes the real outputs into a page, longer and shorter ones than
// it has, and leaves the rest of the page alone.
func TestUpdate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "page.md")
	before := "# Page\n\n```console\n$ app one\nold\n$ app two\na\nb\n$ app three\nsame\n```\n\nEnd.\n"
	if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	page := Page{Path: path, Run: func(_ *testing.T, r Run) (string, int, bool) {
		return map[string]string{"one": "new\nlines\n", "two": "", "three": "same\n"}[r.Args[1]], 0, false
	}}
	t.Setenv(UpdateEnv, "1")
	page.Check(t, 3)
	want := "# Page\n\n```console\n$ app one\nnew\nlines\n$ app two\n$ app three\nsame\n```\n\nEnd.\n"
	if got, err := os.ReadFile(path); err != nil || string(got) != want {
		t.Errorf("%v %q", err, got)
	}
	t.Setenv(UpdateEnv, "")
	page.Check(t, 3)
}
