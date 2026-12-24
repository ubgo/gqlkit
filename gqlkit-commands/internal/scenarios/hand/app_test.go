package hand_test

import (
	"slices"
	"testing"
	"time"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hand"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hand/cmdlist"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// phrase is a secret a person types.
const phrase = "hazel-quarry"

func TestScenario(t *testing.T) {
	h.Play(t, &h.Scenario{
		Name: "round7-hand", App: "hand", List: hand.Lists()[0],
		Mount: func(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
			root.PersistentFlags().StringP("project", "p", "web", "project slug")
			return cmdlist.Mount(root, code(), o)
		},
		Resolve: Resolve(), InSecrets: map[string]string{"phrase": phrase}, OutSecrets: map[string]string{"variable": Variable, "session": Session},
		Token: "tok-sentinel-r7a", Steps: steps(),
	})
}

func code() cmdlist.Code {
	return cmdlist.Code{
		ProjectID: func(c *commands.Ctx) (commands.ID, error) {
			slug := c.RootFlag("project")
			found, err := commands.Lookup(c, cmdlist.ProjectIDOp, cmdlist.ProjectIDVars{Project: slug})
			if err == nil && found.ProjectBySlug == nil {
				return "", commands.Exit(commandspec.ExitNotFound, commandspec.CodeNotFound, "no project "+slug)
			}
			if err != nil {
				return "", err
			}
			return found.ProjectBySlug.ID, nil
		},
		WeekAgo: func(c *commands.Ctx) (commands.Time, error) {
			return commands.Time(c.Now().AddDate(0, 0, -7).Format(time.RFC3339)), nil
		},
		Risky:      func(a cmdlist.ProjectDeleteArgs) bool { return *a.Purge || *a.KeepBackupsDays < 7 },
		Replaces:   func(a cmdlist.SetVariablesArgs) bool { return *a.Mode == "replace" },
		MakesOwner: func(a cmdlist.UserRolesArgs) bool { return slices.Contains(a.Roles, cmdlist.RoleOwner) },
		OpensTCP: func(a cmdlist.PortSetArgs) bool {
			return slices.ContainsFunc(a.Ports, func(p cmdlist.PortInput) bool { protocol, _ := p.Protocol.Get(); return protocol == "tcp" })
		},
		ProjectDelete: func(_ *commands.Ctx, _ cmdlist.ProjectDeleteArgs, next func() error) error { return next() },
		ServiceTopCommand: func(c *commands.Ctx, in cmdlist.ServiceTopInput) error {
			return commands.Print(c, struct {
				Args    []string `json:"args"`
				Every   string   `json:"every"`
				Kind    []string `json:"kind"`
				N       int      `json:"n"`
				Project string   `json:"project"`
			}{[]string{in.Sort}, in.Every.String(), in.Kind, in.N, c.RootFlag("project")})
		},
	}
}
