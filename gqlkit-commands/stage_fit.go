package commands

import (
	"cmp"
	"slices"
	"text/template/parse"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The output stage's one check of whether a format can print an answer
// (misfit): over what a request's document selects before it is sent, over
// the document of a *Result a handler prints, and over a value in hand no
// document describes (a raw c.Print, a --jq result, a JSON scalar). See
// stage.go for the stage and rowShape for the shape both are read into.

// beforeSend refuses, before the request is sent, a format that cannot
// print what the document asks for. --jq results have shapes of their
// own, checked as they come; a default table gives way to JSON instead.
// An after hook of the command registered with AddsFields may add the
// field a format lacks, so then the answer decides, once it came.
func (s *stage) beforeSend(doc string) error {
	if s.inv.g.jq != "" {
		return nil
	}
	sh := printedShape(s.c, doc)
	s.decided = sh.known
	err := s.fit(sh)
	adds := func(h hookReg) bool { return h.adds }
	if (err != nil || s.toJSON) && slices.ContainsFunc(s.inv.hooksFor(s.inv.list.Hooks.After, commandName(s.c)), adds) {
		s.decided, s.toJSON = false, false
		return nil
	}
	return err
}

// fit is misfit for the format of this run: a default table that cannot
// print the value gives way to JSON (print), a format named, or a default
// of another kind, is refused.
func (s *stage) fit(sh rowShape) error {
	err := s.misfit(sh)
	if err != nil && s.f.byDefault && s.f.def.Kind == commandspec.FormatTable && s.inv.g.jq == "" {
		if _, ok := commandspec.FormatDef(s.inv.list, s.c, commandspec.FormatJSON); ok {
			s.toJSON = true
			return nil
		}
	}
	return err
}

// misfit is the one check of the stage: it refuses a format that cannot
// print a value of shape sh, what a document asks for (before sending) or
// a value in hand (an answer, a c.Print value, a --jq result: before it is
// written): a table of rows with no plain field, a key-value, lines or
// template format that reads a field the rows do not have, or a field of a
// list or of a plain value. An unknown shape passes.
func (s *stage) misfit(sh rowShape) error {
	f := s.f
	if f.def.Kind == commandspec.FormatTable {
		return s.tableMisfit(sh)
	}
	if !sh.known {
		return nil
	}
	reads := func(rows rowShape, path specText, bare bool) error {
		if sh.held && sh.records && s.decided {
			return nil
		}
		if why := unread(rows, path, bare); why != "" {
			return s.refused(why)
		}
		return nil
	}
	switch f.def.Kind {
	case commandspec.FormatKeyValue:
		rows, missing := sh.at(f.def.From)
		if missing {
			return s.refused("it reads " + specText(f.def.From) + ", which the answer does not have")
		}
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
			return s.refused(why)
		}
	}
	return nil
}

// refused is the usage error of a format that cannot print an answer.
func (s *stage) refused(why specText) error {
	return usage("%s: format %s cannot print this answer: %s; use %s", specText(commandName(s.c)), specText(s.f.name), why, s.inv.jsonHint())
}

// unread is why rows cannot give what a path reads, or "": the rows are
// plain values or lists, or none has the field. Unknown rows, an empty
// list's among them, and a path of other jq pass.
func unread(rows rowShape, path specText, bare bool) specText {
	fields := fieldsPath(string(path), bare)
	switch {
	case !rows.known || fields == "":
		return ""
	case rows.nested:
		return "it reads " + path + " of each row, and a row is a list"
	case rows.scalar:
		return "it reads " + path + " of each row, and a row is a plain value"
	case rows.fields != nil && rows.lacks(fields):
		return "it reads " + path + ", which the rows do not have"
	}
	return ""
}

// tableMisfit refuses a table that would print blank rows: rows with no
// plain field where the runner makes the columns, or rows the table's own
// columns cannot read. A format's columns are written for its rows, so a
// document must select each one's field; a command's, which --select or a
// hook's document may have left behind, one at least. In a value in hand
// every row must have a field one column reads, unless its document was
// checked (decided). A row that is null, a jq column that is no field path
// and a Go column are not checked.
func (s *stage) tableMisfit(sh rowShape) error {
	o := s.writeOptions(sh.records)
	cols, from := o.Columns, cmp.Or(o.Format.From, o.From)
	if len(o.Format.Columns) > 0 {
		cols = o.Format.Columns
	}
	if l, ok := sh.value.([]any); sh.held && ok && len(l) == 0 {
		return nil // no rows print nothing
	}
	rows, missing := sh.at(from)
	if missing {
		return s.refused("it reads " + specText(from) + ", which the answer does not have")
	}
	switch {
	case len(cols) == 0 && sh.held:
		if rows.nested || !output.TableFits(sh.value, o) {
			return s.inv.noColumns(s.c)
		}
		return nil
	case len(cols) == 0:
		if rows.known && (rows.nested || rows.fields != nil && !hasPlain(rows)) {
			return s.inv.noColumns(s.c)
		}
		return nil
	case sh.held && sh.records && s.decided:
		return nil
	case sh.held:
		return s.rowsMisfit(sh.value, from, cols)
	}
	var first specText
	read := false
	for _, col := range cols {
		why := specText("")
		if col.Func == nil {
			why = unread(rows, specText(col.Path), false)
		}
		read = read || why == ""
		first = cmp.Or(first, why)
	}
	if first != "" && (!read || len(s.f.def.Columns) > 0) {
		return s.refused(first)
	}
	return nil
}

// rowsMisfit refuses a value in hand with a row none of the columns can
// read.
func (s *stage) rowsMisfit(v any, from string, cols []commandspec.Column) error {
	rows, err := output.Items(v, from)
	if err != nil {
		return nil // the writer says why
	}
	row, columns := specText("a row"), "the "+specText(s.f.name)+" format's columns"
	if s.inv.g.jq != "" {
		row += " of the " + specText(s.inv.flagName(commandspec.FlagJQ)) + " result"
	}
	for _, r := range rows {
		if r == nil {
			continue
		}
		one := heldShape([]any{output.Plain(r)})
		reads := func(col commandspec.Column) bool {
			return col.Func != nil || unread(one, specText(col.Path), false) == ""
		}
		if slices.ContainsFunc(cols, reads) {
			continue
		}
		switch {
		case one.nested:
			return s.refused(row + " is a list, which " + columns + " cannot read")
		case one.scalar:
			return s.refused(row + " is a plain value, which " + columns + " cannot read")
		}
		return s.refused(row + " has no field " + columns + " read")
	}
	return nil
}

// heldAt is at for a value in hand: a null on the way is an empty list,
// as output.Items reads it, and a key that is not there (or a value that
// can have none) is missing. each is the path's field of every element of
// the list at names ("[.edges[].node]"), "" for a path of names alone.
func heldAt(v any, path string, names []string, each string) (sh rowShape, missing bool) {
	at := output.Exact(v)
	for _, n := range names {
		if at == nil {
			break
		}
		o, _ := at.(map[string]any)
		next, there := o[n]
		if !there {
			return rowShape{}, true
		}
		at = next
	}
	if list, _ := at.([]any); each != "" && len(list) > 0 {
		row := heldShape(list)
		if row.known && (row.scalar || row.nested || row.lacks(each)) {
			return rowShape{}, true
		}
	}
	rows, err := output.Items(v, path)
	if err != nil {
		return rowShape{}, false
	}
	return heldShape(output.Plain(rows)), false
}
