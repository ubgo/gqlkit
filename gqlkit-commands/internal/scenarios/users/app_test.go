package users_test

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/users"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/users/cmdlist"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// createJSON is a valid createUser input without the phrase.
const createJSON = `{"address":{"city":"X","street":"Y"},"phones":[{"number":"1"}]}`

func TestScenario(t *testing.T) { h.Play(t, scenario()) }

func scenario() *h.Scenario {
	return &h.Scenario{
		Name: "round1-users", App: "acme", List: users.Lists()[0],
		Mount: func(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
			return cmdlist.Mount(root, cmdlist.Code{UserStatsCommand: stats}, o)
		},
		Resolve:    Resolve,
		InSecrets:  map[string]string{"pw": "hunter-sentinel-pw", "key": "Sentinel.Value_one"},
		OutSecrets: map[string]string{"apikey": "apikey-sentinel-"},
		Token:      "tok-sentinel-r1",
		Probes: []h.Probe{
			hooks.ArgProbe("B5: a flag name a hook sets that clashes fails generation", "users", "role", "--offset", func(a *commandspec.Arg) { a.Flag = "offset" }),
		},
		Steps: steps(),
	}
}

// stats reads every user and counts them.
func stats(c *commands.Ctx, in cmdlist.UserStatsInput) error {
	const size = 100
	counts := map[string]int{}
	for offset := 0; ; offset += size {
		page, err := commands.Do(c, cmdlist.UserListOp, cmdlist.UserListVars{Limit: commandspec.Ptr(size), Offset: &offset})
		if err != nil {
			return err
		}
		for _, u := range page.Items {
			key := string(u.Role)
			if in.By == "domain" {
				key = u.Email[strings.IndexByte(u.Email, '@')+1:]
			}
			counts[key]++
		}
		if len(page.Items) < size {
			return commands.Print(c, counts)
		}
	}
}
