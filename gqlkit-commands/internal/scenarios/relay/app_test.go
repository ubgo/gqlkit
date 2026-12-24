package relay_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/relay"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/relay/cmdlist"
)

const (
	signing = "maple-river"
	access  = "birch-harbor"
	typed   = "copper-heron"
)

func TestScenario(t *testing.T) {
	h.Play(t, &h.Scenario{
		Name: "round7-relay", App: "relay", List: relay.Lists()[0],
		Mount: func(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
			return cmdlist.Mount(root, code(), o)
		},
		Resolve:   fake.Answer(map[string]string{"Webhook.signingSecret": signing, "AccessToken.token": access}),
		InSecrets: map[string]string{"typed": typed}, OutSecrets: map[string]string{"signing": signing, "access": access}, Token: "tok-sentinel-r7r", Steps: steps(),
	})
}

func code() cmdlist.Code {
	return cmdlist.Code{
		Forced: func(a cmdlist.CustomerDeleteArgs) bool { return *a.Force },
		Refunds: func(a cmdlist.OrderCancelArgs) bool {
			return a.Refund || strings.Contains(strings.ToLower(a.Reason), "fraud")
		},
		ManyTags: func(a cmdlist.TagRmArgs) bool {
			return len(a.Tags) > 1 || slices.Contains(a.Tags, "vip")
		},
		// The arguments hold the schema's defaults: a currency and a tag list
		// nobody gave.
		PlainProduct: func(a cmdlist.ProductCreateArgs) bool {
			tags, _ := a.Input.Tags.Get()
			return *a.Input.Price.Currency == cmdlist.CurrencyCodeUsd && len(tags) == 0
		},
		OnePiece: func(a cmdlist.OrderCreateArgs) bool {
			return slices.ContainsFunc(a.LineItems, func(item cmdlist.LineItemInput) bool { return *item.Quantity == 1 })
		},
		InAMonth: func(c *commands.Ctx) (commands.Time, error) {
			return commands.Time(c.Now().AddDate(0, 0, 30).Format(time.RFC3339)), nil
		},
	}
}
