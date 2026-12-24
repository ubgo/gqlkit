package hooks

import (
	"fmt"
	"maps"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Define gives a format to the commands of these root fields, beside the
// output settings they have.
func Define(m *commandgen.Model, name string, f commandspec.Format, fields ...string) error {
	for _, field := range fields {
		c := m.Field(field)
		if c == nil {
			return fmt.Errorf("no command for the field %s", field)
		}
		DefineOn(c, map[string]*commandspec.Format{name: &f})
	}
	return nil
}

// DefineOn gives formats to one command.
func DefineOn(c *commandspec.Command, formats map[string]*commandspec.Format) {
	if c.Output == nil {
		c.Output = &commandspec.CommandOutput{}
	}
	if c.Output.Define == nil {
		c.Output.Define = map[string]*commandspec.Format{}
	}
	maps.Copy(c.Output.Define, formats)
}

// Template is a template format.
func Template(text string) commandspec.Format {
	return commandspec.Format{Kind: commandspec.FormatTemplate, Text: text}
}

// Pairs is a key-value format of a style.
func Pairs(style, key, value string) commandspec.Format {
	return commandspec.Format{Kind: commandspec.FormatKeyValue, Style: style, Key: key, Value: value}
}
