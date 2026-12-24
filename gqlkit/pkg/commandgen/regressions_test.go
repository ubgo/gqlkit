package commandgen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Bugs of the first version that can come back:
// gqlkit-commands/REGRESSIONS.md tells each one. A case is named by the finding
// of the blind test that showed it, or by what went wrong.

// buildFront runs the whole generator on frontSDL.
func buildFront(t *testing.T, change func(*Config), hook func(*Model) error) (*Result, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "schema.graphql")
	if err := os.WriteFile(path, []byte(frontSDL), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := scalars()
	cfg.Schema, cfg.Package = []string{path}, "list"
	if change != nil {
		change(&cfg)
	}
	return Build(cfg, Hook(named), Hook(hook))
}

func noHook(*Model) error { return nil }

// A setting that would panic at start-up, or fail every run, fails generation.
func TestRegressionSettingsRefused(t *testing.T) {
	t.Parallel()
	flags := func(key string, f commandspec.FlagSetting) func(*Config) {
		return func(c *Config) { c.Flags = map[string]commandspec.FlagSetting{key: f} }
	}
	custom := func(flags map[string]*commandspec.CustomFlag) func(*Model) error {
		return func(m *Model) error {
			m.Add(&commandspec.Command{Name: "x", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: flags}})
			return nil
		}
	}
	short := func(s string) *commandspec.CustomFlag {
		return &commandspec.CustomFlag{Type: commandspec.CustomFlagString, Short: s}
	}
	out := func(o commandspec.CommandOutput) func(*Model) error {
		return func(m *Model) error { m.Field("widget").Output = &o; return nil }
	}
	for _, tc := range []struct {
		name   string
		change func(*Config)
		hook   func(*Model) error
		want   string
	}{
		{"G31: a runner flag renamed onto another", flags(commandspec.FlagYes, commandspec.FlagSetting{Name: "dry-run"}), noHook, "--dry-run"},
		{"G31: two runner flags of one letter", flags(commandspec.FlagYes, commandspec.FlagSetting{Short: "o"}), noHook, "-o"},
		{"G31: a letter that is two", flags(commandspec.FlagYes, commandspec.FlagSetting{Short: "yy"}), noHook, `"yy"`},
		{"G31: a name with its hyphens", flags(commandspec.FlagJQ, commandspec.FlagSetting{Name: "--q"}), noHook, `"--q"`},
		{"-h on a custom flag", nil, custom(map[string]*commandspec.CustomFlag{"a": short("h")}), "-h"},
		{"two letters on a custom flag", nil, custom(map[string]*commandspec.CustomFlag{"a": short("ab")}), "ab"},
		{"one letter on two custom flags", nil, custom(map[string]*commandspec.CustomFlag{"a": short("x"), "b": short("x")}), "-x"},
		{"a custom flag that is nil", nil, custom(map[string]*commandspec.CustomFlag{"a": nil}), "is nil"},
		{"I10: a key that is jq", nil, out(commandspec.CommandOutput{Define: map[string]*commandspec.Format{
			"env": {Kind: commandspec.FormatKeyValue, Style: commandspec.KVDotenv, Key: `"P_" + .id`, Value: "name"},
		}}), `Define["env"].Key`},
		{"J79: a column without a path", nil, out(commandspec.CommandOutput{Columns: []commandspec.Column{{Title: "X"}}}), "Output.Columns"},
		{"J35: a document with two operations", nil, func(m *Model) error { return m.Document("Two", "query A { names } query B { names }") }, "Two"},
		{"I7: a default that is not UTF-8", nil, arg("deleteWidget", "note", func(a *commandspec.Arg) { a.Default = "caf\xe9" }), "UTF-8"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := buildFront(t, tc.change, tc.hook); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want %q in it", err, tc.want)
			}
		})
	}
}

const regressionSDL = `
scalar X
enum Level { low Low HIGH }
type Query { leveled(level: Level): T under(_: Int!): T items: [T!]! held: [Holder!]! }
type Mutation { put(i: Step): T replace(id: ID!, i: Step, steps: [Step!]): T import(id: ID!, apply: Boolean!): T }
interface Holder { value: String! }
type Open implements Holder { value: String! hidden: Boolean! }
type Closed implements Holder { value: String! }
input Step { password: String name: String next: Step more: [Extra!] }
input Extra { note: String step: Step }
type T { id: ID! a: String b: String }
`

// What the generator writes for a schema or a setting it once got wrong.
func TestRegressionGeneratedCode(t *testing.T) {
	t.Parallel()
	res := built(t, regressionSDL, "X", commandspec.ArgString, func(m *Model) error {
		m.App.Name = "acme"
		m.Errors.Exact = map[string]int{"STOPPED": 130}
		m.Secrets.Fields, m.Secrets.When = []string{"Open.value", "Closed.value"}, map[string]string{"Open.value": "hidden"}
		m.Field("put").Arg("i.password").Secret = true
		m.Field("leveled").Arg("level").Choices = []string{"low", "HIGH"}
		apply := m.Field("import").Arg("apply")
		apply.Default, apply.Invert = true, &commandspec.Invert{Flag: "preview"}
		return m.Select(m.Field("items"), "id b")
	})
	code := map[string]string{}
	for name, text := range res.Files {
		code[name] = strings.Join(strings.Fields(string(text)), " ")
	}
	root := code["root_gen.go"]
	command := func(name string) string {
		_, text, _ := strings.Cut(root, "func "+name+"Command(")
		text, _, _ = strings.Cut(text, " func ")
		return text
	}
	for name, x := range map[string]struct{ in, has, never string }{
		"an argument named _ can be given":                 {command("under"), `commands.IntFlag(cmd, "_"`, `(cmd, ""`},
		"J82: a choice another value differs from in case": {command("leveled"), `LevelLow, LevelHigh).Without(Level_Low)`, ""},
		"J45: a secret below one of its own type":          {command("put"), `"next-json", "the whole Step: JSON, @file or - for stdin").Secrets("password")`, `for stdin")` + " "},
		"J45: through a list of another type":              {command("put"), `it holds a secret (repeat it)").Secrets("step.password")`, ""},
		"J45: in a command that does not mark it":          {command("replace"), `SecretFlag(cmd, "password"`, `StringFlag(cmd, "password"`},
		"J45: in a list of the type":                       {command("replace"), `.Secrets("password")`, ""},
		"I43: the enums for api graphql":                   {code["mount_gen.go"], `Enums: map[string][]string{ "Level": {"low", "Low", "HIGH"}, }`, ""},
		"the exit of an interrupt in an error map":         {code["mount_gen.go"], `return 130`, ""},
		"the columns of a selection":                       {command("items"), `commands.Table( commands.Col("ID", ".id"), commands.Col("B", ".b"), )`, `".a"`},
		"a secret with and without a condition":            {root, `Secrets: []commands.SecretField{ {Path: "value"}, }`, `When: "hidden"`},
		"and by its name":                                  {code["mount_gen.go"], `Secrets: map[string]string{ "value": "", }`, `"value": "hidden"`},
		"a needed switch with a default is not needed":     {command("import"), "vars.Apply = true", `Missing("--preview")`},
		"in its texts":                                     {code["llms.txt"], "--preview", "opposite of apply (required"},
	} {
		if !strings.Contains(x.in, x.has) || x.never != "" && strings.Contains(x.in, x.never) {
			t.Errorf("%s: want %s and not %q in\n%s", name, x.has, x.never, x.in)
		}
	}
}
