package commands

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"text/template"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Check finds what a list and the app's Go code can get wrong together:
// custom commands, wrappers, hooks and go formats declared and not
// registered, or the other way round, and every jq path and template of
// the list that does not parse. Call it from a test: Run compares only the
// registrations (and panics on a mismatch), and a broken path would show
// when its command prints, after the request.
func (a *App) Check() error {
	return errors.Join(a.registrations(), a.expressions())
}

// registrations compares the names the list declares with the ones
// registered in Go, both ways.
func (a *App) registrations() error {
	var declared, registered []string
	for _, c := range a.list.Commands {
		if c.Custom == nil {
			continue
		}
		switch c.Custom.Mode {
		case commandspec.ModeWrap:
			declared = append(declared, "wrap "+c.Name)
		default:
			declared = append(declared, c.Custom.Mode+" "+c.Name)
		}
	}
	for name := range a.handlers {
		mode := commandspec.ModeAdd
		if c := a.list.Command(name); c != nil && c.Custom != nil {
			mode = c.Custom.Mode
		}
		registered = append(registered, mode+" "+name)
	}
	for name := range a.wrappers {
		registered = append(registered, "wrap "+name)
	}
	hookNames := map[string]bool{}
	for _, h := range append(slices.Clone(a.list.Hooks.Before), a.list.Hooks.After...) {
		hookNames[h.Hook] = true
	}
	for name := range hookNames {
		declared = append(declared, "hook "+name)
	}
	for name := range a.hooks {
		registered = append(registered, "hook "+name)
	}
	for _, f := range a.list.Output.Formats {
		if f.Kind == commandspec.FormatGo {
			declared = append(declared, "format "+f.Name)
		}
	}
	for _, c := range a.list.Commands {
		if c.Output == nil {
			continue
		}
		for _, f := range c.Output.Define {
			if f.Kind == commandspec.FormatGo {
				declared = append(declared, "format "+f.Name)
			}
		}
	}
	for name := range a.renderers {
		registered = append(registered, "format "+name)
	}
	slices.Sort(declared)
	slices.Sort(registered)
	declared = slices.Compact(declared)
	if slices.Equal(declared, registered) {
		return nil
	}
	var missing, extra []string
	for _, d := range declared {
		if !slices.Contains(registered, d) {
			missing = append(missing, d)
		}
	}
	for _, r := range registered {
		if !slices.Contains(declared, r) {
			extra = append(extra, r)
		}
	}
	return fmt.Errorf(errPrefix+"the command list and the Go registrations differ; declared but not registered: %v; registered but not declared: %v", missing, extra)
}

// expressions parses every jq path and template of the list.
func (a *App) expressions() error {
	var errs []string
	jq := func(where, expr string, vars ...string) {
		if expr == "" {
			return
		}
		if err := jqx.Check(expr, vars...); err != nil {
			errs = append(errs, where+": "+err.Error())
		}
	}
	columns := func(where string, cols []commandspec.Column) {
		for _, c := range cols {
			if c.Func == nil {
				jq(where+": column "+c.Title, c.Path)
			}
		}
	}
	formats := func(where string, defs map[string]*commandspec.Format) {
		for _, name := range sortedKeys(defs) {
			f, at := defs[name], where+"format "+name
			columns(at, f.Columns)
			jq(at+": From", f.From)
			jq(at+": Path", f.Path)
			for _, item := range []string{f.Key, f.Value} {
				if strings.HasPrefix(item, ".") {
					jq(at, item)
				}
			}
			if _, err := template.New(name).Parse(f.Text); err != nil {
				errs = append(errs, at+": "+err.Error())
			}
		}
	}
	l := a.list
	formats("", l.Output.Formats)
	jq("Errors.CodePath", l.Errors.CodePath)
	for _, name := range sortedKeys(l.Values) {
		if fb := l.Values[name].Fallback; fb != nil {
			jq("value "+name+": Fallback.Pick", fb.Pick, sortedKeys(l.Values)...)
		}
	}
	for _, name := range sortedKeys(l.Arguments) {
		if r := l.Arguments[name].Resolve; r != nil {
			jq("resolver "+name+": Pick", r.Pick, r.Uses...)
		}
	}
	for _, c := range l.Commands {
		at := "command " + c.Name + ": "
		if c.Output != nil {
			columns(at+"Output", c.Output.Columns)
			jq(at+"Output.From", c.Output.From)
			formats(at, c.Output.Define)
		}
		if c.Confirm != nil {
			jq(at+"Confirm.When", c.Confirm.When)
		}
		if p := c.Paging; p != nil {
			jq(at+"Paging.Items", p.Items)
			jq(at+"Paging.Next", p.Next)
			jq(at+"Paging.HasNext", p.HasNext)
			jq(at+"Paging.TotalPages", p.TotalPages)
		}
	}
	if len(errs) > 0 {
		return errors.New(errPrefix + strings.Join(errs, "\n"))
	}
	return nil
}
