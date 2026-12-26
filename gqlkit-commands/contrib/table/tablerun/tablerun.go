// Package tablerun prints the table of a command with contrib/table.
package tablerun

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"unicode"

	"github.com/rivo/uniseg"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// FlagP adds the flag for the format: json or table, and nothing else.
func FlagP(flags *pflag.FlagSet, name, short string) *string {
	f := format("json")
	flags.VarP(&f, name, short, "print the answer as json or table")
	return (*string)(&f)
}

const jsonFlag = "json"

// JSONFlag gives the root command --json, which every command inherits: the
// same as -o json where there is a table, and nothing where there is only
// JSON.
func JSONFlag(root *cobra.Command) {
	const help = "print the answer as json, the same as -o json"
	if f := root.PersistentFlags().Lookup(jsonFlag); f != nil { // a second generated package shares it
		if f.Usage != help {
			panic("commands: the root command has a flag --json of its own, and the table extension gives it one: take yours out")
		}
		return
	}
	root.PersistentFlags().Bool(jsonFlag, false, help)
}

// ReadJSONFlag sets the format flag called name to json when --json was
// given; the two may not contradict each other.
func ReadJSONFlag(cmd *cobra.Command, name string) error {
	if on, err := cmd.Flags().GetBool(jsonFlag); err != nil || !on {
		return err
	}
	f := cmd.Flags().Lookup(name)
	if f.Changed && f.Value.String() != "json" {
		return commands.Usage("--json and --%s %s contradict each other: give one", name, f.Value)
	}
	return f.Value.Set("json")
}

type format string

func (f *format) String() string { return string(*f) }
func (f *format) Type() string   { return "string" }

func (f *format) Set(s string) error {
	if s != "json" && s != "table" {
		return commands.Usage("json or table")
	}
	*f = format(s)
	return nil
}

// Print prints what the server sent, or a table of it when the person asked
// for one (Table).
func Print(app *commands.App, format string, response *commands.Response, path string, columns ...string) error {
	if format != "table" {
		return app.PrintBody(response.Body)
	}
	var data json.RawMessage
	if err := response.Decode(&data); err != nil {
		return err
	}
	return Table(app, data, path, columns...)
}

// Table prints a table of the rows at path in data, with the columns
// "TITLE=path".
func Table(app *commands.App, data json.RawMessage, path string, columns ...string) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var answer any
	if err := dec.Decode(&answer); err != nil {
		return err
	}
	rows := at(answer, strings.FieldsFunc(path, func(r rune) bool { return r == '.' }))
	titles, paths := make([]string, len(columns)), make([][]string, len(columns))
	for i, col := range columns {
		title, p, _ := strings.Cut(col, "=")
		titles[i], paths[i] = title, strings.Split(p, ".")
	}
	lines := [][]string{titles}
	for _, row := range rows {
		line := make([]string, len(paths))
		for i, p := range paths {
			var cells []string
			for _, v := range at(row, p) {
				cells = append(cells, cell(v))
			}
			line[i] = strings.Join(cells, ",")
		}
		lines = append(lines, line)
	}
	_, err := io.WriteString(app.Out(), aligned(lines))
	return err
}

// aligned puts the columns below each other, two spaces apart, by the places
// a text takes on the screen: a wide letter two, a combining accent none.
func aligned(lines [][]string) string {
	widths := make([]int, len(lines[0]))
	for _, line := range lines {
		for i, text := range line {
			widths[i] = max(widths[i], uniseg.StringWidth(text))
		}
	}
	var out strings.Builder
	for _, line := range lines {
		for i, text := range line {
			out.WriteString(text)
			if i < len(line)-1 {
				out.WriteString(strings.Repeat(" ", widths[i]-uniseg.StringWidth(text)+2))
			}
		}
		out.WriteString("\n")
	}
	return out.String()
}

// at are the values at a path; a list on the way or at the end gives each of
// its elements, and null gives none.
func at(v any, path []string) []any {
	switch t := v.(type) {
	case nil:
		return nil
	case []any:
		var all []any
		for _, e := range t {
			all = append(all, at(e, path)...)
		}
		return all
	case map[string]any:
		if len(path) > 0 {
			return at(t[path[0]], path[1:])
		}
	}
	return []any{v}
}

// cell is a value on one line, with nothing in it that moves the cursor.
func cell(v any) string {
	text, ok := v.(string)
	if !ok {
		b, _ := json.Marshal(v)
		text = string(b)
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return ' '
		}
		return r
	}, text)
}
