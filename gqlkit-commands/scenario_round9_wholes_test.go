package commands

import (
	"errors"
	"slices"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// round9WholesScenarios are wholes: an input object that has a default or a
// value of its own, whose fields have flags and values too. It joins tester
// A's k57 to k62, k65 and k70 with B's t28.
func round9WholesScenarios() []*scenario {
	return []*scenario{{
		name: "round9-wholes", app: "wholes",
		opts:    []commandgen.Option{commandgen.Hook(round9WholesHook)},
		options: func(o *Options, r *scenRun) { o.Value = round9EnvValue(r) },
		setup: func(a *App, _ *scenRun) {
			a.Handle("move-go", func(c *Ctx) error {
				_, err := c.Call("move-go", map[string]any{"d.y": "go"})
				return err
			})
		},
		resolve: round7Fake("round9-wholes", nil),
		token:   "tok-sentinel-r9w",
		steps:   slices.Concat(round9WholesFilled(), round9WholesTyped(), round9WholesMatch()),
	}}
}

func round9WholesHook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "wholes", Summary: "Objects and their fields"}
	m.Values = map[string]*commandspec.Value{
		"team": {Fallback: &commandspec.Fallback{Query: "{ me { id } }", Pick: ".me.id"}},
		"obj":  {},
	}
	errs := round7Renames(m, map[string]string{"me": "me", "feed": "feed", "purge": "purge", "move": "move", "moveNeeded": "move-needed", "moveSet": "move-set", "moveValue": "move-value", "moveGo": "move-go", "drop": "drop"})
	for _, field := range []string{"move", "moveNeeded", "moveSet", "moveGo"} {
		m.Field(field).Whole("d").Default = map[string]any{"x": "X", "y": "W"}
	}
	m.Field("moveValue").Whole("d").Source = &commandspec.ArgSource{Value: "obj"}
	m.Field("moveGo").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeReplace}
	m.Field("feed").Whole("page").Default = map[string]any{"first": 5, "after": "1"}
	m.Field("purge").Confirm = &commandspec.Confirm{Message: "Purge, preview {opts.preview}?"}
	m.Field("drop").Confirm = &commandspec.Confirm{Message: "Drop {id}?", Match: "id"}
	return errors.Join(append(errs, m.FillAll("opts.team", "team"), m.Page(m.Field("feed"), commandspec.PagingSpec{Style: commandspec.PagingRelay}))...)
}
