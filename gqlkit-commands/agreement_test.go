package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// clashSDL has API arguments named like every kind of translation flag,
// on paged, confirming, secret and plain commands.
const clashSDL = `
type Item { id: ID! name: String! token: String }
type ItemPage { items: [Item!]! next: String }
type Query {
  items(first: Int, after: String, output: String): ItemPage!
  search(output: String, limit: Int, select: String, all: Boolean, jq: String, noHeaders: Boolean): [Item!]!
  item(id: ID!, json: Boolean): Item
  products(limit: Int, offset: Int): [Item!]!
}
type Mutation {
  approve(id: ID!, yes: Boolean, dryRun: Boolean): Item!
  rotate(id: ID!, secret: String!, showSecrets: Boolean): Item!
}
`

// clashList is clashSDL with paging, a confirmation, a secret argument,
// a secret field and a custom command whose flags take runner names.
func clashList(t *testing.T) []byte {
	return genList(t, clashSDL, commandgen.Hook(func(m *commandgen.Model) error {
		if err := m.Page(m.Field("items"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "first", Cursor: "after", Next: ".next", Items: ".items"}); err != nil {
			return err
		}
		if err := m.Page(m.Field("products"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset"}); err != nil {
			return err
		}
		m.Field("approve").Confirm = &commandspec.Confirm{Message: "Approve {id}?"}
		m.Field("rotate").Arg("secret").Secret = true
		m.Secrets.Fields = []string{"Item.token"}
		m.Add(&commandspec.Command{
			Name: "item stats", Kind: commandspec.KindCustom, Summary: "Count items",
			Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{
				"yes":    {Type: commandspec.CustomFlagBool, Doc: "a custom flag named like --yes"},
				"output": {Type: commandspec.CustomFlagString, Doc: "a custom flag named like --output"},
			}},
		})
		return nil
	}))
}

// mountedFlags are every long flag a mounted command accepts.
func mountedFlags(cc *cobra.Command) map[string]bool {
	out := map[string]bool{}
	add := func(f *pflag.Flag) { out[f.Name] = true }
	cc.LocalFlags().VisitAll(add)
	cc.InheritedFlags().VisitAll(add)
	return out
}

var longFlag = regexp.MustCompile(`--([a-z][a-z0-9-]*)`)

// llmsSection is the part of llms.txt about one command.
func llmsSection(llms, app, name string) string {
	start := strings.Index(llms, "### `"+app+" "+name)
	if start < 0 {
		return ""
	}
	rest := llms[start+4:]
	if end := strings.Index(rest, "\n### "); end >= 0 {
		rest = rest[:end]
	} else if end := strings.Index(rest, "\n## "); end >= 0 {
		rest = rest[:end]
	}
	return rest
}

// Help, describe --json and describe --llms name the flags a command
// really has, with the default and a custom clash prefix and with renamed
// or switched-off flags: an agent that copies a flag from either page gets
// a flag the command accepts, and every clash-named flag is listed.
func TestFlagNamesAgreeAcrossHelpDescribeAndLlms(t *testing.T) {
	t.Parallel()
	list := clashList(t)
	for _, tc := range []struct {
		name   string
		prefix string
		flags  map[string]FlagName
	}{
		{"default", "", nil},
		{"custom prefix", "x-", nil},
		{"custom prefix and renames", "x-", map[string]FlagName{
			commandspec.FlagLimit:  {Name: "max"},
			commandspec.FlagOutput: {Name: "format", Short: "f"},
			commandspec.FlagJQ:     {Off: true},
			commandspec.FlagYes:    {Name: "force"},
		}},
		{"yes everywhere", "", map[string]FlagName{commandspec.FlagYes: {Everywhere: true}}},
		{"yes everywhere renamed", "x-", map[string]FlagName{commandspec.FlagYes: {Name: "force", Everywhere: true}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			prefix := tc.prefix
			if prefix == "" {
				prefix = commandspec.ClashPrefix
			}
			run := func(args ...string) (string, *App) {
				var out bytes.Buffer
				root := appRoot()
				a, err := Mount(root, decodeList(t, list), Options{
					Send: func(context.Context, *cobra.Command, Request) (*Response, error) {
						return &Response{Data: json.RawMessage(`{}`)}, nil
					},
					Flags:       tc.flags,
					ClashPrefix: tc.prefix,
					Stdout:      &out, Stderr: &bytes.Buffer{}, Stdin: strings.NewReader(""),
					Terminal: &Terminal{},
				})
				if err != nil {
					t.Fatal(err)
				}
				a.Handle("item stats", func(*Ctx) error { return nil })
				if code := a.Run(args); code != 0 {
					t.Fatalf("%v: exit %d", args, code)
				}
				return out.String(), a
			}
			llms, a := run("describe", "--llms")
			clashes := 0
			for _, c := range a.list.Commands {
				cc, rest, err := a.Root().Find(strings.Fields(c.Name))
				if err != nil || len(rest) > 0 {
					t.Fatalf("%s is not mounted", c.Name)
				}
				have := mountedFlags(cc)
				section := llmsSection(llms, a.list.App.Name, c.Name)
				if section == "" {
					t.Fatalf("llms.txt has no section for %s", c.Name)
				}
				for _, m := range longFlag.FindAllStringSubmatch(section, -1) {
					if !have[m[1]] {
						t.Errorf("%s: llms.txt names --%s, which the command does not have", c.Name, m[1])
					}
				}
				js, _ := run("describe", "--json", c.Name)
				var d struct {
					Command struct {
						Flags       []describedFlag `json:"flags"`
						RunnerFlags []describedFlag `json:"runnerFlags"`
					} `json:"command"`
				}
				if err := json.Unmarshal([]byte(js), &d); err != nil {
					t.Fatal(err)
				}
				described := map[string]bool{}
				for _, f := range slices.Concat(d.Command.Flags, d.Command.RunnerFlags) {
					described[f.Flag] = true
					if !have[f.Flag] {
						t.Errorf("%s: describe names --%s, which the command does not have", c.Name, f.Flag)
					}
				}
				for name := range have {
					if !strings.HasPrefix(name, prefix) {
						continue
					}
					clashes++
					if !described[name] {
						t.Errorf("%s: describe does not list --%s", c.Name, name)
					}
					if !strings.Contains(section, "--"+name) {
						t.Errorf("%s: llms.txt does not name --%s", c.Name, name)
					}
				}
			}
			if clashes == 0 {
				t.Fatal("the schema should give clash-named flags")
			}
			// The page-wide parts name flags under the app's names.
			for _, off := range tc.flags {
				if off.Name != "" && !strings.Contains(llms, "--"+off.Name) {
					t.Errorf("llms.txt does not use the renamed --%s", off.Name)
				}
			}
		})
	}
}
