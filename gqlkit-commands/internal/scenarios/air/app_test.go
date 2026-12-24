package air_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/air"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/air/cmdlist"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const (
	// slow is an error beside an answer's data.
	slow = `"errors":[{"message":"slow replica"}]`
	// typed is a secret a person types.
	typed = "maple-river"
)

func TestScenario(t *testing.T) {
	h.Play(t, &h.Scenario{
		Unswept: unswept, Name: "round9-air", App: "air", List: air.Lists()[0],
		Mount: func(root *cobra.Command, o commands.Options, r *h.Run) (h.Executor, error) {
			root.PersistentFlags().StringP("network", "w", "", "network id (default: the API key's)")
			root.PersistentFlags().StringP("station", "s", "", "station slug")
			return cmdlist.Mount(root, code(r), o)
		},
		Resolve: Resolve, InSecrets: map[string]string{"typed": typed}, OutSecrets: map[string]string{"stream": Stream}, Token: "tok-sentinel-r9a",
		Steps: slices.Concat(airFindings(), airJobs(), airRuns()),
	})
}

func code(r *h.Run) cmdlist.Code {
	slug := func(c *commands.Ctx) (string, error) { return c.RootFlag("station"), nil }
	return cmdlist.Code{
		NetworkID:   networkID,
		StationID:   stationID,
		StationSlug: slug,
		BelowAWeek: func(a cmdlist.EpisodePurgeArgs) bool {
			days, _ := a.Opts.Days.Get()
			return days < 7
		},
		MyID: func(c *commands.Ctx) (commands.ID, error) {
			me, err := commands.Lookup(c, cmdlist.MyselfOp, cmdlist.MyselfVars{})
			return me.Me.ID, err
		},
		Season: func(*commands.Ctx) (string, error) {
			if season := r.Env("AIR_season"); season != "" {
				return season, nil
			}
			return "2026", nil
		},
		StationMute: func(_ *commands.Ctx, _ cmdlist.StationMuteArgs, next func() error) error { return next() },
		WhereamiCommand: func(c *commands.Ctx, _ cmdlist.WhereamiInput) error {
			network, err := networkID(c)
			if err != nil {
				return err
			}
			return commands.Print(c, map[string]string{"network": string(network), "station": c.RootFlag("station")})
		},
	}
}

func networkID(c *commands.Ctx) (commands.ID, error) {
	if id := c.RootFlag("network"); id != "" {
		return commands.ID(id), nil
	}
	found, err := commands.Lookup(c, cmdlist.KeyNetworkOp, cmdlist.KeyNetworkVars{})
	if err != nil {
		return "", err
	}
	if found.CurrentNetwork == nil {
		return "", fmt.Errorf("pass --network: %w", commands.ErrNotSet)
	}
	return found.CurrentNetwork.ID, nil
}

func stationID(c *commands.Ctx) (commands.ID, error) {
	slug := c.RootFlag("station")
	if slug == "" {
		return "", fmt.Errorf("pass --station: %w", commands.ErrNotSet)
	}
	network, err := networkID(c)
	if err != nil {
		return "", err
	}
	found, err := commands.Lookup(c, cmdlist.FindStationOp, cmdlist.FindStationVars{Network: network, Station: slug})
	if err != nil {
		return "", err
	}
	if found.StationBySlug == nil {
		return "", commands.Exit(commandspec.ExitNotFound, commandspec.CodeNotFound, "no station "+slug)
	}
	return found.StationBySlug.ID, nil
}
