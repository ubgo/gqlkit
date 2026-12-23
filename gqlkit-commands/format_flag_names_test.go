package commands

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Blind test 4, E15: `-o yaml --json` said "--json and the other format
// flag choose different formats" without naming the other flag. Every
// pair of format flags that name different formats (-o and --json, the
// command's own format flag and --json, the command's own and -o), with
// the flags as mounted (default names, renamed, short forms), is refused
// with exit 2 by a message that names both flags, nothing sent.
func TestFormatFlagClashNamesBothFlags(t *testing.T) {
	t.Parallel()
	list := genList(t, modesSDL, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		return m.Edit("item", func(c *commandspec.Command) error {
			c.Output = &commandspec.CommandOutput{FormatFlag: "as", FormatShort: "a"}
			return nil
		})
	}))
	var item *commandspec.Command
	for _, c := range decodeList(t, list).Commands {
		if c.Field == "item" {
			item = c
		}
	}
	if item == nil {
		t.Fatal("no item command")
	}
	cmd := append(strings.Fields(item.Name), "--id", "1")
	for _, tc := range []struct {
		name  string
		flags map[string]FlagName
		args  []string
		want  []string
	}{
		{"-o and --json", nil, []string{"-o", "yaml", "--json"}, []string{"--json", "--output (-o)"}},
		{"--output and --json", nil, []string{"--output", "table", "--json"}, []string{"--json", "--output (-o)"}},
		{"own flag and --json", nil, []string{"--as", "yaml", "--json"}, []string{"--json", "--as (-a)"}},
		{"own short and --json", nil, []string{"-a", "yaml", "--json"}, []string{"--json", "--as (-a)"}},
		{"own flag and -o", nil, []string{"--as", "yaml", "-o", "table"}, []string{"--as (-a)", "--output (-o)"}},
		{"renamed", map[string]FlagName{commandspec.FlagOutput: {Name: "format", Short: "f"}, commandspec.FlagJSON: {Name: "as-json"}}, []string{"--format", "yaml", "--as-json"}, []string{"--as-json", "--format (-f)"}},
	} {
		e := newEnv(t, list)
		e.flags = tc.flags
		r := e.run("", append(append([]string{}, cmd...), tc.args...)...)
		if r.code != commandspec.ExitUsage || e.sent != 0 {
			t.Errorf("%s: exit %d, sent %d; stderr %s", tc.name, r.code, e.sent, r.stderr)
			continue
		}
		msg := r.errLine(t).Message
		for _, w := range tc.want {
			if !strings.Contains(msg, w) {
				t.Errorf("%s: %q does not name %s", tc.name, msg, w)
			}
		}
		if strings.Contains(msg, "the other format flag") {
			t.Errorf("%s: %q does not name the other flag", tc.name, msg)
		}
	}
}
