package two_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/two"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/two/cmdlist"
	whole "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/two/cmdlist_whole"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

func TestScenario(t *testing.T) {
	lists := two.Lists()
	h.Play(t, &h.Scenario{
		Name: "round5-two", App: "two", List: lists[0],
		Mount: func(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
			return cmdlist.Mount(root, cmdlist.Code{}, o)
		},
		Resolve: Resolve, Token: "tok-sentinel-r5t", Steps: steps(),
	}, &h.Scenario{
		Name: "round5-whole", App: "whole", List: lists[1],
		Mount: func(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
			return whole.Mount(root, whole.Code{}, o)
		},
		Resolve: func(*h.Call) any { return 1 },
		Probes:  wholeProbes(),
		Steps:   []h.Step{h.Ln("ok: the whole object and a field over it", `w --p-json '{"f":{"a":1}}' --n 2`).Exits(0).Sends(`{"p":{"f":{"a":1},"n":2}}`)},
	})
}

// wholeProbes are a generator run for every Flatten and WholeFlag: the flag of
// the whole object is the one the settings name.
func wholeProbes() []h.Probe {
	out := []h.Probe{{
		Note:   "F66: a fill of the whole object where Flatten is 0",
		Change: func(c *commandgen.Config) { c.InputObjects.Flatten = commandspec.Ptr(0) },
		Opts:   []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error { return m.Fill(m.Field("w"), "p", "P") })},
		Builds: true,
	}}
	for _, flag := range []string{"", "<arg>-obj"} {
		want := "p-json"
		if flag != "" {
			want = "p-obj"
		}
		for flatten := range 3 {
			var seen string
			out = append(out, h.Probe{
				Note: fmt.Sprintf("F66: Flatten %d, WholeFlag %q", flatten, flag),
				Change: func(c *commandgen.Config) {
					c.InputObjects = commandgen.InputObjects{Flatten: commandspec.Ptr(flatten), WholeFlag: flag}
				},
				Opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error {
					c := m.Field("w")
					var flags []string
					for _, a := range c.Args {
						flags = append(flags, "--"+a.Flag)
					}
					seen = strings.Join(flags, " ")
					if c.Whole("p") == nil || c.Whole("p").Flag != want {
						return fmt.Errorf("expected by the report: c.Whole(%q) is the flag --%s; the flags are %s", "p", want, seen)
					}
					return nil
				})},
				Report: func(_ *commandgen.Result, err error) string {
					if err != nil {
						return "error: " + err.Error()
					}
					return "flags " + seen
				},
				Builds: true,
			})
		}
	}
	return out
}
