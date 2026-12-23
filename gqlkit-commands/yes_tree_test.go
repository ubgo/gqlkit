package commands

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// treeList is everywhereList plus a group that is not a command itself
// (catalog: its only command is catalog sync, no list).
func treeList(t *testing.T) []byte {
	return genList(t, everywhereSDL, commandgen.Hook(func(m *commandgen.Model) error {
		if err := m.Page(m.Field("items"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "first", Cursor: "after", Next: ".next", Items: ".items"}); err != nil {
			return err
		}
		m.Field("removeItem").Confirm = &commandspec.Confirm{Message: "Remove {id}?"}
		m.Field("tagItem").Arg("year").Short = "y"
		m.Field("touchItem").NoFlags = []string{commandspec.FlagYes}
		m.Add(&commandspec.Command{Name: "item stats", Kind: commandspec.KindCustom, Summary: "Count items", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		m.Add(&commandspec.Command{Name: "catalog sync", Kind: commandspec.KindCustom, Summary: "Sync the catalog", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		return nil
	}))
}

// treeRoot is an app root with the app's own commands added before Mount:
// login (from appRoot), logout, version, a group of its own (key add), one
// whose own flag takes -y (yolo) and one with its own --yes (own-yes).
func treeRoot() *cobra.Command {
	root := appRoot()
	noop := func(*cobra.Command, []string) error { return nil }
	root.AddCommand(&cobra.Command{Use: "logout", Short: "Sign out", RunE: noop})
	root.AddCommand(&cobra.Command{Use: "version", Short: "Print the version", RunE: noop})
	key := &cobra.Command{Use: "key", Short: "API keys"}
	key.AddCommand(&cobra.Command{Use: "add", Short: "Add a key", RunE: noop})
	root.AddCommand(key)
	yolo := &cobra.Command{Use: "yolo", Short: "Its -y is its own", RunE: noop}
	yolo.Flags().BoolP("yearly", "y", false, "the command's own -y")
	root.AddCommand(yolo)
	own := &cobra.Command{Use: "own-yes", Short: "Its --yes is its own", RunE: noop}
	own.Flags().Bool("yes", false, "the command's own --yes")
	root.AddCommand(own)
	return root
}

// mountTree mounts treeList on a fresh treeRoot.
func mountTree(t *testing.T, list []byte, flags map[string]FlagName, out *bytes.Buffer) *App {
	t.Helper()
	a, err := mountEverywhere(t, treeRoot(), list, flags, out)
	if err != nil {
		t.Fatal(err)
	}
	a.Handle("catalog sync", func(*Ctx) error { return nil })
	return a
}

// With Everywhere, -y reaches what the runner did not generate: the app's
// own commands, groups that are no command themselves, describe (all three
// forms) and the bare root. v0.1.1 refused each with exit 2 ("unknown
// shorthand flag: y").
func TestYesEverywhereReachesTheWholeTree(t *testing.T) {
	t.Parallel()
	list := treeList(t)
	on := map[string]FlagName{commandspec.FlagYes: {Everywhere: true}}
	for _, args := range [][]string{
		{"login", "-y"}, {"logout", "-y"}, {"version", "--yes"}, {"key", "add", "-y"}, {"key", "-y"},
		{"catalog", "-y"}, {"api", "-y"}, {"describe", "-y"}, {"describe", "--llms", "-y"}, {"describe", "--json", "-y"},
		{"-y"}, {"help", "-y"}, {"completion", "bash", "-y"},
	} {
		var out bytes.Buffer
		if code := mountTree(t, list, on, &out).Run(args); code != 0 {
			t.Errorf("%v: exit %d, want 0: %s", args, code, out.String())
		}
	}
	// The app's own -y and --yes are left alone: -y is still its own flag.
	var out bytes.Buffer
	a := mountTree(t, list, on, &out)
	yolo, _, _ := a.Root().Find([]string{"yolo"})
	if f := yolo.Flags().ShorthandLookup("y"); f == nil || f.Name != "yearly" || yolo.Flags().Lookup("yes") != nil {
		t.Errorf("yolo: the runner touched the command's own -y")
	}
	own, _, _ := a.Root().Find([]string{"own-yes"})
	if f := own.Flags().Lookup("yes"); f == nil || f.Usage != "the command's own --yes" || own.Flags().ShorthandLookup("y") != nil {
		t.Errorf("own-yes: the runner touched the command's own --yes")
	}
	// A command added after Mount gets it at Run.
	a = mountTree(t, list, on, &out)
	a.Root().AddCommand(&cobra.Command{Use: "late", RunE: func(*cobra.Command, []string) error { return nil }})
	if code := a.Run([]string{"late", "-y"}); code != 0 {
		t.Errorf("late -y: exit %d", code)
	}
	// Without Everywhere nothing is added: -y on the app's own command
	// and on describe is still refused.
	for _, args := range [][]string{{"login", "-y"}, {"describe", "-y"}, {"-y"}} {
		if code := mountTree(t, list, nil, &out).Run(args); code != commandspec.ExitUsage {
			t.Errorf("without Everywhere %v: exit %d, want %d", args, code, commandspec.ExitUsage)
		}
	}
}

// runnerUsage are the help texts the runner gives its translation flags,
// so a test can find them on a command by what help prints, apart from
// the app's own flags.
var runnerUsage = map[string]string{
	commandspec.FlagOutput: "output format: ", commandspec.FlagJSON: "compact JSON (same as -o json)",
	commandspec.FlagJQ: "jq expression over the answer", commandspec.FlagSelect: "GraphQL selection that replaces the default",
	commandspec.FlagAll: "follow every page", commandspec.FlagLimit: "stop after N items",
	commandspec.FlagYes: "answer yes to confirmations", commandspec.FlagDryRun: "print the request and send nothing",
	commandspec.FlagShowSecrets: "print secret fields unmasked", commandspec.FlagNoHeaders: "tables without a header row",
}

// actualFlag is the runner flag key as cobra has it on cc ("-y, --yes"),
// "" when cc has none: read from the command's flags, not from the runner.
func actualFlag(cc *cobra.Command, key string) string {
	got := ""
	cc.Flags().VisitAll(func(f *pflag.Flag) {
		if strings.HasPrefix(f.Usage, runnerUsage[key]) && (key != commandspec.FlagOutput || f.Usage != "output format (same as -o)") {
			got = commandspec.ShowFlag(f.Name, f.Shorthand)
		}
	})
	return got
}

// claims are what describe says of each flag: the flag list's form, and
// the commands listed apart under it.
type claims struct {
	shown map[string]string            // key -> "-y, --yes"
	gaps  map[string]map[string]string // key -> command path -> flag ("" none)
}

// describeClaims reads the flags list of describe --json.
func describeClaims(t *testing.T, raw string, keyOf map[string]string) claims {
	t.Helper()
	var d struct {
		Flags []struct {
			Flag   string                `json:"flag"`
			Except []commandspec.FlagGap `json:"except"`
		} `json:"flags"`
	}
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		t.Fatalf("describe --json: %v\n%s", err, raw)
	}
	c := claims{shown: map[string]string{}, gaps: map[string]map[string]string{}}
	for _, f := range d.Flags {
		key := keyOf[longName(f.Flag)]
		c.shown[key] = f.Flag
		c.gaps[key] = map[string]string{}
		for _, g := range f.Except {
			c.gaps[key][g.Command] = g.Flag
		}
	}
	return c
}

// llmsClaims reads the flags section of llms.txt the same way.
func llmsClaims(t *testing.T, page string, keyOf map[string]string) claims {
	t.Helper()
	start := strings.Index(page, "## Flags of every generated command")
	end := strings.Index(page[start+1:], "\n## ")
	c := claims{shown: map[string]string{}, gaps: map[string]map[string]string{}}
	key := ""
	for _, line := range strings.Split(page[start:start+1+end], "\n") {
		switch {
		case strings.HasPrefix(line, "- `"):
			shown := line[3 : strings.Index(line[3:], "`")+3]
			key = keyOf[longName(shown)]
			c.shown[key], c.gaps[key] = shown, map[string]string{}
		case strings.HasPrefix(line, "  - not on `"):
			c.gaps[key][strings.TrimSuffix(strings.TrimPrefix(line, "  - not on `"), "`")] = ""
		case strings.HasPrefix(line, "  - `"):
			cmd, flag, ok := strings.Cut(strings.TrimPrefix(line, "  - `"), "` takes it as `")
			if !ok {
				t.Fatalf("llms.txt: unread line %q", line)
			}
			c.gaps[key][cmd] = strings.TrimSuffix(flag, "`")
		}
	}
	return c
}

// longName is the long name of "-y, --yes" or "--yes".
func longName(shown string) string { return shown[strings.LastIndex(shown, "--")+2:] }

// Every runner flag that claims a scope, checked over the whole mounted
// tree: the root, groups, describe, api, help, completion, the app's own
// commands and every generated one. For each command what describe --json
// and describe --llms claim must be what cobra has on it, and each claimed
// form must parse when run. Each command's runnerFlags in describe --json
// COMMAND must be exactly the runner flags cobra has on it. It never asks
// the runner which commands should have a flag: the flags are read from
// cobra, the claims from the output.
func TestScopeClaimsMatchTheWholeTree(t *testing.T) {
	t.Parallel()
	list := treeList(t)
	for _, tc := range []struct {
		name  string
		flags map[string]FlagName
	}{
		{"defaults", nil},
		{"yes everywhere", map[string]FlagName{commandspec.FlagYes: {Everywhere: true}}},
		{"yes everywhere renamed", map[string]FlagName{commandspec.FlagYes: {Name: "force", Short: "f", Everywhere: true}}},
		{"yes everywhere, json off, dry-run -n", map[string]FlagName{commandspec.FlagYes: {Everywhere: true}, commandspec.FlagJSON: {Off: true}, commandspec.FlagDryRun: {Short: "n"}}},
		{"yes off", map[string]FlagName{commandspec.FlagYes: {Off: true}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			keyOf := map[string]string{}
			for _, key := range commandspec.GlobalFlagValues {
				if name, _, on := commandspec.FlagFor(tc.flags, key); on {
					keyOf[name] = key
				}
			}
			var out bytes.Buffer
			a := mountTree(t, list, tc.flags, &out)
			if code := a.Run([]string{"describe", "--json"}); code != 0 {
				t.Fatalf("describe --json: exit %d: %s", code, out.String())
			}
			fromJSON := describeClaims(t, out.String(), keyOf)
			var page bytes.Buffer
			if code := mountTree(t, list, tc.flags, &page).Run([]string{"describe", "--llms"}); code != 0 {
				t.Fatalf("describe --llms: exit %d", code)
			}
			fromLlms := llmsClaims(t, page.String(), keyOf)
			if fmt.Sprint(fromJSON) != fmt.Sprint(fromLlms) {
				t.Errorf("describe --json and --llms disagree:\njson %v\nllms %v", fromJSON, fromLlms)
			}
			generated := map[string]bool{}
			for _, c := range a.list.Commands {
				generated[a.list.App.Name+" "+c.Name] = true
			}
			everywhere := map[string]bool{}
			for k, s := range tc.flags {
				everywhere[k] = s.Everywhere
			}
			checked := 0
			walkCommands(a.Root(), func(cc *cobra.Command) {
				if hiddenPath(cc) {
					return
				}
				path := cc.CommandPath()
				if cc != a.Root() {
					// describe --json COMMAND lists the runner flags the
					// command takes; each must be what cobra has, and
					// cobra must have no other.
					d, code, out := describeOneJSON(t, list, tc.flags, strings.Fields(strings.TrimPrefix(path, a.Root().Name()))...)
					if code != 0 {
						t.Errorf("describe --json %s: exit %d: %s", path, code, out)
					}
					listed := map[string]string{}
					for _, f := range d.RunnerFlags {
						listed[f.Key] = commandspec.ShowFlag(f.Flag, f.Short)
					}
					for key := range runnerUsage {
						if got := actualFlag(cc, key); got != listed[key] {
							t.Errorf("%s: runnerFlags lists %s as %q, cobra has %q", path, key, listed[key], got)
						}
						checked++
					}
				}
				for key, shown := range fromJSON.shown {
					claimed, inScope := shown, everywhere[key]
					if !inScope && generated[path] {
						c := a.inv.findCommand(strings.TrimPrefix(path, a.list.App.Name+" "))
						// The flag list's own words say where each flag
						// is; what fits a list command is the spec rule.
						inScope = commandspec.RunnerAddsWith(a.list, c, key, tc.flags)
					}
					if !inScope {
						if everywhere[key] {
							t.Errorf("%s: %s is claimed everywhere but not checked", path, key)
						}
						continue
					}
					if g, ok := fromJSON.gaps[key][path]; ok {
						claimed = g
					}
					if got := actualFlag(cc, key); got != claimed {
						t.Errorf("%s: %s claimed as %q, cobra has %q", path, key, claimed, got)
						continue
					}
					checked++
					if claimed == "" {
						continue
					}
					for _, form := range strings.Split(claimed, ", ") {
						arg := form
						if f := cc.Flags().Lookup(longName(claimed)); f != nil && f.Value.Type() != "bool" {
							arg += "=1"
						}
						args := append(strings.Fields(strings.TrimPrefix(path, a.Root().Name())), arg, "--help")
						var o bytes.Buffer
						if code := mountTree(t, list, tc.flags, &o).Run(args); code != 0 {
							t.Errorf("%v: exit %d, want 0: %s", args, code, o.String())
						}
					}
				}
			})
			if checked == 0 {
				t.Fatal("no claim was checked")
			}
			// With Everywhere off, nothing outside the generated commands
			// and their groups takes the runner's --yes.
			if !everywhere[commandspec.FlagYes] {
				for _, p := range [][]string{{}, {"login"}, {"describe"}, {"key", "add"}, {"catalog"}, {"api"}} {
					cc, _, _ := a.Root().Find(p)
					if got := actualFlag(cc, commandspec.FlagYes); got != "" {
						t.Errorf("%v: %s without Everywhere", p, got)
					}
				}
			}
		})
	}
}

// The commands describe lists apart under --yes with Everywhere: the one
// whose NoFlags drops it, the one whose argument takes -y, the one whose
// argument is yes, and the app's own commands that have -y or --yes.
func TestYesEverywhereGaps(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	a := mountTree(t, treeList(t), map[string]FlagName{commandspec.FlagYes: {Everywhere: true}}, &out)
	if code := a.Run([]string{"describe", "--llms"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	page := out.String()
	for _, want := range []string{
		"  - not on `acme touch-item`", "  - `acme tag-item` takes it as `--yes`", "  - `acme approve-item` takes it as `-y, --cli-yes`",
		"  - not on `acme yolo`", "  - not on `acme own-yes`",
		"every command takes it but those listed under it below",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("llms.txt has no %q", want)
		}
	}
	for _, not := range []string{"`acme login`", "`acme describe`", "`acme catalog`"} {
		if strings.Contains(page, "not on "+not) {
			t.Errorf("llms.txt lists %s apart", not)
		}
	}
	if slices.Contains(strings.Split(page, "\n"), "  - not on `acme`") {
		t.Error("llms.txt lists the root apart")
	}
}
