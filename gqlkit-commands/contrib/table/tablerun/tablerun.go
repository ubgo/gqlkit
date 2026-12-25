// Package tablerun prints the table of a command with contrib/table.
package tablerun

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"text/tabwriter"
	"unicode"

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
	root.PersistentFlags().Bool(jsonFlag, false, "print the answer as json, the same as -o json")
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
		return errors.New("json or table")
	}
	*f = format(s)
	return nil
}

// Print prints data as JSON, or as a table of the rows at path with the
// columns "TITLE=path".
func Print(app *commands.App, format string, data json.RawMessage, path string, columns ...string) error {
	if format != "table" {
		return app.Print(data)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var answer any
	if err := dec.Decode(&answer); err != nil {
		return err
	}
	var rows []any
	if path == "" {
		rows = at(answer, nil)
	} else {
		rows = at(answer, strings.Split(path, "."))
	}
	w := tabwriter.NewWriter(app.Out(), 0, 0, 2, ' ', 0)
	paths := make([][]string, len(columns))
	for i, col := range columns {
		title, p, _ := strings.Cut(col, "=")
		paths[i] = strings.Split(p, ".")
		_, _ = fmt.Fprint(w, title, end(i, columns))
	}
	for _, row := range rows {
		for i, p := range paths {
			var cells []string
			for _, v := range at(row, p) {
				cells = append(cells, cell(v))
			}
			_, _ = fmt.Fprint(w, strings.Join(cells, ","), end(i, columns))
		}
	}
	return w.Flush()
}

func end(i int, columns []string) string {
	if i == len(columns)-1 {
		return "\n"
	}
	return "\t"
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
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)
}
