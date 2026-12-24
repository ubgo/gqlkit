// Package tells is blind test 9's app of what the text of a flag says of each
// kind, and whose flag it is where the runner has one of its name.
package tells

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
		Config: hooks.Config(0, map[string]string{"Time": commandspec.ArgTime, "Date": commandspec.ArgDate, "JSON": commandspec.ArgJSON}), Opts: []commandgen.Option{commandgen.Hook(hook)},
	}}
}

func hook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "tells", Summary: "What a flag's text says"}
	names := map[string]string{"between": "between", "labels": "labels", "login": "login", "all": "all", "widget": "widget", "makeSite": "make-site", "drop": "drop"}
	for _, kind := range []string{"whole", "yes", "power", "time", "day", "json", "texts", "powers", "parts", "body", "color"} {
		names[kind] = kind
	}
	m.Field("body").Arg("a").File = true
	m.Field("color").Arg("a").Choices = []string{"red", "blue"}
	err := errors.Join(append(hooks.Renames(m, names), m.FillAll("org", "Org"))...)
	for _, field := range []string{"all", "drop"} {
		m.Field(field).Arg("org").Flag, m.Field(field).Arg("org").Short = "org", "o"
	}
	labels := m.Field("labels")
	labels.Arg("format").Flag, labels.NoFlags = "json", []string{commandspec.FlagJSON}
	m.Field("drop").NoFlags = []string{commandspec.FlagOutput}
	m.Field("all").NoFlags = []string{commandspec.FlagOutput}
	return err
}
