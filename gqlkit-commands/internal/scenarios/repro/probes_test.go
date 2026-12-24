package repro_test

import (
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// reproProbes are settings generation refuses, and the message says
// why, or takes. A default that is not UTF-8 (I7) has no line: it is still
// taken, and sent as another text.
func reproProbes() []h.Probe {
	def := func(field, arg string, value any) []commandgen.Option {
		return []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error { m.Field(field).Arg(arg).Default = value; return nil })}
	}
	hook := func(f func(m *commandgen.Model) error) []commandgen.Option {
		return []commandgen.Option{commandgen.Hook(f)}
	}
	return []h.Probe{
		{Note: "I7: a default that is broken JSON", Opts: def("label", "labels", `{"by":`), Fails: "labels"},
		{Note: "I22: a default that could be two enum values", Opts: def("set", "level", "Low"), Fails: "is not one of low, LOW"},
		{Note: "I15: m.Select on a page", Opts: hook(func(m *commandgen.Model) error { return m.Select(m.Field("orders"), "number") }), Builds: true},
		{Note: "I16: a list of objects in a question", Opts: hook(func(m *commandgen.Model) error {
			m.Field("ports").Confirm = &commandspec.Confirm{Message: "Open {p.n}?"}
			return nil
		}), Fails: "p.n"},
		{Note: "I41: a default in an object that needs another field", Opts: def("save", "input.size", 5), Fails: "requires input.title"},
		{Note: "I31: a command named completion", Opts: hook(func(m *commandgen.Model) error { return m.Rename("thing", "completion") }), Fails: "completion"},
	}
}
