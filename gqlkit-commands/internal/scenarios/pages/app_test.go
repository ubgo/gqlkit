package pages_test

import (
	"slices"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/pages"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/pages/cmdlist"
)

func TestScenario(t *testing.T) {
	h.Play(t, &h.Scenario{
		Name: "round9-pages", App: "pages", List: pages.Lists()[0],
		Mount: func(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
			return cmdlist.Mount(root, cmdlist.Code{EveryUserCommand: everyUser}, o)
		},
		Resolve: Resolve(), OutSecrets: map[string]string{"stream": Stream}, Token: "tok-sentinel-r9p", Probes: pagesProbes(),
		Steps: slices.Concat(pagesArguments(), pagesRaw(), pagesTables(), pagesRuns()),
	})
}

// everyUser collects the pages itself.
func everyUser(c *commands.Ctx, _ cmdlist.EveryUserInput) error {
	var all []cmdlist.UserListRow
	for {
		offset := len(all)
		page, err := commands.Do(c, cmdlist.UserListOp, cmdlist.UserListVars{Offset: &offset})
		if err != nil {
			return err
		}
		if len(page) == 0 {
			return commands.Print(c, all)
		}
		all = append(all, page...)
	}
}
