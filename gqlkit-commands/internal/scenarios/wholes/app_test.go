package wholes_test

import (
	"slices"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/wholes"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/wholes/cmdlist"
)

func TestScenario(t *testing.T) {
	h.Play(t, &h.Scenario{
		Name: "round9-wholes", App: "wholes", List: wholes.Lists()[0],
		Mount: func(root *cobra.Command, o commands.Options, r *h.Run) (h.Executor, error) {
			return cmdlist.Mount(root, cmdlist.Code{Team: func(c *commands.Ctx) (commands.ID, error) {
				if team := r.Env("APP_team"); team != "" {
					return commands.ID(team), nil
				}
				me, err := commands.Lookup(c, cmdlist.MyselfOp, cmdlist.MyselfVars{})
				if err != nil {
					return "", err
				}
				return me.Me.ID, nil
			}}, o)
		},
		Resolve: fake.Answer(nil), Token: "tok-sentinel-r9w", Probes: wholesProbes(), Steps: slices.Concat(wholesFilled(), wholesTyped()),
	})
}
