package commandspec

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"text/template"

	"github.com/itchyny/gojq"
	"github.com/ubgo/gqlkit/gqlkit/pkg/jqshape"
)

// Expression is one jq path or template of a list, where it is set and
// the $variables it may use.
type Expression struct {
	// Where names the setting: "command order list: Confirm.When".
	Where string
	// Text is the jq expression, or the template's text.
	Text string
	// Template marks a Go template (a template format's Text).
	Template bool
	// Vars are the $variables a jq expression may use (a Fallback.Pick
	// sees the values, a resolver's Pick its Uses).
	Vars []string
}

// Expressions are every jq path and template of the list, by where they
// are set: the formats' paths and templates (the list's and each
// command's), table columns, Output.From, Errors.CodePath, the values'
// Fallback.Pick and the resolvers' Pick, each command's Confirm.When and
// its paging paths. CheckExpressions parses them all; the generator and
// the runner's App.Check read this one list.
func Expressions(l *List) []Expression {
	var out []Expression
	add := func(where, text string, vars ...string) {
		if text != "" {
			out = append(out, Expression{Where: where, Text: text, Vars: vars})
		}
	}
	columns := func(where string, cols []Column) {
		for _, c := range cols {
			if c.Func == nil {
				add(where+": column "+c.Title, c.Path)
			}
		}
	}
	formats := func(where string, defs map[string]*Format) {
		for _, name := range sortedNames(defs) {
			f, at := defs[name], where+"format "+name
			if f == nil {
				continue
			}
			columns(at, f.Columns)
			add(at+": From", f.From)
			add(at+": Path", f.Path)
			add(at+": Key", FieldPath(f.Key))
			add(at+": Value", FieldPath(f.Value))
			if f.Text != "" {
				out = append(out, Expression{Where: at + ": Text", Text: f.Text, Template: true})
			}
		}
	}
	formats("", l.Output.Formats)
	add("Errors.CodePath", l.Errors.CodePath)
	values := sortedNames(l.Values)
	for _, name := range values {
		if fb := l.Values[name].Fallback; fb != nil {
			add("value "+name+": Fallback.Pick", fb.Pick, values...)
		}
	}
	for _, name := range sortedNames(l.Arguments) {
		if r := l.Arguments[name].Resolve; r != nil {
			add("resolver "+name+": Pick", r.Pick, r.Uses...)
		}
	}
	for _, c := range l.Commands {
		at := "command " + c.Name + ": "
		if c.Output != nil {
			columns(at+"Output", c.Output.Columns)
			add(at+"Output.From", c.Output.From)
			formats(at, c.Output.Define)
		}
		if c.Confirm != nil {
			add(at+"Confirm.When", c.Confirm.When)
		}
		if p := c.Paging; p != nil {
			pagingPaths(at, p, add)
		}
	}
	return out
}

// pagingPaths adds the paths of a command's paging.
func pagingPaths(at string, p *PagingSpec, add func(where, text string, vars ...string)) {
	add(at+"Paging.Items", p.Items)
	add(at+"Paging.Next", p.Next)
	add(at+"Paging.HasNext", p.HasNext)
	add(at+"Paging.TotalPages", p.TotalPages)
}

// CheckExpressions parses every expression of the list (Expressions): a jq
// path that does not parse or uses a $variable it cannot see, and a
// template that does not parse, each named by where it is set. A broken
// one would otherwise fail every run of its command, after the person
// typed it; the generator fails instead.
func CheckExpressions(l *List) error {
	var errs []error
	for _, e := range Expressions(withoutNil(l)) {
		if err := CheckExpression(e); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", e.Where, err))
		}
	}
	return errors.Join(errs...)
}

// CheckExpression parses one expression: jq with its $variables, or a Go
// template.
func CheckExpression(e Expression) error {
	if e.Template {
		_, err := template.New("format").Parse(e.Text)
		return err
	}
	q, err := gojq.Parse(e.Text)
	if err != nil {
		return fmt.Errorf("jq %q does not parse: %w", e.Text, err)
	}
	dollar := make([]string, len(e.Vars))
	for i, n := range slices.Sorted(slices.Values(e.Vars)) {
		dollar[i] = "$" + n
	}
	if _, err := jqshape.Compile(q, dollar); err != nil {
		return fmt.Errorf("jq %q does not compile: %w%s", e.Text, err, FieldHint(e.Text))
	}
	return nil
}

// bareName is a jq text that is one word: a function call to jq, though
// it reads as a field name.
var bareName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// FieldHint is the pointer to the dotted path (`; a field is ".name"`) for
// a jq text that is one bare word (From: "choices" calls a function named
// choices), else "".
func FieldHint(text string) string {
	if !bareName.MatchString(text) {
		return ""
	}
	return fmt.Sprintf("; a field is %q", "."+text)
}

// CheckGlobs refuses the command-name settings that name no command, a
// typo that would otherwise pass in silence: a Hooks entry's glob (and a
// "!" one) that matches no command of the list (api graphql included) and
// no lookup (LookupCommand, ResolveCommand),
// a Hooks entry with no glob at all, and a ListVerb no command has as its
// last word.
func CheckGlobs(l *List) error {
	l = withoutNil(l)
	names := []string{BuiltinAPIGraphQL, LookupCommand}
	for _, c := range l.Commands {
		names = append(names, c.Name)
	}
	for key, b := range l.Arguments {
		if b != nil && b.Resolve != nil {
			names = append(names, ResolveCommand+key)
		}
	}
	var errs []error
	for _, set := range []struct {
		key  string
		refs []HookRef
	}{{"Hooks.Before", l.Hooks.Before}, {"Hooks.After", l.Hooks.After}} {
		for _, h := range set.refs {
			if len(h.Commands) == 0 {
				errs = append(errs, fmt.Errorf("%s hook %s: no command glob; it would run nowhere", set.key, h.Hook))
			}
			for _, g := range h.Commands {
				glob := strings.TrimPrefix(g, "!")
				if _, err := path.Match(glob, ""); err != nil {
					errs = append(errs, fmt.Errorf("%s hook %s: glob %q is not a glob: %w", set.key, h.Hook, g, err))
					continue
				}
				if !slices.ContainsFunc(names, func(n string) bool { return GlobMatch(glob, n) }) {
					errs = append(errs, fmt.Errorf("%s hook %s: glob %q matches no command", set.key, h.Hook, g))
				}
			}
		}
	}
	if v := l.ListVerb; v != "" && !slices.ContainsFunc(l.Commands, func(c *Command) bool {
		return strings.HasSuffix(" "+c.Name, " "+v) && strings.Contains(c.Name, " ")
	}) {
		errs = append(errs, fmt.Errorf("ListVerb %q: no command in a group ends with it, so no bare group runs one", v))
	}
	return errors.Join(errs...)
}

// GlobMatch reports whether a command-name glob (path.Match, "*" for
// every name) matches name; the runner picks a hook's commands with it.
func GlobMatch(glob, name string) bool {
	if glob == "*" {
		return true
	}
	ok, _ := path.Match(glob, name)
	return ok
}

// GlobsMatch reports whether a Hooks entry's globs choose the command: one
// matches its name and no "!" one does. Globs that only exclude choose
// every other command.
func GlobsMatch(globs []string, name string) bool {
	matched, onlyExcludes := false, true
	for _, g := range globs {
		if ex, ok := strings.CutPrefix(g, "!"); ok {
			if GlobMatch(ex, name) {
				return false
			}
			continue
		}
		onlyExcludes = false
		matched = matched || GlobMatch(g, name)
	}
	return matched || onlyExcludes && len(globs) > 0
}

// sortedNames are a map's keys in order.
func sortedNames[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
