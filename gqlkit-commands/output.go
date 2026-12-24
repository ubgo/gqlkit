package commands

import (
	"io"

	"github.com/spf13/cobra"
)

// OutputSpec is how one command prints.
type OutputSpec struct {
	// Op is the operation whose answer is printed; nil for a command written
	// in Go.
	Op *Operation
	// Select adds --select.
	Select bool
	// Secrets adds --show-secrets.
	Secrets bool
	// Formats are the formats -o takes, in the order help names them.
	Formats []Format
	// Rows is jq that leads from the answer to the items a table, a template
	// or a key-value format prints: ".rows". "" is the answer itself.
	Rows string
	// Default is the format without -o. "" is JSON, and on a terminal Terminal.
	Default string
	// Terminal is the format without -o on a terminal: "table" for a list.
	// "" is indented JSON.
	Terminal string
	// FormatFlag is a second name for --output: "format,f".
	FormatFlag string
	// Without are flags of the runner this command does not have.
	Without []string
}

// Output prints the answers of one command.
type Output struct {
	app  *App
	spec OutputSpec
}

// Output gives cmd its output flags: --output, --json, --jq, and --select,
// --show-secrets, --no-headers and --dry-run where they do something.
func (a *App) Output(cmd *cobra.Command, spec OutputSpec) *Output { return &Output{app: a, spec: spec} }

// Print writes res in the chosen format; a nil res (a dry run) writes nothing.
// It returns the exit-11 error of an answer that came with errors.
func (o *Output) Print(c *Ctx, res *Result) error { return errStub }

// Format is one output format.
type Format struct {
	name string
}

// The formats of most commands.
var (
	JSON = Format{name: "json"}
	YAML = Format{name: "yaml"}
)

// Column is one column of a table.
type Column struct {
	title, path string
	cell        func(row map[string]any) string
}

// Col is a column that shows what the jq path finds in a row: ".user.name".
func Col(title, path string) Column { return Column{title: title, path: path} }

// ColFunc is a column whose text a function of the app makes from the row. A
// number in the row is a float64, or an int or *big.Int where that would round
// it.
func ColFunc(title string, cell func(row map[string]any) string) Column {
	return Column{title: title, cell: cell}
}

// Table is the format "table". Under --select or --jq the rows' plain fields
// are its columns where they lack a field these read.
func Table(columns ...Column) Format { return Format{name: "table"} }

// Template prints the answer through a Go text/template.
func Template(name, text string) Format { return Format{name: name} }

// KeyValue prints one line per item in a style (Dotenv, Shell, Plain,
// JSONObject, YAMLObject). key and value are jq paths in an item: ".key".
func KeyValue(name, style, key, value string) Format { return Format{name: name} }

// Renderer writes an answer in a format of the app's own.
type Renderer func(w io.Writer, data any) error

// GoFormat prints the answer with a function of the app.
func GoFormat(name string, render Renderer) Format { return Format{name: name} }
