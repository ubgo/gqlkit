package commandspec

import (
	"maps"
	"slices"
)

// BuiltinFormats are the formats every app of l has (yaml only when
// List.Output.YAML is on).
func BuiltinFormats(l *List) map[string]Format {
	m := map[string]Format{
		FormatJSON:  {Kind: FormatJSON},
		FormatTable: {Kind: FormatTable},
	}
	if IsTrue(l.Output.YAML) {
		m[FormatYAML] = Format{Kind: FormatYAML}
	}
	return m
}

// FormatNames lists the format names a command allows, sorted: its own
// list when it names one, else the built-ins, the app's and its own.
func FormatNames(l *List, c *Command) []string {
	if c != nil && c.Output != nil && len(c.Output.Formats) > 0 {
		return c.Output.Formats
	}
	names := map[string]bool{}
	for n := range BuiltinFormats(l) {
		names[n] = true
	}
	for n := range l.Output.Formats {
		names[n] = true
	}
	if c != nil && c.Output != nil {
		for n := range c.Output.Define {
			names[n] = true
		}
	}
	return slices.Sorted(maps.Keys(names))
}

// FormatDef is the definition of a format name for a command: its own
// Output.Define, then the app's Output.Formats, then a built-in.
func FormatDef(l *List, c *Command, name string) (Format, bool) {
	if c != nil && c.Output != nil {
		if f, ok := c.Output.Define[name]; ok && f != nil {
			return *f, true
		}
	}
	if f, ok := l.Output.Formats[name]; ok && f != nil {
		return *f, true
	}
	f, ok := BuiltinFormats(l)[name]
	return f, ok
}

// DefaultFormat is the format of a run that names none: the command's own
// default, else the app's for a terminal (tty) or a pipe; on a terminal
// with no default a list is a table and anything else JSON.
func DefaultFormat(l *List, c *Command, isList, tty bool) string {
	switch {
	case c != nil && c.Output != nil && c.Output.Default != "":
		return c.Output.Default
	case !tty:
		return l.Output.Default.Pipe
	case l.Output.Default.TTY != "":
		return l.Output.Default.TTY
	case isList:
		return FormatTable
	}
	return FormatJSON
}

// Tableable reports whether a command can print a table: its answer has
// rows (an object, a list of objects, or a configured table source) and
// one of its formats is a table.
func Tableable(l *List, c *Command) bool {
	rows := c.SelectPlaceholder != "" || (c.Output != nil && (c.Output.From != "" || len(c.Output.Columns) > 0))
	if !rows {
		return false
	}
	for _, name := range FormatNames(l, c) {
		if f, ok := FormatDef(l, c, name); ok && f.Kind == FormatTable {
			return true
		}
	}
	return false
}

// BuiltinFormatNames are the formats every app has; Output.Formats may not
// reuse them (a command's Output.Define may, for that command).
var BuiltinFormatNames = []string{FormatJSON, FormatYAML, FormatTable}
