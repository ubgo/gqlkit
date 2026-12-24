package commands

import (
	"cmp"
	"context"
	"errors"
	"io"
	"slices"
	"strings"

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
//   - beforeSend(doc) (stage_fit.go) refuses a format the request document's answer cannot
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
//     come (never with --jq: it sees the whole list); a wrapped or replaced
//     command, whose Go code gets them all first, writes the same lines.
//   - every print runs in printing (interrupt.go), which Ctrl-C ends at
//     once whatever the format does.
//
// Only this file (with stage_fit.go, the format's fit) writes answers, runs --jq over them, masks them, takes a
// page's items and decides exit 12 (TestOutputStageIsTheOnlyPrinter).
type stage struct {
	inv *invocation
	c   *commandspec.Command // nil: api graphql
	f   format
	// decided: the rows a document selects were checked against the format
	// (beforeSend), so an answer whose rows leave a field out (a type of a
	// union without it) is not checked for it again.
	decided bool
	// partial: the answer is not whole (its error follows it).
	partial bool
	// raw: a handler prints JSON text, which may be an answer's own.
	raw bool
	// atPaths: a value of the app's stands for the command's answer, so
	// its secret paths are masked beside the names.
	atPaths bool
	// lines: the value is the items of a paged run in a pipe, printed one a
	// line as a run that streams prints them.
	lines bool
	// toJSON: the default table cannot print this answer, so JSON does.
	toJSON bool
	// rowsLack is the field that picks the format's rows and that --select
	// left out, under --jq (rowsMissing).
	rowsLack string
	// ownFields: the table shows the fields of the --jq result in hand, not
	// the command's columns (columnsFit).
	ownFields bool
	// gives is what gave the answer in hand: the fields its document asks
	// for are the table's columns.
	gives heldRoot
	// ctx ends a print and out is where it writes (printing).
	ctx context.Context
	out io.Writer
}

// format is a resolved output format.
type format struct {
	name    string
	def     commandspec.Format
	compact bool // --json, beside -o json too, or Output.Pretty: one-line JSON
	// byDefault is a format no flag named: the command's or the app's
	// default. A default table whose rows have no plain field prints JSON.
	byDefault bool
}

// stageFor is the output stage of c (nil for api graphql); list says the
// printed value is a list (a list command, or a paged run's items).
func (inv *invocation) stageFor(c *commandspec.Command, list bool) (*stage, error) {
	if err := inv.printFlagsGiven(c); err != nil {
		return nil, err
	}
	f, err := inv.formatFor(c, list)
	if err != nil {
		return nil, err
	}
	if inv.g.jq != "" {
		if err := jqx.Check(inv.g.jq); err != nil {
			return nil, inv.jqError(err)
		}
	}
	if !f.byDefault && f.def.Kind == commandspec.FormatJSON {
		inv.did.jsonNamed.Store(true)
	}
	return &stage{inv: inv, c: c, f: f}, nil
}

// printFlagsGiven refuses -o, --jq or the command's format flag given empty
// (-o "$FORMAT" with FORMAT not set), as a value's flag is: the answer would
// print as if it was left out.
func (inv *invocation) printFlagsGiven(c *commandspec.Command) error {
	switch {
	case strings.TrimSpace(inv.g.output) == "" && inv.flagGiven(commandspec.FlagOutput):
		return emptyFlag(inv.withShort(inv.flagName(commandspec.FlagOutput)))
	case strings.TrimSpace(inv.g.jq) == "" && inv.flagGiven(commandspec.FlagJQ):
		return emptyFlag(specText(inv.flagName(commandspec.FlagJQ)))
	case c == nil:
		return nil
	}
	if f, ok := commandspec.CommandFormatFlag(inv.list, c); ok && inv.flags.Changed(f.Name) && strings.TrimSpace(inv.flags.String(f.Name)) == "" {
		return emptyFlag(inv.withShort("--" + f.Name))
	}
	return nil
}

// formatFor resolves the output format: -o / --json / the command's
// format flag, the command's default, then the terminal
// or pipe default. With --jq and no format named, a default that is a
// table prints JSON: the jq results have their own shape, which the
// command's columns do not fit (one value per line, as in a pipe).
func (inv *invocation) formatFor(c *commandspec.Command, isList bool) (format, error) {
	name, jqJSON, byDefault := "", false, false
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
		name = commandspec.FormatJSON
	default:
		byDefault = true
		tty := inv.app.tty(stdout)
		name = commandspec.DefaultFormat(inv.list, c, isList, tty)
		if f, ok := commandspec.FormatDef(inv.list, c, name); ok && f.Kind == commandspec.FormatTable && inv.g.jq != "" {
			name, jqJSON = commandspec.FormatJSON, true
		}
	}
	if c != nil && c.Output != nil && len(c.Output.Formats) > 0 && !jqJSON && !slices.Contains(c.Output.Formats, name) {
		return format{}, usage("%s: the format given is not one of %s", specText(c.Name), joined(c.Output.Formats, ", "))
	}
	if f, ok := commandspec.FormatDef(inv.list, c, name); ok {
		return format{name: name, def: f, compact: inv.g.json || !inv.pretty(), byDefault: byDefault}, nil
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
	return s.printing(func() error {
		items, err := s.maskedItems(keptPage{data: page, n: n})
		if err != nil {
			return s.inv.outputFailed(err)
		}
		for _, it := range items {
			if err := output.WriteJSONLine(s.out, it); err != nil {
				return s.inv.outputFailed(err)
			}
		}
		return nil
	})
}

// maskedItems is the kept items of a page, masked as the page is: the
// secret paths lead from the page.
func (s *stage) maskedItems(p keptPage) ([]any, error) {
	items, err := s.maskedPage(p.data, false)
	if err != nil {
		return nil, err
	}
	return items[:min(len(items), p.n)], nil
}

// maskedPage is every item of a page (real values), masked as the page is.
// A secret the items are in (the page, an object on the way to them)
// masks each of them: the list keeps its length.
func (s *stage) maskedPage(page any, byName bool) ([]any, error) {
	items, err := pageItems(s.c, page)
	if err != nil {
		return nil, err
	}
	return maskedItemsOf(s.masked(output.Clone(page), byName), s.c, len(items), s.inv.list.Secrets.Mask)
}

// maskedItemsOf is the n items of a masked page of c's.
func maskedItemsOf(page any, c *commandspec.Command, n int, mask string) ([]any, error) {
	items, err := output.MaskedItems(page, c.Paging.Items, mask)
	if err != nil || len(items) == n {
		return items, err
	}
	return slices.Repeat([]any{mask}, n), nil
}

// maskedPages is the kept items of pages of c's, each masked as its page is.
func (inv *invocation) maskedPages(c *commandspec.Command, pages []keptPage) (any, error) {
	out := []any{}
	for _, p := range pages {
		items, err := pageItems(c, p.data)
		if err == nil {
			items, err = maskedItemsOf(inv.mask(c, output.Clone(p.data), false), c, len(items), inv.list.Secrets.Mask)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, items[:min(len(items), p.n)]...)
	}
	return out, nil
}

// maskedAnswer is an answer (real values) masked, as this format prints
// it: every format but JSON and YAML prints the items of a page, as --all
// does. --jq reads the page.
func (s *stage) maskedAnswer(data any, byName bool) (any, error) {
	_, items := data.([]any)
	if items || data == nil || !s.readsPage() {
		return s.masked(output.Clone(data), byName), nil
	}
	return s.maskedPage(data, byName)
}

// readsPage reports whether this format prints the items of a page, which
// Paging.Items reads: every one but JSON and YAML, and not under --jq.
func (s *stage) readsPage() bool {
	return s.c != nil && s.c.Paging != nil && s.f.def.Kind != commandspec.FormatJSON && s.f.def.Kind != commandspec.FormatYAML && s.inv.g.jq == ""
}

// showsSecrets reports whether the command's secrets print in this format.
func (s *stage) showsSecrets() bool { return s.inv.showSecrets(s.c, s.f.def) }

// masked is a value with its secrets masked, unless they print in this
// format (showSecrets). byName masks by field name: a value whose shape
// the command's secret paths do not describe.
func (s *stage) masked(data any, byName bool) any {
	if s.showsSecrets() {
		return data
	}
	var own []heldRoot
	if byName && s.raw { // JSON text, which may be an answer's own bytes
		var pages []keptPage
		own, pages = s.inv.heldRoots(data)
		if len(own) == 1 {
			s.gives = own[0] // the table has the columns of the Result
		}
		if pages != nil {
			if items, err := s.inv.maskedPages(own[0].c, pages); err == nil {
				return s.inv.maskHeld(items)
			}
			own = nil
		}
	}
	if s.atPaths {
		data = s.inv.mask(s.c, data, false)
	}
	if byName {
		for _, root := range own {
			data = s.inv.mask(root.c, data, false)
		}
		if data = s.inv.maskHeld(data); len(own) > 0 {
			return data
		}
	}
	return s.inv.mask(s.c, data, byName)
}

// outputFailed is a printing failure: exit 12. After an answer a caller
// must know the request ran (a mutation changed data) and must not be
// retried for it; where the runner sent nothing (a dry run, describe, a
// handler's own value) the message says that.
func (inv *invocation) outputFailed(err error) error {
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) && e.Code != commandspec.CodeUsage {
		return err // exit 11 (partial), an exit 12 already made, and the app's own codes stay
	}
	why := specText("the output could not be printed (no request was sent): ")
	if inv.did.sent.Load() {
		why = "the request was answered, but printing it failed: "
	}
	return underPrefix(commandspec.CodeOutputFailed, commandspec.ExitOutputFailed, why, err)
}

// jsonHint is how the person asks for JSON on this command ("-o json"),
// with the output flag as it is mounted; where the app switched that off,
// --json by its name.
func (inv *invocation) jsonHint() specText {
	const name = commandspec.FormatJSON
	if n, ok := inv.mounted[inv.cmd][commandspec.FlagOutput]; ok {
		if f := inv.cmd.Flags().Lookup(n); f != nil && f.Shorthand != "" {
			return "-" + specText(f.Shorthand) + " " + name
		}
		return "--" + specText(n) + " " + name
	}
	if n, ok := inv.mounted[inv.cmd][commandspec.FlagJSON]; ok {
		return "--" + specText(n)
	}
	return "another output format"
}

// noColumns is the usage error of a table whose rows have no plain field.
func (inv *invocation) noColumns(c *commandspec.Command) error {
	if s, ok := inv.flagText(commandspec.FlagSelect); ok && inv.g.jq == "" {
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
		Partial:    s.partial,
		Mask:       inv.list.Secrets.Mask,
		NullsAsEmpty: func(n int) {
			inv.note("the %s format writes a null value as empty text (%s of them here)", specText(f.name), figure(n))
		},
	}
	if c != nil && c.Output != nil && !s.ownFields {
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
	if s.gives.doc != "" && f.def.Kind == commandspec.FormatTable && len(o.Columns) == 0 && len(f.def.Columns) == 0 && inv.g.jq == "" {
		if rows, missing := printedShape(inv.list, s.gives.c, s.gives.doc).at(cmp.Or(f.def.From, o.From)); !missing {
			o.Fields = rows.columns()
		}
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
	if lookups := inv.cache.newLookups(); len(lookups) > 0 {
		out.Set("lookups", lookups)
	}
	out.Set("operation", c.Field)
	out.Set("kind", cl.kind)
	out.Set("document", inv.shownDocument(cl.doc, nil))
	out.Set("variables", inv.shown(cl.vars, cl.secretVars, nil))
	if inv.question != "" {
		// The run's own question, asked once before all it sends: a command
		// its handler calls asks nothing.
		out.Set("confirm", inv.question)
	}
	if len(inv.unsure) > 0 {
		out.Set("confirmUnsure", inv.unsure)
	}
	return output.WriteShownJSON(inv.app.out, out)
}
