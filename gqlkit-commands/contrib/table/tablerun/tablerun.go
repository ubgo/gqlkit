// Package tablerun prints the table of a command with contrib/table.
package tablerun

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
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
		return errors.New("write json or table")
	}
	*f = format(s)
	return nil
}

// Print prints what the server sent, or a table of it when the person asked
// for one: a row for each value at path below the root field in data. A body
// that holds several answers, as the pages of a list, gives one table.
func Print(app *commands.App, format string, body []byte, root, path string, columns ...string) error {
	if format != "table" {
		return app.PrintBody(body)
	}
	var answers []any
	for dec := decoder(body); ; {
		var answer struct{ Data map[string]any }
		err := dec.Decode(&answer)
		if err == io.EOF && len(answers) > 0 {
			return table(app, answers, strings.TrimSuffix(root+"."+path, "."), columns)
		}
		if err != nil || answer.Data == nil {
			return &commands.Error{Code: commands.CodeError, Message: "the server's answer has no data to make a table of", Body: body}
		}
		if !has(answer.Data, strings.Split(root+"."+path, ".")) {
			return &commands.Error{Code: commands.CodeError, Message: "the server's answer has no " + strings.TrimSuffix(root+"."+path, ".") + " to make a table of: the query has to ask for it", Body: body}
		}
		answers = append(answers, answer.Data)
	}
}

// Table prints a table of the rows in data, a JSON list, with the columns
// "TITLE=path", or "path" alone.
func Table(app *commands.App, data []byte, columns ...string) error {
	var rows any
	if err := decoder(data).Decode(&rows); err != nil {
		return err
	}
	return table(app, rows, "", columns)
}

// Column is a column as "TITLE=path"; one that is a path alone gets its last
// word as the title: "owner.lastSeen" is "LAST SEEN=owner.lastSeen".
func Column(col string) string {
	if strings.Contains(col, "=") {
		return col
	}
	title := words.ReplaceAllString(col[strings.LastIndex(col, ".")+1:], "$1$3 $2$4")
	return strings.ToUpper(strings.TrimSpace(strings.ReplaceAll(title, "_", " "))) + "=" + col
}

var words = regexp.MustCompile(`([a-z0-9])([A-Z])|([A-Z])([A-Z][a-z])`)

func decoder(text []byte) *json.Decoder {
	dec := json.NewDecoder(bytes.NewReader(text))
	dec.UseNumber() // each digit as the server sent it
	return dec
}

func table(app *commands.App, answer any, path string, columns []string) error {
	rows := at(answer, strings.FieldsFunc(path, func(r rune) bool { return r == '.' }))
	titles, paths := make([]string, len(columns)), make([][]string, len(columns))
	for i, col := range columns {
		title, p, _ := strings.Cut(Column(col), "=")
		titles[i], paths[i] = title, strings.Split(p, ".")
	}
	lines := [][]string{titles}
	for _, row := range rows {
		line := make([]string, len(paths))
		for i, p := range paths {
			if _, object := row.(map[string]any); !object { // a plain value is every column
				p = nil
			}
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
// a text takes on the screen: a wide letter two, a combining accent none. A
// text of more than 200 places moves its own row only.
func aligned(lines [][]string) string {
	widths := make([]int, len(lines[0]))
	for _, line := range lines {
		for i, text := range line {
			if width := uniseg.StringWidth(text); width <= 200 {
				widths[i] = max(widths[i], width)
			}
		}
	}
	var out strings.Builder
	for _, line := range lines {
		for i, text := range line {
			out.WriteString(text)
			if i < len(line)-1 {
				out.WriteString(strings.Repeat(" ", max(0, widths[i]-uniseg.StringWidth(text))+2))
			}
		}
		out.WriteString("\n")
	}
	return out.String()
}

// has reports whether every object on the way has the field of the path. null
// and an empty list have no rows, which is an answer.
func has(v any, path []string) bool {
	if len(path) == 0 || path[0] == "" || v == nil {
		return true
	}
	if list, ok := v.([]any); ok {
		return !slices.ContainsFunc(list, func(e any) bool { return !has(e, path) })
	}
	object, _ := v.(map[string]any)
	next, ok := object[path[0]]
	return ok && has(next, path[1:])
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
	if len(path) > 0 { // below a plain value there is nothing
		return nil
	}
	return []any{v}
}

// cell is a value on one line, with nothing in it that moves the cursor.
func cell(v any) string {
	text, ok := v.(string)
	if !ok {
		b, _ := commands.JSON(v)
		text = string(b)
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return ' '
		}
		return r
	}, text)
}
