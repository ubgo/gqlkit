package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// flagRules are the ways an app has cobra check flags it declares itself,
// with the words that break each and the ones that keep it.
var flagRules = map[string]struct {
	set  func(c *cobra.Command, persistent bool)
	bad  []string
	good []string
	want string
}{
	"required": {func(c *cobra.Command, persistent bool) {
		if persistent {
			_ = c.MarkPersistentFlagRequired("org")
			return
		}
		_ = c.MarkFlagRequired("org")
	}, nil, []string{"--org", "a"}, "--org is required"},
	"two required": {func(c *cobra.Command, persistent bool) {
		for _, n := range []string{"org", "team"} {
			if persistent {
				_ = c.MarkPersistentFlagRequired(n)
				continue
			}
			_ = c.MarkFlagRequired(n)
		}
	}, nil, []string{"--org", "a", "--team", "t"}, "--org, --team are required"},
	"exclusive": {func(c *cobra.Command, _ bool) { c.MarkFlagsMutuallyExclusive("org", "team") }, []string{"--org", "SEKRIT", "--team", "t"}, []string{"--org", "a"}, "--org, --team cannot be given together"},
	"together":  {func(c *cobra.Command, _ bool) { c.MarkFlagsRequiredTogether("org", "team") }, []string{"--org", "SEKRIT"}, []string{"--org", "a", "--team", "t"}, "--org, --team go together; --team is missing"},
	"one of":    {func(c *cobra.Command, _ bool) { c.MarkFlagsOneRequired("org", "team") }, nil, []string{"--org", "a"}, "one of --org, --team is required"},
	"kind":      {func(*cobra.Command, bool) {}, []string{"--size", "SEKRIT"}, []string{"--size", "3"}, "--size"},
}

// TestAppFlagRulesAreUsageErrors (class guard, I49 of blind test 7): every
// rule cobra checks for flags an app declares itself (required, exclusive,
// together, one of, a kind) × declared on the root for every command, on a
// generated, a wrapped, a replaced, an added command and one of the app's
// own × with a pre-run of the app's or not: exit 2, code usage, the flags
// named and no value, nothing sent and no code of the app's command run.
// Before, all but a wrong kind were exit 1, api_error, in cobra's words.
func TestAppFlagRulesAreUsageErrors(t *testing.T) {
	t.Parallel()
	list := genList(t, `type Query { box(id: ID!): String crate(id: ID!): String shelf(id: ID!): String }`, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Field("crate").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
		m.Field("shelf").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeReplace}
		m.Add(runCommand(nil))
		return errors.Join(m.Rename("box", "box"), m.Rename("crate", "crate"), m.Rename("shelf", "shelf"))
	}))
	for rule, r := range flagRules {
		for _, words := range [][]string{{"box", "--id", "1"}, {"crate", "--id", "1"}, {"shelf", "--id", "1"}, {"run"}, {"own"}} {
			for _, persistent := range []bool{false, true} {
				for _, preRun := range []bool{false, true} {
					run := func(flags []string) (code, worked int, errs string) {
						root := appRoot()
						root.AddCommand(&cobra.Command{Use: "own", RunE: func(*cobra.Command, []string) error { worked++; return nil }})
						if preRun {
							root.PersistentPreRunE = func(*cobra.Command, []string) error { return nil }
						}
						var out, errOut bytes.Buffer
						a := MustMount(root, decodeList(t, list), Options{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut, Send: func(context.Context, *cobra.Command, Request) (*Response, error) {
							worked++
							return &Response{Data: []byte(`{"box":"b","crate":"c"}`)}, nil
						}})
						a.Handle("run", func(*Ctx) error { worked++; return nil })
						a.Handle("shelf", func(*Ctx) error { worked++; return nil })
						a.Wrap("crate", func(_ *Ctx, next func() (*Result, error)) (*Result, error) { return next() })
						on := childNamed(root, words[0])
						fs := on.Flags()
						if persistent {
							on, fs = root, root.PersistentFlags()
						}
						fs.String("org", "", "")
						fs.String("team", "", "")
						fs.Int("size", 0, "")
						r.set(on, persistent)
						code = a.Run(append(append([]string{}, words...), flags...))
						return code, worked, errOut.String()
					}
					at := func() string { return strings.Join(words, " ") + ", " + rule }
					if code, worked, errs := run(r.good); code != 0 || worked != 1 {
						t.Errorf("%s, persistent %v, kept: exit %d, worked %d %s", at(), persistent, code, worked, errs)
					}
					code, worked, errs := run(r.bad)
					var line Error
					_ = json.Unmarshal([]byte(errs), &line)
					if code != commandspec.ExitUsage || worked != 0 || line.Code != commandspec.CodeUsage || !strings.Contains(line.Message, r.want) || strings.Contains(errs, "SEKRIT") {
						t.Errorf("%s, persistent %v, pre-run %v: exit %d, worked %d, want exit 2 and %q: %s", at(), persistent, preRun, code, worked, r.want, errs)
					}
				}
			}
		}
	}
}

// TestDescribeSaysAnAppsFlagIsRequired: describe of the app's own command
// marks a flag cobra refuses the command without, as a declared one.
func TestDescribeSaysAnAppsFlagIsRequired(t *testing.T) {
	t.Parallel()
	root := withCommand("own")
	own := childNamed(root, "own")
	own.Flags().String("team", "", "the team")
	own.Flags().String("note", "", "a note")
	_ = own.MarkFlagRequired("team")
	var out bytes.Buffer
	a := MustMount(root, decodeList(t, genList(t, "type Query { a: String }", commandgen.Hook(func(m *commandgen.Model) error { m.App.Name = "acme"; return nil }))), Options{Stdout: &out, Send: func(context.Context, *cobra.Command, Request) (*Response, error) { return nil, nil }})
	if code := a.Run([]string{"describe", "own", "--json"}); code != 0 {
		t.Fatal(code)
	}
	var got struct {
		Command struct {
			Flags []describedFlag `json:"flags"`
		} `json:"command"`
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil || len(got.Command.Flags) != 2 {
		t.Fatalf("%v %s", err, out.String())
	}
	for _, f := range got.Command.Flags {
		if f.Required != (f.Flag == "team") {
			t.Errorf("--%s: required %v", f.Flag, f.Required)
		}
	}
}
