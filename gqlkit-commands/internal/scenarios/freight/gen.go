// Package freight is blind test 3's app: a shipping API with every unusual
// setting. Every runner flag is renamed or off, an input four levels deep has
// flags two levels down, answers are interfaces and unions, secrets stand at
// several depths, and commands are wrapped and added.
package freight

import (
	"errors"
	"strconv"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// exitCarrier is freight's own exit: the carrier's system is down.
const exitCarrier = 71

// Lists are the app's generated packages: with every runner flag renamed, and
// with the default names.
func Lists() []harness.List {
	list := func(dir string, flags map[string]commandspec.FlagSetting) harness.List {
		return harness.List{
			Dir: dir,
			Config: commandgen.Config{
				Scalars:      map[string]string{"Date": commandspec.ArgDate, "Time": commandspec.ArgTime, "JSON": commandspec.ArgJSON, "BigInt": commandspec.ArgInt},
				Naming:       commandgen.Naming{Command: commandgen.GroupVerb()},
				InputObjects: commandgen.InputObjects{Flatten: commandspec.Ptr(2), Prefix: true},
				Flags:        flags,
			},
			Opts: []commandgen.Option{commandgen.Filter(func(op *commandgen.Operation) bool { return op.Name != "legacyStats" }), commandgen.Hook(hook)},
		}
	}
	return []harness.List{
		list("", map[string]commandspec.FlagSetting{
			commandspec.FlagOutput: {Name: "out", Short: "O"}, commandspec.FlagJSON: {Off: true}, commandspec.FlagJQ: {Name: "filter"}, commandspec.FlagSelect: {Name: "fields"},
			commandspec.FlagDryRun: {Name: "preview", Short: "n"}, commandspec.FlagAll: {Name: "every"}, commandspec.FlagLimit: {Name: "max"}, commandspec.FlagYes: {Name: "assume-yes", Short: "Y", Everywhere: true},
			commandspec.FlagShowSecrets: {Name: "reveal"}, commandspec.FlagNoHeaders: {Name: "bare"},
		}),
		list("cmdlist_defaults", nil),
	}
}

func hook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "freight", Summary: "Shipments, warehouses and carriers"}
	m.Groups = map[string][]string{"shipment": {"s", "ship"}}
	m.GroupSummaries = map[string]string{"shipment": "Shipments", "warehouse": "Warehouses"}
	m.Secrets.Fields = []string{"Shipment.trackingSecret", "Label.pdfToken", "Company.apiToken", "Warehouse.dockCode", "Me.apiKey"}
	m.Errors = commandspec.Errors{Segment: map[string]int{"NOT_FOUND": commandspec.ExitNotFound}, Prefix: map[string]int{"carrier.": exitCarrier}, Exits: map[string]string{strconv.Itoa(exitCarrier): "carrier_down"}}
	added(m)
	return errors.Join(
		m.Document("Me", "{ me { id name apiKey } }"),
		m.Edit("shipments", func(c *commandspec.Command) error {
			c.Aliases = []string{"ls"}
			return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingRelay, Limit: "first", Cursor: "after", Items: "edges.node", Max: 2})
		}),
		m.Edit("shipment", func(c *commandspec.Command) error {
			c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
			return m.Positional(c, "id")
		}),
		m.Edit("cancelShipment", func(c *commandspec.Command) error {
			c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
			c.Confirm = &commandspec.Confirm{Message: "Cancel shipment {id}?"}
			return errors.Join(m.Rename("cancelShipment", "shipment cancel"), m.Positional(c, "id"))
		}),
		m.Edit("warehouses", func(c *commandspec.Command) error {
			c.Output = &commandspec.CommandOutput{FormatFlag: "as", FormatShort: "a", Define: map[string]*commandspec.Format{
				"md":  {Kind: commandspec.FormatGo, Code: "WarehouseCount"},
				"env": {Kind: commandspec.FormatKeyValue, Key: "id", Value: "city"},
				"tpl": {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{.name}} in {{.city}}\n{{end}}"},
			}}
			return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: "items", Total: "total"})
		}),
		m.Edit("relabel", func(c *commandspec.Command) error {
			c.Confirm = &commandspec.Confirm{If: "MoreThanTwo"}
			return m.Positional(c, "carrier", "ids...")
		}),
		m.Edit("setBrokerPin", func(c *commandspec.Command) error {
			c.Arg("pin").Secret = true
			return m.Rename("setBrokerPin", "broker-pin set")
		}),
		m.Edit("rotateCarrierKey", func(c *commandspec.Command) error {
			c.Arg("key").Secret = true
			c.Secrets, c.Sensitive = commandspec.SecretsShow, true
			return nil
		}),
		m.Edit("createShipment", func(c *commandspec.Command) error { c.Arg("input.apiKey").Secret = true; return nil }),
		m.Edit("purgeWarehouse", func(c *commandspec.Command) error {
			c.Confirm = &commandspec.Confirm{Message: "Purge warehouse {id} keeping {keepDays} days?"}
			return m.Positional(c, "id")
		}),
		m.Edit("archive", func(c *commandspec.Command) error {
			c.Confirm = &commandspec.Confirm{If: "Recent"}
			return nil
		}),
		m.Rename("ping", "ping"),
		m.Rename("options", "options"),
		m.Edit("party", func(c *commandspec.Command) error { return m.Positional(c, "id") }),
		m.Edit("node", func(c *commandspec.Command) error { return m.Positional(c, "id") }),
		m.Edit("ping", func(c *commandspec.Command) error {
			c.Hidden, c.NoFlags = true, []string{commandspec.FlagJQ}
			return nil
		}),
	)
}

// added are the commands written in Go.
func added(m *commandgen.Model) {
	m.Add(&commandspec.Command{
		Name: "shipment export-all", Kind: commandspec.KindCustom, Summary: "Every shipment, one per line",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{
			"status": {Type: commandspec.CustomFlagString, Doc: "only this status", Choices: []string{"DRAFT", "IN_TRANSIT", "DELIVERED", "CANCELLED"}},
		}, DryRun: true},
		Output: &commandspec.CommandOutput{},
	})
	m.Add(&commandspec.Command{
		Name: "me show", Kind: commandspec.KindCustom, Summary: "Who am I (a raw query)", Output: &commandspec.CommandOutput{},
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, DryRun: true},
	})
	m.Add(&commandspec.Command{
		Name: "shipment explode", Kind: commandspec.KindCustom, Summary: "A handler that panics", Hidden: true,
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd},
	})
}
