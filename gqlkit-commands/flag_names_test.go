package commands

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// renamedAll gives every translation flag another name and short form.
func renamedAll() map[string]FlagName {
	out := map[string]FlagName{}
	for i, key := range commandspec.GlobalFlagValues {
		out[key] = FlagName{Name: "zz-" + key, Short: string(rune('A' + i))}
	}
	return out
}

// defaultSpelling matches a translation flag by its default name or short
// form: "-o json", "--dry-run".
var defaultSpelling = regexp.MustCompile("(?:^|[\\s(`,\"'])(-[oyn]|--(?:" + strings.Join(commandspec.GlobalFlagValues, "|") + "))(?:$|[\\s)`,.;:=\"'])")

// TestTextsNameTheAppsFlags (blind test 7, I70): with every runner flag
// renamed, no help text, description or page names one by its default:
// `--json` was "same as -o json" where -o is exit 2. A flag switched off
// is not named either. The older guards compared the flags mounted, not
// the ones a flag's text speaks of.
func TestTextsNameTheAppsFlags(t *testing.T) {
	t.Parallel()
	off := renamedAll()
	off[commandspec.FlagOutput] = FlagName{Off: true}
	if got := commandspec.JSONFlagHelp("format", "", true); got != "compact JSON (--format json on one line)" {
		t.Errorf("with no short form: %s", got) // its own is the command's
	}
	for _, tc := range []struct {
		name  string
		flags map[string]FlagName
		want  string // of --json's help
	}{
		{"defaults", nil, "compact JSON (-o json on one line)"},
		{"renamed", renamedAll(), "compact JSON (-A json on one line)"},
		{"output off", off, "compact JSON on one line"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			page, list := mountedBuild(t, tc.flags, "")
			texts := map[string]string{"generated llms.txt": page}
			a, _ := mountedApp(t, list, tc.flags, "", "describe", "--json")
			_, texts["describe --llms"] = mountedApp(t, list, tc.flags, "", "describe", "--llms")
			_, texts["describe --json"] = mountedApp(t, list, tc.flags, "", "describe", "--json")
			walkCommands(a.Root(), func(cc *cobra.Command) {
				path := strings.Fields(strings.TrimPrefix(cc.CommandPath(), "acme"))
				if len(path) == 0 || path[0] == "completion" || path[0] == "help" {
					return
				}
				_, texts[strings.Join(path, " ")+" --help"] = mountedApp(t, list, tc.flags, "", append(slices.Clone(path), "--help")...)
			})
			if len(texts) < 20 {
				t.Fatalf("only %d texts", len(texts))
			}
			for where, text := range texts {
				speaks := strings.Contains(text, "compact JSON (") || strings.Contains(text, "compact JSON on one line") || where == "widget list --help"
				if speaks && where != "widget touch --help" && !strings.Contains(text, tc.want) {
					t.Errorf("%s: --json is not described as %q", where, tc.want)
				}
				if tc.flags == nil {
					continue
				}
				if where == "describe --help" || strings.HasPrefix(where, "gadget") || strings.HasPrefix(where, "yolo") || strings.HasPrefix(where, "own-yes") {
					continue // describe's own --json, and flags of the API's and the app's by those names
				}
				for _, line := range strings.Split(text, "\n") {
					if strings.HasPrefix(line, "- `--") && !strings.Contains(line, "zz-") {
						continue // an argument of gadget list
					}
					for _, m := range defaultSpelling.FindAllStringSubmatch(line, -1) {
						t.Errorf("%s names %s: %s", where, m[1], line[max(0, strings.Index(line, m[1])-80):min(len(line), strings.Index(line, m[1])+80)])
					}
				}
			}
		})
	}
}

// TestJSONHintNamesAFlagTheCommandHas: the way to JSON an error names is
// one this command takes, however the app set -o and --json.
func TestJSONHintNamesAFlagTheCommandHas(t *testing.T) {
	t.Parallel()
	off := FlagName{Off: true}
	for want, flags := range map[string]map[string]FlagName{
		"-o json":               nil,
		"-F json":               {commandspec.FlagOutput: {Name: "format", Short: "F"}},
		"--json":                {commandspec.FlagOutput: off},
		"--js":                  {commandspec.FlagOutput: off, commandspec.FlagJSON: {Name: "js"}},
		"another output format": {commandspec.FlagOutput: off, commandspec.FlagJSON: off},
	} {
		_, list := mountedBuild(t, flags, "")
		a, _ := mountedApp(t, list, flags, "", "widget", "list", "--help")
		a.inv.cmd = a.inv.mountedCommand("widget list")
		if got := string(a.inv.jsonHint()); got != want {
			t.Errorf("%v: %q, want %q", flags, got, want)
		}
	}
}
