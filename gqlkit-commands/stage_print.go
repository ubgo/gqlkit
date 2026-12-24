package commands

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/ubgo/gqlkit/gqlkit/pkg/jqshape"
)

// The printing half of the output stage (stage.go): what a Result, a value of
// the app's and an answer go through to be written, masked, in one piece.

// printResult prints a *Result (a generated command's answer, the items a
// paged run collected, api graphql's data object, a handler's c.Print of
// a Call), through the stage of its command. running is the command that
// runs, whose stage prints a Result the app made. One whose Raw the app
// wrote prints that (printChanged).
func (inv *invocation) printResult(running *commandspec.Command, r *Result) error {
	if r == nil {
		if inv.g.dryRun {
			return nil // Ctx.Call gave none: the request is printed
		}
		return internal("the app printed a nil Result; Ctx.Call gives one only under --dry-run")
	}
	if r.held != nil {
		r.held.given.Store(true) // its error is returned below
	}
	if r.changed() {
		return inv.printChanged(running, r)
	}
	c := r.command
	s, err := inv.stageFor(c, r.items || c != nil && c.List)
	if err != nil {
		return inv.outputFailed(err)
	}
	s.partial, s.lines = r.partial != nil, inv.paged && s.streams()
	if r.doc != "" {
		// A Result printed by a handler: its document was not checked
		// against this format before it was sent.
		if err = s.keyMisfit(); err == nil && inv.g.jq == "" {
			err = s.answerFits(r.doc)
		}
	}
	if err == nil {
		err = s.printing(func() error { return s.printResult(r) })
	}
	if err != nil {
		err = inv.outputFailed(err)
		if r.partial != nil {
			return notWholeEither(err, r.partial)
		}
		return err
	}
	if r.partial != nil {
		return r.partial
	}
	return nil
}

// printChanged prints the Raw an app wrote into a Result: as any value of
// the app's, masked by field name, and where the command's secret paths
// still lead to one, there too. A partial answer keeps its exit 11.
func (inv *invocation) printChanged(running *commandspec.Command, r *Result) error {
	if len(bytes.TrimSpace(r.Raw)) == 0 {
		return internal("the app printed a Result with no answer; set its Raw to JSON (null for none)")
	}
	c, field := r.command, ""
	if c == nil {
		c = running
	}
	if c != nil && c.Field != "" && !r.items && !inv.paged && !commandspec.IsTrue(inv.list.Output.Unwrap) {
		field = c.Field
	}
	// The keys the document gave secret fields count by name.
	inv.written.add(r.doc)
	if c != nil {
		inv.written.add(c.Document)
	}
	err := inv.printAppValue(c, r.Raw, c != nil, field)
	switch {
	case r.partial == nil:
		return err
	case err != nil:
		return notWholeEither(err, r.partial)
	}
	return r.partial
}

func (s *stage) printResult(r *Result) error {
	// A document selected the answer's objects field by field, unless the
	// command answers a scalar (a JSON value).
	records := s.c == nil || s.c.SelectPlaceholder != ""
	if r.items || r.data != nil || s.c != nil && s.c.List {
		s.gives = heldRoot{s.c, r.doc} // one object that is null has no row, and so no table
	}
	if r.items {
		items := []any{}
		for _, p := range r.pages {
			kept, err := s.maskedItems(p)
			if err != nil {
				return s.inv.outputFailed(err)
			}
			items = append(items, kept...)
		}
		return s.inv.outputFailed(s.print(items, "", records))
	}
	field := ""
	if s.c != nil && !commandspec.IsTrue(s.inv.list.Output.Unwrap) {
		field = s.c.Field
	}
	data, err := s.maskedAnswer(r.data, false)
	if err != nil {
		return s.inv.outputFailed(err)
	}
	return s.inv.outputFailed(s.print(data, field, records))
}

// printValue prints a custom command's raw value (c.Print of anything but
// a *Result), masked by field name: no document described its shape.
func (inv *invocation) printValue(c *commandspec.Command, v any) error {
	return inv.printAppValue(c, v, false, "")
}

// printAppValue is printValue under a field (print says where it shows);
// atPaths: it is the Raw of a Result, masked at the command's secret paths
// too.
func (inv *invocation) printAppValue(c *commandspec.Command, v any, atPaths bool, field string) error {
	raw, isRaw := v.(json.RawMessage)
	if isRaw {
		raw = bytes.Clone(raw) // seen keeps it
	} else {
		b, err := json.Marshal(withLists(v))
		if err != nil {
			return inv.outputFailed(err)
		}
		raw = b
	}
	inv.seen.answer(raw)
	data, err := output.Decode(raw)
	if err != nil {
		return inv.outputFailed(err)
	}
	_, list := data.([]any)
	s, err := inv.stageFor(c, list)
	if err != nil {
		return inv.outputFailed(err)
	}
	s.raw, s.atPaths, s.lines = isRaw, atPaths, atPaths && inv.paged && s.streams()
	return s.printing(func() error {
		data, err := s.maskedAnswer(data, true)
		if err != nil {
			return inv.outputFailed(err)
		}
		return inv.outputFailed(s.print(data, field, false))
	})
}

// print writes one masked value through the stage's format, cut to
// --limit.
// A field (List.Output.Unwrap off) puts the value back under its root
// field in JSON and YAML when no --jq is given; the other formats, and
// --jq in every format, read the value itself. records: a document
// selected the value's objects field by field (output.Options.Records).
func (s *stage) print(data any, field string, records bool) error {
	inv, c := s.inv, s.c
	if inv.g.limit > 0 {
		data = truncate(data, inv.g.limit)
	}
	if inv.g.jq != "" {
		return s.printJQ(data)
	}
	if !s.toJSON {
		if err := s.fit(s.valueShape(data, records)); err != nil {
			return err
		}
	}
	if items, ok := data.([]any); ok && s.lines {
		return s.writeLines(items)
	}
	if s.toJSON {
		s.f.name = commandspec.FormatJSON
		s.f.def, _ = commandspec.FormatDef(inv.list, c, commandspec.FormatJSON)
	}
	if field != "" && (s.f.def.Kind == commandspec.FormatJSON || s.f.def.Kind == commandspec.FormatYAML) {
		o := newObject()
		o.Set(field, data)
		data = o
	}
	return s.write(data, records)
}

// printJQ runs --jq once over the value and prints each result, all or,
// when a format cannot print one of them, none. Under a table a plain
// result (a scalar, a list of plain values) prints as the text it is
// (output.WriteText); objects go through the command's columns where they
// have the fields those read (columnsFit), else each of their own plain
// fields is a column. A named format's own columns always hold (exit 12
// when they cannot read a row).
func (s *stage) printJQ(data any) error {
	res, err := jqx.RunContext(s.ctx, s.inv.g.jq, output.Exact(data), nil)
	if err != nil {
		return s.inv.jqError(err)
	}
	for _, x := range res {
		if s.f.def.Kind == commandspec.FormatTable && plainResult(x) {
			continue // printed as it is, with no columns
		}
		s.ownFields = !s.columnsFit(x)
		if s.picksNone(x, s.rowsFrom()) {
			return s.refused("it reads " + specText(s.rowsFrom()) + ", which finds no row" + s.ofJQ())
		}
		if err := s.misfit(s.valueShape(x, false)); err != nil {
			return err
		}
	}
	var out bytes.Buffer
	for i, x := range res {
		if s.f.def.Kind == commandspec.FormatTable && plainResult(x) {
			if err := output.WriteText(&out, x, s.inv.app.tty(stdout)); err != nil {
				return err
			}
			continue
		}
		s.ownFields = !s.columnsFit(x)
		o := s.writeOptions(false)
		o.Next = s.inv.printed.Load() || i > 0
		err := s.render(&out, x, o)
		if errors.Is(err, output.ErrColumn) {
			// The answer came; the --jq result is not rows the table's
			// columns read. The cell's value stays out of the message.
			return usage("%s: a result is not a row the %s format's columns can read; print it with %s", specText(s.inv.flagName(commandspec.FlagJQ)), specText(s.f.name), s.inv.jsonHint())
		}
		if err != nil {
			return err
		}
	}
	return s.flush(&out)
}

// columnsFit reports whether the command's own columns are for the rows of
// a --jq result: each reads a field that some row has, and none fails over
// a row. Else the result has a shape of its own (counts, a renamed field),
// which the columns would hide. A Go column alone reads no field we know of,
// so it stays.
func (s *stage) columnsFit(v any) bool {
	if s.f.def.Kind != commandspec.FormatTable || s.c == nil || s.c.Output == nil {
		return true
	}
	if _, missing := s.valueShape(v, false).at(s.c.Output.From); missing {
		return false
	}
	if s.picksNone(v, s.c.Output.From) {
		return false
	}
	rows, err := output.MaskedItems(v, s.c.Output.From, s.inv.list.Secrets.Mask)
	if err != nil || mixedRows(rows, s.inv.list.Secrets.Mask) {
		return false
	}
	shape := heldShape(output.Plain(rows))
	for _, col := range s.c.Output.Columns {
		if col.Func != nil {
			continue
		}
		if _, why := jqshape.Misses(col.Path, shape.oneRow(), true); why != "" {
			return false
		}
		for _, r := range rows {
			if _, err := jqx.Run(col.Path, output.Exact(r), nil); err != nil && !output.HoldsMask(r, s.inv.list.Secrets.Mask) {
				return false
			}
		}
	}
	return s.rowsMisfit(v, s.c.Output.From, s.c.Output.Columns) == nil // no row the columns read nothing of
}

// write prints one value, whole or, when it cannot be, not at all.
func (s *stage) write(data any, records bool) error {
	o := s.writeOptions(records)
	o.Next = s.inv.printed.Load()
	var out bytes.Buffer
	if err := s.render(&out, data, o); err != nil {
		return err
	}
	return s.flush(&out)
}

// writeLines writes each item as a JSON line, all or none.
func (s *stage) writeLines(items []any) error {
	var out bytes.Buffer
	for _, it := range items {
		if err := output.WriteJSONLine(&out, it); err != nil {
			return err
		}
	}
	return s.flush(&out)
}

// flush writes what was rendered to stdout.
func (s *stage) flush(out *bytes.Buffer) error {
	s.inv.printed.Store(true)
	if out.Len() == 0 {
		return nil
	}
	_, err := s.out.Write(out.Bytes())
	return err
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

// render writes one value to w with the given settings.
func (s *stage) render(w io.Writer, data any, o output.Options) error {
	err := output.Write(w, data, o)
	if errors.Is(err, output.ErrNoColumns) {
		if l, ok := data.([]any); ok && len(l) == 0 {
			return nil // no rows, so no columns to make: nothing to print
		}
		return s.inv.noColumns(s.c)
	}
	if errors.Is(err, output.ErrLine) {
		return underPrefix(commandspec.CodeUsage, commandspec.ExitUsage, "", err).then("; use %s", s.inv.jsonHint())
	}
	if errors.Is(err, output.ErrUsage) {
		return foreign(commandspec.CodeUsage, commandspec.ExitUsage, err)
	}
	return err
}
