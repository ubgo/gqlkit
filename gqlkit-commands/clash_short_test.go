package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// shortClashSDL has a paged query with a secret field (every translation flag
// but --yes and --confirm fits it) and a mutation that confirms by a
// typed-back id (--yes and --confirm fit). Each has two spare arguments,
// a and b, whose flags the cases point at a translation flag's long name
// and short form.
const shortClashSDL = `
type Widget { id: ID! name: String! token: String! }
type WidgetPage { items: [Widget!]! next: String }
type Query { widgets(first: Int, after: String, a: String, b: String): WidgetPage! }
type Mutation { removeWidget(id: ID!, a: String, b: String): Widget! }
`

// clashShort is the short form a case gives a translation flag.
var clashShort = map[string]string{
	commandspec.FlagOutput: "O", commandspec.FlagJSON: "j", commandspec.FlagJQ: "q", commandspec.FlagSelect: "s",
	commandspec.FlagAll: "a", commandspec.FlagLimit: "n", commandspec.FlagYes: "f", commandspec.FlagConfirm: "c",
	commandspec.FlagDryRun: "d", commandspec.FlagShowSecrets: "S", commandspec.FlagNoHeaders: "H",
}

// clashUse is a value a translation flag takes ("" for a bool flag).
var clashUse = map[string]string{
	commandspec.FlagOutput: "json", commandspec.FlagJQ: ".", commandspec.FlagSelect: "id", commandspec.FlagLimit: "1", commandspec.FlagConfirm: "w1",
}

// C8: where only a translation flag's long name clashed with an API
// argument, the flag moved to --<prefix><name> and lost its short form
// too, though nothing else on the command used it (-f of a renamed,
// Everywhere --yes). Every translation flag × every way the app names it
// (the default, renamed, renamed with a short, a short given) × every
// clash (none, the long name, the short, both) is mounted, and the command
// must take exactly the long and short that describe and llms.txt give:
// the short is kept whenever nothing else on the command uses it.
func TestClashKeepsAFreeShort(t *testing.T) {
	t.Parallel()
	for _, key := range commandspec.GlobalFlagValues {
		renames := []struct {
			name string
			set  FlagName
		}{
			{"default", FlagName{}},
			{"renamed", FlagName{Name: "zz-" + key}},
			{"renamed with short", FlagName{Name: "zz-" + key, Short: clashShort[key]}},
			{"short given", FlagName{Short: clashShort[key]}},
		}
		for _, rn := range renames {
			set := map[string]FlagName{key: rn.set}
			name, short, _ := commandspec.FlagFor(set, key)
			for _, clash := range []string{"none", "long", "short", "both"} {
				if short == "" && (clash == "short" || clash == "both") {
					continue
				}
				t.Run(key+"/"+rn.name+"/"+clash, func(t *testing.T) {
					t.Parallel()
					checkClashCase(t, key, set, name, short, clash)
				})
			}
		}
	}
}

func checkClashCase(t *testing.T, key string, set map[string]FlagName, name, short, clash string) {
	command, field := "widgets", "widgets"
	if key == commandspec.FlagYes || key == commandspec.FlagConfirm {
		command, field = "remove-widget", "removeWidget"
	}
	list := genListWith(t, shortClashSDL, commandgen.Config{Flags: set}, commandgen.Hook(func(m *commandgen.Model) error {
		m.Secrets.Fields = []string{"Widget.token"}
		if err := m.Page(m.Field("widgets"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "first", Cursor: "after", Next: ".next", Items: ".items"}); err != nil {
			return err
		}
		m.Field("removeWidget").Confirm = &commandspec.Confirm{Message: "Remove {id}?", Match: "id"}
		c := m.Field(field)
		if clash == "long" || clash == "both" {
			c.Arg("a").Flag = name
		}
		if clash == "short" || clash == "both" {
			c.Arg("b").Short = short
		}
		return nil
	}))
	wantName, wantShort := name, short
	if clash == "long" || clash == "both" {
		wantName = commandspec.ClashPrefix + name
	}
	if clash == "short" || clash == "both" {
		wantShort = ""
	}
	want := commandspec.ShowFlag(wantName, wantShort)
	var out bytes.Buffer
	mount := func() *App {
		a, err := Mount(appRoot(), decodeList(t, list), Options{
			Send: func(context.Context, *cobra.Command, Request) (*Response, error) {
				return &Response{Data: json.RawMessage(`{"widgets":{"items":[{"id":"w1","name":"a","token":"t"}],"next":null},"removeWidget":{"id":"w1","name":"a","token":"t"}}`)}, nil
			},
			Flags: set, Stdout: &out, Stderr: &out, Stdin: strings.NewReader(""), Terminal: &Terminal{},
		})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	a := mount()
	cc, _, err := a.Root().Find([]string{command})
	if err != nil {
		t.Fatal(err)
	}
	got := ""
	if n, ok := a.inv.mounted[cc][key]; ok {
		got = commandspec.ShowFlag(n, cc.Flags().Lookup(n).Shorthand)
	}
	if got != want {
		t.Fatalf("mounted %q, want %q", got, want)
	}
	// describe (the mounted tree) and llms.txt (the list alone) agree.
	documented := func(gaps map[string][]commandspec.FlagGap, path string) string {
		for _, g := range gaps[key] {
			if g.Command == path {
				return g.Flag
			}
		}
		return commandspec.ShowFlag(name, short)
	}
	if d := documented(a.inv.flagGaps(), "acme "+command); d != want {
		t.Errorf("describe gives %q, mounted %q", d, want)
	}
	if d := documented(commandspec.ListFlagGaps(a.list, set, ""), a.list.App.Name+" "+command); d != want {
		t.Errorf("llms.txt gives %q, mounted %q", d, want)
	}
	// The command takes the long and the short given, and refuses a short
	// it does not document.
	base := []string{command, "--id", "w1", "--confirm", "w1"}
	if command == "widgets" {
		base = []string{command}
	}
	if key == commandspec.FlagConfirm {
		base = []string{command, "--id", "w1"}
	}
	runWith := func(flag string) (int, string) {
		out.Reset()
		args := append(append([]string{}, base...), flag)
		if v := clashUse[key]; v != "" {
			args = append(args, v)
		}
		return mount().Run(args), out.String()
	}
	if code, msg := runWith("--" + wantName); code == commandspec.ExitUsage {
		t.Errorf("--%s refused: %s", wantName, msg)
	}
	if short == "" {
		return
	}
	code, msg := runWith("-" + short)
	switch {
	case wantShort != "" && code == commandspec.ExitUsage && strings.Contains(msg, "unknown"):
		t.Errorf("-%s refused though documented: %s", short, msg)
	case clash == "short" || clash == "both":
		// -short is the argument b's own: it is that argument here.
	case wantShort == "" && !strings.Contains(msg, "unknown shorthand"):
		t.Errorf("-%s accepted though not documented: exit %d %s", short, code, msg)
	}
}
