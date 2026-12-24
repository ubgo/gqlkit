package kinds_test

import (
	"slices"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/kinds"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/kinds/cmdlist"
)

func TestScenario(t *testing.T) {
	h.Play(t, &h.Scenario{
		Unswept: unswept, Name: "round9-kinds", App: "kinds", List: kinds.Lists()[0],
		Mount: func(root *cobra.Command, o commands.Options, r *h.Run) (h.Executor, error) {
			return cmdlist.Mount(root, cmdlist.Code{Word: func(*commands.Ctx) (string, error) { return r.Env("APP_v"), nil }}, o)
		},
		Resolve: fake.Answer(nil), Token: "tok-sentinel-r9k", Probes: kindsProbes(), Steps: slices.Concat(kindsLists(), kindsJSON(), kindsNumbers(), kindsLines(), kindsRuns()),
	})
}
