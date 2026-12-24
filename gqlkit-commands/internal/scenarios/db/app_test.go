package db_test

import (
	"encoding/json"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/db"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/db/cmdlist"
	four "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/db/cmdlist_four"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

const (
	stored = "willow-bark"
	given  = "thistle-down"
)

func TestScenario(t *testing.T) {
	h.Play(t, &h.Scenario{
		Name: "round7-db", App: "db", List: db.Lists()[0],
		Mount: func(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
			return cmdlist.Mount(root, code(), o)
		},
		Resolve: fake.Answer(map[string]string{"users.api_key": stored}), InSecrets: map[string]string{"given": given}, OutSecrets: map[string]string{"stored": stored},
		Token: "tok-sentinel-r7d", Steps: steps(),
	}, &h.Scenario{Name: "round7-db-four", App: "db", List: db.Lists()[1], Mount: atMostFour, Resolve: fake.Answer(nil), Token: "tok-sentinel-r7d", Steps: []h.Step{
		h.Ln("ok: two rows a page", "events list --limit 3 --select id --jq length").Answer(`{"data":{"events":[{"id":1},{"id":2}]}}`, `{"data":{"events":[{"id":3}]}}`).Exits(0).Sends(`"limit":2`, `"limit":1`),
	}})
}

// atMostFour collects four rows at most, two a page.
func atMostFour(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
	return four.Mount(root, four.Code{}, o)
}

func code() cmdlist.Code {
	return cmdlist.Code{
		TenantID: func(c *commands.Ctx) (int, error) {
			own, err := commands.Lookup(c, cmdlist.OwnTenantOp, cmdlist.OwnTenantVars{})
			if err == nil && len(own.Memberships) == 0 {
				return 0, commands.Missing("--tenant")
			}
			if err != nil {
				return 0, err
			}
			return own.Memberships[0].TenantID, nil
		},
		ManyUsers:       func(a cmdlist.UsersDeleteManyArgs) bool { return broad(a.Where) },
		ManyInvoices:    func(a cmdlist.InvoicesDeleteManyArgs) bool { return broad(a.Where) },
		ManyMemberships: func(a cmdlist.MembershipsDeleteManyArgs) bool { return broad(a.Where) },
		ManyEvents:      func(a cmdlist.EventsDeleteManyArgs) bool { return broad(a.Where) },
		MuchMoney:       muchMoney,
	}
}

// broad is whether a filter picks rows by something else than their key.
func broad[T any](where T) bool {
	b, err := json.Marshal(where)
	var fields map[string]json.RawMessage
	if err != nil || json.Unmarshal(b, &fields) != nil {
		return true
	}
	delete(fields, "tenant_id")
	_, one := fields["id"]
	return !one || len(fields) > 1
}

// muchMoney is whether a change sets a balance above 1000 or adds to it.
func muchMoney(a cmdlist.UsersUpdateArgs) bool {
	if a.Inc != nil {
		if _, ok := a.Inc.Balance.Get(); ok {
			return true
		}
	}
	if a.Set == nil {
		return false
	}
	set, _ := a.Set.Balance.Get()
	balance, _ := set.Float64()
	return balance > 1000
}
