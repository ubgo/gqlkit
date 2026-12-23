package commands

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Blind test 4, E14: a list and Go registrations that differ (a handler
// for a command the list does not declare, a declared add, replace, wrap,
// hook or go format with nothing registered) made every run end in a Go
// panic with its stack and exit 2, which an agent reads as its own usage
// mistake. Every kind of drift, on every kind of command line, ends in
// one JSON error line, code internal, exit 1, naming the mismatch, with
// no stack and nothing on stdout; App.Check still reports it.
func TestRegistrationDriftIsOneInternalLine(t *testing.T) {
	t.Parallel()
	drifts := map[string]struct {
		edit func(a *App)
		want string
	}{
		"add not declared":  {func(a *App) { a.Handle("order export", func(*Ctx) error { return nil }) }, "registered but not declared: [add order export]"},
		"add not handled":   {func(a *App) { delete(a.handlers, "var rotate") }, "declared but not registered: [add var rotate]"},
		"replace no handle": {func(a *App) { delete(a.handlers, "order show") }, "declared but not registered: [replace order show]"},
		"wrap no wrapper":   {func(a *App) { delete(a.wrappers, "var list") }, "declared but not registered: [wrap var list]"},
		"wrap not declared": {func(a *App) { a.Wrap("order list", nil) }, "registered but not declared: [wrap order list]"},
		"hook not declared": {func(a *App) { a.Hook("nobody", nil) }, "registered but not declared: [hook nobody]"},
		"hook missing":      {func(a *App) { delete(a.hooks, "stamp") }, "declared but not registered: [hook stamp]"},
		"format missing":    {func(a *App) { delete(a.renderers, "count") }, "declared but not registered: [format count]"},
		"format extra":      {func(a *App) { a.Format("nobody", nil) }, "registered but not declared: [format nobody]"},
	}
	lines := [][]string{
		{"order", "get", "1"},
		{"order", "list", "--json"},
		{"var", "rotate", "DB", "--value-stdin"},
		{"--help"},
		{"describe", "--llms"},
		{"api", "graphql", "--query", "{ me { id } }"},
		{"nosuchcommand"},
		{},
	}
	list := genList(t, shopSDL, custom...)
	for name, d := range drifts {
		for _, args := range lines {
			e := newEnv(t, list)
			e.appValues = map[string]string{"workspaceId": "ws_7", "project": "shop-api"}
			e.setup = func(a *App) { register(a); d.edit(a) }
			r := e.run("x\n", args...)
			label := name + " / " + strings.Join(args, " ")
			if r.code != commandspec.ExitAPIError {
				t.Errorf("%s: exit %d, want 1; stderr %q", label, r.code, r.stderr)
				continue
			}
			if r.stdout != "" {
				t.Errorf("%s: printed %q", label, r.stdout)
			}
			if strings.Count(strings.TrimSpace(r.stderr), "\n") != 0 || strings.Contains(r.stderr, "goroutine") || strings.Contains(r.stderr, "panic") {
				t.Errorf("%s: stderr is not one JSON line: %q", label, r.stderr)
				continue
			}
			el := r.errLine(t)
			if el.Code != commandspec.CodeInternal || !strings.Contains(el.Message, d.want) {
				t.Errorf("%s: line %+v, want code internal naming %q", label, el, d.want)
			}
			if e.sent != 0 {
				t.Errorf("%s: sent %d requests", label, e.sent)
			}
		}
		// App.Check, which a test calls at build time, still finds it.
		a := MustMount(appRoot(), decodeList(t, list), Options{Send: func(context.Context, *cobra.Command, Request) (*Response, error) { return nil, nil }})
		register(a)
		d.edit(a)
		if err := a.Check(); err == nil || !strings.Contains(err.Error(), d.want) {
			t.Errorf("%s: Check gives %v", name, err)
		}
	}
}

// Blind test 6, H60 and H24: two pages still said such a run panics. No
// page, go doc comment or example says that of app.Run.
func TestNoPageSaysADriftedAppPanics(t *testing.T) {
	t.Parallel()
	pages := 0
	for _, root := range []string{"../docs", "../examples/commands", ".", "../gqlkit/pkg"} {
		err := filepath.WalkDir(root, func(path string, _ fs.DirEntry, err error) error {
			name := filepath.Base(path)
			if err != nil || strings.HasSuffix(name, "_test.go") || name == "CHANGELOG.md" || name == "REGRESSIONS.md" || !slices.Contains([]string{".md", ".go", ".txt"}, filepath.Ext(name)) {
				return err
			}
			b, err := os.ReadFile(path)
			pages++
			for i, line := range strings.Split(string(b), "\n") {
				if low := strings.ToLower(line); strings.Contains(low, "start-up panic") || strings.Contains(low, "panics at") {
					t.Errorf("%s:%d says an app panics; a run ends with one error line, exit 1: %s", path, i+1, strings.TrimSpace(line))
				}
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if pages < 100 {
		t.Fatalf("read %d files only", pages)
	}
}
