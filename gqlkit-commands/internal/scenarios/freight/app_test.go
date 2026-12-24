package freight_test

import (
	"fmt"
	"io"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/freight"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/freight/cmdlist"
	defaults "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/freight/cmdlist_defaults"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// ship is the field flags of a whole shipment but its parcels.
const ship = "--input-reference R1 --input-from-name A --input-from-line1 L --input-from-city C --input-from-country SE " +
	"--input-to-name B --input-to-line1 L --input-to-city C --input-to-country NO"

// parcels is a valid parcels JSON.
const parcels = `{"parcels":[{"label":"P","items":[{"sku":"S","qty":1}]}]}`

func TestScenario(t *testing.T) {
	secrets := map[string]string{
		"tracking": "trk-sentinel-", "pdftoken": "pdf-sentinel-", "apitoken": "cotok-sentinel-", "dock": "dock-sentinel-", "meapikey": "me-sentinel-key",
	}
	lists := freight.Lists()
	h.Play(t, &h.Scenario{
		Name: "round3-freight", App: "freight", List: lists[0],
		Mount: func(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
			return cmdlist.Mount(root, code(), o)
		},
		Resolve: Resolve,
		InSecrets: map[string]string{
			"pin": "hunterpin", "apikeyin": "sentinel-input-field", "carrierkey": "carrier-key-sentinel", "urlkey": "Sentinel.Query_one", "urlpass": "Sentinel.Pass_one",
		},
		OutSecrets: secrets, Token: "tok-sentinel-r3f", Probes: probes(), Steps: freightSteps(),
	}, &h.Scenario{
		Allowed: sweepAllows,
		Name:    "round3-freight-defaults", App: "freight", List: lists[1],
		Mount: func(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
			return defaults.Mount(root, defaultsCode(), o)
		},
		Resolve: Resolve, InSecrets: map[string]string{"pin": "hunterpin"}, OutSecrets: secrets, Token: "tok-sentinel-r3d", Steps: defaultsSteps(),
	})
}

func code() cmdlist.Code {
	return cmdlist.Code{
		MeShowCommand: func(c *commands.Ctx, _ cmdlist.MeShowInput) error {
			me, err := commands.Do(c, cmdlist.MeOp, cmdlist.MeVars{})
			if err != nil {
				return err
			}
			key := *me.Me.APIKey
			return commands.Print(c, map[string]string{"id": string(me.Me.ID), "name": me.Me.Name, "apiKey": c.Show(key)})
		},
		MoreThanTwo:              func(a cmdlist.RelabelArgs) bool { return len(a.Ids) > 2 },
		Recent:                   func(a cmdlist.ArchiveArgs) bool { return *a.OlderThanDays < 7 },
		ShipmentCancel:           cancel,
		ShipmentExplodeCommand:   func(*commands.Ctx, cmdlist.ShipmentExplodeInput) error { panic("no such handler") },
		ShipmentExportAllCommand: exportAll,
		ShipmentGet:              func(_ *commands.Ctx, _ cmdlist.ShipmentGetArgs, next func() error) error { return next() },
		WarehouseCount: func(w io.Writer, rows []cmdlist.WarehouseListRow) error {
			_, err := fmt.Fprintf(w, "| rows |\n|---|\n| %d |\n", len(rows))
			return err
		},
	}
}

func cancel(c *commands.Ctx, _ cmdlist.ShipmentCancelArgs, next func() error) error {
	_, _ = fmt.Fprintln(c.Stderr, "wrap: before")
	err := next()
	_, _ = fmt.Fprintln(c.Stderr, "wrap: after")
	return err
}

// exportAll follows the pages itself.
func exportAll(c *commands.Ctx, in cmdlist.ShipmentExportAllInput) error {
	size := 2
	vars := cmdlist.ShipmentListVars{First: &size}
	if in.Status != "" {
		status := cmdlist.Status(in.Status)
		vars.Status = &status
	}
	var all []cmdlist.ShipmentListRow
	for {
		page, err := commands.Do(c, cmdlist.ShipmentListOp, vars)
		if err != nil {
			return err
		}
		for _, e := range page.Edges {
			all = append(all, e.Node)
		}
		if vars.After = page.PageInfo.EndCursor; !page.PageInfo.HasNextPage {
			return commands.Print(c, all)
		}
	}
}

// defaultsCode serves commands whose behaviour the other list's lines cover.
func defaultsCode() defaults.Code {
	return defaults.Code{
		MeShowCommand:            func(*commands.Ctx, defaults.MeShowInput) error { return nil },
		MoreThanTwo:              func(a defaults.RelabelArgs) bool { return len(a.Ids) > 2 },
		Recent:                   func(a defaults.ArchiveArgs) bool { return *a.OlderThanDays < 7 },
		ShipmentCancel:           func(_ *commands.Ctx, _ defaults.ShipmentCancelArgs, next func() error) error { return next() },
		ShipmentExplodeCommand:   func(*commands.Ctx, defaults.ShipmentExplodeInput) error { return nil },
		ShipmentExportAllCommand: func(*commands.Ctx, defaults.ShipmentExportAllInput) error { return nil },
		ShipmentGet:              func(_ *commands.Ctx, _ defaults.ShipmentGetArgs, next func() error) error { return next() },
		WarehouseCount:           func(io.Writer, []defaults.WarehouseListRow) error { return nil },
	}
}
