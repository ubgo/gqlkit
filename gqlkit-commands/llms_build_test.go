package commands

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// buildTimeNote starts the line the generated llms.txt puts under a flag
// set Everywhere: the one thing it cannot know.
const buildTimeNote = "  - the app's own commands are not known when this page is generated"

// llmsBuild generates treeSDL's list with the app's flag settings in
// Config and returns the generated llms.txt and the list.
func llmsBuild(t *testing.T, flags map[string]FlagName, prefix string) (string, []byte) {
	t.Helper()
	dir := t.TempDir()
	schema := filepath.Join(dir, "schema.graphql")
	if err := os.WriteFile(schema, []byte(everywhereSDL), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := commandgen.Build(commandgen.Config{
		Schema: []string{schema}, Output: filepath.Join(dir, "cmdlist"), Package: "cmdlist",
		Flags: flags, ClashPrefix: prefix,
	}, commandgen.Hook(treeHook))
	if err != nil {
		t.Fatal(err)
	}
	return string(res.Files[commandspec.LlmsFile]), listJSON(t, res.Model.List)
}

// treeHook is treeList's hook, plus a hidden command with its own --yes,
// which no page lists.
func treeHook(m *commandgen.Model) error {
	m.App.Name = "acme"
	if err := m.Page(m.Field("items"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "first", Cursor: "after", Next: ".next", Items: ".items"}); err != nil {
		return err
	}
	m.Field("removeItem").Confirm = &commandspec.Confirm{Message: "Remove {id}?"}
	m.Field("tagItem").Arg("year").Short = "y"
	m.Field("touchItem").NoFlags = []string{commandspec.FlagYes}
	m.Add(&commandspec.Command{Name: "item stats", Kind: commandspec.KindCustom, Summary: "Count items", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
	m.Add(&commandspec.Command{Name: "catalog sync", Kind: commandspec.KindCustom, Summary: "Sync the catalog", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
	m.Add(&commandspec.Command{Name: "debug dump", Kind: commandspec.KindCustom, Summary: "Dump state", Hidden: true, Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{
		"yes": {Type: commandspec.CustomFlagBool, Doc: "its own --yes"},
	}}})
	return nil
}

// llmsMounted is describe --llms of the list mounted on root.
func llmsMounted(t *testing.T, root *cobra.Command, list []byte, flags map[string]FlagName, prefix string) string {
	t.Helper()
	var out bytes.Buffer
	a, err := Mount(root, decodeList(t, list), Options{
		Send: func(context.Context, *cobra.Command, Request) (*Response, error) { return &Response{}, nil }, Flags: flags, ClashPrefix: prefix,
		Stdout: &out, Stderr: &out, Stdin: strings.NewReader(""), Terminal: &Terminal{},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"item stats", "catalog sync", "debug dump"} {
		a.Handle(name, func(*Ctx) error { return nil })
	}
	if code := a.Run([]string{"describe", "--llms"}); code != 0 {
		t.Fatalf("describe --llms: exit %d: %s", code, out.String())
	}
	return out.String()
}

// dropLines removes the lines for which drop is true.
func dropLines(page string, drop func(string) bool) string {
	var keep []string
	for _, l := range strings.Split(page, "\n") {
		if !drop(l) {
			keep = append(keep, l)
		}
	}
	return strings.Join(keep, "\n")
}

// llmsSettings are the flag settings both pages are compared under.
var llmsSettings = []struct {
	name   string
	flags  map[string]FlagName
	prefix string
}{
	{"defaults", nil, ""},
	{"yes everywhere", map[string]FlagName{commandspec.FlagYes: {Everywhere: true}}, ""},
	{"yes everywhere renamed", map[string]FlagName{commandspec.FlagYes: {Name: "force", Short: "f", Everywhere: true}}, ""},
	{"yes renamed", map[string]FlagName{commandspec.FlagYes: {Name: "force"}}, ""},
	{"yes short q", map[string]FlagName{commandspec.FlagYes: {Short: "q"}}, ""},
	{"yes off", map[string]FlagName{commandspec.FlagYes: {Off: true}}, ""},
	{"json off, dry-run -n, output -f", map[string]FlagName{commandspec.FlagJSON: {Off: true}, commandspec.FlagDryRun: {Short: "n"}, commandspec.FlagOutput: {Short: "f"}}, ""},
	{"yes everywhere, clash prefix x-", map[string]FlagName{commandspec.FlagYes: {Everywhere: true}}, "x-"},
	{"yes everywhere named like describe's --llms", map[string]FlagName{commandspec.FlagYes: {Name: "llms", Everywhere: true}}, ""},
	{"yes everywhere named like api's --query", map[string]FlagName{commandspec.FlagYes: {Name: "query", Everywhere: true}}, ""},
	{"yes everywhere short like tag-item's -y, limit -l", map[string]FlagName{commandspec.FlagYes: {Everywhere: true}, commandspec.FlagLimit: {Short: "l"}}, ""},
}

// The llms.txt the generator writes with Config.Flags and ClashPrefix is
// the page describe --llms prints for an app mounted with the same
// settings, line for line, but the one note under a flag set Everywhere
// that the app's own commands are not known at build time. v0.1.2 wrote
// the defaults whatever the app mounted with ("-y, --yes: ... (commands
// that confirm)" beside an app with --yes everywhere), and no line for a
// command that takes a flag otherwise.
func TestGeneratedLlmsMatchesDescribe(t *testing.T) {
	t.Parallel()
	for _, tc := range llmsSettings {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			built, list := llmsBuild(t, tc.flags, tc.prefix)
			everywhere := commandspec.Everywhere(tc.flags, commandspec.FlagYes)
			if got := strings.Contains(built, buildTimeNote); got != everywhere {
				t.Errorf("build-time note present %v, want %v", got, everywhere)
			}
			mounted := llmsMounted(t, appRoot(), list, tc.flags, tc.prefix)
			built = dropLines(built, func(l string) bool { return strings.HasPrefix(l, buildTimeNote) })
			if built != mounted {
				t.Errorf("generated llms.txt differs from describe --llms:\n%s", lineDiff(built, mounted))
			}
		})
	}
}

// With commands of the app's own that take the flag otherwise, describe
// --llms lists them under the flag and the generated page cannot: it has
// the note instead, and every other line is the same.
func TestGeneratedLlmsAppCommandsAreTheException(t *testing.T) {
	t.Parallel()
	for _, tc := range llmsSettings {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			built, list := llmsBuild(t, tc.flags, tc.prefix)
			mounted := llmsMounted(t, treeRoot(), list, tc.flags, tc.prefix)
			appOwn := func(l string) bool {
				return strings.HasPrefix(l, "  - `acme yolo`") || strings.HasPrefix(l, "  - not on `acme yolo`") || strings.HasPrefix(l, "  - not on `acme own-yes`") || strings.HasPrefix(l, "  - `acme own-yes`")
			}
			name, short, _ := commandspec.FlagFor(tc.flags, commandspec.FlagYes)
			if commandspec.Everywhere(tc.flags, commandspec.FlagYes) && (name == "yes" || short == "y") {
				// yolo's own -y and own-yes's own --yes keep theirs.
				if dropLines(mounted, func(l string) bool { return !appOwn(l) }) == "" {
					t.Fatalf("describe --llms lists none of the app's own commands that take --yes otherwise:\n%s", mounted)
				}
			}
			if commandspec.Everywhere(tc.flags, commandspec.FlagYes) {
				if !strings.Contains(built, buildTimeNote) {
					t.Fatalf("the generated page does not say the app's own commands are not known")
				}
			}
			built = dropLines(built, func(l string) bool { return strings.HasPrefix(l, buildTimeNote) })
			mounted = dropLines(mounted, appOwn)
			if built != mounted {
				t.Errorf("generated llms.txt differs from describe --llms beyond the app's own commands:\n%s", lineDiff(built, mounted))
			}
		})
	}
}

// Generate refuses flag settings Mount would refuse, so a bad shared
// variable fails at generation, not only when the app starts.
func TestGeneratedLlmsRefusesBadSettings(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		flags  map[string]FlagName
		prefix string
		want   string
	}{
		{"not yes", map[string]FlagName{commandspec.FlagLimit: {Everywhere: true}}, "", `Options.Flags["limit"].Everywhere`},
		{"off and everywhere", map[string]FlagName{commandspec.FlagYes: {Everywhere: true, Off: true}}, "", "both Everywhere and Off"},
		{"unknown flag", map[string]FlagName{"verbose": {}}, "", "not a translation flag"},
		{"bad prefix", nil, "--X ", `ClashPrefix "--X " must start with a letter`},
		{"rename onto dry-run", map[string]FlagName{commandspec.FlagJSON: {Name: "dry-run"}}, "", "both take the flag --dry-run"},
		{"one short twice", map[string]FlagName{commandspec.FlagLimit: {Short: "o"}}, "", "both take the short flag -o"},
		{"long short", map[string]FlagName{commandspec.FlagJQ: {Short: "qq"}}, "", "must be one ASCII letter or digit"},
		{"dashed name", map[string]FlagName{commandspec.FlagJQ: {Name: "--q"}}, "", "is not a flag name"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			schema := filepath.Join(dir, "schema.graphql")
			if err := os.WriteFile(schema, []byte(everywhereSDL), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := commandgen.Build(commandgen.Config{Schema: []string{schema}, Output: dir, Package: "cmdlist", Flags: tc.flags, ClashPrefix: tc.prefix})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Build error %v, want one containing %q", err, tc.want)
			}
		})
	}
}

// lineDiff shows the lines only one page has.
func lineDiff(a, b string) string {
	in := func(s string) map[string]int {
		m := map[string]int{}
		for _, l := range strings.Split(s, "\n") {
			m[l]++
		}
		return m
	}
	ma, mb := in(a), in(b)
	var out []string
	for _, l := range strings.Split(a, "\n") {
		if ma[l] > mb[l] {
			out = append(out, "- generated: "+l)
		}
	}
	for _, l := range strings.Split(b, "\n") {
		if mb[l] > ma[l] {
			out = append(out, "+ describe:  "+l)
		}
	}
	if len(out) == 0 {
		return "(same lines, another order)"
	}
	return strings.Join(out, "\n")
}
