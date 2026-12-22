package commands

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// A hook, a wrapper and a Sender that add context with %w keep the exit
// code of the *Error they wrap: scripts rely on the code, not the text.
func TestWrappedErrorKeepsExitCode(t *testing.T) {
	t.Parallel()
	wrapped := func(code int) error {
		return fmt.Errorf("auth: %w", Exit(code, "signed_out", "sign in again"))
	}
	t.Run("hook", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t, genList(t, shopSDL, with(func(m *commandgen.Model) error {
			m.Hooks.Before = []commandspec.HookRef{{Hook: "gate", Commands: []string{"*"}}}
			return nil
		})...))
		e.appValues = map[string]string{"workspaceId": "ws_7", "project": "shop-api"}
		e.setup = func(a *App) { a.Hook("gate", func(*HookCtx) error { return wrapped(3) }) }
		r := e.run("", "order", "get", "o_1")
		if r.code != commandspec.ExitUnauthenticated || r.errLine(t).Code != "signed_out" {
			t.Fatalf("exit %d %s", r.code, r.stderr)
		}
	})
	t.Run("wrapper", func(t *testing.T) {
		t.Parallel()
		e := shopEnv(t)
		e.edit = func(l *commandspec.List) {
			l.Command("order get").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap, Wraps: "order get"}
		}
		e.setup = func(a *App) {
			a.Wrap("order get", func(*Ctx, func() (*Result, error)) (*Result, error) { return nil, wrapped(4) })
		}
		if r := e.run("", "order", "get", "o_1"); r.code != commandspec.ExitForbidden {
			t.Fatalf("exit %d %s", r.code, r.stderr)
		}
	})
	t.Run("sender", func(t *testing.T) {
		t.Parallel()
		e := shopEnv(t)
		e.sendErr = wrapped(3)
		if r := e.run("", "order", "get", "o_1"); r.code != commandspec.ExitUnauthenticated {
			t.Fatalf("exit %d %s", r.code, r.stderr)
		}
	})
	t.Run("plain hook error stays exit 1", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t, genList(t, shopSDL, with(func(m *commandgen.Model) error {
			m.Hooks.Before = []commandspec.HookRef{{Hook: "gate", Commands: []string{"*"}}}
			return nil
		})...))
		e.setup = func(a *App) { a.Hook("gate", func(*HookCtx) error { return fmt.Errorf("plain") }) }
		r := e.run("", "order", "get", "o_1")
		if r.code != commandspec.ExitAPIError || r.errLine(t).Code != commandspec.CodeHook {
			t.Fatalf("exit %d %s", r.code, r.stderr)
		}
	})
}

// A partial answer keeps exit 11 and prints its data through every path
// that sends: a generated command, api graphql and a custom command that
// prints the Result of Ctx.Call (it exited 0 before).
func TestPartialAnswerEveryPath(t *testing.T) {
	t.Parallel()
	partial := func(gqlReq) (int, string, map[string]string) {
		return 200, `{"data":{"order":{"id":"o_1"}},"errors":[{"message":"customer hidden","path":["order","customer"]}]}`, nil
	}
	e := shopEnv(t)
	e.fake.handlers["order"] = partial
	e.setup = func(a *App) {
		a.Handle("order show", func(c *Ctx) error {
			res, err := c.Call("order get", map[string]any{"id": "o_1"})
			if err != nil {
				return err
			}
			return c.Print(res)
		})
	}
	e.edit = func(l *commandspec.List) {
		l.Commands = append(l.Commands, &commandspec.Command{Name: "order show", Kind: commandspec.KindCustom, Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}, Summary: "Show an order"})
	}
	for _, args := range [][]string{
		{"order", "get", "o_1"},
		{"api", "graphql", "--query", "query { order(id: \"o_1\") { id } }"},
		{"order", "show"},
	} {
		r := e.run("", args...)
		if r.code != commandspec.ExitPartial || r.errLine(t).Code != commandspec.CodePartial {
			t.Fatalf("%v: exit %d out %q err %q", args, r.code, r.stdout, r.stderr)
		}
		if want := `"o_1"`; !strings.Contains(r.stdout, want) {
			t.Fatalf("%v: data not printed: %q", args, r.stdout)
		}
	}
}
