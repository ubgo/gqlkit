// Package bits is blind test 8's small schemas: how a value is read, what a
// question says and how an answer prints.
package bits

import (
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Lists are the whole app, and echo alone where every list splits at commas.
func Lists() []harness.List {
	cfg := commandgen.Config{Scalars: map[string]string{
		"Zip": commandspec.ArgString, "Blob": commandspec.ArgJSON, "Decimal": commandspec.ArgFloat, "Time": commandspec.ArgTime, "Day": commandspec.ArgDate,
	}}
	return []harness.List{
		{Config: cfg, Opts: []commandgen.Option{commandgen.Hook(hook)}},
		{Dir: "cmdlist_comma", Config: cfg, Opts: []commandgen.Option{
			commandgen.Filter(func(op *commandgen.Operation) bool { return op.Name == "echo" }),
			commandgen.Hook(func(m *commandgen.Model) error {
				m.App.Name, m.Flags.Lists.Comma = "bits", commandspec.CommaAll
				return nil
			}),
		}},
	}
}

func hook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "bits", Summary: "Small shapes"}
	m.Field("echo").Arg("mode").Choices = []string{"Merge", "replace"}
	m.Field("wipe").Confirm = &commandspec.Confirm{Message: "Wipe days={opts.days} force={opts.force}?"}
	m.Field("deleteUser").Confirm = &commandspec.Confirm{Message: "Delete user {id}? ({ticket.note})"}
	byID, err := m.Copy(m.Field("act"), "act-on")
	if err != nil {
		return err
	}
	byID.Confirm = &commandspec.Confirm{Message: "Act on it?", If: "IDIsFive"}
	m.Field("act").Confirm = &commandspec.Confirm{Message: "Act five times?", If: "NIsFive"}
	return m.Positional(m.Field("sheet"), "id", "output")
}
