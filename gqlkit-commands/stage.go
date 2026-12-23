package commands

import (
	"cmp"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"text/template/parse"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The output stage: every answer a run prints goes through it, whichever
// command printed it (a generated query, list, page, --all collected or
// streamed, mutation; a custom command's c.Print of a raw value or a
// *Result; api graphql). Its contract:
//
//   - inv.stageFor(c, list) resolves the format (-o, --json, the command's
//     format flag and default, the terminal or pipe default) and checks the
//     --jq expression; call it before anything is sent, its errors are
//     exit 2.
//   - beforeSend(doc) refuses a format the request document's answer cannot
//     fill (exit 2, nothing sent). The document and a value in hand are read
//     into one shape model (rowShape) and checked by one check (misfit).
//   - printResult and printValue print after the request ran: mask (unless
//     --show-secrets or SecretsShow, never in the app's mask mode), take a
//     page's items for every format but JSON and YAML, cut to --limit, let
//     a default table that has nothing to show give way to JSON, run --jq
//     once over the value (with --all over every item), check each value
//     in hand by the same check, and write. Any failure there is exit 12
//     (outputFailed): the request ran. A partial answer's exit 11 follows.
//   - streams and streamPage: --all in a pipe writes JSON items as pages
//     come (never with --jq: it sees the whole list).
//
// Only this file writes answers, runs --jq over them, masks them, takes a
// page's items and decides exit 12 (TestOutputStageIsTheOnlyPrinter).
type stage struct {
	inv *invocation
	c   *commandspec.Command // nil: api graphql
	f   format
}

// format is a resolved output format.
type format struct {
	name    string
	def     commandspec.Format
	compact bool // --json or a pipe: one-line JSON
	// byDefault is a format no flag named: the command's or the app's
	// default. A default table whose rows have no plain field prints JSON.
	byDefault bool
}

// stageFor is the output stage of c (nil for api graphql); list says the
// printed value is a list (a list command, or a paged run's items).
func (inv *invocation) stageFor(c *commandspec.Command, list bool) (*stage, error) {
	f, err := inv.formatFor(c, list)
	if err != nil {
		return nil, err
	}
	if inv.g.jq != "" {
		if err := jqx.Check(inv.g.jq); err != nil {
			return nil, inv.jqError(err)
		}
	}
	inv.jsonNamed = inv.jsonNamed || !f.byDefault && f.def.Kind == commandspec.FormatJSON
	return &stage{inv: inv, c: c, f: f}, nil
}

// formatFor resolves the output format: -o / --json / the command's
// format flag, the command's default, then the terminal
// or pipe default. With --jq and no format named, a default that is a
// table prints JSON: the jq results have their own shape, which the
// command's columns do not fit (one value per line, as in a pipe).
func (inv *invocation) formatFor(c *commandspec.Command, isList bool) (format, error) {
	name, compact, jqJSON, byDefault := "", false, false, false
	if c != nil {
		if f, ok := commandspec.CommandFormatFlag(inv.list, c); ok {
			name = inv.flags.String(f.Name)
		}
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
		return format{}, usage("%s: the format given is not one of %s", specText(c.Name), joined(c.Output.Formats, ", "))
	}
	if f, ok := commandspec.FormatDef(inv.list, c, name); ok {
		return format{name: name, def: f, compact: compact || !inv.pretty(), byDefault: byDefault}, nil
	}
	return format{}, usage("unknown output format; use one of %s", joined(commandspec.FormatNames(inv.list, c), ", "))
}

// formatFlagsAgree refuses two format flags that name different formats:
// the command's own format flag (named, its value) and -o, or either and
// --json, which is -o json. One of them would be dropped silently.
func (inv *invocation) formatFlagsAgree(c *commandspec.Command, named string) error {
	output := inv.withShort(inv.flagName(commandspec.FlagOutput))
	if named != "" && inv.g.output != "" && named != inv.g.output {
		return usage("%s and %s choose different formats; pass one of them", inv.withShort("--"+c.Output.FormatFlag), output)
	}
	if picked := cmp.Or(named, inv.g.output); inv.g.json && picked != "" && picked != commandspec.FormatJSON {
		other := output
		if named != "" {
			other = inv.withShort("--" + c.Output.FormatFlag)
		}
		return usage("%s and %s choose different formats; pass one of them", specText(inv.flagName(commandspec.FlagJSON)), other)
	}
	return nil
}

// withShort is a flag as the running command mounted it ("--output")
// with its short form when it has one ("--output (-o)").
func (inv *invocation) withShort(flag string) specText {
	if f := inv.cmd.Flags().Lookup(strings.TrimPrefix(flag, "--")); f != nil && f.Shorthand != "" {
		return specText(flag) + " (-" + specText(f.Shorthand) + ")"
	}
	return specText(flag)
}

// jqError is the usage error of a --jq that fails: what went wrong, never
// the expression the person typed or a value of the answer.
func (inv *invocation) jqError(err error) error {
	return usage("%s: %s", specText(inv.flagName(commandspec.FlagJQ)), jqFailure(err))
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

// beforeSend refuses, before the request is sent, a format that cannot
// print what the document asks for. --jq results have shapes of their
// own, checked as they come; a default table gives way to JSON instead.
func (s *stage) beforeSend(doc string) error {
	if s.inv.g.jq != "" {
		return nil
	}
	return s.misfit(printedShape(s.c, doc))
}

// misfit is the one check of the stage: it refuses a format that cannot
// print a value of shape sh, what a document asks for (before sending) or
// a value in hand (an answer, a c.Print value, a --jq result: before it is
// written): a table of rows with no plain field, a key-value, lines or
// template format that reads a field the rows do not have, or a field of a
// list or of a plain value. An unknown shape passes.
func (s *stage) misfit(sh rowShape) error {
	c, f := s.c, s.f
	if f.def.Kind == commandspec.FormatTable {
		return s.tableMisfit(sh)
	}
	if !sh.known {
		return nil
	}
	refuse := func(why specText) error {
		return usage("%s: format %s cannot print this answer: %s; use %s", specText(commandName(c)), specText(f.name), why, s.inv.jsonHint())
	}
	reads := func(rows rowShape, path specText, bare bool) error {
		name := firstName(string(path), bare)
		switch {
		case !rows.known || name == "" || rows.fields == nil && !rows.scalar:
			// fields nil: an empty list in hand, whose rows are unknown.
			return nil
		case rows.scalar:
			return refuse("it reads " + path + " of each row, and a row is a plain value")
		case !hasField(rows, name):
			return refuse("it reads " + path + ", which the rows do not have")
		}
		return nil
	}
	switch f.def.Kind {
	case commandspec.FormatKeyValue:
		rows := sh.at(f.def.From)
		if err := reads(rows, specText(f.def.Key), true); err != nil {
			return err
		}
		return reads(rows, specText(f.def.Value), true)
	case commandspec.FormatLines:
		return reads(sh, specText(f.def.Path), false)
	case commandspec.FormatTemplate:
		t, err := parse.Parse("output", f.def.Text, "", "", nil)
		if err != nil {
			return nil // the template's own error comes when it runs
		}
		if why := specText(templateMisfit(t["output"].Root, shapeDot(sh))); why != "" {
			return refuse(why)
		}
	}
	return nil
}

// tableMisfit refuses a table whose rows have no plain field. A value in
// hand is laid out as the writer lays it out (a row per key of one object
// of objects no document selected); for a document, a table named with -o
// is refused, a default one gives way to JSON, and columns a hook or the
// format set decide for themselves.
func (s *stage) tableMisfit(sh rowShape) error {
	c, f := s.c, s.f
	if sh.held {
		if l, ok := sh.value.([]any); ok && len(l) == 0 || output.TableFits(sh.value, s.writeOptions(sh.records)) {
			return nil // no rows print nothing
		}
		return s.inv.noColumns(c)
	}
	if !sh.known || f.byDefault || len(f.def.Columns) > 0 || c != nil && c.Output != nil && len(c.Output.Columns) > 0 && s.inv.g.selectSet == "" {
		return nil
	}
	from := f.def.From
	if from == "" && c != nil && c.Output != nil {
		from = c.Output.From
	}
	if rows := sh.at(from); rows.known && !rows.scalar && rows.fields != nil && !hasPlain(rows) {
		return s.inv.noColumns(c)
	}
	return nil
}

// keptPage is one page of a collected run and how many of its items the
// run kept (the last page may be cut at the stop).
type keptPage struct {
	data any
	n    int
}

// pageItems is the items of one page of c's answer (real values).
func pageItems(c *commandspec.Command, page any) ([]any, error) {
	return output.Items(page, c.Paging.Items)
}

// streams reports whether a paged run prints each item as it comes: a
// pipe, JSON, List.Output.ListStream, and no --jq (which sees the whole
// list, as on a terminal).
func (s *stage) streams() bool {
	return !s.inv.app.tty(stdout) && commandspec.IsTrue(s.inv.list.Output.ListStream) && s.f.def.Kind == commandspec.FormatJSON && s.inv.g.jq == ""
}

// streamPage writes the first n items of a page as JSON lines, masked.
func (s *stage) streamPage(page any, n int) error {
	items, err := s.maskedItems(keptPage{data: page, n: n})
	if err != nil {
		return outputFailed(err)
	}
	for _, it := range items {
		if err := output.WriteJSONLine(s.inv.app.out, it); err != nil {
			return outputFailed(err)
		}
	}
	return nil
}

// maskedItems is the kept items of a page, masked as the page is: the
// secret paths lead from the page.
func (s *stage) maskedItems(p keptPage) ([]any, error) {
	page := s.masked(output.Clone(p.data), false)
	items, err := pageItems(s.c, page)
	if err != nil {
		return nil, err
	}
	return items[:min(len(items), p.n)], nil
}

// masked is a value with its secrets masked, unless they print in this
// format (showSecrets). byName masks by field name: a value whose shape
// the command's secret paths do not describe.
func (s *stage) masked(data any, byName bool) any {
	if s.inv.showSecrets(s.c, s.f.def) {
		return data
	}
	return s.inv.mask(s.c, data, byName)
}

// printResult prints a *Result (a generated command's answer, the items a
// paged run collected, api graphql's data object, a handler's c.Print of
// a Call), through the stage of its command.
func (inv *invocation) printResult(r *Result) error {
	c := r.command
	s, err := inv.stageFor(c, r.items || c != nil && c.List)
	if err != nil {
		return outputFailed(err)
	}
	if err := s.printResult(r); err != nil {
		return err
	}
	if r.partial != nil {
		return r.partial
	}
	return nil
}

func (s *stage) printResult(r *Result) error {
	// A document selected the answer's objects field by field, unless the
	// command answers a scalar (a JSON value).
	records := s.c == nil || s.c.SelectPlaceholder != ""
	if r.items {
		items := []any{}
		for _, p := range r.pages {
			kept, err := s.maskedItems(p)
			if err != nil {
				return outputFailed(err)
			}
			items = append(items, kept...)
		}
		return outputFailed(s.print(items, "", records))
	}
	field := ""
	if s.c != nil && !commandspec.IsTrue(s.inv.list.Output.Unwrap) {
		field = s.c.Field
	}
	return outputFailed(s.print(s.masked(output.Clone(r.data), false), field, records))
}

// printValue prints a custom command's raw value (c.Print of anything but
// a *Result), masked by field name: no document described its shape.
func (inv *invocation) printValue(c *commandspec.Command, v any) error {
	inv.seen.answers = append(inv.seen.answers, v)
	raw, ok := v.(json.RawMessage)
	if !ok {
		b, err := json.Marshal(v)
		if err != nil {
			return outputFailed(err)
		}
		raw = b
	}
	data, err := output.Decode(raw)
	if err != nil {
		return outputFailed(err)
	}
	_, list := data.([]any)
	s, err := inv.stageFor(c, list)
	if err != nil {
		return outputFailed(err)
	}
	return outputFailed(s.print(s.masked(data, true), "", false))
}

// print writes one masked value through the stage's format, cut to
// --limit. A page's items are taken for every format but JSON and YAML.
// A field (List.Output.Unwrap off) puts the value back under its root
// field in JSON and YAML when no --jq is given; the other formats, and
// --jq in every format, read the value itself. records: a document
// selected the value's objects field by field (output.Options.Records).
func (s *stage) print(data any, field string, records bool) error {
	inv, c, f := s.inv, s.c, s.f
	if _, items := data.([]any); c != nil && c.Paging != nil && !items && f.def.Kind != commandspec.FormatJSON && f.def.Kind != commandspec.FormatYAML && inv.g.jq == "" {
		// A page run without --all: every format but JSON and YAML prints
		// the page's items, as --all does, after the masks (whose paths
		// lead from the page).
		items, err := pageItems(c, data)
		if err != nil {
			return err
		}
		data = items
	}
	if inv.g.limit > 0 {
		data = truncate(data, inv.g.limit)
	}
	if f.byDefault && f.def.Kind == commandspec.FormatTable && inv.g.jq == "" && !output.TableFits(data, s.writeOptions(records)) {
		// A table would print blank lines: rows whose every field is an
		// object or a list. The default gives way to JSON; a table named
		// with -o is refused.
		if jf, ok := commandspec.FormatDef(inv.list, c, commandspec.FormatJSON); ok {
			s.f.name, s.f.def = commandspec.FormatJSON, jf
		}
	}
	if inv.g.jq != "" {
		return s.printJQ(data)
	}
	if err := s.misfit(valueShape(data, records)); err != nil {
		return err
	}
	if field != "" && (s.f.def.Kind == commandspec.FormatJSON || s.f.def.Kind == commandspec.FormatYAML) {
		o := newObject()
		o.Set(field, data)
		data = o
	}
	return s.write(data, records)
}

// printJQ runs --jq once over the value and prints each result. Every
// result is checked before any is written: a format that reads a field a
// result lacks fails instead of printing part of the results. In a table
// a plain result (a scalar, a list of plain values) prints alone; objects
// go through the table's columns (exit 12 when they cannot read them).
func (s *stage) printJQ(data any) error {
	res, err := jqx.Run(s.inv.g.jq, output.Exact(data), nil)
	if err != nil {
		return s.inv.jqError(err)
	}
	for _, x := range res {
		if err := s.misfit(valueShape(x, false)); err != nil {
			return err
		}
	}
	for _, x := range res {
		o := s.writeOptions(false)
		if s.f.def.Kind == commandspec.FormatTable && plainResult(x) {
			// A plain value prints alone, one per line: no table's columns
			// or From read a scalar, whoever made them.
			o.Columns, o.From, o.Format.Columns, o.Format.From = nil, "", nil, ""
		}
		err := s.writeWith(x, o)
		if errors.Is(err, output.ErrColumn) {
			// The answer came; the --jq result is not rows the table's
			// columns read. The cell's value stays out of the message.
			return usage("%s: a result is not a row the %s format's columns can read; print it with %s", specText(s.inv.flagName(commandspec.FlagJQ)), specText(s.f.name), s.inv.jsonHint())
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// write renders one value.
func (s *stage) write(data any, records bool) error {
	return s.writeWith(data, s.writeOptions(records))
}

// plainResult reports whether a --jq result is a plain value: a scalar,
// or a list none of whose items is an object.
func plainResult(x any) bool {
	switch t := x.(type) {
	case map[string]any:
		return false
	case []any:
		for _, it := range t {
			if _, obj := it.(map[string]any); obj {
				return false
			}
		}
	}
	return true
}

// writeWith renders one value with the given settings.
func (s *stage) writeWith(data any, o output.Options) error {
	err := output.Write(s.inv.app.out, data, o)
	if errors.Is(err, output.ErrNoColumns) {
		if l, ok := data.([]any); ok && len(l) == 0 {
			return nil // no rows, so no columns to make: nothing to print
		}
		return s.inv.noColumns(s.c)
	}
	if errors.Is(err, output.ErrUsage) {
		// The output package's reason names fields and kinds; the error
		// line replaces any value of the run in it.
		return foreign(commandspec.CodeUsage, commandspec.ExitUsage, strings.TrimPrefix(err.Error(), output.ErrUsage.Error()+": "))
	}
	return err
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
		return err // exit 11 (partial), an exit 12 already made, and the app's own codes stay
	}
	return underPrefix(commandspec.CodeOutputFailed, commandspec.ExitOutputFailed, "the request was answered, but printing it failed: ", err)
}

// jsonHint is how the person asks for JSON on this command ("-o json"),
// with the output flag as it is mounted.
func (inv *invocation) jsonHint() specText {
	const name = commandspec.FormatJSON
	if n, ok := inv.mounted[inv.cmd][commandspec.FlagOutput]; ok {
		if f := inv.cmd.Flags().Lookup(n); f != nil && f.Shorthand != "" {
			return "-" + specText(f.Shorthand) + " " + name
		}
		return "--" + specText(n) + " " + name
	}
	return "-o " + name
}

// noColumns is the usage error of a table whose rows have no plain field.
func (inv *invocation) noColumns(c *commandspec.Command) error {
	if s, ok := inv.flagText(commandspec.FlagSelect); ok {
		return usage("%s: the rows have no plain fields to show in a table; use %s, or %s with plain fields", specText(commandName(c)), inv.jsonHint(), specText(s))
	}
	return usage("%s: the rows have no plain fields to show in a table; use %s", specText(commandName(c)), inv.jsonHint())
}

// commandName is the command's name in a message; api graphql has no
// list entry.
func commandName(c *commandspec.Command) string {
	if c == nil || c.Name == "" {
		return apiGraphQL
	}
	return c.Name
}

// writeOptions are the output settings of one value in the stage's
// format; records as print says.
func (s *stage) writeOptions(records bool) output.Options {
	inv, c, f := s.inv, s.c, s.f
	o := output.Options{
		Format:     f.def,
		Pretty:     !f.compact,
		MaxColumns: inv.list.Output.Table.MaxColumns,
		NoHeaders:  inv.g.noHeaders,
		TimeMode:   inv.list.Output.Table.Time,
		Now:        inv.app.now,
		Renderers:  inv.app.renderers,
		Records:    records,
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

// printDryRun prints the request a real run would send through the app's
// Send (operation, document, variables with secrets redacted), with the
// lookups it would make first and the confirmation it would ask; nothing
// is sent.
func (inv *invocation) printDryRun(c *commandspec.Command, cl *call) error {
	if err := sendable(cl.doc, cl.vars); err != nil {
		return err
	}
	out := newObject()
	if len(inv.lookups) > 0 {
		out.Set("lookups", inv.lookups)
	}
	out.Set("operation", c.Field)
	out.Set("kind", cl.kind)
	out.Set("document", inv.shownDocument(cl.doc))
	out.Set("variables", inv.shown(cl.vars, cl.secretVars))
	msg, need, err := inv.confirmMessage(c, cl)
	if err != nil {
		// The real run fails there too: the dry run says so.
		return err
	}
	if need {
		out.Set("confirm", msg)
	}
	return output.WriteJSONLine(inv.app.out, out)
}
