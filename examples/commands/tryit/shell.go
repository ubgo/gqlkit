package tryit

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Sandbox is a copy of an example module in a temporary folder, where a
// page's commands run through sh as a reader types them: `go run ./gen`
// rewrites the copy's files, never the repository's.
type Sandbox struct {
	// Dir is the copy; every command runs there.
	Dir string
	// Name is the example's folder name: `cd examples/commands/<Name>`
	// is the folder a page starts in, so it runs as nothing.
	Name string
	// Env is added to the environment of every command.
	Env []string
}

// shellTimeout bounds one command.
const shellTimeout = 3 * time.Minute

// relativeReplace matches a go.mod replace that points at a folder.
var relativeReplace = regexp.MustCompile(`(=>\s*)(\.\.?/[^\s]*)`)

// NewSandbox copies the module in dir (an example's folder) into a
// temporary folder the test removes, with its replace lines made absolute
// so it builds where it is, outside the workspace (GOWORK=off).
func NewSandbox(t testing.TB, dir string) *Sandbox {
	t.Helper()
	src, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), filepath.Base(src))
	err = filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if rel == "go.mod" {
			b = relativeReplace.ReplaceAllFunc(b, func(m []byte) []byte {
				p := relativeReplace.FindSubmatch(m)
				return append(append([]byte{}, p[1]...), filepath.Join(src, string(p[2]))...)
			})
		}
		return os.WriteFile(target, b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return &Sandbox{Dir: dst, Name: filepath.Base(src), Env: []string{"GOWORK=off"}}
}

// Run runs one command of a page through sh in the sandbox, stdout and
// stderr into one pipe in the order written, as a reader's terminal
// shows a command whose output is piped. It returns the output and the
// exit code.
func (s *Sandbox) Run(t testing.TB, r Run) (string, int) {
	t.Helper()
	if r.Raw == "cd examples/commands/"+s.Name {
		return "", 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), shellTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", r.Raw)
	cmd.Dir = s.Dir
	cmd.Env = append(os.Environ(), s.Env...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	cmd.Stdin = strings.NewReader("")
	err := cmd.Run()
	code := 0
	if ee := (*exec.ExitError)(nil); errors.As(err, &ee) {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("%s: %v", r, err)
	}
	return out.String(), code
}
