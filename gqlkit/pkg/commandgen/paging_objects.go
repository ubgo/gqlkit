package commandgen

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// A page is written into an object that nobody may have given. Where the object
// needs another field, it would be sent without it.

// pageNeeds are the other fields that the optional objects around a paged
// argument require, and that neither a hook nor the paging gives.
func (g *generator) pageNeeds(c *commandspec.Command, a *commandspec.Arg) []string {
	over := g.objectsOver(c, a)
	first := slices.IndexFunc(over, func(o object) bool { return !o.required })
	if first < 0 {
		return nil
	}
	var needs []string
	for _, o := range over[first:] {
		for _, f := range o.def.Fields {
			path := o.path + "." + f.Name
			paged := slices.ContainsFunc(pageArgs(c.Paging), func(p pagePart) bool { return leadsTo([]string{p.name}, path) })
			if !f.Type.NonNull || f.DefaultValue != nil || paged {
				continue
			}
			if x := g.argAt(c, path); x == nil || !g.alwaysSent(x) {
				needs = append(needs, path)
			}
		}
	}
	return needs
}

// argAt is the argument of a path, an object too, or nil below the flags.
func (g *generator) argAt(c *commandspec.Command, path string) *commandspec.Arg {
	if a := c.Arg(path); a != nil {
		return a
	}
	return c.Whole(path)
}

// allPageNeeds are the needs of every paged argument, or of those in one object.
func (g *generator) allPageNeeds(c *commandspec.Command, variable string) []string {
	var needs []string
	if c.Paging == nil {
		return nil
	}
	for _, p := range pageArgs(c.Paging) {
		if a := c.Arg(p.name); a != nil && (variable == "" || a.Var == variable) {
			needs = append(needs, g.pageNeeds(c, a)...)
		}
	}
	slices.Sort(needs)
	return slices.Compact(needs)
}

// checkPageNeeds refuses paging in an object whose other field nobody can give.
func (g *generator) checkPageNeeds(c *commandspec.Command) error {
	var errs []error
	for _, path := range g.allPageNeeds(c, "") {
		a := g.argAt(c, path)
		if a != nil && a.Fill != nil {
			errs = append(errs, fmt.Errorf("the setting Paging: a page needs %s, and %s gives it only where the object is given; use Fill", path, fillText(a.Fill)))
			continue
		}
		open := a != nil && has(a)
		for at := path; !open && strings.Contains(at, "."); {
			at = at[:strings.LastIndex(at, ".")]
			whole := c.Whole(at)
			open = whole != nil && has(whole)
		}
		if !open {
			errs = append(errs, fmt.Errorf("the setting Paging: a page needs %s, which nobody can give: it has no flag, and neither has an object around it", path))
		}
	}
	return errors.Join(errs...)
}

// pageNeeds refuses --all and --limit without a field that the object of the page
// requires. One request that sends no such object needs none.
func (w *fn) pageNeeds(whole *commandspec.Arg, obj string) {
	for _, path := range w.g.allPageNeeds(w.c, whole.Var) {
		field := strings.TrimPrefix(path, whole.Var+".")
		label := field
		if a := w.g.argAt(w.c, path); a != nil {
			label = w.label(a)
		} else if has(whole) {
			label += " in --" + whole.Flag
		}
		w.f.p("if (limitFlag.Given() || allFlag.Given()) && !%s.Has(%q) {\nreturn commands.Missing(%q)\n}", obj, field, label)
	}
}
