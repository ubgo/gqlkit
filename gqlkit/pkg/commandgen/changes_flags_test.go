package commandgen

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

type flagSet = map[string]commandspec.FlagSetting

// settingsSDL has a command that takes each runner flag, and arguments
// that have the names or short forms flags are renamed to.
const settingsSDL = `type W { id: ID! token: String } type Query {
  clash(output: String, force: Boolean): W
  drop(id: ID!): W
  list(first: Int, after: String): C!
  plain: Int
} type C { nodes: [W!]! pageInfo: P! } type P { hasNextPage: Boolean! endCursor: String }`

func settingsHook(m *Model) error {
	m.Secrets.Fields = []string{"W.token"}
	m.Field("drop").Confirm = &commandspec.Confirm{Match: "id"}
	m.Field("clash").Confirm = &commandspec.Confirm{}
	m.Field("clash").Arg("force").Short = "f"
	return m.Page(m.Field("list"), commandspec.PagingSpec{Style: commandspec.PagingRelay})
}

// settingsChanges are the changes when an app regenerates with other flag
// settings and nothing else.
func settingsChanges(t *testing.T, was, now Config, edit func(src string) string) []string {
	t.Helper()
	dir := t.TempDir()
	schema, out := filepath.Join(dir, "s.graphql"), filepath.Join(dir, "cmdlist")
	if err := os.WriteFile(schema, []byte(settingsSDL), 0o600); err != nil {
		t.Fatal(err)
	}
	var sum *Summary
	for i, cfg := range []Config{was, now} {
		cfg.Schema, cfg.Output = []string{schema}, out
		var err error
		if sum, err = Generate(cfg, Hook(named), Hook(settingsHook)); err != nil {
			t.Fatal(err)
		}
		if file := filepath.Join(out, "commands_gen.go"); i == 0 && edit != nil {
			src, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(edit(string(src))), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	var got []string
	for _, c := range sum.Changes {
		if c.Breaks {
			got = append(got, c.Text)
		} else {
			got = append(got, keeps+c.Text)
		}
	}
	return got
}

// TestChangesOfTheFlagSettings (blind test 7, I18): a runner flag renamed,
// switched off or on, given another short form or no longer Everywhere,
// and another clash prefix, are told by Changes: once for the app, and for
// a command where a clash makes it another there. It said "(none)" while
// every script that passed the flag was exit 2.
func TestChangesOfTheFlagSettings(t *testing.T) {
	t.Parallel()
	const app = "the runner's "
	for _, tc := range []struct {
		name     string
		was, now Config
		want     []string
	}{
		{"nothing", Config{}, Config{}, nil},
		{"the defaults spelled out", Config{}, Config{Flags: flagSet{commandspec.FlagYes: {Name: "yes", Short: "y"}}, ClashPrefix: commandspec.ClashPrefix}, nil},
		{"same settings", Config{Flags: flagSet{commandspec.FlagYes: {Name: "ok"}}}, Config{Flags: flagSet{commandspec.FlagYes: {Name: "ok"}}}, nil},
		{"off", Config{}, Config{Flags: flagSet{commandspec.FlagJSON: {Off: true}}}, []string{app + "--json removed"}},
		{"on", Config{Flags: flagSet{commandspec.FlagJSON: {Off: true}}}, Config{}, []string{keeps + app + "--json added"}},
		{"renamed", Config{}, Config{Flags: flagSet{commandspec.FlagJQ: {Name: "filter"}}}, []string{app + "--jq is now --filter"}},
		{"renamed beside an argument of that name", Config{}, Config{Flags: flagSet{commandspec.FlagYes: {Name: "force"}}}, []string{app + "--yes is now --force", "clash: --yes is now --cli-force"}},
		{"short", Config{}, Config{Flags: flagSet{commandspec.FlagOutput: {Short: "O"}}}, []string{app + "-o (--output) is now -O", "clash: -o (--cli-output) is now -O"}},
		{"short a command has", Config{}, Config{Flags: flagSet{commandspec.FlagOutput: {Short: "f"}}}, []string{app + "-o (--output) is now -f", "clash: -o (--cli-output) removed"}},
		{"clash prefix", Config{}, Config{ClashPrefix: "x-"}, []string{"clash: --cli-output is now --x-output"}},
		{"everywhere", Config{}, Config{Flags: flagSet{commandspec.FlagYes: {Everywhere: true}}}, []string{keeps + app + "--yes is taken by every command"}},
		{"no longer everywhere", Config{Flags: flagSet{commandspec.FlagYes: {Everywhere: true}}}, Config{}, []string{app + "--yes is no longer taken by every command, only where it does something"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := settingsChanges(t, tc.was, tc.now, nil)
			if !slices.Equal(got, tc.want) {
				t.Errorf("\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(tc.want, "\n  "))
			}
		})
	}
}

// TestChangesNameEveryRunnerFlag: every flag × renamed, off, another short
// form gives one line that names it and what it is now.
func TestChangesNameEveryRunnerFlag(t *testing.T) {
	t.Parallel()
	for _, key := range commandspec.GlobalFlagValues {
		for change, set := range map[string]commandspec.FlagSetting{"is now --zz": {Name: "zz"}, "removed": {Off: true}} {
			got := settingsChanges(t, Config{}, Config{Flags: flagSet{key: set}}, nil)
			want := fmt.Sprintf("the runner's --%s %s", key, change)
			n := 0
			for _, line := range got {
				if line == want {
					n++
				}
			}
			if n != 1 {
				t.Errorf("%s %s: %d lines %q in:\n  %s", key, change, n, want, strings.Join(got, "\n  "))
			}
		}
	}
}

// TestChangesOfAListWithoutItsSettings: a list generated before does not
// say which settings it was for, so none is told as changed.
func TestChangesOfAListWithoutItsSettings(t *testing.T) {
	t.Parallel()
	got := settingsChanges(t, Config{}, Config{Flags: flagSet{commandspec.FlagJSON: {Off: true}}, ClashPrefix: "x-"}, func(src string) string {
		var out []string
		for _, l := range strings.Split(src, "\n") {
			if !strings.Contains(l, "AppFlags:") {
				out = append(out, l)
			}
		}
		if len(out) == strings.Count(src, "\n")+1 {
			t.Error("the generated file has no AppFlags")
		}
		return strings.Join(out, "\n")
	})
	if got != nil {
		t.Errorf("told %q", got)
	}
}

// TestChangesNameTheAppsFlags: the other lines of Changes name a runner
// flag as the app mounts it.
func TestChangesNameTheAppsFlags(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	schema, out := filepath.Join(dir, "s.graphql"), filepath.Join(dir, "cmdlist")
	if err := os.WriteFile(schema, []byte(settingsSDL), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Schema: []string{schema}, Output: out, Flags: flagSet{commandspec.FlagYes: {Name: "sure"}, commandspec.FlagConfirm: {Name: "typed"}, commandspec.FlagAll: {Name: "every"}}}
	bare := Hook(func(m *Model) error {
		m.Paging.MaxItems = 50
		m.Secrets.Fields = []string{"W.token"}
		m.Field("clash").Arg("force").Short = "f"
		return nil
	})
	if _, err := Generate(cfg, Hook(named), bare); err != nil {
		t.Fatal(err)
	}
	sum, err := Generate(cfg, Hook(named), Hook(settingsHook))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range sum.Changes {
		got = append(got, c.Text)
	}
	text := strings.Join(got, "\n")
	for _, want := range []string{"needs --sure", "needs --typed with the value of", "without --every a run", "--every stops at"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
	for _, not := range []string{"--yes", "--confirm", "--all"} {
		if strings.Contains(text, not) {
			t.Errorf("names %s:\n%s", not, text)
		}
	}
}
