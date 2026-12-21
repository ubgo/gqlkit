package commandspec

import "testing"

// --no-headers goes only where a table can print. The runner checked the
// formats itself while llms.txt used RunnerAdds alone, so llms.txt could
// name a --cli-no-headers the command did not have.
func TestRunnerAddsNoHeadersOnlyWithATable(t *testing.T) {
	l := &List{}
	rows := func(formats ...string) *Command {
		c := &Command{Name: "order list", Kind: KindQuery, Field: "orders", SelectPlaceholder: "...", Output: &CommandOutput{}}
		c.Output.Formats = formats
		return c
	}
	if !RunnerAdds(l, rows(), FlagNoHeaders) {
		t.Error("a command with rows and the default formats gets --no-headers")
	}
	if RunnerAdds(l, rows(FormatJSON), FlagNoHeaders) {
		t.Error("a JSON-only command must not get --no-headers")
	}
	scalar := &Command{Name: "ping", Kind: KindQuery, Field: "ping"}
	if RunnerAdds(l, scalar, FlagNoHeaders) {
		t.Error("a scalar answer must not get --no-headers")
	}
	custom := &Command{Name: "order stats", Kind: KindCustom}
	if !RunnerAdds(l, custom, FlagNoHeaders) {
		t.Error("a custom command gets every flag but --select")
	}
	if RunnerAdds(l, &Command{Name: "x", Kind: KindCustom, NoFlags: []string{FlagNoHeaders}}, FlagNoHeaders) {
		t.Error("NoFlags turns a flag off")
	}
}
