package commandspec

import (
	"strings"
	"testing"
)

// --no-headers goes only where a table can print. The runner checked the
// formats itself while llms.txt used RunnerAdds alone, so llms.txt could
// name a --cli-no-headers the command did not have.
func TestRunnerAddsNoHeadersOnlyWithATable(t *testing.T) {
	l := &List{}
	rows := func(formats ...string) *Command {
		c := &Command{Name: "order list", Kind: KindQuery, Field: "orders", SelectPlaceholder: "...", Output: &CommandOutput{}}
		c.Output.Formats = formats
		return c
	}
	if !RunnerAdds(l, rows(), FlagNoHeaders) {
		t.Error("a command with rows and the default formats gets --no-headers")
	}
	if RunnerAdds(l, rows(FormatJSON), FlagNoHeaders) {
		t.Error("a JSON-only command must not get --no-headers")
	}
	scalar := &Command{Name: "ping", Kind: KindQuery, Field: "ping"}
	if RunnerAdds(l, scalar, FlagNoHeaders) {
		t.Error("a scalar answer must not get --no-headers")
	}
	custom := &Command{Name: "order stats", Kind: KindCustom}
	if !RunnerAdds(l, custom, FlagNoHeaders) {
		t.Error("a custom command gets every flag but --select")
	}
	if RunnerAdds(l, &Command{Name: "x", Kind: KindCustom, NoFlags: []string{FlagNoHeaders}}, FlagNoHeaders) {
		t.Error("NoFlags turns a flag off")
	}
}

// TestLlmsWithoutAFlag (regression): with a translation flag turned off,
// llms.txt told the reader to pass "--".
func TestLlmsWithoutAFlag(t *testing.T) {
	t.Parallel()
	l := &List{App: App{Name: "acme"}, Commands: []*Command{{
		Name: "todo drop", Kind: KindMutation, Field: "dropTodo", Document: "x", SelectPlaceholder: "{id}",
		Confirm: &Confirm{}, Paging: &PagingSpec{Style: PagingOffset, Items: "."},
	}}}
	FillList(l)
	everyFlag := map[string]FlagSetting{}
	for _, f := range GlobalFlagValues {
		one := map[string]FlagSetting{f: {Off: true}}
		everyFlag[f] = FlagSetting{Off: true}
		if page := LlmsWith(l, LlmsOptions{Flags: one}); strings.Contains(page, "--"+f) || strings.Contains(page, "-- ") {
			t.Errorf("--%s is off and still in the page, or has no name:\n%s", f, page)
		}
	}
	page := LlmsWith(l, LlmsOptions{Flags: everyFlag})
	for _, want := range []string{"terminal: pass secrets through", "- Piped: compact JSON of the answer.\n", "without a terminal it ends with exit 10"} {
		if !strings.Contains(page, want) {
			t.Errorf("no %q in\n%s", want, page)
		}
	}
	if strings.Contains(page, "Paged:") {
		t.Errorf("no paging flag is left, and the page describes one:\n%s", page)
	}
}

func TestUsage(t *testing.T) {
	t.Parallel()
	id, rest := &Arg{Name: "id", Positional: 1}, &Arg{Name: "tags", Positional: 2, List: true, Variadic: true}
	for want, c := range map[string]*Command{
		"x":                      {Args: []*Arg{{Name: "title", Flag: "title"}}},
		"x ID TAGS...":           {Args: []*Arg{id, rest}},
		"x PROJECT [-- ARGS...]": {Custom: &CustomSpec{Positional: []string{"PROJECT"}, Passthrough: true}},
	} {
		if got := Usage("x", c); got != want {
			t.Errorf("Usage = %q, want %q", got, want)
		}
	}
	l := &List{Flags: Flags{FileRef: Ptr("%")}}
	if got := strings.Join(ArgNotes(l, &Arg{Kind: ArgJSON, Required: true}), "; "); got != "required; JSON, %file or -" {
		t.Errorf("notes follow Flags.FileRef: %q", got)
	}
	l.Flags.FileRef = Ptr("")
	if got := strings.Join(ArgNotes(l, &Arg{Kind: ArgJSON}), "; "); got != "JSON, or - for stdin" {
		t.Errorf("notes without FileRef: %q", got)
	}
}

// FlagSetting.Everywhere puts --yes on every command but one whose NoFlags
// drops it, only for --yes, and the doc says so; RunnerAdds keeps the
// default.
func TestRunnerAddsWithEverywhere(t *testing.T) {
	l := &List{}
	on := map[string]FlagSetting{FlagYes: {Everywhere: true}}
	for _, tc := range []struct {
		name      string
		c         *Command
		def, with bool
	}{
		{"query", &Command{Name: "q", Kind: KindQuery}, false, true},
		{"mutation", &Command{Name: "m", Kind: KindMutation}, false, true},
		{"confirms", &Command{Name: "c", Kind: KindMutation, Confirm: &Confirm{}}, true, true},
		{"custom", &Command{Name: "x", Kind: KindCustom}, true, true},
		{"NoFlags", &Command{Name: "n", Kind: KindMutation, Confirm: &Confirm{}, NoFlags: []string{FlagYes}}, false, false},
	} {
		if got := RunnerAdds(l, tc.c, FlagYes); got != tc.def {
			t.Errorf("%s: RunnerAdds %v, want %v", tc.name, got, tc.def)
		}
		if got := RunnerAddsWith(l, tc.c, FlagYes, on); got != tc.with {
			t.Errorf("%s: RunnerAddsWith %v, want %v", tc.name, got, tc.with)
		}
		if RunnerAddsWith(l, tc.c, FlagAll, map[string]FlagSetting{FlagAll: {Everywhere: true}}) {
			t.Errorf("%s: Everywhere put --all on a command that is not paged", tc.name)
		}
	}
	for _, f := range TranslationFlags(on) {
		if f[0] == "-y, --yes" && f[1] != everywhereDocs[FlagYes] {
			t.Errorf("--yes doc %q", f[1])
		}
	}
	for set, ok := range map[*map[string]FlagSetting]bool{
		&on:                                      true,
		{FlagLimit: {Everywhere: true}}:          false,
		{FlagYes: {Everywhere: true, Off: true}}: false,
		{"force": {}}:                            false,
	} {
		if err := CheckFlagSettings(*set); (err == nil) != ok {
			t.Errorf("CheckFlagSettings(%v): %v", *set, err)
		}
	}
}

// TestShowSecretsNeedsSecretFields (G9): a custom command (api graphql is
// one) gets --show-secrets only when the list declares secret fields, and
// the app's flag list names it only then.
func TestShowSecretsNeedsSecretFields(t *testing.T) {
	custom := &Command{Name: "peek", Kind: KindCustom, Custom: &CustomSpec{Mode: ModeAdd}}
	listed := func(l *List) bool {
		for _, f := range ListTranslationFlags(l, nil) {
			if f.Key == FlagShowSecrets {
				return true
			}
		}
		return false
	}
	none := &List{}
	if RunnerAdds(none, custom, FlagShowSecrets) || listed(none) {
		t.Error("no secret fields: --show-secrets is mounted or listed")
	}
	some := &List{Secrets: Secrets{Fields: []string{"Vault.value"}}}
	if !RunnerAdds(some, custom, FlagShowSecrets) || !listed(some) {
		t.Error("secret fields declared: a custom command lacks --show-secrets")
	}
}
