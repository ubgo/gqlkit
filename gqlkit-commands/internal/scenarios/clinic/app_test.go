package clinic_test

import (
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/clinic"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/clinic/cmdlist"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

func TestScenario(t *testing.T) {
	h.Play(t, &h.Scenario{
		Name: "round5-clinic", App: "clinic", List: clinic.Lists()[0],
		Mount: func(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
			return cmdlist.Mount(root, cmdlist.Code{
				ClinicID: func(c *commands.Ctx) (commands.ID, error) {
					mine, err := commands.Lookup(c, cmdlist.MineOp, cmdlist.MineVars{})
					return mine.Whoami.ID, err
				},
				MoreThanTwo: func(a cmdlist.VisitCancelArgs) bool { return len(a.Ids) > 2 },
				Really:      func(a cmdlist.VisitPurgeArgs) bool { return !*a.DryRun },
			}, o)
		},
		Resolve:    Resolve,
		InSecrets:  map[string]string{"phrase": "np-IN-1", "latin": "caf\xe9pw"},
		OutSecrets: map[string]string{"portal": "PORTAL-PW-1", "access": "ACCESS-"},
		Token:      "tok-sentinel-r5c", Steps: clinicSteps(),
	})
}
