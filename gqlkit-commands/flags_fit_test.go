package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// fitSettings is the catalog's paging plus a secret output field, so
// every kind of command is in one list: paged, confirmed, with secret
// output, with a table, with a scalar answer, and with API arguments named
// like the runner's flags.
func fitSettings(m *commandgen.Model) error {
	m.App.Name = "acme"
	m.Secrets.Fields = []string{"Document.body"}
	return do(
		pageBy(m, "products", commandspec.PagingOverride{Style: commandspec.PagingRelay, Max: 250}),
		pageBy(m, "customers", commandspec.PagingOverride{Style: commandspec.PagingCursor}),
		name(m, "searchProducts", "product search"),
		name(m, "rateLimit", "quota get"),
		name(m, "exportProducts", "product export"),
		name(m, "renderDocument", "document render"),
		pos(m, "deleteProduct", "id"),
		confirm(m, "deleteProduct", "", ""),
		name(m, "approveRefund", "refund approve"),
		pos(m, "approveRefund", "id"),
		confirm(m, "approveRefund", "", ""),
	)
}

func fitEnv(t *testing.T) *env {
	t.Helper()
	return newEnv(t, listJSON(t, genFrom(t, []string{catalogSchema}, nil, hook(fitSettings)).Model.List))
}

// helpFlags is the long flag names a command's help lists under Flags.
func helpFlags(t *testing.T, e *env, cmd ...string) []string {
	t.Helper()
	r := e.run("", append(cmd, "--help")...)
	if r.code != 0 {
		t.Fatalf("%v --help: exit %d %s", cmd, r.code, r.stderr)
	}
	local, _, _ := strings.Cut(r.stdout, "Global Flags:")
	var out []string
	for _, line := range strings.Split(local, "\n") {
		for _, f := range strings.Fields(line) {
			if strings.HasPrefix(f, "--") {
				out = append(out, strings.TrimSuffix(f, ","))
				break
			}
		}
	}
	return out
}

// TestTranslationFlagsOnlyWhereTheyFit: --limit and --all only on paged
// commands, --yes only on commands that confirm, --show-secrets only where
// the answer has secret fields, --no-headers only where a table is
// possible (an object or list of objects), --select only where the answer
// has a selection. Regression: ping (a scalar) showed --no-headers, and a
// plain list showed --limit.
func TestTranslationFlagsOnlyWhereTheyFit(t *testing.T) {
	t.Parallel()
	e := fitEnv(t)
	runner := []string{"--all", "--limit", "--yes", "--show-secrets", "--no-headers", "--select", "--cli-yes", "--cli-output", "--cli-limit", "--cli-all"}
	for _, tc := range []struct {
		cmd  []string
		want []string // the runner flags it has (of the list above)
	}{
		{[]string{"product", "list"}, []string{"--all", "--limit", "--no-headers", "--select"}},
		{[]string{"customer", "list"}, []string{"--all", "--limit", "--no-headers", "--select"}},
		{[]string{"order", "list"}, []string{"--no-headers", "--select"}},
		{[]string{"tag", "list"}, nil},
		{[]string{"product", "delete"}, []string{"--yes"}},
		{[]string{"document", "render"}, []string{"--show-secrets", "--no-headers", "--select", "--cli-output"}},
		{[]string{"quota", "get"}, []string{"--no-headers", "--select"}},
		{[]string{"refund", "approve"}, []string{"--cli-yes"}},
		{[]string{"product", "export"}, []string{"--no-headers", "--select"}},
		{[]string{"product", "search"}, []string{"--no-headers", "--select"}},
	} {
		got := helpFlags(t, e, tc.cmd...)
		for _, f := range runner {
			has, want := contains(got, f), contains(tc.want, f)
			// An API argument may own the plain name (order list --limit).
			if has && !want && apiOwns(e, tc.cmd, f) {
				continue
			}
			if has != want {
				t.Errorf("%v: has %s = %v, want %v (flags %v)", tc.cmd, f, has, want, got)
			}
		}
		seen := map[string]bool{}
		for _, f := range got {
			if seen[f] {
				t.Errorf("%v: %s listed twice", tc.cmd, f)
			}
			seen[f] = true
		}
	}
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// apiOwns reports whether the command has an API argument with that flag.
func apiOwns(e *env, cmd []string, flag string) bool {
	l := decodeList(e.t, e.list)
	c := l.Command(strings.Join(cmd, " "))
	for _, a := range c.Args {
		if "--"+a.Flag == flag {
			return true
		}
	}
	return false
}

// TestTranslationFlagsRenamedOrOffPerKind: the app renames or turns off
// each fitting flag (Options.Flags) and the help of each kind of command
// follows; a new name an API argument already takes gets the clash prefix.
func TestTranslationFlagsRenamedOrOffPerKind(t *testing.T) {
	t.Parallel()
	e := fitEnv(t)
	e.flags = map[string]FlagName{
		commandspec.FlagLimit:       {Name: "first"}, // the API's --first on product list: --cli-first there
		commandspec.FlagAll:         {Name: "every"},
		commandspec.FlagYes:         {Name: "assume-yes"},
		commandspec.FlagShowSecrets: {Name: "reveal"},
		commandspec.FlagNoHeaders:   {Off: true},
	}
	for _, tc := range []struct {
		cmd       []string
		want, not []string
	}{
		{[]string{"product", "list"}, []string{"--every", "--first", "--cli-first"}, []string{"--all", "--limit", "--no-headers"}},
		{[]string{"customer", "list"}, []string{"--every", "--first"}, []string{"--all", "--limit", "--no-headers"}},
		{[]string{"product", "delete"}, []string{"--assume-yes"}, []string{"--yes"}},
		{[]string{"refund", "approve"}, []string{"--assume-yes", "--yes"}, []string{"--cli-yes"}},
		{[]string{"document", "render"}, []string{"--reveal", "--output", "--cli-output"}, []string{"--show-secrets", "--no-headers"}},
		{[]string{"quota", "get"}, []string{"--limit"}, []string{"--no-headers"}},
	} {
		got := helpFlags(t, e, tc.cmd...)
		for _, f := range tc.want {
			if !contains(got, f) {
				t.Errorf("%v lacks %s: %v", tc.cmd, f, got)
			}
		}
		for _, f := range tc.not {
			if contains(got, f) {
				t.Errorf("%v has %s: %v", tc.cmd, f, got)
			}
		}
	}
	// The renamed flags work: --every follows pages; --assume-yes confirms.
	e.fake.on("customers", `{"customers":[{"id":"c1","email":"a@example.com"}],"nextCursor":null}`)
	if r := e.run("", "customer", "list", "--every", "-o", "json"); r.code != 0 || !strings.Contains(r.stdout, "c1") {
		t.Fatalf("--every: exit %d %q %s", r.code, r.stdout, r.stderr)
	}
	e.fake.on("deleteProduct", `true`)
	if r := e.run("", "product", "delete", "p1", "--assume-yes"); r.code != 0 {
		t.Fatalf("--assume-yes: exit %d %s", r.code, r.stderr)
	}
}

// TestHelpGoldenPerKind pins the whole help of a command of each kind.
func TestHelpGoldenPerKind(t *testing.T) {
	t.Parallel()
	e := fitEnv(t)
	for _, cmd := range [][]string{
		{"product", "list"}, {"tag", "list"}, {"product", "delete"}, {"document", "render"},
		{"quota", "get"}, {"refund", "approve"}, {"product", "search"},
	} {
		r := e.run("", append(cmd, "--help")...)
		golden := filepath.Join("testdata", "help", strings.Join(cmd, "_")+".txt")
		if *update {
			if err := os.MkdirAll(filepath.Dir(golden), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(golden, []byte(r.stdout), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(golden)
		if err != nil {
			t.Fatalf("%v (run with -update)", err)
		}
		if string(want) != r.stdout {
			t.Errorf("%s differs (run with -update and review the diff):\n%s", golden, r.stdout)
		}
	}
}

// TestDescribeListsClashFlags: describe --json lists a command's
// translation flags that took the clash name (--cli-output where the API
// argument owns --output), each with the runner flag it stands for, and
// no other command gets them. Regression: describe left them out, so an
// agent could not find --cli-yes on refund approve.
func TestDescribeListsClashFlags(t *testing.T) {
	t.Parallel()
	e := fitEnv(t)
	for _, tc := range []struct {
		cmd  string
		want map[string]string // clash flag -> runner flag
	}{
		{"document render", map[string]string{"cli-output": "output"}},
		{"refund approve", map[string]string{"cli-yes": "yes"}},
		{"product list", map[string]string{}},
	} {
		r := e.run("", append([]string{"describe", "--json"}, strings.Fields(tc.cmd)...)...)
		if r.code != 0 {
			t.Fatalf("describe %s: exit %d %s", tc.cmd, r.code, r.stderr)
		}
		var d struct {
			Command struct {
				Flags []struct {
					Flag, Runner, Doc string
				} `json:"flags"`
			} `json:"command"`
		}
		if err := json.Unmarshal([]byte(r.stdout), &d); err != nil {
			t.Fatalf("describe %s: %v", tc.cmd, err)
		}
		got := map[string]string{}
		for _, f := range d.Command.Flags {
			if f.Runner != "" {
				if f.Doc == "" {
					t.Errorf("%s: %s has no doc", tc.cmd, f.Flag)
				}
				got[f.Flag] = f.Runner
			}
		}
		if len(got) != len(tc.want) {
			t.Errorf("%s: clash flags %v, want %v", tc.cmd, got, tc.want)
		}
		for k, v := range tc.want {
			if got[k] != v {
				t.Errorf("%s: %s stands for %q, want %q", tc.cmd, k, got[k], v)
			}
		}
	}
}
