package commands

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// panicValue is what the app's code panics with: a value no error line may
// show, nor the stack trace a panic prints.
const panicValue = "Zq9Panic_value"

// D3: a panic in a handler ended the run with Go's stack trace and exit
// 2 (a command-line mistake), no JSON line. A panic in each place the
// runner calls the app's code (a custom handler, a replacing handler, a
// wrapper, a before and an after hook, Send, Send for a resolver's
// lookup, Value, a Go format, a column's Func, a confirmation's If, the
// mask mode switch) ends with one JSON error line, code internal, exit 1,
// and nothing of the panic's value or stack.
func TestPanicInAppCodeIsOneErrorLine(t *testing.T) {
	t.Parallel()
	boom := func() { panic(panicValue + " at /home/alice/app/main.go:12") }
	// registered sets the app up with register, then app.
	registered := func(app func(a *App)) func(e *env) {
		return func(e *env) { e.setup = func(a *App) { register(a); app(a) } }
	}
	cases := []struct {
		name string
		set  func(e *env)
		args []string
	}{
		{name: "custom handler", set: registered(func(a *App) { a.Handle("order summary", func(*Ctx) error { boom(); return nil }) }), args: []string{"order", "summary"}},
		{name: "replacing handler", set: registered(func(a *App) { a.Handle("order show", func(*Ctx) error { boom(); return nil }) }), args: []string{"order", "show", "o_1"}},
		{name: "wrapper", set: registered(func(a *App) {
			a.Wrap("var list", func(*Ctx, func() (*Result, error)) (*Result, error) { boom(); return nil, nil })
		}), args: []string{"var", "list"}},
		{name: "before hook", set: registered(func(a *App) { a.Hook("stamp", func(*HookCtx) error { boom(); return nil }) }), args: []string{"order", "show", "o_1"}},
		{name: "after hook", set: func(e *env) {
			e.fake.on("order", `{"id":"o_1","number":"n1","status":"PAID","total":1,"customer":{"id":"c","email":"e","name":"n"},"createdAt":"2026-12-19T09:00:00Z"}`)
			e.setup = func(a *App) { register(a); a.Hook("upper", func(*HookCtx) error { boom(); return nil }) }
		}, args: []string{"order", "show", "o_1"}},
		{name: "Send", set: func(e *env) { e.sendErrFor = func(Request) error { boom(); return nil } }, args: []string{"order", "show", "o_1"}},
		{name: "Send for a resolver's lookup", set: func(e *env) {
			e.sendErrFor = func(r Request) error {
				if strings.Contains(r.Document, "project(") {
					boom()
				}
				return nil
			}
		}, args: []string{"var", "list"}},
		{name: "Value", set: func(e *env) {
			e.value = func(context.Context, *cobra.Command, string) (string, bool, error) { boom(); return "", false, nil }
		}, args: []string{"var", "list"}},
		{name: "Go format", set: func(e *env) {
			e.fake.on("order", `{"id":"o_1","number":"n1","status":"PAID","total":1,"customer":{"id":"c","email":"e","name":"n"},"createdAt":"2026-12-19T09:00:00Z"}`)
			e.setup = func(a *App) { register(a); a.Format("count", func(io.Writer, any) error { boom(); return nil }) }
		}, args: []string{"order", "show", "o_1", "-o", "count"}},
		{name: "column Func", set: func(e *env) {
			e.fake.on("orders", `{"edges":[{"cursor":"c1","node":{"id":"o_1","number":"n1","status":"PAID","total":1,"customer":{"id":"c","email":"e","name":"n"},"createdAt":"2026-12-19T09:00:00Z"}}],"pageInfo":{"hasNextPage":false,"endCursor":null}}`)
			e.edit = func(l *commandspec.List) {
				c := l.Command("order list")
				c.Output.Columns[0] = commandspec.ColumnFromFunc("NUMBER", func(map[string]any) string { boom(); return "" })
			}
		}, args: []string{"order", "list", "-o", "table"}},
		{name: "confirmation If", set: func(e *env) {
			e.edit = func(l *commandspec.List) {
				l.Command("order cancel").Confirm.If = func(map[string]any) bool { boom(); return false }
			}
		}, args: []string{"order", "cancel", "o_1"}},
		{name: "mask mode switch", set: func(e *env) {
			e.fake.on("order", `{"id":"o_1","number":"n1","status":"PAID","total":1,"customer":{"id":"c","email":"e","name":"n"},"createdAt":"2026-12-19T09:00:00Z"}`)
			e.maskSecrets = func() bool { boom(); return false }
		}, args: []string{"order", "show", "o_1"}},
	}
	for _, tc := range cases {
		e := customEnv(t)
		e.setup = register
		tc.set(e)
		r := e.run("", tc.args...)
		if r.code != commandspec.ExitAPIError {
			t.Errorf("%s: exit %d, want 1: %s", tc.name, r.code, r.stderr)
			continue
		}
		lines := strings.Split(strings.TrimSpace(r.stderr), "\n")
		line := r.errLine(t)
		if line.Code != commandspec.CodeInternal || !strings.Contains(line.Message, "panicked") {
			t.Errorf("%s: error line %+v, want code internal naming the panic", tc.name, line)
		}
		if strings.Contains(r.stderr+r.stdout, panicValue) || strings.Contains(r.stderr, "goroutine") || strings.Contains(r.stderr, ".go:") {
			t.Errorf("%s: the panic's value or stack is shown: %s", tc.name, r.stderr)
		}
		for _, l := range lines[:len(lines)-1] {
			if strings.HasPrefix(l, "{") {
				t.Errorf("%s: more than one JSON line: %s", tc.name, r.stderr)
			}
		}
	}
}
