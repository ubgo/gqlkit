// Package hooks holds what the scenarios' generator settings share.
package hooks

import (
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Config groups commands by resource and gives fields down to depth a flag.
func Config(depth int, scalars map[string]string) commandgen.Config {
	return commandgen.Config{
		Naming:       commandgen.Naming{Command: commandgen.GroupVerb()},
		Scalars:      scalars,
		InputObjects: commandgen.InputObjects{Flatten: commandspec.Ptr(depth)},
	}
}

// Renames names commands by their root field.
func Renames(m *commandgen.Model, names map[string]string) []error {
	var errs []error
	for field, name := range names {
		errs = append(errs, m.Rename(field, name))
	}
	return errs
}

// Edit is m.Edit for a change that cannot fail.
func Edit(m *commandgen.Model, field string, f func(c *commandspec.Command)) error {
	return m.Edit(field, func(c *commandspec.Command) error { f(c); return nil })
}

// Add adds a command of the app's own.
func Add(m *commandgen.Model, name, summary string, spec commandspec.CustomSpec) *commandspec.Command {
	spec.Mode = commandspec.ModeAdd
	c := &commandspec.Command{Name: name, Kind: commandspec.KindCustom, Summary: summary, Custom: &spec}
	m.Add(c)
	return c
}

// KeyValues are formats over rows with a key and a value, by name and style.
func KeyValues(styles map[string]string) map[string]*commandspec.Format {
	formats := map[string]*commandspec.Format{}
	for name, style := range styles {
		formats[name] = &commandspec.Format{Kind: commandspec.FormatKeyValue, Key: "key", Value: "value", Style: style}
	}
	return formats
}

// IDs is a format of one id per line, which other commands take as words.
func IDs() *commandspec.Format {
	return &commandspec.Format{Kind: commandspec.FormatTemplate, Text: "{{range .}}{{.id}}\n{{end}}"}
}

// Probe is a generator run with one more hook that must fail saying fails,
// or succeed when that is empty.
func Probe(note, fails string, hook func(m *commandgen.Model) error) harness.Probe {
	return harness.Probe{Note: note, Fails: fails, Builds: fails == "", Opts: []commandgen.Option{commandgen.Hook(hook)}}
}

// Alone is Probe without the app's own hooks, for a setting they have.
func Alone(note, fails string, hook func(m *commandgen.Model) error) harness.Probe {
	x := Probe(note, fails, hook)
	x.Alone = true
	return x
}

// PositionalProbe makes an argument of field a word.
func PositionalProbe(note, field, arg, fails string) harness.Probe {
	return Probe(note, fails, func(m *commandgen.Model) error { return m.Positional(m.Field(field), arg) })
}

// ArgProbe sets something on an argument of field.
func ArgProbe(note, field, name, fails string, set func(a *commandspec.Arg)) harness.Probe {
	return Probe(note, fails, func(m *commandgen.Model) error { set(m.Field(field).Arg(name)); return nil })
}
