package commandspec

import (
	"strings"
	"testing"
)

// --no-headers goes only where a table can print. The runner checked the
// formats itself while llms.txt used the scope rule alone, so llms.txt could
// name a --cli-no-headers the command did not have.
func TestMountFlagsNoHeadersOnlyWithATable(t *testing.T) {
	l := &List{}
	rows := func(formats ...string) *Command {
		c := &Command{Name: "order list", Kind: KindQuery, Field: "orders", SelectPlaceholder: "...", Output: &CommandOutput{}}
		c.Output.Formats = formats
		return c
	}
	if !takes(l, rows(), FlagNoHeaders, nil) {
		t.Error("a command with rows and the default formats gets --no-headers")
	}
	if takes(l, rows(FormatJSON), FlagNoHeaders, nil) {
		t.Error("a JSON-only command must not get --no-headers")
	}
	scalar := &Command{Name: "ping", Kind: KindQuery, Field: "ping"}
	if takes(l, scalar, FlagNoHeaders, nil) {
		t.Error("a scalar answer must not get --no-headers")
	}
	custom := &Command{Name: "order stats", Kind: KindCustom}
	if !takes(l, custom, FlagNoHeaders, nil) {
		t.Error("a custom command gets every flag but --select")
	}
	if takes(l, &Command{Name: "x", Kind: KindCustom, NoFlags: []string{FlagNoHeaders}}, FlagNoHeaders, nil) {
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
	for _, want := range []string{"with JSON output: pass secrets through", "- Piped: compact JSON of the answer.\n", "without a terminal it ends with exit 10"} {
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
	if got := strings.Join(ArgNotes(FactsOf(l, nil), &Arg{Kind: ArgJSON, Required: true}), "; "); got != "required; JSON, %file or -" {
		t.Errorf("notes follow Flags.FileRef: %q", got)
	}
	l.Flags.FileRef = Ptr("")
	if got := strings.Join(ArgNotes(FactsOf(l, nil), &Arg{Kind: ArgJSON}), "; "); got != "JSON, or - for stdin" {
		t.Errorf("notes without FileRef: %q", got)
	}
}

// FlagSetting.Everywhere puts --yes on every command but one whose NoFlags
// drops it, only for --yes, and the doc says so; the defaults keep it
// where it confirms.
func TestMountFlagsWithEverywhere(t *testing.T) {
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
		if got := takes(l, tc.c, FlagYes, nil); got != tc.def {
			t.Errorf("%s: default settings %v, want %v", tc.name, got, tc.def)
		}
		if got := takes(l, tc.c, FlagYes, on); got != tc.with {
			t.Errorf("%s: Everywhere %v, want %v", tc.name, got, tc.with)
		}
		if takes(l, tc.c, FlagAll, map[string]FlagSetting{FlagAll: {Everywhere: true}}) {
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

// A flag setting that cannot be mounted as written is refused, not mounted
// some other way: a rename onto another translation flag's name made
// --dry-run the --json flag (so --dry-run sent requests), two flags one
// short form, a short of two letters (pflag panics at start-up) and a name
// written with its dashes ("----q" in help). Defaults count: a rename onto
// a default name or short form clashes with that flag unless it is off.
func TestCheckFlagSettingsRefusesBrokenNamesAndShorts(t *testing.T) {
	for _, tc := range []struct {
		name string
		set  map[string]FlagSetting
		want string
	}{
		{"name onto a default name", map[string]FlagSetting{FlagJSON: {Name: "dry-run"}}, `Options.Flags["json"] and Options.Flags["dry-run"] both take the flag --dry-run`},
		{"two renames one name", map[string]FlagSetting{FlagJSON: {Name: "fmt"}, FlagOutput: {Name: "fmt"}}, `both take the flag --fmt`},
		{"short onto a default short", map[string]FlagSetting{FlagLimit: {Short: "o"}}, `Options.Flags["output"] and Options.Flags["limit"] both take the short flag -o`},
		{"two shorts", map[string]FlagSetting{FlagJQ: {Short: "q"}, FlagSelect: {Short: "q"}}, `both take the short flag -q`},
		{"long short", map[string]FlagSetting{FlagJQ: {Short: "qq"}}, `Options.Flags["jq"].Short "qq" must be one ASCII letter or digit`},
		{"non-ASCII short", map[string]FlagSetting{FlagJQ: {Short: "é"}}, `must be one ASCII letter or digit`},
		{"dash short", map[string]FlagSetting{FlagJQ: {Short: "-"}}, `must be one ASCII letter or digit`},
		{"name with dashes", map[string]FlagSetting{FlagJQ: {Name: "--q"}}, `Options.Flags["jq"].Name "--q" is not a flag name`},
		{"name with a blank", map[string]FlagSetting{FlagJQ: {Name: "j q"}}, `is not a flag name`},
		{"help", map[string]FlagSetting{FlagJQ: {Name: "help"}}, `cobra's help and Options.Flags["jq"] both take the flag --help`},
		{"short h", map[string]FlagSetting{FlagJQ: {Short: "h"}}, `cobra's help and Options.Flags["jq"] both take the short flag -h`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckFlagSettings(tc.set)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("CheckFlagSettings: %v, want %q", err, tc.want)
			}
		})
	}
	for _, ok := range []map[string]FlagSetting{
		nil,
		{FlagOutput: {Off: true}, FlagLimit: {Short: "o"}},
		{FlagJSON: {Off: true}, FlagJQ: {Name: "json"}},
		{FlagOutput: {Name: "format", Short: "f"}, FlagYes: {Short: "Y", Everywhere: true}},
		{FlagJQ: {Short: "7"}},
	} {
		if err := CheckFlagSettings(ok); err != nil {
			t.Errorf("CheckFlagSettings(%v): %v, want nil", ok, err)
		}
	}
}

// A command's section in llms.txt says its first sentence once: the
// generator takes the summary from the doc's first sentence, and the page
// printed the summary and then the doc that starts with it.
func TestLlmsSaysTheSummaryOnce(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, summary, doc string
		times              int // "List widgets" in the page
		want               string
	}{
		{"doc starts with it", "List widgets.", "List widgets. Newest first,\nfifty a page.", 1, "List widgets. Newest first,\nfifty a page.\n\n"},
		{"summary without a period", "List widgets", "List widgets. Newest first.", 1, "List widgets. Newest first.\n\n"},
		{"wrapped doc", "List widgets of a project.", "List widgets of\na project. Newest first.", 1, "List widgets of\na project. Newest first.\n\n"},
		{"same text", "List widgets.", "List widgets.", 1, "List widgets.\n\n"},
		{"doc goes on in the sentence", "List widgets", "List widgets of a project.", 2, "List widgets\n\nList widgets of a project.\n\n"},
		{"another doc", "List widgets.", "Newest first.", 1, "List widgets.\n\nNewest first.\n\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			l := &List{App: App{Name: "acme"}, Commands: []*Command{{
				Name: "widget list", Kind: KindQuery, Field: "widgets", Document: "x", Summary: tc.summary, Doc: tc.doc,
			}}}
			FillList(l)
			page := LlmsWith(l, LlmsOptions{})
			if !strings.Contains(page, tc.want) {
				t.Errorf("no %q in the page:\n%s", tc.want, page)
			}
			if n := strings.Count(page, "List widgets"); n != tc.times {
				t.Errorf("\"List widgets\" is said %d times, want %d:\n%s", n, tc.times, page)
			}
		})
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
	if takes(none, custom, FlagShowSecrets, nil) || listed(none) {
		t.Error("no secret fields: --show-secrets is mounted or listed")
	}
	some := &List{Secrets: Secrets{Fields: []string{"Vault.value"}}}
	if !takes(some, custom, FlagShowSecrets, nil) || !listed(some) {
		t.Error("secret fields declared: a custom command lacks --show-secrets")
	}
}

// takes reports whether MountFlags mounts flag on c.
func takes(l *List, c *Command, flag string, set map[string]FlagSetting) bool {
	_, ok := MountFlags(MountInput{List: l, Command: c, Flags: set}).Get(flag)
	return ok
}
