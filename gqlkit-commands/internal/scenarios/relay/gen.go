// Package relay is blind test 7's shop: Relay pages, unions and interfaces,
// answers with userErrors, short tables made with jq, questions with conditions.
package relay

import (
	"errors"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Lists are the one command list of the app.
func Lists() []harness.List {
	cfg := hooks.Config(2, map[string]string{"DateTime": commandspec.ArgTime, "Date": commandspec.ArgDate, "JSON": commandspec.ArgJSON})
	cfg.Flags = map[string]commandspec.FlagSetting{commandspec.FlagYes: {Everywhere: true}, commandspec.FlagJSON: {Short: "j"}}
	return []harness.List{{Config: cfg, Opts: []commandgen.Option{
		commandgen.Filter(func(op *commandgen.Operation) bool { return op.Name != "node" && op.Name != "nodes" }),
		commandgen.Hook(shape), commandgen.Hook(tables), commandgen.Hook(guard),
	}}}
}

func shape(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "relay", Summary: "Orders, customers and products of a shop"}
	m.Groups = map[string][]string{"customer": {"cust", "customers"}}
	m.GroupSummaries = map[string]string{"customer": "Customers of the shop"}
	m.Errors.Exact = map[string]int{"THROTTLED": commandspec.ExitRateLimited}
	errs := hooks.Renames(m, map[string]string{
		"shop": "shop", "customerByIdentifier": "customer find", "ordersCount": "order count", "customerMerge": "customer merge",
		"productsPublish": "product publish", "productMediaAdd": "product add-media", "tagsAdd": "tag add", "tagsRemove": "tag rm",
		"orderClose": "order close", "orderCancel": "order cancel", "search": "search", "media": "product media",
		// An order with items and a total reads as a page of a list.
		"order": "order get", "orders": "order list", "featured": "product featured", "currencyRates": "rates",
	})
	for field, words := range map[string][]string{
		"customer": {"id"}, "order": {"id"}, "product": {"id"}, "webhook": {"id"}, "customerDelete": {"id"}, "orderCancel": {"id"},
		"orderClose": {"id"}, "customerUpdate": {"input.id"}, "tagsAdd": {"id", "tags..."}, "tagsRemove": {"id", "tags..."},
		"productsPublish": {"ids..."}, "search": {"query"}, "customerMerge": {"fromId", "intoId"},
	} {
		errs = append(errs, m.Positional(m.Field(field), words...))
	}
	for _, c := range m.Commands {
		if op := m.Operation(c); op != nil && strings.HasSuffix(op.Field.Type.Name(), "Connection") {
			items := "nodes"
			if m.Schema.Types[op.Field.Type.Name()].Fields.ForName("nodes") == nil {
				items = "edges.node"
			}
			errs = append(errs, m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingRelay, Limit: "first", Cursor: "after", Items: items, Max: 250}))
		}
	}
	c := m.Field("customers")
	c.Aliases, c.Arg("query").Short = []string{"ls"}, "q"
	return errors.Join(errs...)
}

// tables gives every payload one row, whose errors stand beside its object.
func tables(m *commandgen.Model) error {
	columns := func(field string, cols ...string) {
		m.Field(field).Output = &commandspec.CommandOutput{Columns: commandspec.Columns(cols...)}
	}
	for field, read := range map[string][3]string{
		"customerCreate": {"customer", "id", "email"}, "customerUpdate": {"customer", "id", "email"}, "customerMerge": {"customer", "id", "email"},
		"orderCreate": {"order", "id", "number"}, "orderClose": {"order", "id", "status"}, "orderCancel": {"order", "id", "status"},
		"productCreate": {"product", "id", "title"}, "productUpdate": {"product", "id", "title"}, "productDelete": {"product", "id", "title"},
		"productMediaAdd": {"product", "id", "title"}, "webhookCreate": {"webhook", "id", "topic"}, "webhookDelete": {"webhook", "id", "topic"},
	} {
		columns(field, "ID=."+read[0]+"."+read[1], commandspec.ColumnFromPath(read[2]).Title+"=."+read[0]+"."+read[2],
			`ERRORS=[.userErrors[]? | (.field // [] | join(".")) + ": " + .message] | join("; ")`)
	}
	columns("orders", "number", "status", `TOTAL="\(.total.amount) \(.total.currency)"`, `CUSTOMER=.customer.displayName // "guest"`,
		`ITEMS=[.lineItems[].quantity] | add // 0`, "createdAt")
	columns("customers", "id", "displayName", `CITY=.where.city // "-"`, "ORDERS=.numberOfOrders")
	columns("media", "KIND=.__typename", "url", `INFO=if .__typename == "Video" then "\(.seconds)s" else .alt end`)
	hook := m.Field("webhookCreate")
	hook.Secrets = commandspec.SecretsShow
	hook.Output.Define = map[string]*commandspec.Format{"env": {
		Kind: commandspec.FormatTemplate, Text: "WEBHOOK_SECRET={{.webhook.signingSecret}}\n",
	}}
	return errors.Join(hooks.Define(m, "ids", *hooks.IDs(), "orders"), m.Select(m.Field("customers"), "id displayName email numberOfOrders where: defaultAddress { city country }"))
}

func guard(m *commandgen.Model) error {
	m.Secrets.Fields = []string{"Webhook.signingSecret", "AccessToken.token"}
	for field, k := range map[string]commandspec.Confirm{
		"customerDelete": {Message: "Delete customer {id} for good?", If: "Forced"},
		"orderCancel":    {Message: "Cancel {id} ({reason}), refund {refund}?", If: "Refunds"},
		"productDelete":  {Message: "Delete product {id}?"},
		"webhookDelete":  {Message: "Delete webhook {id}?"},
		"tagsRemove":     {Message: "Remove {tags} from {id}?", If: "ManyTags"},
	} {
		m.Field(field).Confirm = &k
	}
	m.Field("productCreate").Confirm = &commandspec.Confirm{Message: "Create it in dollars, or without tags?", If: "PlainProduct"}
	m.Field("orderCreate").Confirm = &commandspec.Confirm{Message: "Order a single piece?", If: "OnePiece"}
	m.Field("customerCreate").Arg("input.phrase").Secret = true
	m.Field("webhookCreate").Arg("secret").Secret = true
	c := m.Field("accessTokenCreate")
	c.Secrets, c.Sensitive = commandspec.SecretsShow, true
	a := c.Arg("expiresAt")
	a.Fill, a.Flag = &commandspec.Fill{Code: "InAMonth"}, "expires-at"
	return nil
}
