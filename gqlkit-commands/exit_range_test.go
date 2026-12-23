package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"runtime"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestAnExitCodeAlwaysFits (class guard, I68 of blind test 7): every way app
// code names an exit code (Exit, an *Error, one joined or wrapped,
// SilentExit), from every place the runner takes an error of the app's, ×
// codes inside and outside 0 to 255. A system keeps the low 8 bits, so 256
// read as success. One outside ends the run with exit 1 and a line that
// says so; one inside is as it was.
func TestAnExitCodeAlwaysFits(t *testing.T) {
	t.Parallel()
	list := genListWith(t, resultSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Add(runCommand(nil))
		return nil
	}))
	ways := map[string]func(code int) error{
		"Exit":       func(code int) error { return Exit(code, "gone", "the case is gone") },
		"*Error":     func(code int) error { return &Error{Code: "gone", Message: "the case is gone", Exit: code} },
		"wrapped":    func(code int) error { return fmt.Errorf("saving: %w", Exit(code, "gone", "the case is gone")) },
		"joined":     func(code int) error { return errors.Join(Exit(code, "gone", "the case is gone"), errors.New("more")) },
		"SilentExit": SilentExit,
	}
	for at, p := range nilPlaces() {
		set := p.set
		p.set = func(e *env, l *commandspec.List, give func() error) {
			if set != nil {
				set(e, l, give)
			}
			next := e.setup
			e.setup = func(a *App) {
				a.Handle("run", func(*Ctx) error { return nil })
				if next != nil {
					next(a)
				}
			}
		}
		for way, give := range ways {
			fits := p.run(t, list, func() error { return give(70) })
			for _, code := range []int{2, 255, -1, 256, 512, 1000, math.MaxInt32, math.MinInt32} {
				if code > 255 && runtime.GOOS == "windows" {
					continue // a program there may exit with 32 bits
				}
				r := p.run(t, list, func() error { return give(code) })
				if fits.code != 70 {
					// The place gives an exit of its own (a failed write is 12).
					if r.code != fits.code {
						t.Errorf("%s, %s(%d): exit %d, want %d", at, way, code, r.code, fits.code)
					}
					continue
				}
				if code >= 0 && code <= 255 {
					if want := strings.ReplaceAll(fits.stderr, `"exit":70`, fmt.Sprintf(`"exit":%d`, code)); r.code != code || r.stderr != want {
						t.Errorf("%s, %s(%d): exit %d %q, want %q", at, way, code, r.code, r.stderr, want)
					}
					continue
				}
				var line Error
				if r.code != 1 || json.Unmarshal([]byte(r.stderr), &line) != nil || line.Exit != 1 || !strings.Contains(line.Message, fmt.Sprint(code)) {
					t.Errorf("%s, %s(%d): exit %d %q, want exit 1 and a line that names %d", at, way, code, r.code, r.stderr, code)
				}
				if way != "SilentExit" && (line.Code != "gone" || !strings.Contains(line.Message, "the case is gone")) {
					t.Errorf("%s, %s(%d): the app's own code and message went: %q", at, way, code, r.stderr)
				}
			}
		}
	}
}
