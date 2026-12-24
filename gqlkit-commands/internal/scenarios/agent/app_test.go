package agent_test

import (
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/agent"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/agent/cmdlist"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

func TestScenario(t *testing.T) {
	h.Play(t, &h.Scenario{
		Name: "round4-agent", App: "gadgetry", List: agent.Lists()[0],
		Mount: func(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
			return cmdlist.Mount(root, cmdlist.Code{WidgetCloneCommand: clone, WidgetReportCommand: report, WidgetRotateKeyCommand: rotate}, o)
		},
		Resolve: Resolve, InSecrets: map[string]string{"reason": "topsecretreason"}, OutSecrets: map[string]string{"apikey": "wkey-sentinel-"},
		Token: "tok-sentinel-r4a", Steps: agentSteps(),
	})
}

func clone(c *commands.Ctx, in cmdlist.WidgetCloneInput) error {
	w, err := commands.Do(c, cmdlist.WidgetGetOp, cmdlist.WidgetGetVars{ID: commands.ID(in.ID)})
	if err != nil {
		return err
	}
	made, err := commands.Do(c, cmdlist.WidgetCreateOp, cmdlist.WidgetCreateVars{Name: w.Name + " copy", Kind: w.Kind})
	if err != nil {
		return err
	}
	return commands.Print(c, made)
}

func rotate(c *commands.Ctx, in cmdlist.WidgetRotateKeyInput) error {
	reason, err := c.ReadSecret("reason:", in.ReasonStdin)
	if err != nil {
		return err
	}
	w, err := commands.Do(c, cmdlist.WidgetRotateKeyRawOp, cmdlist.WidgetRotateKeyRawVars{ID: commands.ID(in.ID), Reason: &reason})
	if err != nil {
		return err
	}
	return commands.Print(c, w)
}

type kindCount struct {
	Kind  string `json:"kind"`
	Count int    `json:"count"`
}

// report counts the first fifty widgets of a kind.
func report(c *commands.Ctx, in cmdlist.WidgetReportInput) error {
	page, err := commands.Do(c, cmdlist.WidgetListOp, cmdlist.WidgetListVars{First: commandspec.Ptr(50)})
	if err != nil {
		return err
	}
	out := kindCount{Kind: in.Kind}
	for _, e := range page.Edges {
		if string(e.Node.Kind) == in.Kind {
			out.Count++
		}
	}
	return commands.Print(c, out)
}
