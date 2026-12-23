package commands

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// stderrOf is what fn writes to the process's own stderr, where cobra
// writes why it could not complete a line.
func stderrOf(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stderr
	os.Stderr = w
	defer func() { os.Stderr = was }()
	done := make(chan string)
	go func() { b, _ := io.ReadAll(r); done <- string(b) }()
	fn()
	_ = w.Close()
	return <-done
}

// F19: a completion request whose line cobra cannot read printed the whole
// line on stderr, a secret typed on it too, and said a flag given once was
// "given twice". Every place a word can stand is tried with every kind of
// line cobra refuses, and with lines it completes.
//
//nolint:paralleltest // it swaps the process's stderr
func TestCompletionNeverShowsTheLine(t *testing.T) {
	const s = "pw-Zq9-IN-1"
	list := leakFieldsList(t)
	for _, tc := range []struct {
		name string
		args []string
		// want is in the note on stderr; "" for a line that completes.
		want string
	}{
		{"a refused secret flag", []string{"var", "set", "K", "--value", s, ""}, ""},
		{"a refused secret flag with =", []string{"var", "set", "K", "--value=" + s, ""}, ""},
		{"an unknown flag after it", []string{"var", "set", s, "--nope", ""}, "unknown flag: --nope"},
		{"an unknown flag holding it", []string{"var", "set", "K", "--" + s, ""}, "unknown flag"},
		{"an unknown flag's value being typed", []string{"var", "set", s, "--nope=" + s}, "unknown flag: --nope"},
		{"an unknown short flag's value being typed", []string{"var", "set", s, "-Z=" + s}, "unknown shorthand flag"},
		{"an unknown short flag", []string{"var", "set", "-Z" + s, ""}, "unknown shorthand flag"},
		{"a flag of a wrong kind", []string{"order", "list", "--limit", s, ""}, "--limit"},
		{"a flag with no value, a flag being typed", []string{"order", "list", "--profile", s, "--status", "--js"}, "flag --status needs a value"},
		{"an unknown command", []string{s, "x", ""}, "unknown command"},
		{"an unknown command after the app's flag", []string{"--profile", s, "nope", ""}, "unknown command \"nope\""},
		{"bad syntax", []string{"order", "list", s, "--=x", ""}, "bad flag syntax"},
		{"a flag given once", []string{"order", "list", "--limit", "3", "-o", ""}, ""},
		{"a flag given twice", []string{"order", "list", "--limit", "3", "--limit", "4", "-o", ""}, ""},
		{"a value being typed", []string{"order", "list", "--profile", s, "--limit", ""}, ""},
		{"a word after --", []string{"var", "set", "--", "--nope=" + s}, ""},
		{"an app command", []string{"login", s, ""}, ""},
	} {
		for _, request := range []string{cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd} {
			for _, traverse := range []bool{false, true} {
				e := leakFieldsEnv(t, list, nil)
				setup := e.setup
				e.setup = func(a *App) { setup(a); a.Root().TraverseChildren = traverse }
				var r result
				direct := stderrOf(t, func() { r = e.run("", append([]string{request}, tc.args...)...) })
				if all := direct + r.stderr + r.stdout; strings.Contains(all, s) {
					t.Errorf("%s (traverse %v): the line shows: %s", tc.name, traverse, all)
				}
				if r.code != 0 || !strings.Contains(r.stdout, ":") {
					t.Errorf("%s: exit %d, want 0 and a directive: %q %s", tc.name, r.code, r.stdout, r.stderr)
				}
				if strings.Contains(direct+r.stderr, "twice") || !traverse && (tc.want == "") == strings.Contains(direct+r.stderr, "[Error]") {
					t.Errorf("%s (traverse %v): stderr %q%q, want an error: %v", tc.name, traverse, direct, r.stderr, tc.want != "")
				}
				if !strings.Contains(r.stderr, tc.want) && !traverse {
					t.Errorf("%s: %q, want %q in it", tc.name, r.stderr, tc.want)
				}
			}
		}
	}
}
