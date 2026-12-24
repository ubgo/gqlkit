package upgrade_test

import (
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/upgrade"
	v1 "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/upgrade/cmdlist_v1"
	v2 "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/upgrade/cmdlist_v2"
)

func TestScenario(t *testing.T) {
	lists := upgrade.Lists()
	h.Play(t, &h.Scenario{
		Name: "round4-upgrade-v1", App: "gizmo", List: lists[0],
		Mount: func(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
			return v1.Mount(root, v1.Code{}, o)
		},
		Resolve: Resolve,
		Steps: []h.Step{
			h.Ln("v1: help", "--help"),
			h.Ln("v1: get", "widget get w1"),
			h.Ln("v1: list", "widget list --limit 2"),
			h.Ln("v1: count", "gadget-count get"),
			h.Ln("v1: create", "widget create --name A --dry-run"),
			h.Ln("v1: llms.txt", "describe --llms"),
		},
	}, &h.Scenario{
		Name: "round4-upgrade-v2", App: "gizmo", List: lists[1],
		Mount: func(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
			return v2.Mount(root, v2.Code{}, o)
		},
		Resolve: Resolve,
		Probes:  []h.Probe{hooks.PositionalProbe("E15: a positional naming an argument the schema renamed", "widget", "id", "widgetId")},
		Steps: []h.Step{
			h.Ln("E9: v2 help", "--help"),
			h.Ln("E9: the old flag is gone", "widget get --id w1"),
			h.Ln("E9: the new one", "widget get --widget-id w1"),
			h.Ln("E9: the old paging flags", "widget list --limit 2 --offset 1"),
			h.Ln("E9: the new paging", "widget list --all"),
			h.Ln("E9: the removed command", "gadget-count get"),
			h.Ln("E9: the new required field", "widget create --name A --dry-run"),
			h.Ln("E9: given", "widget create --name A --owner-id o1 --dry-run"),
			h.Ln("E9: llms.txt", "describe --llms"),
		},
	})
}
