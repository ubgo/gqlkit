package commands

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/ubgo/gqlkit/gqlkit/pkg/jqshape"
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
	if err := s.keyMisfit(); err != nil {
		return err
	}
	if s.inv.g.jq != "" {
		s.rowsLack = s.rowsMissing(doc)
		return s.jqMisfit(doc)
	}
	return s.answerFits(doc)
}

// answerFits is beforeSend's check of the format against what the document
// asks for, for a Result a handler prints too.
func (s *stage) answerFits(doc string) error {
	if s.readsPage() && !s.fieldsAdded() {
		if err := s.inv.admitSelectItems(s.c, doc); err != nil {
			return err
		}
	}
	if err := s.rowsKept(doc); err != nil {
		return err
	}
	sh := printedShape(s.inv.list, s.c, doc)
	s.decided = sh.known
	err := s.fit(sh)
	if (err != nil || s.toJSON) && s.fieldsAdded() {
		s.decided, s.toJSON = false, false
		return nil
	}
	return err
}

// rowsFrom is the jq that picks the rows a table or key-value format prints:
// the format's own From, else for a table the command's.
func (s *stage) rowsFrom() string {
	if s.f.def.Kind == commandspec.FormatTable {
		o := s.writeOptions(false)
		return cmp.Or(o.Format.From, o.From)
	}
	return s.f.def.From
}

// rowsKept refuses a --select without a field that decides which rows of
// the command's own answer print (map(select(.live)), {{if .live}}): they
// would be left out, or stand in another order, without a word. A path of
// names that is not there is said by fit.
func (s *stage) rowsKept(doc string) error {
	missing := s.rowsMissing(doc)
	if missing == "" {
		return nil
	}
	return usage("%s must ask for %s, by which format %s picks the rows it prints; add it, or use %s", specText(s.inv.flagName(commandspec.FlagSelect)), specText(missing), specText(s.f.name), s.inv.jsonHint())
}

// rowsMissing is the first field by which the format picks rows of the
// command's own answer and which doc, made by --select, does not ask for;
// "" for none.
func (s *stage) rowsMissing(doc string) string {
	if s.c == nil || s.inv.g.selectSet == "" || doc == s.c.Document || s.fieldsAdded() {
		return ""
	}
	own, given := printedShape(s.inv.list, s.c, s.c.Document), printedShape(s.inv.list, s.c, doc)
	if text := s.f.def.Text; text != "" {
		if !given.list || !given.judged() || jqshape.TemplateSkips(text, own.whole()) != "" {
			return ""
		}
		return jqshape.TemplateSkips(text, given.whole())
	}
	from := s.rowsFrom()
	if output.PlainPath(from) {
		return ""
	}
	if own.made != nil { // named from the answer on
		own, given = answerShape(s.inv.list, s.c, s.c.Document), answerShape(s.inv.list, s.c, doc)
	}
	own.types = answerTypesOf(s.c.Answer) // a wrapper changes no type of the document
	given.list = false                    // the names lead on from an item
	for _, read := range jqshape.Fields(from, own.whole()) {
		path := strings.Trim(strings.ReplaceAll(read, "[]", ""), ".")
		if _, missing := given.at("." + path); missing {
			return path
		}
	}
	return ""
}

// picksNone reports whether the From at path leaves nothing of a --jq result
// that holds something, for it reads a field the result does not have.
func (s *stage) picksNone(v any, path string) bool {
	if output.PlainPath(path) {
		return false
	}
	if held, _ := output.Items(v, ""); len(held) == 0 {
		return false
	}
	rows, err := output.MaskedItems(v, path, s.inv.list.Secrets.Mask)
	if err != nil || len(rows) > 0 {
		return false
	}
	if s.rowsLack != "" {
		return true
	}
	_, why := jqshape.Misses(path, s.valueShape(v, false).whole(), true)
	return why != ""
}

// fieldsAdded reports whether an after hook of the command may add a field
// the document does not ask for (AddsFields).
func (s *stage) fieldsAdded() bool {
	return slices.ContainsFunc(s.inv.hooksFor(s.inv.list.Hooks.After, commandName(s.c)), func(h hookReg) bool { return h.adds })
}

// jqMisfit refuses a --jq that fails over every answer the document can
// have: a field of a plain value, the items of a number. It would end as
// exit 12 with the answer lost, after a mutation ran. One that finds null
// prints it, and a result's own shape is checked as it comes. What a
// wrapper or a hook that adds fields makes of the answer is not known.
func (s *stage) jqMisfit(doc string) error {
	if s.fieldsAdded() || s.wrapped() {
		return nil
	}
	sh := answerShape(s.inv.list, s.c, doc)
	if s.c != nil && s.c.Paging != nil && s.readsItems() {
		sh = pageShape(s.c, sh)
	}
	if _, why, fails := jqshape.Reads(s.inv.g.jq, sh.whole()); fails {
		return usage("%s fails over this answer: %s", specText(s.inv.flagName(commandspec.FlagJQ)), specText(why.Plain))
	}
	return nil
}

// readsItems reports whether --jq gets the items of all pages rather than
// one page.
func (s *stage) readsItems() bool {
	return s.c.Paging != nil && (s.inv.g.all || s.inv.g.limit > 0)
}

// wrapped reports whether the app's wrapper may change the answer.
func (s *stage) wrapped() bool { return s.c != nil && s.c.Custom != nil }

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
	if !sh.known && sh.made == nil {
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
		if rows.judged() && jqshape.Nothing(commandspec.FieldPath(f.def.Key), rows.oneRow()) {
			return s.refused("a row has no key: " + specText(f.def.Key) + " gives nothing")
		}
		if rows.judged() && commandspec.NamesVariables(f.def.Style) && jqshape.NoName(commandspec.FieldPath(f.def.Key), rows.oneRow()) != "" {
			return s.refused("a row's key (" + specText(f.def.Key) + ") is no text, so it names no variable")
		}
		return reads(rows, specText(f.def.Value), true)
	case commandspec.FormatLines:
		return reads(sh, specText(f.def.Path), false)
	case commandspec.FormatGo:
		return s.goMisfit(sh)
	case commandspec.FormatTemplate:
		rows, _ := sh.value.([]any)
		if mask := any(s.inv.list.Secrets.Mask); sh.held && (sh.value == mask || slices.Contains(rows, mask)) {
			return nil // a masked row reads as whatever the template takes it for
		}
		if why := specText(jqshape.TemplateReads(f.def.Text, sh.whole())); why != "" {
			return s.refused(why)
		}
	}
	return nil
}

// goMisfit refuses rows without a field a renderer in Go reads (the format's
// Columns). The runner cannot see what the renderer prints, so it asks for
// every one of them, of every row, also below a list (.envs[].name).
func (s *stage) goMisfit(sh rowShape) error {
	if sh.held && sh.records && s.decided {
		return nil
	}
	for _, rows := range s.eachRow(sh) {
		for _, col := range s.f.def.Columns {
			path := specText(col.Path)
			if names := fieldsPath(strings.ReplaceAll(col.Path, "[]", ""), false); names != "" && rows.fields != nil && rows.lacks(names) {
				return s.refused("it reads " + path + ", which the rows do not have")
			}
			if why := unread(rows, path, false); why != "" {
				return s.refused(why)
			}
		}
	}
	return nil
}

// eachRow is the shape of each row of a value in hand, so that a field one of
// them lacks is missing; a null or a masked row is none. A document has one
// shape for all rows.
func (s *stage) eachRow(sh rowShape) []rowShape {
	if !sh.held {
		return []rowShape{sh}
	}
	value := output.Plain(sh.value)
	rows, list := value.([]any)
	if !list {
		rows = []any{value}
	}
	var out []rowShape
	for _, r := range rows {
		if r != nil && r != any(s.inv.list.Secrets.Mask) {
			out = append(out, heldShape([]any{r}))
		}
	}
	return out
}

// keyMisfit refuses a key-value format whose key is, or may be, masked:
// one mask for the keys of several rows, or a row without a key. It is
// known from the document, so no answer decides it after a mutation ran.
func (s *stage) keyMisfit() error {
	f := s.f.def
	if f.Kind != commandspec.FormatKeyValue || s.inv.g.jq != "" || s.showsSecrets() {
		return nil
	}
	rows, plainRows := namesRead(f.From, false)
	if s.c != nil && s.c.Paging != nil {
		items, plain := namesRead(s.c.Paging.Items, false)
		if plainRows {
			rows = nil // a path of names over a list reads the list
		}
		rows, plainRows = slices.Concat(items, rows), plainRows && plain
	}
	key, plainKey := namesRead(f.Key, true)
	to := slices.Concat(rows, key)
	masks := func(p string) bool {
		secret := pathNamesOf(p)
		switch {
		case plainRows && (plainKey || len(secret) <= len(rows)):
			return len(secret) <= len(to) && slices.Equal(secret, to[:len(secret)])
		case len(secret) == 0:
			return s.c.SelectPlaceholder != "" // other jq finds no rows in a scalar
		}
		return slices.Contains(to, secret[len(secret)-1])
	}
	byName := s.inv.namedSecrets(s.c).Keys
	if s.c != nil && slices.ContainsFunc(s.inv.secretsOf(s.c).paths, masks) || slices.ContainsFunc(to, func(n string) bool { return byName[output.Fold(n)] }) {
		return s.refused("a row's key (" + specText(f.Key) + ") is or may be a secret, which is masked")
	}
	return nil
}

// namesRead is the field names a path of the format reads (bare: a bare
// name is a field), in order; plain is false for other jq than a path of
// names, whose names say no more than that they are read.
func namesRead(path string, bare bool) (names []string, plain bool) {
	if path == "" || path == "." || fieldsPath(path, bare) != "" || elementItems.MatchString(path) {
		return pathNamesOf(path), true
	}
	for _, m := range jqNames.FindAllStringSubmatch(path, -1) {
		names = append(names, m[1])
	}
	return names, false
}

// jqNames finds the field names a jq path reads: .name, ."name", ["name"].
var jqNames = regexp.MustCompile(`(?:\.\s*"?|\[\s*")([A-Za-z_][A-Za-z0-9_]*)`)

// pathNamesOf is the field names of a path: ".edges[].node" and
// "[.edges[].node]" are edges and node, "." and ".[]" none.
func pathNamesOf(path string) []string {
	return strings.FieldsFunc(path, func(r rune) bool { return strings.ContainsRune(".[]", r) })
}

// refused is the usage error of a format that cannot print an answer.
func (s *stage) refused(why specText) error {
	return usage("%s: format %s cannot print this answer: %s; use %s", specText(commandName(s.c)), specText(s.f.name), why, s.inv.jsonHint())
}

// unread is why rows cannot give what a path reads, or "": the rows are
// plain values or lists, or none has the field, or the path is other jq
// that fails or finds null whatever the rows hold (jqshape). Unknown rows,
// an empty list's among them, pass, and other jq over a value in hand: it
// says itself when it runs.
func unread(rows rowShape, path specText, bare bool) specText {
	fields := fieldsPath(string(path), bare)
	switch {
	case !rows.known || fields == "":
	case rows.nested:
		return "it reads " + path + " of each row, and a row is a list"
	case rows.scalar:
		return "it reads " + path + " of each row, and a row is a plain value"
	case rows.fields != nil && rows.lacks(fields):
		return "it reads " + path + ", which the rows do not have"
	}
	if !rows.judged() {
		return ""
	}
	text := string(path)
	if bare {
		text = commandspec.FieldPath(text)
	}
	if _, why, _ := jqshape.Reads(text, rows.oneRow()); why != nil {
		return "it reads " + path + ", and " + specText(why.Full)
	}
	return ""
}

// tableMisfit refuses a table that would print blank rows: rows with no
// plain field where the runner makes the columns, or rows the table's own
// columns cannot read: a document must select the field of each (--select
// drops the command's columns for its own). In a value in hand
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
		if items, err := output.MaskedItems(sh.value, from, o.Mask); err == nil && mixedRows(items, o.Mask) {
			return s.refused("some rows" + s.ofJQ() + " are objects and some are not")
		}
		return nil
	case len(cols) == 0:
		if rows.known && (rows.nested || rows.fields != nil && !rows.hasColumn()) {
			return s.inv.noColumns(s.c)
		}
		return nil
	case sh.held && sh.records && s.decided:
		return nil
	case sh.held:
		return s.rowsMisfit(sh.value, from, cols)
	}
	for _, col := range cols {
		if col.Func != nil {
			continue
		}
		if why := unread(rows, specText(col.Path), false); why != "" {
			return s.refused(why)
		}
	}
	return nil
}

// mixedRows reports whether some of the rows are objects and others plain
// values or lists: no columns read both. Nulls and masked rows go with
// either.
func mixedRows(rows []any, mask string) bool {
	objects, others := false, false
	for _, r := range rows {
		switch output.Plain(r).(type) {
		case nil:
		case map[string]any:
			objects = true
		default:
			others = others || r != any(mask)
		}
	}
	return objects && others
}

// ofJQ says that a value's rows are those of the --jq result, where they are.
func (s *stage) ofJQ() specText {
	if s.inv.g.jq == "" {
		return ""
	}
	return " of the " + specText(s.inv.flagName(commandspec.FlagJQ)) + " result"
}

// rowsMisfit refuses a value in hand with a row none of the columns can
// read.
func (s *stage) rowsMisfit(v any, from string, cols []commandspec.Column) error {
	rows, err := output.MaskedItems(v, from, s.inv.list.Secrets.Mask)
	if err != nil {
		return nil // the writer says why
	}
	row, columns := "a row"+s.ofJQ(), "the "+specText(s.f.name)+" format's columns"
	allFuncs := !slices.ContainsFunc(cols, func(col commandspec.Column) bool { return col.Func == nil })
	for _, r := range rows {
		if r == nil || r == any(s.inv.list.Secrets.Mask) {
			continue
		}
		one := heldShape([]any{output.Plain(r)})
		// What a Go column reads is not known, so it says nothing of a row
		// that has no field of the others.
		reads := func(col commandspec.Column) bool {
			return col.Func == nil && unread(one, specText(col.Path), false) == ""
		}
		if slices.ContainsFunc(cols, reads) || allFuncs {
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
// A masked secret on the way is the rows' own shape: not known.
func (s rowShape) heldAt(path string, names []string, each string) (sh rowShape, missing bool) {
	v := s.value
	at := output.Exact(v)
	for _, n := range names {
		if at == any(s.mask) {
			return rowShape{}, false
		}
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
		row := heldShape(slices.DeleteFunc(slices.Clone(list), func(x any) bool { return x == any(s.mask) }))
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
