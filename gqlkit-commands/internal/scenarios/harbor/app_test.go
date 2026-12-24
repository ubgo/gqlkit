package harbor_test

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harbor"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harbor/cmdlist"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// heron is a secret a person types.
const heron = "copper-heron"

func TestScenario(t *testing.T) {
	secrets := map[string]string{"bridge": Bridge, "pin": Pin, "pass": Pass, "door": Door}
	lists := harbor.Lists()
	h.Play(t, &h.Scenario{
		Unswept: unswept, Name: "round6-harbor", App: "harbor", List: lists[0],
		Mount: func(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
			root.PersistentFlags().String("slug", "", "berth slug")
			return cmdlist.Mount(root, deskCode(), o)
		},
		Root: func(root *cobra.Command) {
			root.AddCommand(&cobra.Command{Use: "whoami", Short: "The app's own", RunE: func(c *cobra.Command, _ []string) error {
				_, err := fmt.Fprintln(c.OutOrStdout(), "me")
				return err
			}})
		},
		Resolve: Resolve, InSecrets: map[string]string{"heron": heron}, OutSecrets: secrets, Token: "tok-sentinel-r6h", Steps: harborSteps(),
	}, &h.Scenario{
		Unswept: benchUnswept, Allowed: sweepAllows, Name: "round6-harbor-bench", App: "harbor", List: lists[1], Mount: mountBench,
		Resolve: Resolve, InSecrets: map[string]string{"heron": heron}, OutSecrets: secrets, Token: "tok-sentinel-r6b",
		Probes: harborProbes(t), Steps: slices.Concat(benchFindings(), benchRuns(), benchMounts()),
	})
}

func deskCode() cmdlist.Code {
	return cmdlist.Code{
		Forced: func(a cmdlist.VesselDeleteArgs) bool { return *a.Force },
		HarborID: func(c *commands.Ctx) (commands.ID, error) {
			me, err := commands.Lookup(c, cmdlist.MeOp, cmdlist.MeVars{})
			return me.Me.ID, err
		},
		BerthID: func(c *commands.Ctx) (commands.ID, error) {
			slug := c.RootFlag("slug")
			if slug == "" {
				return "", commands.Missing("--slug")
			}
			found, err := commands.Lookup(c, cmdlist.HarborBySlugOp, cmdlist.HarborBySlugVars{Slug: slug})
			if err != nil {
				return "", err
			}
			if found.HarborBySlug == nil {
				return "", commands.Exit(commandspec.ExitNotFound, "no_berth", "no berth "+slug)
			}
			return found.HarborBySlug.ID, nil
		},
		Shout: func(w io.Writer, rows []cmdlist.VesselGetResult) error {
			b, err := json.Marshal(rows[0])
			if err == nil {
				_, err = fmt.Fprintf(w, "!!%s\n", b)
			}
			return err
		},
		TagStars: func(row cmdlist.VesselScrapRow) string { return strings.Repeat("*", len(row.Tags)) },
		VesselDelete: func(c *commands.Ctx, a cmdlist.VesselDeleteArgs, next func() error) error {
			if !c.DryRun() {
				_, _ = fmt.Fprintln(c.Stderr, "deleting", a.ID)
			}
			return next()
		},
		VoyageGet:          func(_ *commands.Ctx, _ cmdlist.VoyageGetArgs, next func() error) error { return next() },
		VesselBoardCommand: board,
	}
}

// board prints what it was given.
func board(c *commands.Ctx, in cmdlist.VesselBoardInput) error {
	harbor := in.Harbor
	if harbor == "" {
		me, err := commands.Lookup(c, cmdlist.MeOp, cmdlist.MeVars{})
		if err != nil {
			return err
		}
		harbor = string(me.Me.ID)
	}
	return commands.Print(c, struct {
		Args   []string `json:"args"`
		Harbor string   `json:"harbor"`
		Every  string   `json:"every"`
		Tier   string   `json:"tier"`
		Names  []string `json:"names"`
		Count  int      `json:"count"`
		Now    string   `json:"now"`
	}{append([]string{in.VesselID}, in.More...), harbor, in.Every.String(), in.Tier, in.Names, in.Count, c.Now().Format(time.RFC3339)})
}
