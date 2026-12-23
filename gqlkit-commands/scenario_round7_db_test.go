package commands

import (
	"errors"
	"regexp"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The database's hidden values: a user's stored key, and one a person sets.
const (
	round7Stored = "willow-bark"
	round7Given  = "thistle-down"
)

// round7DBScenarios are db: a database API with filters that hold
// themselves, upserts, two-column keys and numbers of 19 digits.
func round7DBScenarios() []*scenario {
	return []*scenario{{
		name: "round7-db", app: "db",
		cfg: commandgen.Config{
			Naming: commandgen.Naming{Command: round7DBName},
			Scalars: map[string]string{
				"timestamptz": commandspec.ArgTime, "date": commandspec.ArgDate, "jsonb": commandspec.ArgJSON,
				"numeric": commandspec.ArgFloat, "bigint": commandspec.ArgInt,
			},
			InputObjects: commandgen.InputObjects{Prefix: true},
		},
		opts:       []commandgen.Option{commandgen.Hook(round7DBHook)},
		resolve:    round7Fake("round7-db", map[string]string{"users.api_key": round7Stored}),
		inSecrets:  map[string]string{"given": round7Given},
		outSecrets: map[string]string{"stored": round7Stored},
		token:      "tok-sentinel-r7d",
		steps:      round7DBSteps(),
	}}
}

var round7Table = regexp.MustCompile(`^(insert|update|delete)_(.*?)(_one|_by_pk)?$`)

// round7DBName names a command by its table: invoices update,
// invoices update-many, invoices get, invoices stats.
func round7DBName(op *commandgen.Operation) string {
	if p := round7Table.FindStringSubmatch(op.Name); p != nil {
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

func round7DBHook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "db", Summary: "Rows of the billing database"}
	m.Values = map[string]*commandspec.Value{"tenant": {
		Short: "t", Doc: "tenant number", Fallback: &commandspec.Fallback{Query: `{ memberships(limit: 1) { tenant_id } }`, Pick: `.memberships[0].tenant_id`},
	}}
	m.Secrets.Fields = []string{"users.api_key"}
	var errs []error
	for _, c := range m.Commands {
		errs = append(errs, round7DBCommand(m, c))
	}
	stats := m.Field("users_aggregate")
	stats.Output = &commandspec.CommandOutput{Columns: commandspec.Columns("COUNT=.aggregate.count", "AVG=.aggregate.avg.balance", "SUM=.aggregate.sum.balance")}
	m.Field("invoices_aggregate").Output = &commandspec.CommandOutput{From: ".aggregate", Columns: commandspec.Columns("count", "SUM=.sum.total")}
	m.Field("insert_users_one").Arg("object.api_key").Secret = true
	m.Field("update_users_by_pk").Confirm = &commandspec.Confirm{When: `(._set.balance // 0) > 1000 or ._inc.balance != null`, Match: "pk_columns.id"}
	m.Field("events").Output.Define = map[string]*commandspec.Format{"csv": {Kind: commandspec.FormatLines, Path: `[.id, .kind, (.at | tostring)] | @csv`}}
	return errors.Join(append(errs,
		m.FillAll("tenant_id", "tenant"),
		m.Fill(m.Field("update_invoices_by_pk"), "pk_columns.tenant_id", "tenant"),
		m.Select(stats, "aggregate { count avg { balance } sum { balance } }"),
	)...)
}

// round7DBCommand gives a command its key as a word, a question where it
// deletes, and pages.
func round7DBCommand(m *commandgen.Model, c *commandspec.Command) error {
	var err error
	byKey := strings.HasSuffix(c.Field, "_by_pk")
	for _, key := range []string{"number", "user_id", "id", "pk_columns.id", "pk_columns.number", "pk_columns.user_id"} {
		if byKey && c.Arg(key) != nil {
			err = m.Positional(c, key)
			break
		}
	}
	if strings.HasPrefix(c.Field, "delete_") {
		c.Confirm = &commandspec.Confirm{}
		if !byKey {
			c.Confirm = &commandspec.Confirm{Message: "Delete every row where {where}?", When: `.where == {} or ((.where | keys) - ["id","tenant_id"] | length > 0)`}
		}
	}
	if m.Operation(c).Paging == commandspec.PagingOffset && c.Field != "users_aggregate" {
		err = errors.Join(err, m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingOffset, Max: 1000}))
	}
	return err
}
