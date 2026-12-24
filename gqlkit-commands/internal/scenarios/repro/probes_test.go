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
		{Note: "I7: a default that is broken JSON", Alone: true, Opts: def("label", "labels", `{"by":`), Fails: "labels"},
		{Note: "I22: a default that could be two enum values", Opts: def("set", "level", "Low"), Fails: "is not one of low, LOW"},
		{Note: "I15: m.Select on a page", Opts: hook(func(m *commandgen.Model) error { return m.Select(m.Field("orders"), "number") }), Builds: true},
		{Note: "I16: a list of objects in a question", Alone: true, Opts: hook(func(m *commandgen.Model) error {
			m.Field("ports").Confirm = &commandspec.Confirm{Message: "Open {p.n}?"}
			return nil
		}), Fails: "p.n"},
		{Note: "I41: a default in an object that needs another field", Opts: def("save", "input.size", 5), Fails: "requires input.title"},
		{Note: "a field the schema has no more", Opts: hook(func(m *commandgen.Model) error { m.Field("gone").Hidden = true; return nil }), Fails: "uses something that is nil"},
		{Note: "and given to a helper", Opts: hook(func(m *commandgen.Model) error { return m.Page(m.Field("gone"), commandspec.PagingSpec{}) }), Fails: "Page: no such command"},
		{Note: "a nil hook and a nil filter", Opts: []commandgen.Option{commandgen.Hook(nil), commandgen.Filter(nil)}, Fails: "Filter 1 is given nil"},
		{Note: "H15: Mode add on a generated command", Opts: hook(func(m *commandgen.Model) error {
			m.Field("save").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeAdd}
			return nil
		}), Fails: "Custom.Mode add and Args do not go together"},
		{Note: "H19: a blank alias", Opts: hook(func(m *commandgen.Model) error { m.Field("save").Aliases = []string{" "}; return nil }), Fails: "is no word to type"},
		{Note: "H19: an alias the shell reads", Opts: hook(func(m *commandgen.Model) error { m.Field("save").Aliases = []string{"a$b"}; return nil }), Fails: "is no word to type"},
		{Note: "H19: a format of two words", Opts: hook(func(m *commandgen.Model) error {
			m.Field("thing").Output = &commandspec.CommandOutput{Define: map[string]*commandspec.Format{"a b": {Kind: commandspec.FormatTemplate, Text: "x"}}}
			return nil
		}), Fails: `"a b" is no word to type`},
		{Note: "H26: a package named as a word of Go", Change: func(c *commandgen.Config) { c.Package = "func" }, Fails: `Config.Package "func" is not a Go package name`},
		{Note: "I31: a command named completion", Opts: hook(func(m *commandgen.Model) error { return m.Rename("thing", "completion") }), Fails: "completion"},
	}
}
