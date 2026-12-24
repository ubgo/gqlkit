// Package sprout is blind test 6's greenhouse: cursor and offset pages, a
// conditional secret, an export in every key-value style, and questions.
package sprout

import (
	"errors"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Lists are the one command list of the app.
func Lists() []harness.List {
	return []harness.List{{
		Config: hooks.Config(1, map[string]string{"DateTime": commandspec.ArgTime, "Date": commandspec.ArgDate, "Long": commandspec.ArgInt, "JSON": commandspec.ArgJSON}),
		Opts:   []commandgen.Option{commandgen.Hook(hook)},
	}}
}

func hook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "sprout", Summary: "Plants and devices of a greenhouse"}
	m.Paging.PageSize = 3
	m.Secrets.Fields = []string{"Setting.value", "Device.pairingCode"}
	m.Secrets.When = map[string]string{"Setting.value": "secret"}
	m.Errors.Exact = map[string]int{"NOT_FOUND": 5, "RATE_LIMITED": 7, "UNAUTHENTICATED": 3, "CONFLICT": 6}
	errs := []error{
		m.Page(m.Field("plants"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "limit", Cursor: "after", Next: "next", Items: "items"}),
		m.Page(m.Field("beds"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset"}),
	}
	for _, r := range [][2]string{
		{"setSetting", "setting set"}, {"exportSettings", "setting export"}, {"pairDevice", "device pair"}, {"movePlants", "plant move"},
		{"emptyBed", "bed empty"}, {"plantCount", "plant count"}, {"plantNames", "plant names"},
	} {
		errs = append(errs, m.Rename(r[0], r[1]))
	}
	for field, args := range map[string][]string{
		"plant": {"id"}, "deletePlant": {"id"}, "movePlants": {"bedId", "ids..."}, "setSetting": {"key"}, "emptyBed": {"id"}, "readings": {"deviceId"},
	} {
		errs = append(errs, m.Edit(field, func(c *commandspec.Command) error { return m.Positional(c, args...) }))
	}
	return errors.Join(append(errs,
		hooks.Define(m, "ids", *hooks.IDs(), "plants"),
		hooks.Edit(m, "deletePlant", func(c *commandspec.Command) { c.Confirm = &commandspec.Confirm{Message: "Remove plant {id}?"} }),
		hooks.Edit(m, "emptyBed", func(c *commandspec.Command) {
			c.Confirm = &commandspec.Confirm{Message: "Empty bed {id} (hard: {hard})?", If: "Hard"}
		}),
		hooks.Edit(m, "pairDevice", func(c *commandspec.Command) { c.Arg("phrase").Secret = true }),
		hooks.Edit(m, "setSetting", func(c *commandspec.Command) { c.Arg("value").Secret = true }),
		hooks.Edit(m, "exportSettings", func(c *commandspec.Command) {
			styles := hooks.KeyValues(map[string]string{
				"dotenv": commandspec.KVDotenv, "shell": commandspec.KVShell, "plain": commandspec.KVPlain, "json": commandspec.KVJSON, "yaml": commandspec.KVYAML,
			})
			c.Output = &commandspec.CommandOutput{Default: "dotenv", FormatFlag: "format", FormatShort: "f", Formats: []string{"dotenv", "shell", "plain", "json", "yaml"}, Define: styles}
			c.Secrets, c.Sensitive = commandspec.SecretsShow, true
		}))...)
}
