package commandgen

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The checks of a setting whose needed part is missing: a column with
// nothing to show, a paging style without the argument it fills. Each would
// generate and fail, or do nothing, at every run. Parts another check
// needs anyway (a Fallback's Query, a format's Key) are told there.

// partsFit checks the parts of one command's settings.
func (g *generator) partsFit(c *commandspec.Command) []error {
	var errs []error
	if c.Document == "" && c.Kind != commandspec.KindCustom {
		errs = append(errs, misfit("Document", "it is empty, and a %s sends one", c.Kind))
	}
	if c.Custom != nil {
		for i, name := range c.Custom.Positional {
			if strings.TrimSpace(name) == "" {
				errs = append(errs, misfit(fmt.Sprintf("Custom.Positional[%d]", i), "it has no name, which help shows"))
			}
		}
	}
	if o := c.Output; o != nil {
		errs = append(errs, columnParts("Output", o.Columns)...)
		for _, name := range slices.Sorted(maps.Keys(o.Define)) {
			errs = append(errs, columnParts("format "+name, o.Define[name].Columns)...)
		}
	}
	if p := c.Paging; p != nil {
		if needs := pagingNeeds(p); needs != "" {
			errs = append(errs, misfit("Paging", "%s", needs))
		}
	}
	for i, a := range c.Args {
		if a.Name == "" {
			errs = append(errs, misfit(fmt.Sprintf("Args[%d]", i), "it has no Name"))
			continue
		}
		if a.Type == "" && c.Document != "" {
			errs = append(errs, inside("argument "+a.Name+": ", misfit("Type", "it is empty; give the type of the document's variable")))
		}
		if a.Bool != nil {
			errs = append(errs, boolParts(a)...)
		}
	}
	return errs
}

// columnParts checks that each column has something to show.
func columnParts(where string, cols []commandspec.Column) []error {
	var errs []error
	for i, col := range cols {
		if col.Func == nil && col.Path == "" {
			errs = append(errs, misfit(fmt.Sprintf("%s: Columns[%d]", where, i), "column %q has neither Path nor Func, so it can show nothing; name its field (commandspec.Columns(\"TITLE=field\")) or give it a Go function", col.Title))
		}
	}
	return errs
}

// boolParts checks the two texts of a switch.
func boolParts(a *commandspec.Arg) []error {
	var err error
	switch b := a.Bool; {
	case b.True == b.False:
		err = misfit("Bool", "True and False are both %q, so the switch says nothing", b.True)
	case b.True == "":
		err = misfit("Bool", "it has no True, the text --%s sends", a.Flag)
	case b.False == "":
		err = softError{misfit("Bool", "it has no False"), "--" + a.Flag + "=false sends an empty text"}
	}
	if err == nil {
		return nil
	}
	return one(inside("argument "+a.Name+": ", err))
}

// pagingNeeds says which part a paging style lacks, without which a run
// cannot ask for the next page or tell the last one; "" for none.
func pagingNeeds(p *commandspec.PagingSpec) string {
	switch p.Style {
	case commandspec.PagingCursor, commandspec.PagingRelay:
		if p.Cursor == "" || p.Next == "" {
			return "style " + p.Style + " needs Cursor and Next"
		}
	case commandspec.PagingOffset:
		if p.Offset == "" || p.Limit == "" {
			return "style offset needs Offset and Limit (a short page ends it)"
		}
	case commandspec.PagingPage:
		if p.Page == "" {
			return "style page needs Page (the argument that takes the page number)"
		}
		if p.HasNext == "" && p.TotalPages == "" && p.Limit == "" {
			return "style page needs HasNext, TotalPages or Limit (a short page ends it) to know where the pages end"
		}
	}
	return ""
}

// listPartsFit checks the parts of the list's own settings. A Prefix ""
// is every code no other one names.
func (g *generator) listPartsFit() []error {
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(g.list.Output.Formats)) {
		errs = append(errs, columnParts("format "+name, g.list.Output.Formats[name].Columns)...)
	}
	e := &g.list.Errors
	for _, code := range slices.Sorted(maps.Keys(e.Exits)) {
		if strings.TrimSpace(e.Exits[code]) == "" {
			errs = append(errs, misfit("Errors.Exits."+code, "it has no name, which help and describe show"))
		}
	}
	for _, code := range slices.Sorted(maps.Keys(e.Messages)) {
		if strings.TrimSpace(e.Messages[code]) == "" {
			errs = append(errs, misfit(fmt.Sprintf("Errors.Messages[%q]", code), "it is empty, so the error would say nothing; take it out for the server's own text"))
		}
	}
	for _, part := range []struct {
		name string
		has  bool
	}{{"Exact", hasEmpty(e.Exact)}, {"Segment", hasEmpty(e.Segment)}, {"Messages", hasEmpty(e.Messages)}} {
		if part.has {
			errs = append(errs, misfit("Errors."+part.name+`[""]`, "it names no code; an error without one maps by its HTTP status"))
		}
	}
	return errs
}

func hasEmpty[T any](m map[string]T) bool { _, has := m[""]; return has }
