package commandgen

import (
	"os"
	"path/filepath"
	"reflect"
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
	scalar := func(name, kind string) func(*Config) {
		return func(c *Config) { c.Scalars[name] = kind }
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
		{"C25: --yes turned off where a command asks", flags(commandspec.FlagYes, commandspec.FlagSetting{Off: true}), func(m *Model) error {
			m.Field("deleteWidget").Confirm = &commandspec.Confirm{}
			return nil
		}, "command widget delete: Config.Flags turns off --yes, which Confirm needs"},
		{"L5: a kind for a scalar of GraphQL's own", scalar("String", commandspec.ArgInt), noHook, `Config.Scalars["String"]: String is GraphQL's own`},
		{"L5: a kind for an enum", scalar("Color", commandspec.ArgString), noHook, `Config.Scalars["Color"]: Color is an enum`},
		{"L6: Naming.Flag gives no flag", func(c *Config) { c.Naming.Flag = func(s string) string { return "--" + s + " y" } }, noHook, `argument id: Config.Naming.Flag gives "--id y"`},
		{"L9: an argument that is not there", nil, func(m *Model) error { m.Field("deleteWidget").Arg("nota").Secret = true; return nil }, `regressions_test.go:`},
		{"L9: which one", nil, func(m *Model) error { m.Field("deleteWidget").Arg("nota").Secret = true; return nil }, `Arg("nota").Secret = true`},
		{"L9: a command that is not there", nil, func(m *Model) error { m.Field("delWidget").Hidden = true; return nil }, `m.Field("delWidget").Hidden = true`},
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

// C22: a value for a secret field would stand in the code and in help, and the
// generated type hides it, so it was sent as nothing.
func TestSecretInAFixedValue(t *testing.T) {
	t.Parallel()
	step := map[string]any{"name": "a", "password": "FIXED"}
	for _, tc := range []struct {
		name string
		hook func(m *Model) error
		want string
	}{
		{"Set of a list", func(m *Model) error { return m.Set(m.Field("replace"), "steps", []any{step}) }, "argument steps: Set gives steps.password"},
		{"Default of a list", func(m *Model) error { m.Field("replace").Arg("steps").Default = []any{step}; return nil }, "argument steps: Default gives steps.password"},
		{"deeper", func(m *Model) error {
			return m.Set(m.Field("replace"), "steps", []any{map[string]any{"more": []any{map[string]any{"step": step}}}})
		}, "Set gives steps.more.step.password"},
		{"an object inside another", func(m *Model) error { return m.Set(m.Field("replace"), "i.next", step) }, "argument i.next: Set gives i.next.password"},
		{"the field itself", func(m *Model) error { return m.Set(m.Field("replace"), "i.password", "FIXED") }, "argument i.password: Set gives i.password"},
		{"its default", func(m *Model) error { m.Field("replace").Arg("i.password").Default = "FIXED"; return nil }, "argument i.password: Default gives i.password, which is secret"},
		{"another setting of the field", func(m *Model) error { return m.Positional(m.Field("replace"), "i.password") }, "i.password has both Secret (of another command) and Positional"},
		{"none", func(m *Model) error { return m.Set(m.Field("replace"), "steps", []any{map[string]any{"name": "a"}}) }, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := front(t, regressionSDL, Config{}, Hook(named), Hook(func(m *Model) error {
				m.Field("put").Arg("i.password").Secret = true
				return nil
			}), Hook(tc.hook))
			switch {
			case tc.want == "" && err != nil, tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
				t.Errorf("err = %v, want %q", err, tc.want)
			case err != nil && strings.Contains(err.Error(), "FIXED"):
				t.Errorf("the message shows the value: %v", err)
			}
		})
	}
}

// Build changes nothing a hook gave: a value two hooks share, or two runs, would
// be another one the second time.
func TestAHookKeepsWhatItGave(t *testing.T) {
	t.Parallel()
	type shared struct {
		Choices []string
		Bool    *commandspec.BoolMap
		Confirm *commandspec.Confirm
		Output  *commandspec.CommandOutput
		Custom  *commandspec.CustomSpec
		Aliases []string
		Exact   map[string]int
		Fields  []string
		Default map[string]any
	}
	ours := func() shared {
		return shared{
			Choices: []string{"high", "low"}, Bool: &commandspec.BoolMap{Flag: "loud", True: "high", False: "low"}, Confirm: &commandspec.Confirm{},
			Output:  &commandspec.CommandOutput{Define: map[string]*commandspec.Format{"env": {Kind: commandspec.FormatKeyValue, Key: "id", Value: "a"}}},
			Custom:  &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{"b": {Type: "bool"}, "a": {Type: "bool"}}},
			Aliases: []string{"z", "y"}, Exact: map[string]int{"B": 5, "A": 5}, Fields: []string{"Open.value", "Closed.value"},
			Default: map[string]any{"name": "a"},
		}
	}
	gave := ours()
	hook := func(m *Model) error {
		m.Field("leveled").Arg("level").Choices = gave.Choices
		m.Field("loud").Arg("level").Bool = gave.Bool
		m.Field("put").Confirm, m.Field("import").Confirm = gave.Confirm, gave.Confirm
		m.Field("leveled").Output = gave.Output
		m.Field("leveled").Aliases = gave.Aliases
		m.Field("replace").Arg("steps").Default = []any{gave.Default}
		m.Errors.Exact, m.Secrets.Fields = gave.Exact, gave.Fields
		m.Add(&commandspec.Command{Name: "extra", Custom: gave.Custom})
		return nil
	}
	sdl := strings.Replace(regressionSDL, "enum Level { low Low HIGH }\ntype Query {", "enum Level { LOW HIGH }\ntype Query { loud(level: Level): T", 1)
	res := built(t, sdl, "X", commandspec.ArgString, hook)
	if want := ours(); !reflect.DeepEqual(gave, want) {
		t.Errorf("a hook's own values are now %+v, and were %+v", gave, want)
	}
	for name, asks := range map[string]string{"put": "Run `put`?", "import": "Run `import`?"} {
		if got := res.Model.Field(name).Confirm.Message; got != asks {
			t.Errorf("%s asks %q, want %q", name, got, asks)
		}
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
		"an argument named _ can be given":                 {command("under"), `commands.IntFlag(cmd, "arg"`, `(cmd, ""`},
		"J82: a choice another value differs from in case": {command("leveled"), `Level_low, LevelHigh).Without(Level_Low)`, ""},
		"J45: a secret below one of its own type":          {command("put"), `"next-json", "the whole Step: @file or - for stdin, since it can hold a secret").Secrets("password")`, `a secret")` + " "},
		"J45: through a list of another type":              {command("put"), `it can hold a secret (repeat it)").Secrets("step.password")`, ""},
		"J45: in a command that does not mark it":          {command("replace"), `SecretFlag(cmd, "password"`, `StringFlag(cmd, "password"`},
		"J45: in a list of the type":                       {command("replace"), `.Secrets("password")`, ""},
		"I43: the enums for api graphql":                   {code["mount_gen.go"], `Enums: map[string][]string{ "Level": {"low", "Low", "HIGH"}, }`, ""},
		"the exit of an interrupt in an error map":         {code["mount_gen.go"], `return 130`, ""},
		"the columns of a selection":                       {command("items"), `commands.Table( commands.Col("ID", ".id"), commands.Col("B", ".b"), )`, `".a"`},
		"a secret with and without a condition":            {root, `Secrets: []commands.SecretField{ {Path: "value"}, }`, `When: "hidden"`},
		"and by its name":                                  {code["mount_gen.go"], `Secrets: map[string]string{ "Open.value": "hidden", "value": "", }`, ` "value": "hidden"`},
		"a needed switch with a default is not needed":     {command("import"), "vars.Apply = true", `Missing("--preview")`},
		"and is not said to be required in llms.txt":       {code["llms.txt"], "--preview", "opposite of apply (required"},
	} {
		if !strings.Contains(x.in, x.has) || x.never != "" && strings.Contains(x.in, x.never) {
			t.Errorf("%s: want %s and not %q in\n%s", name, x.has, x.never, x.in)
		}
	}
}
