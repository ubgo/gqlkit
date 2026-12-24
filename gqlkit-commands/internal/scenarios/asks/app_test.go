package asks_test

import (
	"slices"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/asks"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/asks/cmdlist"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// typed is a secret a person types.
const typed = "maple-river"

func TestScenario(t *testing.T) {
	h.Play(t, &h.Scenario{
		Name: "round9-asks", App: "asks", List: asks.Lists()[0],
		Mount: func(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
			root.PersistentFlags().String("slug", "", "slug")
			return cmdlist.Mount(root, code(), o)
		},
		Resolve: fake.Answer(nil), InSecrets: map[string]string{"given": typed}, Token: "tok-sentinel-r9q", Probes: asksProbes(), Steps: slices.Concat(asksUnsure(), asksDefaults(), asksRuns()),
	})
}

func code() cmdlist.Code {
	return cmdlist.Code{
		NIsFour: func(a cmdlist.RmArgs) bool { return *a.N == 4 },
		BySlug: func(c *commands.Ctx) (commands.ID, error) {
			slug := c.RootFlag("slug")
			if slug == "" {
				return "", commands.ErrNotSet
			}
			found, err := commands.Lookup(c, cmdlist.BySlugOp, cmdlist.BySlugVars{Slug: slug})
			if err != nil {
				return "", err
			}
			return found.By.ID, nil
		},
		OrgID: func(c *commands.Ctx) (commands.ID, error) {
			me, err := commands.Lookup(c, cmdlist.MyselfOp, cmdlist.MyselfVars{})
			if err != nil {
				return "", err
			}
			return me.Me.ID, nil
		},
	}
}
