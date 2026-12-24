package asks_test

import (
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

func asksProbes() []h.Probe {
	message := func(note, fails, text string) h.Probe {
		return hooks.Alone(note, fails, func(m *commandgen.Model) error {
			keep := m.Field("keep")
			keep.Arg("phrase").Secret, keep.Arg("in.pin").Secret = true, true
			keep.Confirm = &commandspec.Confirm{Message: text}
			return nil
		})
	}
	return []h.Probe{
		message("ok: a question that names nothing", "nope", "{nope}?"),
		message("ok: a secret in the question", "{phrase} is a secret", "P {phrase}?"),
		message("ok: one in an object", "in", "X {in}?"),
	}
}
