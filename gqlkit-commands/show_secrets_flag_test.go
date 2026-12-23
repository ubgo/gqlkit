package commands

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestShowSecretsOnlyWithSecretFields (G9): an app that declares no secret
// field mounts --show-secrets on no command, custom commands and api
// graphql included, and neither llms.txt nor describe --json mention it or
// masking; an app that declares one mounts it on custom commands and api
// graphql and describes it. v0.1.2 mounted it on every custom command and
// api graphql, and llms.txt said "Secret fields are masked" about nothing.
func TestShowSecretsOnlyWithSecretFields(t *testing.T) {
	t.Parallel()
	for _, declared := range []bool{false, true} {
		e := safeEnv(t, func(m *commandgen.Model) error {
			if !declared {
				m.Secrets.Fields = nil
			}
			m.Agents.RawAPI = commandspec.Ptr(true)
			m.Add(&commandspec.Command{Name: "peek", Kind: commandspec.KindCustom, Summary: "Print a vault",
				Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
			return nil
		})
		e.setup = func(a *App) { a.Handle("peek", func(c *Ctx) error { return c.Print(map[string]any{"id": "1"}) }) }
		for _, args := range [][]string{
			{"peek", "--show-secrets"},
			{"api", "graphql", "--query", "{ vault { id } }", "--show-secrets"},
			{"vault", "--show-secrets"},
		} {
			r := e.run("", args...)
			if accepted := r.code == 0; accepted != declared {
				t.Errorf("declared=%v %v: exit %d %s", declared, args, r.code, r.stderr)
			}
			if !declared && (r.code != 2 || !strings.Contains(r.stderr, "unknown flag: --show-secrets")) {
				t.Errorf("declared=%v %v: want exit 2 unknown flag, got %d %s", declared, args, r.code, r.stderr)
			}
		}
		page := e.run("", "describe", "--llms").stdout
		js := e.run("", "describe", "--json").stdout
		for what, text := range map[string]string{"llms.txt": page, "describe --json": js} {
			for _, claim := range []string{"show-secrets", "Secret fields are masked"} {
				if what == "describe --json" && claim != "show-secrets" {
					continue
				}
				if got := strings.Contains(text, claim); got != declared {
					t.Errorf("declared=%v: %s mentions %q: %v\n%s", declared, what, claim, got, text)
				}
			}
		}
	}
}
