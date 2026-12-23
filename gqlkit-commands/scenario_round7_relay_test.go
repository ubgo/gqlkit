package commands

import (
	"errors"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The shop's hidden values: what signs a webhook, an access token, and the
// words a person types for a password or a webhook.
const (
	round7Signing = "maple-river"
	round7Access  = "birch-harbor"
	round7Typed   = "copper-heron"
)

// round7RelayScenarios are relay: Relay pages, unions and interfaces,
// answers with userErrors, short tables made with jq, questions with
// conditions.
func round7RelayScenarios() []*scenario {
	return []*scenario{{
		name: "round7-relay", app: "relay",
		cfg: commandgen.Config{
			Naming:       commandgen.Naming{Command: commandgen.GroupVerb()},
			Scalars:      map[string]string{"DateTime": commandspec.ArgTime, "Date": commandspec.ArgDate, "JSON": commandspec.ArgJSON},
			InputObjects: commandgen.InputObjects{Flatten: commandspec.Ptr(2)},
		},
		opts: []commandgen.Option{
			commandgen.Filter(func(op *commandgen.Operation) bool { return op.Name != "node" && op.Name != "nodes" }),
			commandgen.Hook(round7RelayShape), commandgen.Hook(round7RelayTables), commandgen.Hook(round7RelayGuard),
		},
		flags:      map[string]FlagName{commandspec.FlagYes: {Everywhere: true}, commandspec.FlagJSON: {Short: "j"}},
		resolve:    round7Fake("round7-relay", map[string]string{"Webhook.signingSecret": round7Signing, "AccessToken.token": round7Access}),
		inSecrets:  map[string]string{"typed": round7Typed},
		outSecrets: map[string]string{"signing": round7Signing, "access": round7Access},
		token:      "tok-sentinel-r7r",
		steps:      round7RelaySteps(),
	}}
}

func round7RelayShape(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "relay", Summary: "Orders, customers and products of a shop"}
	m.Groups = map[string][]string{"customer": {"cust", "customers"}}
	m.GroupSummaries = map[string]string{"customer": "Customers of the shop"}
	m.Errors.Exact = map[string]int{"THROTTLED": commandspec.ExitRateLimited}
	var errs []error
	for field, name := range map[string]string{
		"shop": "shop", "customerByIdentifier": "customer find", "ordersCount": "order count", "customerMerge": "customer merge",
		"productsPublish": "product publish", "productMediaAdd": "product add-media", "tagsAdd": "tag add", "tagsRemove": "tag rm",
		"orderClose": "order close", "orderCancel": "order cancel", "search": "search", "media": "product media",
		"featured": "product featured", "currencyRates": "rates",
	} {
		errs = append(errs, m.Rename(field, name))
	}
	for field, words := range map[string][]string{
		"customer": {"id"}, "order": {"id"}, "product": {"id"}, "webhook": {"id"}, "customerDelete": {"id"}, "orderCancel": {"id"},
		"orderClose": {"id"}, "customerUpdate": {"input.id"}, "tagsAdd": {"id", "tags..."}, "tagsRemove": {"id", "tags..."},
		"productsPublish": {"ids..."}, "search": {"query"}, "customerMerge": {"fromId", "intoId"},
	} {
		errs = append(errs, m.Positional(m.Field(field), words...))
	}
	for _, c := range m.Commands {
		if op := m.Operation(c); op != nil && op.Paging == commandspec.PagingRelay {
			errs = append(errs, m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingRelay, Max: 250}))
		}
	}
	c := m.Field("customers")
	c.Aliases, c.Arg("query").Short = []string{"ls"}, "q"
	return errors.Join(errs...)
}

// round7RelayTables gives every payload one row, whose errors stand beside
// its object, and one format that finds an id wherever an answer has it.
func round7RelayTables(m *commandgen.Model) error {
	m.Output.Formats = map[string]*commandspec.Format{"ids": {
		Kind: commandspec.FormatLines, Path: `.id // .customer?.id // .order?.id // .product?.id // .webhook?.id // empty`,
	}}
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
		Kind: commandspec.FormatKeyValue, From: "[.webhook]", Key: `"WEBHOOK_SECRET"`, Value: ".signingSecret",
	}}
	return m.Select(m.Field("customers"), "id displayName email numberOfOrders where: defaultAddress { city country }")
}

func round7RelayGuard(m *commandgen.Model) error {
	m.Secrets.Fields = []string{"Webhook.signingSecret", "AccessToken.token"}
	for field, k := range map[string]commandspec.Confirm{
		"customerDelete": {Message: "Delete customer {id} for good?", When: ".force", Match: "id"},
		"orderCancel":    {Message: "Cancel {id} ({reason}), refund {refund}?", When: `.refund or (.reason | test("fraud"; "i"))`},
		"productDelete":  {},
		"webhookDelete":  {Message: "Delete webhook {id}?"},
		"tagsRemove":     {Message: "Remove {tags} from {id}?", When: "(.tags | length) > 1"},
	} {
		m.Field(field).Confirm = &k
	}
	m.Field("customerCreate").Arg("input.password").Secret = true
	m.Field("webhookCreate").Arg("secret").Secret = true
	c := m.Field("accessTokenCreate")
	c.Secrets, c.Sensitive, c.Arg("expiresAt").Default = commandspec.SecretsShow, true, "+30d"
	return nil
}
