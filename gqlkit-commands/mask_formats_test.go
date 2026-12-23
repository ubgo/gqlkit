package commands

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// formatOfKind is one output format per kind (commandspec.FormatKindValues)
// that prints every row's secret value when it is not masked.
var formatOfKind = map[string]*commandspec.Format{
	commandspec.FormatJSON:     {Kind: commandspec.FormatJSON},
	commandspec.FormatYAML:     {Kind: commandspec.FormatYAML},
	commandspec.FormatTable:    {Kind: commandspec.FormatTable},
	commandspec.FormatKeyValue: {Kind: commandspec.FormatKeyValue, Key: "note", Value: "value", Style: commandspec.KVPlain},
	commandspec.FormatLines:    {Kind: commandspec.FormatLines, Path: ".value"},
	commandspec.FormatTemplate: {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{.value}}\n{{end}}"},
	commandspec.FormatGo:       {Kind: commandspec.FormatGo},
}

// everyFormatEnv is the safe app with one format of each kind (named after
// its kind with an "x-" prefix), a custom command peek that prints the raw
// answer of c.Query, and the Go renderer. show makes vaults and peek print
// their secrets on purpose (SecretsShow).
func everyFormatEnv(t *testing.T, show bool) *env {
	t.Helper()
	e := safeEnv(t, func(m *commandgen.Model) error {
		if m.Output.Formats == nil {
			m.Output.Formats = map[string]*commandspec.Format{}
		}
		for kind, f := range formatOfKind {
			if kind == commandspec.FormatJSON || kind == commandspec.FormatYAML || kind == commandspec.FormatTable {
				continue // the built-ins
			}
			c := *f
			if kind == commandspec.FormatGo {
				c.Name = "x-go"
			}
			m.Output.Formats["x-"+kind] = &c
		}
		m.Output.YAML = commandspec.Ptr(true)
		peek := &commandspec.Command{Name: "peek", Kind: commandspec.KindCustom, Summary: "Print every vault",
			Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}}
		if show {
			m.Field("vaults").Secrets = commandspec.SecretsShow
			peek.Secrets = commandspec.SecretsShow
		}
		m.Add(peek)
		return nil
	})
	e.setup = func(a *App) {
		a.Format("x-go", func(w io.Writer, data any) error {
			_, err := fmt.Fprintf(w, "%v\n", output.Plain(data))
			return err
		})
		a.Handle("peek", func(c *Ctx) error {
			var out struct{ Vaults []map[string]any }
			if err := c.Query("{ vaults { id note value } }", nil, &out); err != nil {
				return err
			}
			return c.Print(out.Vaults)
		})
	}
	e.fake.on("vaults", `[{"id":"1","note":"n","value":"hunter2"}]`)
	return e
}

// formatName is how a run names the format of a kind.
func formatName(kind string) string {
	if kind == commandspec.FormatJSON || kind == commandspec.FormatYAML || kind == commandspec.FormatTable {
		return kind
	}
	return "x-" + kind
}

// TestEveryFormatMasks (class guard, G26 and G27): a secret field prints
// as the mask in every output format kind, from a generated command, a
// custom command printing a raw c.Query answer and api graphql, unless
// --show-secrets is given or the command prints secrets on purpose
// (SecretsShow; its table still masks); the app's mask mode masks over
// both. v0.1.2 printed the value in keyvalue, lines, template and go
// formats with no flag, and a custom command's raw answer always.
func TestEveryFormatMasks(t *testing.T) {
	matrix(t)
	t.Parallel()
	for _, kind := range commandspec.FormatKindValues {
		if formatOfKind[kind] == nil {
			t.Fatalf("format kind %q has no case here: add one so it is checked for masking", kind)
		}
	}
	commands := map[string][]string{
		"generated":   {"vaults"},
		"custom":      {"peek"},
		"api graphql": {"api", "graphql", "--query", "{ vaults { id note value } }", "--jq", ".vaults"},
	}
	for _, show := range []bool{false, true} {
		for _, maskMode := range []bool{false, true} {
			for _, flag := range []bool{false, true} {
				for name, base := range commands {
					for _, kind := range commandspec.FormatKindValues {
						e := everyFormatEnv(t, show)
						e.maskSecrets = func() bool { return maskMode }
						args := append(slices.Clone(base), "-o", formatName(kind))
						if flag {
							args = append(args, "--show-secrets")
						}
						onPurpose := show && name != "api graphql" && kind != commandspec.FormatTable
						want := !maskMode && (flag || onPurpose)
						r := e.run("", args...)
						label := fmt.Sprintf("show=%v mask mode=%v %v", show, maskMode, args)
						if r.code != 0 {
							t.Errorf("%s: exit %d %s", label, r.code, r.stderr)
							continue
						}
						if got := strings.Contains(r.stdout, secretText); got != want {
							t.Errorf("%s: printed the secret %v, want %v:\n%s", label, got, want, r.stdout)
						}
						if !want && !strings.Contains(r.stdout, "****") {
							t.Errorf("%s: no mask in:\n%s", label, r.stdout)
						}
					}
				}
			}
		}
	}
}

// TestCustomPrintFollowsAliases (G26): a custom command's raw answer is
// masked by field name, under an alias of its c.Query document too.
func TestCustomPrintFollowsAliases(t *testing.T) {
	t.Parallel()
	e := everyFormatEnv(t, false)
	first := e.setup
	e.setup = func(a *App) {
		first(a)
		a.Handle("peek", func(c *Ctx) error {
			var out map[string]any
			if err := c.Query("{ vault { v: value } }", nil, &out); err != nil {
				return err
			}
			return c.Print(out)
		})
	}
	e.fake.on("vault", `{"v":"hunter2"}`)
	masked(t, e, "peek", "-o", "json")
}
