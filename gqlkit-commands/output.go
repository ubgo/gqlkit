package commands

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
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
func (a *App) Output(cmd *cobra.Command, spec OutputSpec) *Output {
	o := &Output{app: a, spec: spec}
	f := a.flagsOf(cmd)
	f.out = o
	names, table := make([]string, len(spec.Formats)), false
	for i, x := range spec.Formats {
		names[i] = x.f.Name
		table = table || x.f.Kind == commandspec.FormatTable
	}
	add := func(fits bool, flag *ownFlag, key, more string) {
		if fits && !without(spec.Without, key) {
			a.add(cmd, flag, key, more)
		}
	}
	add(true, &f.output, FlagOutput, strings.Join(names, ", "))
	add(true, &f.json, FlagJSON, "")
	add(true, &f.jq, FlagJQ, "")
	add(spec.Select, &f.sel, FlagSelect, "")
	add(spec.Secrets, &f.showSecrets, FlagShowSecrets, "")
	add(table, &f.noHeaders, FlagNoHeaders, "")
	add(spec.Op != nil, &f.dryRun, FlagDryRun, "")
	if name, short, _ := strings.Cut(spec.FormatFlag, ","); name != "" {
		f.format.name = name
		addOwn(cmd, &f.format, name, short, ownDocs[FlagOutput]+strings.Join(names, ", "))
	}
	return o
}

// Print ends a command with what Ctx.Do gave: it writes res in the chosen
// format, when there is one, and returns err. A partial answer is both.
func (o *Output) Print(c *Ctx, res *Result, err error) error {
	if res == nil {
		return err
	}
	return errors.Join(c.Print(res), err)
}

// Print writes v in the chosen format, after --jq. A *Result is masked as its
// operation says; any other value is printed as it is, so the handler masks.
func (c *Ctx) Print(v any) error {
	if err := c.ready(); err != nil {
		return err
	}
	res, isResult := v.(*Result)
	if !isResult {
		raw, err := output.Marshal(v)
		if err != nil {
			return internal("the value to print is no JSON: %v", err)
		}
		return c.printJSON(raw, nil, false)
	}
	if res == nil {
		return nil
	}
	return c.printJSON(res.raw, res.secrets, res.op != nil && res.op.ShowSecrets)
}

func (c *Ctx) printJSON(raw json.RawMessage, fields []SecretField, show bool) error {
	v, err := output.Decode(raw)
	if err != nil {
		return internal("the value to print is no JSON: %v", err)
	}
	f, err := c.flags.out.format(c.app, c.flags)
	if err != nil {
		return err
	}
	if c.masks(show, f) {
		v = maskIn(v, fields, c.app.set.Mask)
	}
	return c.show(v, f)
}

// masks is whether the secret fields of an answer are masked in a format. show
// says that the command is made to print them, which a table does not take
// part in: it is for people to look at.
func (c *Ctx) masks(show bool, f Format) bool {
	switch {
	case c.MaskSecrets():
		return true
	case c.flags.showSecrets.on():
		return false
	}
	return !show || f.f.Kind == commandspec.FormatTable
}

// show writes a masked value: --jq, then the format.
func (c *Ctx) show(v any, f Format) error {
	r := c.run
	r.printing.Lock()
	defer r.printing.Unlock()
	o := c.writeOptions()
	values := []any{v}
	if c.flags.jq.given {
		var err error
		if values, err = jqx.Run(r.ctx, c.flags.jq.text, output.Plain(v)); err != nil {
			return c.printError(err)
		}
		if f.f.Kind == commandspec.FormatTable && len(values) != 1 {
			values = []any{values}
		}
	}
	var text bytes.Buffer
	for _, x := range values {
		o.Next = r.printed
		err := f.f.Write(&text, x, o)
		if errors.Is(err, output.ErrNoColumns) && !c.flags.named() {
			err = JSON.f.Write(&text, x, o) // nobody asked for the table
		}
		if err != nil {
			return c.printError(err)
		}
		r.printed = true
	}
	_, err := r.out.Write(text.Bytes())
	return c.printError(err)
}

func (c *Ctx) writeOptions() output.Options {
	tty := c.app.terminal().Out
	o := output.Options{
		Context: c.run.ctx, Pretty: tty && !c.flags.json.on(), NoHeaders: c.flags.noHeaders.on(), Terminal: tty,
		PlainColumns: c.flags.reshapes() != "", Mask: c.app.set.Mask, Now: c.Now(), Note: c.run.note,
	}
	if c.flags.out != nil {
		o.Rows = c.flags.out.spec.Rows
	}
	return o
}

// printError is a failure to print an answer the server gave. It is no reason
// to send the request again, which its exit code says.
func (c *Ctx) printError(err error) error {
	if err == nil || c.run.ctx.Err() != nil {
		return err
	}
	return &Error{Code: CodeOutputFailed, Message: "the answer came, but printing it failed: " + err.Error(), Exit: ExitOutputFailed}
}

// named is whether the person chose the format.
func (f *runnerFlags) named() bool { return f.output.given || f.format.given || f.json.on() }

// format is the format of a run.
func (o *Output) format(a *App, f *runnerFlags) (Format, error) {
	if o == nil {
		return JSON, nil // a command without output flags
	}
	name, by := "", ""
	for _, flag := range []struct {
		*ownFlag
		says string
	}{{&f.output, f.output.text}, {&f.format, f.format.text}, {&f.json, commandspec.FormatJSON}} {
		if !flag.given || flag.toggle && !flag.on() {
			continue
		}
		if by != "" && flag.says != name {
			return Format{}, usage("--%s and --%s name different formats", by, flag.name)
		}
		name, by = flag.says, flag.name
	}
	if by == "" {
		name = o.spec.Default
		if name == "" && a.terminal().Out {
			name = o.spec.Terminal
		}
		if name == "" || f.reshapes() != "" && name != commandspec.FormatYAML && name != commandspec.FormatTable {
			name = commandspec.FormatJSON
		}
	}
	names := make([]string, len(o.spec.Formats))
	for i, x := range o.spec.Formats {
		names[i] = x.f.Name
		if x.f.Name == name {
			return x, f.fits(x)
		}
	}
	if by == "" {
		return JSON, nil // --jq or --select where the command has no format json
	}
	return Format{}, usage("there is no format %q here; use one of %s", name, strings.Join(names, ", "))
}

// reshapes is the flag that gives the answer other fields than the command asks
// for, "" when there is none.
func (f *runnerFlags) reshapes() string {
	switch {
	case f.sel.given:
		return f.sel.name
	case f.jq.given:
		return f.jq.name
	}
	return ""
}

// fits refuses --select and --jq with a format that reads fields of its own.
func (f *runnerFlags) fits(x Format) error {
	by := f.reshapes()
	switch x.f.Kind {
	case commandspec.FormatJSON, commandspec.FormatYAML, commandspec.FormatTable:
		return nil
	}
	if by == "" {
		return nil
	}
	return usage("--%s changes the fields, and the format %s reads its own; use it with -o json, yaml or table", by, x.f.Name)
}

// Format is one output format.
type Format struct{ f output.Format }

// The formats of most commands.
var (
	JSON = Format{output.Format{Name: "json", Kind: commandspec.FormatJSON}}
	YAML = Format{output.Format{Name: "yaml", Kind: commandspec.FormatYAML}}
)

// Column is one column of a table.
type Column struct{ c output.Column }

// Col is a column that shows what the jq path finds in a row: ".user.name".
func Col(title, path string) Column { return Column{output.Column{Title: title, Path: path}} }

// ColFunc is a column whose text a function of the app makes from the row. A
// number in the row is a float64, or an int or *big.Int where that would round
// it.
func ColFunc(title string, cell func(row map[string]any) string) Column {
	return Column{output.Column{Title: title, Cell: cell}}
}

// Table is the format "table". Under --select and --jq the plain fields of the
// rows are its columns.
func Table(columns ...Column) Format {
	f := output.Format{Name: "table", Kind: commandspec.FormatTable}
	for _, c := range columns {
		f.Columns = append(f.Columns, c.c)
	}
	return Format{f}
}

// Template prints the answer through a Go text/template.
func Template(name, text string) Format {
	return Format{output.Format{Name: name, Kind: commandspec.FormatTemplate, Template: text}}
}

// KeyValue prints one line per item in a style (Dotenv, Shell, Plain,
// JSONObject, YAMLObject). key and value are paths of fields in an item:
// "owner.name".
func KeyValue(name, style, key, value string) Format {
	return Format{output.Format{Name: name, Kind: commandspec.FormatKeyValue, Style: style, Key: key, Value: value}}
}

// Renderer writes an answer in a format of the app's own.
type Renderer func(w io.Writer, data any) error

// GoFormat prints the answer with a function of the app.
func GoFormat(name string, render Renderer) Format {
	return Format{output.Format{Name: name, Kind: commandspec.FormatGo, Render: render}}
}
