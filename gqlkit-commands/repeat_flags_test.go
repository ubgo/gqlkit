package commands

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// D25 (blind test 3): a single-value flag given twice kept the last
// silently (`--status DRAFT --status DELIVERED`, and a typed-back
// `--confirm w2 --confirm w1` confirmed w1). Every flag the runner mounts
// that takes one value, of every kind (an argument's string, number,
// enum, time, date, JSON, a positional's flag, an input field's, a
// value's, a resolver's hidden flag, a custom command's string, int and
// duration, the runner's -o, --jq, --select, --limit and --confirm, a
// command's format flag, api graphql's --query, --file and --var-stdin)
// refuses a second value with exit 2 before anything runs; a list flag
// and the app's own flags take a value again.
func TestSingleValueFlagsRefuseASecondValue(t *testing.T) {
	t.Parallel()
	lists := map[string][]byte{
		"ways": waysList(t),
		"confirm": genList(t, modesSDL, commandgen.Hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			m.Field("removeItem").Confirm = &commandspec.Confirm{Match: "id"}
			return m.Edit("item", func(c *commandspec.Command) error {
				c.Output = &commandspec.CommandOutput{Default: commandspec.FormatJSON, FormatFlag: "as"}
				return nil
			})
		})),
	}
	kinds := map[string]bool{}
	for name, list := range lists {
		root := appRoot()
		a, err := Mount(root, decodeList(t, list), Options{Send: func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
			return &Response{Data: picked(req.Document, waysAnswer)}, nil
		}})
		if err != nil {
			t.Fatal(err)
		}
		app := root.PersistentFlags()
		walkCommands(a.Root(), func(cc *cobra.Command) {
			if cc == root || !cc.Runnable() {
				return
			}
			path := strings.Fields(cc.CommandPath())[1:]
			cc.LocalFlags().VisitAll(func(f *pflag.Flag) {
				typ := f.Value.Type()
				if f.Name == "help" || app.Lookup(f.Name) != nil || f.NoOptDefVal != "" || typ == "bool" {
					return // a switch, or the app's own
				}
				list := strings.HasSuffix(typ, "Array") || strings.HasSuffix(typ, "Slice")
				args := append(append([]string{}, path...), "--"+f.Name+"=1", "--"+f.Name+"=2")
				code, stderr := runRepeat(t, lists[name], args)
				twice := strings.Contains(stderr, "is given twice")
				switch {
				case list && twice:
					t.Errorf("%s: list flag --%s refused a second value: %s", name, f.Name, stderr)
				case !list && (code != commandspec.ExitUsage || !twice):
					t.Errorf("%s %q: exit %d, want exit 2 (given twice): %s", name, args, code, stderr)
				}
				kinds[typ] = true
			})
		})
	}
	// The walk met every kind of flag that takes a value.
	for _, k := range []string{"string", commandspec.ArgInt, commandspec.ArgFloat, "stringArray"} {
		if !kinds[k] {
			t.Errorf("no flag of type %s was walked (walked %v)", k, kinds)
		}
	}
	// The app's own flag takes a value again.
	if code, stderr := runRepeat(t, lists["ways"], []string{"probe-s", "--host", "a", "--host", "b", "--v", "x"}); code != 0 {
		t.Errorf("--host twice: exit %d: %s", code, stderr)
	}
	// A typed-back confirmation given twice never runs.
	if code, stderr := runRepeat(t, lists["confirm"], []string{"item", "remove", "w1", "--confirm", "w2", "--confirm", "w1"}); code != commandspec.ExitUsage {
		t.Errorf("--confirm twice: exit %d: %s", code, stderr)
	}
}

// runRepeat runs list's app once and returns its exit and stderr.
func runRepeat(t *testing.T, list []byte, args []string) (int, string) {
	t.Helper()
	var errOut bytes.Buffer
	sent := 0
	a, err := Mount(appRoot(), decodeList(t, list), Options{
		Send: func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
			sent++
			return &Response{Data: picked(req.Document, waysAnswer)}, nil
		},
		Stdin: strings.NewReader(""), Stdout: &bytes.Buffer{}, Stderr: &errOut,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range a.list.Commands {
		if c.Custom != nil && c.Custom.Mode == commandspec.ModeAdd {
			a.Handle(c.Name, func(*Ctx) error { return nil })
		}
	}
	code := a.Run(args)
	if code == commandspec.ExitUsage && sent > 0 {
		t.Errorf("%q: sent a request before refusing", args)
	}
	return code, errOut.String()
}
