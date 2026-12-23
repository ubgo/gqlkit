package commands

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// format is a resolved output format.
type format struct {
	name    string
	def     commandspec.Format
	compact bool // --json or a pipe: one-line JSON
	// byDefault is a format no flag named: the command's or the app's
	// default. A default table whose rows have no plain field prints JSON.
	byDefault bool
}

// formatFor resolves the output format: -o / --json / the command's
// format flag, the command's default, then the terminal
// or pipe default. With --jq and no format named, a default that is a
// table prints JSON: the jq results have their own shape, which the
// command's columns do not fit (one value per line, as in a pipe).
func (inv *invocation) formatFor(c *commandspec.Command, isList bool) (format, error) {
	name, compact, jqJSON, byDefault := "", false, false, false
	if c != nil && c.Output != nil && c.Output.FormatFlag != "" {
		name = inv.flags.String(c.Output.FormatFlag)
	}
	if err := inv.formatFlagsAgree(c, name); err != nil {
		return format{}, err
	}
	switch {
	case name != "":
	case inv.g.output != "":
		name = inv.g.output
	case inv.g.json:
		name, compact = commandspec.FormatJSON, true
	default:
		byDefault = true
		tty := inv.app.tty(stdout)
		name = commandspec.DefaultFormat(inv.list, c, isList, tty)
		compact = !tty && (c == nil || c.Output == nil || c.Output.Default == "")
		if f, ok := commandspec.FormatDef(inv.list, c, name); ok && f.Kind == commandspec.FormatTable && inv.g.jq != "" {
			name, jqJSON = commandspec.FormatJSON, true
		}
	}
	if c != nil && c.Output != nil && len(c.Output.Formats) > 0 && !jqJSON && !slices.Contains(c.Output.Formats, name) {
		return format{}, usage("%s: format %q is not one of %s", c.Name, name, strings.Join(c.Output.Formats, ", "))
	}
	if f, ok := commandspec.FormatDef(inv.list, c, name); ok {
		return format{name: name, def: f, compact: compact || !inv.pretty(), byDefault: byDefault}, nil
	}
	return format{}, usage("unknown output format %q; use one of %s", name, strings.Join(commandspec.FormatNames(inv.list, c), ", "))
}

// formatFlagsAgree refuses two format flags that name different formats:
// the command's own format flag (named, its value) and -o, or either and
// --json, which is -o json. One of them would be dropped silently.
func (inv *invocation) formatFlagsAgree(c *commandspec.Command, named string) error {
	if named != "" && inv.g.output != "" && named != inv.g.output {
		return usage("--%s and %s choose different formats; pass one of them", c.Output.FormatFlag, inv.flagName(commandspec.FlagOutput))
	}
	if picked := cmp.Or(named, inv.g.output); inv.g.json && picked != "" && picked != commandspec.FormatJSON {
		return usage("%s and format %q choose different formats; pass one of them", inv.flagName(commandspec.FlagJSON), picked)
	}
	return nil
}

// jqError is the usage error of a --jq that fails: what went wrong, never
// the expression the person typed or a value of the answer.
func (inv *invocation) jqError(err error) error {
	reason := "it failed"
	var je *jqx.Error
	if errors.As(err, &je) {
		reason = je.Safe()
	}
	return usage("%s: %s", inv.flagName(commandspec.FlagJQ), reason)
}

// checkOutput refuses an unknown format or a broken --jq before anything is
// sent: after a mutation it is too late.
func (inv *invocation) checkOutput(c *commandspec.Command) error {
	if _, err := inv.formatFor(c, c != nil && c.List); err != nil {
		return err
	}
	if inv.g.jq != "" {
		if err := jqx.Check(inv.g.jq); err != nil {
			return inv.jqError(err)
		}
	}
	return nil
}

// pretty reports whether JSON is indented (List.Output.Pretty: always,
// never, or only on a terminal).
func (inv *invocation) pretty() bool {
	switch inv.list.Output.Pretty {
	case commandspec.PrettyAlways:
		return true
	case commandspec.PrettyNever:
		return false
	}
	return inv.app.tty(stdout)
}

// printResult writes a command's answer: mask, --jq, --limit, format.
// check: the format was not checked against the request before sending (a
// custom command's c.Print), so it is checked against the answer.
func (inv *invocation) printResult(c *commandspec.Command, r *Result, check bool) error {
	field := ""
	if c != nil && !commandspec.IsTrue(inv.list.Output.Unwrap) && !r.items {
		field = c.Field
	}
	if err := inv.print(c, output.Clone(r.data), r.items || c != nil && c.List, field, false, check); err != nil {
		return outputFailed(err)
	}
	if r.partial != nil {
		return r.partial
	}
	return nil
}

// print writes one value through the selected format, masked and cut to
// --limit. A field (List.Output.Unwrap off) puts the value back under its
// root field in JSON and YAML when no --jq is given; the other formats, and
// --jq in every format, read the value itself. byName masks a value whose shape the command's secret
// paths do not describe (a custom command's raw c.Print) by field name.
// check refuses a format the value cannot fill (printAs).
func (inv *invocation) print(c *commandspec.Command, data any, isList bool, field string, byName, check bool) error {
	f, err := inv.formatFor(c, isList)
	if err != nil {
		return err
	}
	if !inv.showSecrets(c, f.def) {
		data = inv.mask(c, data, byName)
	}
	if _, items := data.([]any); c != nil && c.Paging != nil && !items && f.def.Kind != commandspec.FormatJSON && f.def.Kind != commandspec.FormatYAML && inv.g.jq == "" {
		// A page run without --all: every format but JSON and YAML prints
		// the page's items, as --all does, after the masks (whose paths
		// lead from the page).
		items, err := output.Items(data, c.Paging.Items)
		if err != nil {
			return err
		}
		data = items
	}
	if inv.g.limit > 0 {
		data = truncate(data, inv.g.limit)
	}
	if f.byDefault && f.def.Kind == commandspec.FormatTable && inv.g.jq == "" && !output.TableFits(data, inv.writeOptions(c, f)) {
		// A table would print blank lines: rows whose every field is an
		// object or a list. The default gives way to JSON; a table named
		// with -o is refused (write).
		if jf, ok := commandspec.FormatDef(inv.list, c, commandspec.FormatJSON); ok {
			f.name, f.def = commandspec.FormatJSON, jf
		}
	}
	if field != "" && inv.g.jq == "" && (f.def.Kind == commandspec.FormatJSON || f.def.Kind == commandspec.FormatYAML) {
		// --jq sees the field's value in every format; its results print
		// as they are.
		o := newObject()
		o.Set(field, data)
		data = o
	}
	return inv.printAs(c, data, f, check)
}

// printAs writes a value that is ready to print: --jq, then the format.
// Before anything is written, a value no request document described (each
// --jq result, and with check the value itself) is checked as a document
// is before sending: a format that reads a field the rows lack fails
// instead of printing nothing.
func (inv *invocation) printAs(c *commandspec.Command, data any, f format, check bool) error {
	if inv.g.jq == "" {
		if check {
			if err := inv.checkShape(c, f, valueShape(data)); err != nil {
				return err
			}
		}
		return inv.write(c, data, f)
	}
	res, err := jqx.Run(inv.g.jq, output.Plain(data), nil)
	if err != nil {
		return inv.jqError(err)
	}
	for _, x := range res {
		if err := inv.checkShape(c, f, valueShape(x)); err != nil {
			return err
		}
	}
	for _, x := range res {
		err := inv.write(c, x, f)
		if errors.Is(err, output.ErrColumn) {
			// The answer came; the --jq result is not rows the table's
			// columns read. The cell's value stays out of the message.
			return usage("%s: a result is not a row the %s format's columns can read; print it with %s", inv.flagName(commandspec.FlagJQ), f.name, inv.formatHint(commandspec.FormatJSON))
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// formatHint is how the person names an output format on this command
// ("-o json"), with the output flag as it is mounted.
func (inv *invocation) formatHint(name string) string {
	if n, ok := inv.mounted[inv.cmd][commandspec.FlagOutput]; ok {
		if f := inv.cmd.Flags().Lookup(n); f != nil && f.Shorthand != "" {
			return "-" + f.Shorthand + " " + name
		}
		return "--" + n + " " + name
	}
	return "-o " + name
}

// write renders one value.
func (inv *invocation) write(c *commandspec.Command, data any, f format) error {
	err := output.Write(inv.app.out, data, inv.writeOptions(c, f))
	if errors.Is(err, output.ErrNoColumns) {
		if l, ok := data.([]any); ok && len(l) == 0 {
			return nil // no rows, so no columns to make: nothing to print
		}
		return inv.noColumns(c)
	}
	if errors.Is(err, output.ErrUsage) {
		return usage("%s", strings.TrimPrefix(err.Error(), output.ErrUsage.Error()+": "))
	}
	return err
}

// noColumns is the usage error of a table whose rows have no plain field.
func (inv *invocation) noColumns(c *commandspec.Command) error {
	msg := fmt.Sprintf("%s: the rows have no plain fields to show in a table; use %s", commandName(c), inv.formatHint(commandspec.FormatJSON))
	if s, ok := inv.flagText(commandspec.FlagSelect); ok {
		msg += ", or " + s + " with plain fields"
	}
	return usage("%s", msg)
}

// outputFailed is a printing failure after the request was answered: exit
// 12, so a caller knows the request ran (a mutation changed data) and
// must not be retried for it.
func outputFailed(err error) error {
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) && e.Code != commandspec.CodeUsage {
		return err // exit 11 (partial) and the app's own codes stay
	}
	msg := err.Error()
	if e != nil {
		msg = e.Message
	}
	return &Error{Code: commandspec.CodeOutputFailed, Message: "the request was answered, but printing it failed: " + msg, Exit: commandspec.ExitOutputFailed}
}

// commandName is the command's name in a message; api graphql has no
// list entry.
func commandName(c *commandspec.Command) string {
	if c == nil || c.Name == "" {
		return apiGraphQL
	}
	return c.Name
}

// writeOptions are the output settings of one value in format f.
func (inv *invocation) writeOptions(c *commandspec.Command, f format) output.Options {
	o := output.Options{
		Format:     f.def,
		Pretty:     !f.compact,
		MaxColumns: inv.list.Output.Table.MaxColumns,
		NoHeaders:  inv.g.noHeaders,
		TimeMode:   inv.list.Output.Table.Time,
		Now:        inv.app.now,
		Renderers:  inv.app.renderers,
	}
	if c != nil && c.Output != nil {
		o.Columns, o.From = c.Output.Columns, c.Output.From
	}
	if inv.g.selectSet != "" {
		// --select chose the fields: the table shows them (every row's
		// scalar fields), not the columns of the command's own selection.
		o.Columns = nil
	}
	if c != nil && inv.g.jq == "" {
		// Columns made from the rows follow the selection that was sent.
		// A paged command's selection is its items' (the generator wraps
		// it in the page), and by now its rows are the items (print).
		o.Selection = cmp.Or(inv.g.selectSet, c.SelectPlaceholder)
	}
	return o
}

// truncate keeps the first n items of a list answer (or its page items).
func truncate(data any, n int) any {
	if arr, ok := data.([]any); ok {
		if len(arr) > n {
			return arr[:n]
		}
		return arr
	}
	return data
}
