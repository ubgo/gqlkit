package commands

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// keySDL is an API whose key knows the workspace, project and environment
// the items query needs.
const keySDL = `type Key { ws: ID! project: String! env: String! } type Item { id: ID! }
type Query { key: Key items(ws: ID!, project: String!, env: String!): [Item!]! }`

// keyEnv is an app whose Options.Value looks every value up with Query.
func keyEnv(t *testing.T) *env {
	t.Helper()
	e := newEnv(t, genList(t, keySDL, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Errors.Prefix = map[string]int{"auth.": commandspec.ExitUnauthenticated}
		for _, a := range []string{"ws", "project", "env"} {
			if err := m.FillAll(a, a); err != nil {
				return err
			}
		}
		m.Field("key").Hidden = true
		return m.Rename("items", "item list")
	})))
	e.value = func(ctx context.Context, _ *cobra.Command, name string) (string, bool, error) {
		data, err := Query(ctx, "query { key { ws project env } }", nil)
		if err != nil {
			return "", false, err
		}
		var a struct{ Key map[string]string }
		if err := json.Unmarshal(data, &a); err != nil {
			return "", false, err
		}
		v, ok := a.Key[name]
		return v, ok, nil
	}
	return e
}

// TestValueLooksUpWithQuery: the app's Value looks values up through the
// runner: one request for the three values, mapped errors, and a dry run
// that lists the lookup and sends nothing.
func TestValueLooksUpWithQuery(t *testing.T) {
	t.Parallel()
	e := keyEnv(t)
	e.fake.on("key", `{"ws":"w1","project":"p1","env":"dev"}`)
	e.fake.on("items", `[{"id":"i1"}]`)
	if r := e.run("", "item", "list"); r.code != 0 {
		t.Fatalf("exit %d %s", r.code, r.stderr)
	}
	reqs := e.fake.requests()
	if len(reqs) != 2 || reqs[1].Variables["ws"] != "w1" || reqs[1].Variables["project"] != "p1" || reqs[1].Variables["env"] != "dev" {
		t.Fatalf("%d requests: %+v", len(reqs), reqs)
	}

	dry := keyEnv(t)
	r := dry.run("", "item", "list", "--dry-run")
	if r.code != 0 || len(dry.fake.requests()) != 0 {
		t.Fatalf("dry run: exit %d, %d requests %s", r.code, len(dry.fake.requests()), r.stderr)
	}
	if !strings.Contains(r.stdout, `"value":"ws"`) || !strings.Contains(r.stdout, `"ws":"$lookup:ws"`) {
		t.Fatalf("dry run output: %s", r.stdout)
	}

	refused := keyEnv(t)
	refused.fake.handlers["key"] = func(gqlReq) (int, string, map[string]string) {
		return 200, `{"errors":[{"message":"key revoked","extensions":{"code":"auth.revoked"}}]}`, nil
	}
	if r := refused.run("", "item", "list"); r.code != commandspec.ExitUnauthenticated || r.errLine(t).Message != "key revoked (the lookup of ws failed; only lookups were sent)" {
		t.Fatalf("mapped lookup error: exit %d %s", r.code, r.stderr)
	}

	broken := keyEnv(t)
	broken.value = func(context.Context, *cobra.Command, string) (string, bool, error) {
		return "", false, &Error{Code: commandspec.CodeNotFound, Message: "no such project", Exit: commandspec.ExitNotFound}
	}
	if r := broken.run("", "item", "list"); r.code != commandspec.ExitNotFound || r.errLine(t).Message != "no such project" {
		t.Fatalf("Value error: exit %d %s", r.code, r.stderr)
	}
}

// TestQueryNeedsTheValueContext: Query outside Options.Value fails.
func TestQueryNeedsTheValueContext(t *testing.T) {
	t.Parallel()
	if _, err := Query(context.Background(), "query { key { ws } }", nil); err == nil || errors.Is(err, ErrDryRun) {
		t.Fatalf("err = %v", err)
	}
}
