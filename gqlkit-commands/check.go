package commands

import (
	"errors"
	"slices"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Check finds what a list and the app's Go code can get wrong together:
// custom commands, wrappers, hooks and go formats declared and not
// registered, or the other way round, or registered as nil, and every jq path and template of
// the list that does not parse. Call it from a test: Run compares only the
// registrations (a mismatch ends every run with one exit-1 internal
// error line, before anything runs), and a broken path would show
// when its command prints, after the request.
func (a *App) Check() error {
	return errors.Join(a.registrations(), a.expressions())
}

// registrations compares the names the list declares with the ones
// registered in Go, both ways: an exit-1 internal error naming each
// difference, which Run writes as its one error line.
func (a *App) registrations() error {
	declared, registered, nils := a.declared(), a.registered(false), a.registered(true)
	if slices.Equal(declared, registered) {
		if len(nils) > 0 {
			return internal("registered as nil: %s; each needs a Go function", bracketed(nils))
		}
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
	if len(nils) == 0 {
		return internal("the command list and the Go registrations differ; declared but not registered: %s; registered but not declared: %s", bracketed(missing), bracketed(extra))
	}
	return internal("the command list and the Go registrations differ; declared but not registered: %s; registered but not declared: %s; registered as nil: %s", bracketed(missing), bracketed(extra), bracketed(nils))
}

// bracketed is declared or registered names as a list in brackets
// ("[add var rotate]"), as Check has always named them.
func bracketed(names []string) specText {
	return "[" + joined(names, " ") + "]"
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

// registered is what the app registered in Go, named as declared names it;
// with onlyNil, what it registered as nil.
func (a *App) registered(onlyNil bool) []string {
	var out []string
	add := func(name string, isNil bool) {
		if isNil || !onlyNil {
			out = append(out, name)
		}
	}
	for name, h := range a.handlers {
		mode := commandspec.ModeAdd
		if c := a.list.Command(name); c != nil && c.Custom != nil {
			mode = c.Custom.Mode
		}
		add(mode+" "+name, h == nil)
	}
	for name, w := range a.wrappers {
		add(commandspec.ModeWrap+" "+name, w == nil)
	}
	for name, h := range a.hooks {
		add("hook "+name, h.fn == nil)
	}
	for name, r := range a.renderers {
		add("format "+name, r == nil)
	}
	slices.Sort(out)
	return out
}

// expressions parses every jq path and template of the list, and refuses
// the command globs and ListVerb that name no command: the checks the
// generator runs (commandspec.CheckExpressions, CheckGlobs), for a list
// written or changed by hand.
func (a *App) expressions() error {
	if err := errors.Join(commandspec.CheckExpressions(a.list), commandspec.CheckGlobs(a.list)); err != nil {
		return errors.New(errPrefix + err.Error())
	}
	return nil
}
