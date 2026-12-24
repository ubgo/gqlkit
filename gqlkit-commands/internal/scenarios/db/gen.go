// Package db is blind test 7's database API: filters that hold themselves,
// upserts, two-column keys and numbers of 19 digits.
package db

import (
	"errors"
	"regexp"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Lists are the whole database, and its events alone where a run collects at
// most four rows.
func Lists() []harness.List {
	cfg := commandgen.Config{
		Naming: commandgen.Naming{Command: name},
		Scalars: map[string]string{
			"timestamptz": commandspec.ArgTime, "date": commandspec.ArgDate, "jsonb": commandspec.ArgJSON, "numeric": commandspec.ArgFloat, "bigint": commandspec.ArgInt,
		},
		InputObjects: commandgen.InputObjects{Prefix: true},
	}
	return []harness.List{
		{Config: cfg, Opts: []commandgen.Option{commandgen.Hook(pages), commandgen.Hook(hook)}},
		{Dir: "cmdlist_four", Config: cfg, Opts: []commandgen.Option{
			commandgen.Filter(func(op *commandgen.Operation) bool { return op.Name == "events" }), commandgen.Hook(pages),
			commandgen.Hook(func(m *commandgen.Model) error { m.Paging.PageSize, m.Paging.MaxItems = 2, 4; return nil }),
		}},
	}
}

var table = regexp.MustCompile(`^(insert|update|delete)_(.*?)(_one|_by_pk)?$`)

// name names a command by its table: invoices update,
// invoices update-many, invoices get, invoices stats.
func name(op *commandgen.Operation) string {
	if p := table.FindStringSubmatch(op.Name); p != nil {
		if p[3] == "" {
			return p[2] + " " + p[1] + "-many"
		}
		return p[2] + " " + p[1]
	}
	if table, ok := strings.CutSuffix(op.Name, "_by_pk"); ok {
		return table + " get"
	}
	if table, ok := strings.CutSuffix(op.Name, "_aggregate"); ok {
		return table + " stats"
	}
	if op.Kind == commandspec.KindQuery && op.Name != "search_users" {
		return op.Name + " list"
	}
	return strings.ReplaceAll(op.Name, "_", "-")
}

// pages names the app and pages every table.
func pages(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "db", Summary: "Rows of the billing database"}
	var errs []error
	for _, c := range m.Commands {
		if c.List && c.Arg("limit") != nil && c.Arg("offset") != nil && c.Field != "users_aggregate" {
			errs = append(errs, m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Max: 1000}))
		}
	}
	return errors.Join(errs...)
}

func hook(m *commandgen.Model) error {
	m.Secrets.Fields = []string{"users.api_key"}
	errs := []error{
		m.Document("OwnTenant", "{ memberships(limit: 1) { tenant_id } }"),
		m.FillAll("tenant_id", "TenantID"), m.Fill(m.Field("update_invoices_by_pk"), "pk_columns.tenant_id", "TenantID"),
	}
	for _, c := range m.Commands {
		errs = append(errs, command(m, c))
	}
	stats := m.Field("users_aggregate")
	stats.Output = &commandspec.CommandOutput{Columns: commandspec.Columns("COUNT=.aggregate.count", "AVG=.aggregate.avg.balance", "SUM=.aggregate.sum.balance")}
	m.Field("invoices_aggregate").Output = &commandspec.CommandOutput{From: ".aggregate", Columns: commandspec.Columns("count", "SUM=.sum.total")}
	m.Field("insert_users_one").Arg("object.api_key").Secret = true
	m.Field("insert_users").Arg("objects").SecretFields = []string{"api_key"}
	m.Field("update_users_by_pk").Confirm = &commandspec.Confirm{Message: "Change the balance of {pk_columns.id}?", If: "MuchMoney"}
	return errors.Join(append(errs, m.Select(stats, "aggregate { count avg { balance } sum { balance } }"))...)
}

// command gives a command its key as a word, the tenant as --tenant, and a
// question where it deletes.
func command(m *commandgen.Model, c *commandspec.Command) error {
	for _, a := range c.Args {
		if a.Fill != nil {
			a.Flag, a.Short, a.Doc = "tenant", "t", "tenant number"
		}
	}
	byKey := strings.HasSuffix(c.Field, "_by_pk")
	if rows, ok := strings.CutPrefix(c.Field, "delete_"); ok {
		c.Confirm = &commandspec.Confirm{Message: "Delete this row?"}
		if !byKey {
			c.Confirm = &commandspec.Confirm{Message: "Delete every row where {where}?", If: "Many" + strings.ToUpper(rows[:1]) + rows[1:]}
		}
	}
	for _, key := range []string{"number", "user_id", "id", "pk_columns.id", "pk_columns.number", "pk_columns.user_id"} {
		if byKey && c.Arg(key) != nil {
			return m.Positional(c, key)
		}
	}
	return nil
}
