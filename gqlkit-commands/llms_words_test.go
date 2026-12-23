package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// usageWords are the words a command's llms.txt heading names after its
// command path: the upper-case positional words (ID, COLOR, IDS...) and
// the tails ([ARGS...], [-- ARGS...]), each as its line names it.
func usageWords(heading string) []string {
	var out []string
	rest := heading
	if i := strings.Index(rest, "[-- ARGS...]"); i >= 0 {
		out = append(out, "-- ARGS...")
		rest = rest[:i]
	} else if i := strings.Index(rest, "[ARGS...]"); i >= 0 {
		out = append(out, "ARGS...")
		rest = rest[:i]
	}
	for _, w := range strings.Fields(rest) {
		if w == strings.ToUpper(w) && strings.ContainsAny(w, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") {
			out = append(out, strings.TrimSuffix(w, "..."))
		}
	}
	return out
}

// checkLlmsWords fails for each word of a command heading in page that
// has no line of its own in the command's section.
func checkLlmsWords(t *testing.T, name, page string) int {
	t.Helper()
	checked := 0
	for head, body := range llmsSections(page) {
		for _, w := range usageWords(head) {
			checked++
			if !strings.Contains(body, "\n- `"+w) && !strings.HasPrefix(strings.TrimLeft(body, "\n"), "- `"+w) {
				t.Errorf("%s: `%s` names %s, which has no line of its own:\n%s", name, head, w, body)
			}
		}
	}
	return checked
}

// Blind test 4, E15: in llms.txt an added command's positional word
// (`widget clone ID`) had no line, while a generated command's has
// "- `ID` (position 1, or `--id`) ...". Every word a command's heading
// names (a generated command's positional and variadic arguments, an
// added command's Positional words, its MoreArgs and Passthrough tails)
// has its own line, in every example app's llms.txt and in a list with
// every kind.
func TestLlmsNamesEveryUsageWord(t *testing.T) {
	t.Parallel()
	pages, err := filepath.Glob("../examples/commands/*/cmdlist/llms.txt")
	if err != nil || len(pages) == 0 {
		t.Fatalf("no example llms.txt: %v", err)
	}
	checked := 0
	for _, p := range pages {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		checked += checkLlmsWords(t, p, string(b))
	}
	list := genList(t, shopSDL, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		add := func(name string, c *commandspec.CustomSpec) {
			c.Mode = commandspec.ModeAdd
			m.Add(&commandspec.Command{Name: name, Kind: commandspec.KindCustom, Summary: "A probe", Custom: c})
		}
		add("probe words", &commandspec.CustomSpec{Positional: []string{"id", "color"}})
		add("probe more", &commandspec.CustomSpec{Positional: []string{"id"}, MoreArgs: true})
		add("probe pass", &commandspec.CustomSpec{Passthrough: true})
		return nil
	}))
	e := newEnv(t, list)
	e.setup = func(a *App) {
		for _, c := range []string{"probe words", "probe more", "probe pass"} {
			a.Handle(c, func(*Ctx) error { return nil })
		}
	}
	page := e.run("", "describe", "--llms").stdout
	checked += checkLlmsWords(t, "describe --llms", page)
	for _, want := range []string{"probe words ID COLOR", "probe more ID [ARGS...]", "probe pass [-- ARGS...]"} {
		if !strings.Contains(page, want) {
			t.Errorf("describe --llms has no heading %q", want)
		}
	}
	if checked < 10 {
		t.Fatalf("checked %d words: the guard looks at too little", checked)
	}
}
