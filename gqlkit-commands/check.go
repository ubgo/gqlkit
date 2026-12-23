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
	declared, registered := a.declared(), a.registered()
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

// declared is what the list asks the Go code for, sorted: "add NAME",
// "replace NAME", "wrap NAME", "hook NAME", "format NAME".
func (a *App) declared() []string {
	var out []string
	for _, c := range a.list.Commands {
		if c.Custom != nil {
			out = append(out, c.Custom.Mode+" "+c.Name)
		}
	}
	for _, h := range slices.Concat(a.list.Hooks.Before, a.list.Hooks.After) {
		out = append(out, "hook "+h.Hook)
	}
	formats := []map[string]*commandspec.Format{a.list.Output.Formats}
	for _, c := range a.list.Commands {
		if c.Output != nil {
			formats = append(formats, c.Output.Define)
		}
	}
	for _, defs := range formats {
		for _, f := range defs {
			if f.Kind == commandspec.FormatGo {
				out = append(out, "format "+f.Name)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// registered is what the app registered in Go, named as declared names it.
func (a *App) registered() []string {
	var out []string
	for name := range a.handlers {
		mode := commandspec.ModeAdd
		if c := a.list.Command(name); c != nil && c.Custom != nil {
			mode = c.Custom.Mode
		}
		out = append(out, mode+" "+name)
	}
	for name := range a.wrappers {
		out = append(out, commandspec.ModeWrap+" "+name)
	}
	for name := range a.hooks {
		out = append(out, "hook "+name)
	}
	for name := range a.renderers {
		out = append(out, "format "+name)
	}
	slices.Sort(out)
	return out
}

// expressions parses every jq path and template of the list.
func (a *App) expressions() error {
	x := &exprCheck{}
	l := a.list
	x.formats("", l.Output.Formats)
	x.jq("Errors.CodePath", l.Errors.CodePath)
	for _, name := range sortedKeys(l.Values) {
		if fb := l.Values[name].Fallback; fb != nil {
			x.jq("value "+name+": Fallback.Pick", fb.Pick, sortedKeys(l.Values)...)
		}
	}
	for _, name := range sortedKeys(l.Arguments) {
		if r := l.Arguments[name].Resolve; r != nil {
			x.jq("resolver "+name+": Pick", r.Pick, r.Uses...)
		}
	}
	for _, c := range l.Commands {
		x.command(c)
	}
	if len(x.errs) > 0 {
		return errors.New(errPrefix + strings.Join(x.errs, "\n"))
	}
	return nil
}

// exprCheck collects the jq paths and templates that do not parse.
type exprCheck struct{ errs []string }

// jq records expr when it does not parse with the given $variables.
func (x *exprCheck) jq(where, expr string, vars ...string) {
	if expr == "" {
		return
	}
	if err := jqx.Check(expr, vars...); err != nil {
		x.errs = append(x.errs, where+": "+err.Error())
	}
}

// columns checks the paths of columns that are not Go functions.
func (x *exprCheck) columns(where string, cols []commandspec.Column) {
	for _, c := range cols {
		if c.Func == nil {
			x.jq(where+": column "+c.Title, c.Path)
		}
	}
}

// formats checks the paths and templates of named formats.
func (x *exprCheck) formats(where string, defs map[string]*commandspec.Format) {
	for _, name := range sortedKeys(defs) {
		f, at := defs[name], where+"format "+name
		x.columns(at, f.Columns)
		x.jq(at+": From", f.From)
		x.jq(at+": Path", f.Path)
		for _, item := range []string{f.Key, f.Value} {
			if strings.HasPrefix(item, ".") {
				x.jq(at, item)
			}
		}
		if _, err := template.New(name).Parse(f.Text); err != nil {
			x.errs = append(x.errs, at+": "+err.Error())
		}
	}
}

// command checks one command's output, confirmation and paging paths.
func (x *exprCheck) command(c *commandspec.Command) {
	at := "command " + c.Name + ": "
	if c.Output != nil {
		x.columns(at+"Output", c.Output.Columns)
		x.jq(at+"Output.From", c.Output.From)
		x.formats(at, c.Output.Define)
	}
	if c.Confirm != nil {
		x.jq(at+"Confirm.When", c.Confirm.When)
	}
	if p := c.Paging; p != nil {
		x.jq(at+"Paging.Items", p.Items)
		x.jq(at+"Paging.Next", p.Next)
		x.jq(at+"Paging.HasNext", p.HasNext)
		x.jq(at+"Paging.TotalPages", p.TotalPages)
	}
}
