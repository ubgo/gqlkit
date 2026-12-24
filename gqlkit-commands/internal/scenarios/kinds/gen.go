// Package kinds is blind test 9's app of how a value of each kind is read, by a
// flag, in a document and as a default.
package kinds

import (
	"encoding/json"
	"errors"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Lists are the one command list of the app.
func Lists() []harness.List {
	return []harness.List{{
		Config: commandgen.Config{Scalars: map[string]string{"JSON": commandspec.ArgJSON, "Long": commandspec.ArgInt, "Time": commandspec.ArgTime, "Day": commandspec.ArgDate}},
		Opts:   []commandgen.Option{commandgen.Hook(hook)},
	}}
}

func hook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "kinds", Summary: "How a value is read"}
	m.Field("setRate").Arg("f").Default = json.Number("9007199254740993")
	m.Field("setRates").Arg("f").Default = []any{[]any{json.Number("9007199254740993"), json.Number("0.1000000000000000055511")}}
	m.Field("deleteWidget").Confirm = &commandspec.Confirm{Message: "Delete {id}?"}
	return errors.Join(append(hooks.Renames(m, map[string]string{
		"crates": "crate list", "createCrate": "crate create", "users": "user list", "importUser": "user import", "widgets": "widget list", "widget": "widget get", "deleteWidget": "widget delete",
	}), m.Fill(m.Field("setWordBy"), "f", "Word"), m.Positional(m.Field("deleteWidget"), "id"))...)
}
