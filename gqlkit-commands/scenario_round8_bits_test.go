package commands

import (
	"slices"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// round8BitsScenarios are bits: how a value is read, what a question says
// and how an answer prints. It joins tester B's mini and conf with the
// variants of tester A's program about inputs and output.
func round8BitsScenarios() []*scenario {
	return []*scenario{{
		name: "round8-bits", app: "bits",
		cfg: commandgen.Config{Scalars: map[string]string{
			"Zip": commandspec.ArgString, "Blob": commandspec.ArgJSON, "Decimal": commandspec.ArgFloat, "Time": commandspec.ArgTime, "Day": commandspec.ArgDate,
		}},
		opts:    []commandgen.Option{commandgen.Hook(round8BitsHook)},
		resolve: round8BitsResolve(),
		probes:  round8BitsProbes(),
		steps:   slices.Concat(round8BitsInputs(), round8BitsQuestions(), round8BitsOutput(), round8BitsRuns()),
	}}
}

func round8BitsHook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "bits", Summary: "Small shapes"}
	m.Field("echo").Arg("mode").Choices = []string{"Merge", "replace"}
	m.Field("wipe").Confirm = &commandspec.Confirm{Message: "Wipe days={opts.days} force={opts.force}?"}
	m.Field("deleteUser").Confirm = &commandspec.Confirm{Message: "Delete user {id}? ({ticket.note})"}
	m.Output.Formats = map[string]*commandspec.Format{"ids": {Kind: commandspec.FormatLines, Path: ".id"}}
	return m.Positional(m.Field("sheet"), "id", "output")
}

// round8BitsResolve is the made-up server, whose items are four.
func round8BitsResolve() func(c *scenCall) any {
	fake := round7Fake("round8-bits", nil)
	return func(c *scenCall) any {
		if c.Mode != "" || c.Field != "items" && c.Field != "ordered" {
			return fake(c)
		}
		return []any{
			obj{"id": "1", "name": "north", "size": 3}, obj{"id": "2", "name": "south", "size": 4},
			obj{"id": "3", "name": "north", "size": 5}, obj{"id": "4", "name": "east", "size": 6},
		}
	}
}
