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

// everywhereSDL has every kind of command --yes can meet: a plain query, a
// paged one, a mutation that confirms and one that does not, a mutation
// whose own argument is named yes, one whose argument takes -y, and one
// whose NoFlags drops --yes.
const everywhereSDL = `
type Item { id: ID! name: String! }
type ItemPage { items: [Item!]! next: String }
type Query {
  item(id: ID!): Item
  items(first: Int, after: String): ItemPage!
}
type Mutation {
  removeItem(id: ID!): Item!
  renameItem(id: ID!, name: String!): Item!
  approveItem(id: ID!, yes: Boolean): Item!
  tagItem(id: ID!, year: Int): Item!
  touchItem(id: ID!): Item!
}
`

func everywhereList(t *testing.T) []byte {
	return genList(t, everywhereSDL, commandgen.Hook(func(m *commandgen.Model) error {
		if err := m.Page(m.Field("items"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "first", Cursor: "after", Next: ".next", Items: ".items"}); err != nil {
			return err
		}
		m.Field("removeItem").Confirm = &commandspec.Confirm{Message: "Remove {id}?"}
		m.Field("tagItem").Arg("year").Short = "y"
		m.Field("touchItem").NoFlags = []string{commandspec.FlagYes}
		m.Add(&commandspec.Command{Name: "item stats", Kind: commandspec.KindCustom, Summary: "Count items", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		return nil
	}))
}

// mountEverywhere mounts the list on root with flags.
func mountEverywhere(t *testing.T, root *cobra.Command, list []byte, flags map[string]FlagName, out *bytes.Buffer) (*App, error) {
	t.Helper()
	a, err := Mount(root, decodeList(t, list), Options{
		Send: func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
			return &Response{Data: picked(req.Document, json.RawMessage(`{"removeItem":{"id":"1","name":"a"},"renameItem":{"id":"1","name":"a"}}`))}, nil
		},
		Flags:  flags,
		Stdout: out, Stderr: out, Stdin: strings.NewReader(""),
		Terminal: &Terminal{},
	})
	if a != nil {
		a.Handle("item stats", func(*Ctx) error { return nil })
	}
	return a, err
}

// The runner's yes flag on each kind of command, with Everywhere off and
// on, renamed, and next to an API argument or a short form already taken:
// "" means the command has no runner yes flag, else "--name/-short" (no
// short: "--name/").
func TestYesEverywhereMountsTheFlag(t *testing.T) {
	t.Parallel()
	list := everywhereList(t)
	commands := []string{"item get", "item list", "item remove", "rename-item", "approve-item", "tag-item", "touch-item", "item stats", "api graphql"}
	for _, tc := range []struct {
		name  string
		flags map[string]FlagName
		want  map[string]string
	}{
		// api graphql asks nothing: no --yes unless Everywhere (B12).
		{"default", nil, map[string]string{
			"item remove": "--yes/y", "item stats": "--yes/y",
		}},
		{"everywhere", map[string]FlagName{commandspec.FlagYes: {Everywhere: true}}, map[string]string{
			"item get": "--yes/y", "item list": "--yes/y", "item remove": "--yes/y", "rename-item": "--yes/y",
			"approve-item": "--cli-yes/y", "tag-item": "--yes/", "item stats": "--yes/y", "api graphql": "--yes/y",
		}},
		{"everywhere renamed", map[string]FlagName{commandspec.FlagYes: {Name: "force", Short: "f", Everywhere: true}}, map[string]string{
			"item get": "--force/f", "item list": "--force/f", "item remove": "--force/f", "rename-item": "--force/f",
			"approve-item": "--force/f", "tag-item": "--force/f", "item stats": "--force/f", "api graphql": "--force/f",
		}},
		{"renamed only", map[string]FlagName{commandspec.FlagYes: {Name: "force"}}, map[string]string{
			"item remove": "--force/y", "item stats": "--force/y",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, err := mountEverywhere(t, appRoot(), list, tc.flags, &bytes.Buffer{})
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range commands {
				cc, rest, err := a.Root().Find(strings.Fields(name))
				if err != nil || len(rest) > 0 {
					t.Fatalf("%s is not mounted", name)
				}
				got := ""
				if n, ok := a.inv.mounted[cc][commandspec.FlagYes]; ok {
					got = "--" + n + "/" + cc.Flags().Lookup(n).Shorthand
				}
				if got != tc.want[name] {
					t.Errorf("%s: yes flag %q, want %q", name, got, tc.want[name])
				}
			}
		})
	}
}

// With Everywhere, -y on a command that asks nothing runs it as without
// it, and on a command that asks it answers yes.
func TestYesEverywhereRunsAsWithout(t *testing.T) {
	t.Parallel()
	list := everywhereList(t)
	run := func(flags map[string]FlagName, args ...string) (int, string) {
		var out bytes.Buffer
		a, err := mountEverywhere(t, appRoot(), list, flags, &out)
		if err != nil {
			t.Fatal(err)
		}
		return a.Run(args), out.String()
	}
	on := map[string]FlagName{commandspec.FlagYes: {Everywhere: true}}
	codeWith, outWith := run(on, "rename-item", "--id", "1", "--name", "b", "-y")
	codeWithout, outWithout := run(on, "rename-item", "--id", "1", "--name", "b")
	if codeWith != 0 || codeWith != codeWithout || outWith != outWithout {
		t.Errorf("-y changed a command that asks nothing: exit %d %q, without %d %q", codeWith, outWith, codeWithout, outWithout)
	}
	if code, _ := run(nil, "rename-item", "--id", "1", "--name", "b", "-y"); code != commandspec.ExitUsage {
		t.Errorf("without Everywhere, -y on a command that asks nothing: exit %d, want %d", code, commandspec.ExitUsage)
	}
	if code, _ := run(on, "item", "remove", "--id", "1", "-y"); code != 0 {
		t.Errorf("-y on a command that asks: exit %d", code)
	}
	if code, _ := run(on, "item", "remove", "--id", "1"); code != commandspec.ExitConfirmationRequired {
		t.Errorf("no -y on a command that asks, no terminal: exit %d, want %d", code, commandspec.ExitConfirmationRequired)
	}
}

// Help, describe --json and describe --llms say --yes is on every command.
func TestYesEverywhereIsDescribed(t *testing.T) {
	t.Parallel()
	list := everywhereList(t)
	on := map[string]FlagName{commandspec.FlagYes: {Everywhere: true}}
	var out bytes.Buffer
	a, err := mountEverywhere(t, appRoot(), list, on, &out)
	if err != nil {
		t.Fatal(err)
	}
	if code := a.Run([]string{"rename-item", "--help"}); code != 0 || !strings.Contains(out.String(), "-y, --yes") {
		t.Errorf("help of a command that asks nothing has no -y, --yes (exit %d):\n%s", code, out.String())
	}
	out.Reset()
	a, _ = mountEverywhere(t, appRoot(), list, on, &out)
	if code := a.Run([]string{"describe", "--json"}); code != 0 || !strings.Contains(out.String(), "every command; does nothing where nothing asks") {
		t.Errorf("describe --json does not say --yes is on every command (exit %d)", code)
	}
	out.Reset()
	a, _ = mountEverywhere(t, appRoot(), list, on, &out)
	if code := a.Run([]string{"describe", "--llms"}); code != 0 || !strings.Contains(out.String(), "every command takes it") {
		t.Errorf("llms.txt does not say --yes is on every command (exit %d)", code)
	}
	if !strings.Contains(llmsSection(out.String(), a.list.App.Name, "approve-item"), "`--cli-yes` (-y) here") {
		t.Errorf("llms.txt does not name --cli-yes on the command whose argument is yes:\n%s", llmsSection(out.String(), a.list.App.Name, "approve-item"))
	}
}

// Mount refuses Everywhere where it cannot hold: on a flag other than
// --yes, together with Off, and with a short form the app's own flags take.
func TestYesEverywhereRefusedAtMount(t *testing.T) {
	t.Parallel()
	list := everywhereList(t)
	yolo := func() *cobra.Command {
		root := appRoot()
		root.PersistentFlags().BoolP("quiet", "q", false, "the app's own -q")
		return root
	}
	for _, tc := range []struct {
		name  string
		root  *cobra.Command
		flags map[string]FlagName
		want  string
	}{
		{"not yes", appRoot(), map[string]FlagName{commandspec.FlagLimit: {Everywhere: true}}, `Options.Flags["limit"].Everywhere`},
		{"off", appRoot(), map[string]FlagName{commandspec.FlagYes: {Everywhere: true, Off: true}}, "both Everywhere and Off"},
		{"short taken by the app", yolo(), map[string]FlagName{commandspec.FlagYes: {Short: "q", Everywhere: true}}, "item get: translation flag -q clashes with a flag of the app"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := mountEverywhere(t, tc.root, list, tc.flags, &bytes.Buffer{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Mount error %v, want one containing %q", err, tc.want)
			}
		})
	}
	// Another short form clears it.
	if _, err := mountEverywhere(t, yolo(), list, map[string]FlagName{commandspec.FlagYes: {Everywhere: true}}, &bytes.Buffer{}); err != nil {
		t.Errorf("Mount with -y: %v", err)
	}
}
