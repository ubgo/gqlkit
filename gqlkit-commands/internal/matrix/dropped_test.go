package matrix

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestDroppedErrors wraps every command that can be, in Go that drops the error
// of next, and runs each beside the command as it is generated: whatever fails,
// the two end alike and print the same.
func TestDroppedErrors(t *testing.T) {
	t.Parallel()
	report := newReport(t)
	a := app{name: "dropped", sdl: outputSDL, hook: outputApp}
	var runs []job
	for _, o := range outputs {
		if o.field == "page" {
			continue // a paged command takes no wrapper
		}
		wrapped := o.field + "Dropped"
		both := func(m *commandgen.Model, c *commandspec.Command) error {
			if o.apply == nil {
				return nil
			}
			return o.apply(m, c)
		}
		a.recipes = append(a.recipes, recipe{o.field, o.field, both}, recipe{wrapped, o.field, func(m *commandgen.Model, c *commandspec.Command) error {
			c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
			return both(m, c)
		}})
		name := strings.ToUpper(wrapped[:1]) + wrapped[1:]
		a.code += fmt.Sprintf("code.%s = func(_ *commands.Ctx, _ %sArgs, next func() error) error { _ = next(); return nil }\n", name, name)

		good := json.RawMessage(`{"Data":{"` + o.field + `":` + o.answer + `}}`)
		failed := json.RawMessage(`{"Errors":[{"message":"no","code":"BROKEN"}]}`)
		for _, answer := range []json.RawMessage{good, failed, broken(o.field, "null", "no"), broken(o.field, o.answer, "no")} {
			for _, more := range [][]string{nil, {"--json"}, {"-o", "yaml"}, {"-o", "table"}, {"-o", "typed"}, {"--jq", ".nope"}, {"--jq", ".[0].nope"}, {"--jq", "error"}, {"--jq", "keys[0]|.x"}, {"--select", "nope"}, {"--dry-run"}, {"--show-secrets"}, {"--nope"}} {
				line := run{App: a.name, Command: o.field, Args: append(slices.Clone(o.args), more...), Answers: []json.RawMessage{answer}}
				twin := line
				twin.Command = wrapped
				var plain seen
				runs = append(runs, job{line, func(got seen) { plain = got }}, job{twin, func(got seen) {
					got.Err = strings.ReplaceAll(got.Err, "Dropped", "")
					if got.Exit != plain.Exit || got.Out != plain.Out || got.Err != plain.Err || len(got.Sent) != len(plain.Sent) || got.Panic != plain.Panic {
						report.add(o.field+" | "+strings.Join(more, " "), fmt.Sprintf("$ %s\ngot       exit %d %s %s\nexpected  exit %d %s %s", twin.line(), got.Exit, got.Out, got.Err, plain.Exit, plain.Out, plain.Err))
					}
				}})
			}
		}
	}
	program := compile(t, []app{a}, func(name, why string) { t.Errorf("%s does not compile: %s", name, why) })
	program.play(t, slices.Values(runs))
	t.Logf("%d command lines", len(runs))
}
