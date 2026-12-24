// Package wholes is blind test 9's app of input objects with defaults, and what
// a field that is typed or filled does to the rest.
package wholes

import (
	"errors"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Lists are the one command list of the app.
func Lists() []harness.List {
	return []harness.List{{Opts: []commandgen.Option{commandgen.Hook(hook)}}}
}

func hook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "wholes", Summary: "Objects and their fields"}
	errs := append(hooks.Renames(m, map[string]string{"me": "me", "feed": "feed", "purge": "purge", "move": "move", "moveNeeded": "move-needed", "moveSet": "move-set", "moveValue": "move-value", "moveGo": "move-go", "drop": "drop"}),
		m.Document("Myself", "{ me { id } }"), m.FillWhenGiven(m.Field("purge"), "opts.team", "Team"),
		m.Page(m.Field("feed"), commandspec.PagingSpec{Style: commandspec.PagingRelay, Limit: "page.first", Cursor: "page.after", Items: "nodes"}))
	for _, field := range []string{"move", "moveNeeded"} {
		m.Field(field).Arg("d.x").Default, m.Field(field).Arg("d.y").Default = "X", "W"
	}
	m.Field("move").Arg("d.z").Default = 2 // the two defaults above send d every time
	m.Field("purge").Confirm = &commandspec.Confirm{Message: "Purge, preview {opts.preview}?"}
	return errors.Join(errs...)
}
