package commandgen

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// callHook runs one hook. m.Field and c.Arg give nil for a name that is not
// there, so that a hook can ask; one that uses it all the same, after a rename
// in the schema, is told its own line and not Go's trace.
func callHook(h func(*Model) error, m *Model) (err error) {
	defer func() {
		p := recover()
		if p == nil {
			return
		}
		if fault, ok := p.(runtime.Error); !ok || !strings.Contains(fault.Error(), "nil pointer") {
			panic(p)
		}
		err = fmt.Errorf("%s uses something that is nil: m.Field, m.Command, c.Arg and c.Whole give nil for a name the schema or the command does not have; m.Edit, m.Fill and m.Set name it", hookLine())
	}()
	return h(m)
}

// hookLine is where a hook panicked, with the text of the line where its source
// is at hand. It is called while the panic is handled.
func hookLine() string {
	pcs := make([]uintptr, 32)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(1, pcs)])
	fell := false
	for {
		f, more := frames.Next()
		// The frames of the panic itself stand above the line that made it.
		inGo := strings.HasPrefix(f.Function, "runtime.")
		switch {
		case inGo:
			fell = true
		case fell && !strings.Contains(f.Function, "/pkg/commandspec."):
			at := fmt.Sprintf("%s:%d", filepath.Base(f.File), f.Line)
			if src, err := os.ReadFile(f.File); err == nil {
				if lines := strings.Split(string(src), "\n"); f.Line <= len(lines) {
					at += " (" + strings.TrimSpace(lines[f.Line-1]) + ")"
				}
			}
			return at
		}
		if !more {
			return "it"
		}
	}
}
