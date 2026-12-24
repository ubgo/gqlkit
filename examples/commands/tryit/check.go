package tryit

import (
	"os"
	"strings"
	"sync"
	"testing"
)

// UpdateEnv is the variable that, set to 1, makes Page.Check write the real outputs into the page
// instead of failing. Read the diff before you commit it.
const UpdateEnv = "TRYIT_UPDATE"

// Page is a page whose transcripts a test runs.
type Page struct {
	// Path is the page, from the test's folder.
	Path string
	// Tag picks the blocks: "" those without one.
	Tag string
	// Run gives a command's output, stdout and stderr in the order written, and
	// its exit code. skip says that another test checks the command.
	Run func(t *testing.T, r Run) (out string, code int, skip bool)
	// Fresh says that a time in an output was made during the test, so the page
	// cannot know it; nil is none.
	Fresh func(time string) bool
}

// Check runs the commands of the page in its order and compares what they
// print with what the page shows. It fails when there are fewer than least,
// so that a page nobody reads does not pass.
func (p Page) Check(t *testing.T, least int) {
	t.Helper()
	b, err := os.ReadFile(p.Path)
	if err != nil {
		t.Fatal(err)
	}
	runs, err := Runs(string(b), p.Tag)
	if err != nil {
		t.Fatalf("%s: %v", p.Path, err)
	}
	if len(runs) < least {
		t.Fatalf("found %d commands tagged %q in %s, want %d or more: the transcripts were not read", len(runs), p.Tag, p.Path, least)
	}
	update := os.Getenv(UpdateEnv) == "1"
	lines := strings.Split(string(b), "\n")
	shift := 0 // how many lines the outputs written so far added
	for _, r := range runs {
		out, code, skip := p.Run(t, r)
		if skip {
			continue
		}
		got := r.Shown(out) + r.ExitTail(code)
		if Match(r.Want, got) || p.Fresh != nil && SameOutput(r.Want, got, p.Fresh) {
			continue
		}
		if !update {
			t.Errorf("%s: %s\n got:\n%s\nwant (the page):\n%s", p.Path, r, got, r.Want)
			continue
		}
		at := r.Line + shift
		was, is := strings.Count(r.Want, "\n"), strings.Split(strings.TrimSuffix(got, "\n"), "\n")
		if got == "" {
			is = nil
		}
		lines = append(append(append([]string{}, lines[:at]...), is...), lines[at+was:]...)
		shift += len(is) - was
	}
	if update {
		if err := os.WriteFile(p.Path, []byte(strings.Join(lines, "\n")), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// Screen takes stdout and stderr of a run in the order written, as a terminal
// does. A bytes.Buffer given for both loses what a child process writes: two
// goroutines then fill it at once.
type Screen struct {
	mu   sync.Mutex
	text strings.Builder
}

// Write adds to the screen.
func (s *Screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.Write(p)
}

// String is what the screen shows.
func (s *Screen) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.String()
}
