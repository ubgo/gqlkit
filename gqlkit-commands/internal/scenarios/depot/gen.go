// Package depot is an invented warehouse, shaped as the command lines of big
// APIs are: some sixty operations in many groups, one page object for every
// list, documents a hook adds from a map, error codes in families, a wrapper
// and a command that waits for a job.
package depot

import (
	"errors"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The app's own exits.
const (
	ExitNoOperator = 70
	ExitDepotShut  = 71
	ExitLimit      = 72
	ExitStock      = 73
)

// Lists are the one command list of the app.
func Lists() []harness.List {
	cfg := hooks.Config(1, map[string]string{"DateTime": commandspec.ArgTime, "Json": commandspec.ArgJSON})
	cfg.Flags = map[string]commandspec.FlagSetting{commandspec.FlagYes: {Short: "y", Everywhere: true}}
	return []harness.List{{Config: cfg, Opts: []commandgen.Option{
		// The parts of a count are the documents of `stock count`.
		commandgen.Filter(func(op *commandgen.Operation) bool {
			return !slices.Contains([]string{"startCount", "countStatus", "countResult"}, op.Name)
		}),
		commandgen.Hook(names), commandgen.Hook(documents), commandgen.Hook(lists), commandgen.Hook(changes), commandgen.Hook(outputs), commandgen.Hook(faults), commandgen.Hook(added),
	}}}
}

func names(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "depot", Summary: "Widgets, orders and shipments of a depot"}
	m.RootFlags = []string{"workspace"}
	m.Groups = map[string][]string{"widget": {"w"}, "supplier": {"sup"}}
	return errors.Join(hooks.Renames(m, map[string]string{
		"me": "whoami", "workspaces": "workspace list", "stockSummary": "stock summary", "trackShipment": "shipment track", "moveWidget": "widget move", "tagWidget": "widget tag",
		"closeOrder": "order close", "cancelOrder": "order cancel", "receiveShipment": "shipment receive", "assignCarrier": "shipment assign", "approveReturn": "return approve",
		"printLabel": "label print", "ackAlerts": "alert ack", "inviteOperator": "operator invite", "setOperatorRole": "operator role", "tidyBins": "bin tidy",
	})...)
}

// documents are the app's own requests. The range is over a map on purpose:
// what is written may not depend on its order.
func documents(m *commandgen.Model) error {
	var errs []error
	for name, text := range map[string]string{
		"KeyWorkspace": "query { workspaces { id name } }",
		"StartCount":   "mutation($workspaceId: ID!, $binId: ID) { startCount(workspaceId: $workspaceId, binId: $binId) { id state } }",
		"CountStatus":  "query($id: ID!) { countStatus(id: $id) { state done } }",
		"CountResult":  "query($id: ID!) { countResult(id: $id) { counted missing } }",
	} {
		errs = append(errs, m.Document(name, text))
	}
	return errors.Join(append(errs, m.FillAll("workspaceId", "WorkspaceID"), m.FillAll("input.workspaceId", "WorkspaceID"))...)
}

// lists pages every list by the fields of its one page object.
func lists(m *commandgen.Model) error {
	m.Paging = commandspec.Paging{PageSize: 4, MaxItems: 20}
	var errs []error
	for _, c := range m.Commands {
		if c.Arg("list.offset") == nil {
			continue
		}
		errs = append(errs, m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "list.limit", Offset: "list.offset", Items: "rows", Total: "page.total", Max: 200}))
	}
	return errors.Join(errs...)
}

// changes takes ids as words, and asks before what cannot be taken back.
func changes(m *commandgen.Model) error {
	var errs []error
	for _, c := range m.Commands {
		switch words := map[string][]string{
			"moveWidget": {"id", "toBinId"}, "tagWidget": {"id", "tags..."}, "assignCarrier": {"id", "carrierId"}, "ackAlerts": {"ids..."}, "inviteOperator": {"email"}, "setOperatorRole": {"id", "role"},
		}[c.Field]; {
		case words != nil:
			errs = append(errs, m.Positional(c, words...))
		case c.Arg("id") != nil:
			errs = append(errs, m.Positional(c, "id"))
		}
		if strings.HasPrefix(c.Field, "delete") {
			c.Confirm = &commandspec.Confirm{Message: "Delete " + strings.Fields(c.Name)[0] + " {id}?"}
		}
	}
	m.Field("cancelOrder").Confirm = &commandspec.Confirm{Message: "Cancel order {id} ({reason})?"}
	m.Field("removeOperator").Confirm = &commandspec.Confirm{Message: "Remove operator {id} from {workspace}?", With: map[string]string{"workspace": "WorkspaceName"}}
	m.Field("tidyBins").Confirm = &commandspec.Confirm{Message: "Empty every bin older than {olderThanDays} days?", If: "TidiesFresh"}
	m.Field("approveReturn").Arg("approved").Invert = &commandspec.Invert{Flag: "reject"}
	m.Field("createLabel").Arg("input.copies").Default = 2
	return errors.Join(errs...)
}

func outputs(m *commandgen.Model) error {
	columns := func(field string, specs ...string) {
		m.Field(field).Output = &commandspec.CommandOutput{Columns: commandspec.Columns(specs...)}
	}
	columns("widgets", "id", "sku", "name", "BIN=.bin.code", `KG=.grams / 1000`, `TAGS=.tags | join(",")`)
	columns("orders", "number", "status", "supplier.name", `EUR=.cents / 100`, `ITEMS=[.lines[].quantity] | add`)
	columns("shipments", "id", "NUMBER=.order.number", "CARRIER=carrier.name", "status")
	columns("movements", "at", "widget.sku", `WAY=(.from.code // "-") + " > " + (.to.code // "-")`, "quantity")
	// The rows of a summary are made: one for each color.
	m.Field("stockSummary").Output = &commandspec.CommandOutput{
		From: `.byBin | map(. + {share: (.widgets * 100 / ([.widgets, 1] | max))})`, Columns: commandspec.Columns("bin", "widgets", "PERCENT=.share"),
	}
	return hooks.Define(m, "ids", *hooks.IDs(), "widgets", "orders", "shipments")
}

func faults(m *commandgen.Model) error {
	m.Errors = commandspec.Errors{
		Exact:   map[string]int{"DEPOT_SHUT": ExitDepotShut, "stock.none": commandspec.ExitConflict},
		Prefix:  map[string]int{"stock.": ExitStock},
		Segment: map[string]int{"NOT_FOUND": commandspec.ExitNotFound, "QUOTA": ExitLimit},
		HTTP:    map[string]int{"429": commandspec.ExitRateLimited},
		Exits:   map[string]string{"70": "no_operator", "71": "depot_shut", "72": "limit_reached", "73": "stock"},
	}
	return nil
}

func added(m *commandgen.Model) error {
	m.Field("me").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap, Code: "Whoami"}
	hooks.Add(m, "stock count", "Count the stock and wait for the result", commandspec.CustomSpec{
		DryRun: true, Flags: map[string]*commandspec.CustomFlag{
			"bin":   {Type: commandspec.CustomFlagString, Doc: "count one bin only"},
			"every": {Type: commandspec.CustomFlagDuration, Doc: "how often to look"},
		},
	}).Output = &commandspec.CommandOutput{}
	return nil
}
