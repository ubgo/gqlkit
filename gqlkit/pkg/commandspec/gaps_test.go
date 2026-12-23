package commandspec

import (
	"strings"
	"testing"
)

// The build-time page under a flag set Everywhere points to describe
// --llms only when the list keeps describe on; with describe off it says
// the app's own commands may take the flag otherwise and names no command
// that does not exist.
func TestBuildTimeNoteFollowsDescribe(t *testing.T) {
	t.Parallel()
	set := map[string]FlagSetting{FlagYes: {Everywhere: true}}
	for _, describe := range []bool{true, false} {
		l := &List{App: App{Name: "acme"}, Commands: []*Command{{Name: "ping", Kind: KindQuery}}}
		FillList(l)
		l.Agents.Describe = Ptr(describe)
		page := LlmsWith(l, LlmsOptions{Flags: set, BuildTime: true, Gaps: ListFlagGaps(l, set, "")})
		if got := strings.Contains(page, "acme describe --llms"); got != describe {
			t.Errorf("describe %v: page names describe --llms: %v\n%s", describe, got, page)
		}
		if !strings.Contains(page, "the app's own commands are not known when this page is generated") {
			t.Errorf("describe %v: no build-time note", describe)
		}
	}
}

// ListFlagGaps lists, sorted by command, every visible list command that
// takes a flag otherwise: the clash prefix next to an API argument (the
// short kept where free), the long form only where the short is taken, ""
// where NoFlags drops it; a hidden command is left out.
func TestListFlagGaps(t *testing.T) {
	t.Parallel()
	l := &List{App: App{Name: "acme"}, Commands: []*Command{
		{Name: "z-last", Kind: KindMutation, Confirm: &Confirm{Message: "?"}, NoFlags: []string{FlagYes}},
		{Name: "approve", Kind: KindMutation, Confirm: &Confirm{Message: "?"}, Args: []*Arg{{Name: "yes", Flag: "yes", Kind: ArgBool}}},
		{Name: "tag", Kind: KindMutation, Confirm: &Confirm{Message: "?"}, Args: []*Arg{{Name: "year", Flag: "year", Short: "y", Kind: ArgInt}}},
		{Name: "secret", Kind: KindMutation, Hidden: true, Confirm: &Confirm{Message: "?"}, Args: []*Arg{{Name: "yes", Flag: "yes", Kind: ArgBool}}},
	}}
	FillList(l)
	got := ListFlagGaps(l, map[string]FlagSetting{FlagYes: {Everywhere: true}}, "x-")[FlagYes]
	want := []FlagGap{{Command: "acme approve", Flag: "-y, --x-yes"}, {Command: "acme tag", Flag: "--yes"}, {Command: "acme z-last"}}
	if len(got) != len(want) {
		t.Fatalf("gaps %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("gap %d = %v, want %v", i, got[i], want[i])
		}
	}
}
