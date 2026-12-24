package commandgen

import (
	"errors"
	"fmt"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/ubgo/gqlkit/gqlkit/pkg/jqshape"
)

// fit is one row of the table of settings that name something or that fit
// only some commands: what it checks and how.
type fit struct {
	// settings are the settings the row checks, as the messages name them.
	settings string
	check    func(g *generator, c *commandspec.Command) []error
}

// fits is every check of a command's settings against the schema, its
// arguments, its document's selection and the settings beside it: a name
// nothing has, or a setting on something it does not fit, can never work
// and fails generation here instead of every run. A setting is refused
// only when it can never work; TestEverySettingIsCheckedOrExplained says
// for each setting which check reads it, or why nothing can.
var fits = []fit{
	{"Name, Aliases, Custom, Arg.Global, Arg.Short, Output.Define", (*generator).namesFit},
	{"Document, Output.Columns, Paging, Arg.Name, Type, Bool, Custom.Positional", (*generator).partsFit},
	{"Confirm.When", (*generator).confirmFits},
	{"Document, Returns, Field, Arg.Var", (*generator).documentFits},
	{"Arg.Kind, List, File, Bool, Invert, Choices, Flag, Positional, HiddenFlag, Source", (*generator).argsFit},
	{"Source.Value, Resolve.Uses, Command.Values", (*generator).sourcesFit},
	{"Paging", (*generator).pagingFits},
	{"Output.Columns, Output.From, Output.Define", (*generator).outputFits},
}

// listFits are the checks of the list's own settings.
var listFits = []struct {
	settings string
	check    func(g *generator) []error
}{
	{"Groups, Values, Output.Formats", (*generator).listNamesFit},
	{"Output.Formats, Errors.Exits, Exact, Segment, Messages", (*generator).listPartsFit},
	{"Values.Fallback, Arguments.Resolve", (*generator).lookupFits},
	{"Output.Formats", (*generator).listFormatFits},
	{"Errors.CodePath", (*generator).codePathFits},
}

// checkFits runs both tables. A setting that Go code of the app can still
// make work is a note (softened), the rest fail.
func (g *generator) checkFits() error {
	var errs []error
	add := func(prefix string, found []error) {
		for _, err := range found {
			var s softError
			if errors.As(err, &s) {
				g.notes = append(g.notes, fmt.Sprintf("%s%v", prefix, err))
				continue
			}
			errs = append(errs, fmt.Errorf("%s%w", prefix, err))
		}
	}
	for _, f := range listFits {
		add("", f.check(g))
	}
	for _, c := range g.list.Commands {
		for _, f := range fits {
			add("command "+c.Name+": ", f.check(g, c))
		}
	}
	return errors.Join(errs...)
}

// softError is a setting that works only when Go code of the app helps.
type softError struct {
	err error
	but string
}

func (e softError) Error() string { return e.err.Error() + "; " + e.but }

// softened makes errors notes: but says what must make the setting work.
func softened(errs []error, but string) []error {
	for i, err := range errs {
		errs[i] = softError{err, but}
	}
	return errs
}

// fitError is a setting that can never work: the jq or template text of it,
// if it is one, and why.
type fitError struct {
	setting, text, why string
}

// misfit is a fitError of a setting that is not jq.
func misfit(setting, format string, args ...any) error {
	return &fitError{setting: setting, why: fmt.Sprintf(format, args...)}
}

func (e *fitError) Error() string {
	if e.text == "" {
		return e.setting + ": " + e.why
	}
	return e.setting + " " + e.text + ": " + e.why
}

// one is the error of one check, or none.
func one(err error) []error {
	if err == nil {
		return nil
	}
	return []error{err}
}

// jqFits checks one jq setting over the value it reads.
func jqFits(setting, text string, in *jqValue, either bool) (*jqValue, error) {
	out, why := jqshape.Misses(text, in, either)
	if why != "" {
		return anyValue, &fitError{setting, text, why}
	}
	return out, nil
}

// neverAsks is the Confirm.When that says in so many words that a command
// does not ask: an app that sets it by a condition of its own means it.
const neverAsks = "false"

// confirmFits checks that Confirm.When reads variables the command sends:
// one it lacks (the schema renamed the argument) is null at every run, so
// the question would never be asked; nor would it where the condition holds
// for no value they can have. If wins over When, and an added command has no
// variables.
func (g *generator) confirmFits(c *commandspec.Command) []error {
	if c.Confirm == nil || c.Confirm.If != nil || c.Document == "" {
		return nil
	}
	const setting = "Confirm.When"
	when, sent := c.Confirm.When, g.variables(c)
	_, err := jqFits(setting, when, sent, false)
	if err == nil && when != neverAsks && jqshape.NeverTrue(when, sent) {
		err = &fitError{setting, when, "it is false or null for every value the command can send, so the command never asks (take the Confirm away if it should not)"}
	}
	return one(err)
}

// codePathFits checks that Errors.CodePath can find a code in an error.
func (g *generator) codePathFits() []error {
	const setting = "Errors.CodePath"
	path := g.list.Errors.CodePath
	if path == "" {
		return nil // the default
	}
	v, err := jqFits(setting, path, graphQLError(), true)
	switch {
	case err != nil:
	case jqshape.Nothing(path, graphQLError()):
		err = &fitError{setting, path, "it finds nothing in any error"}
	case v.Kind == kindObject || v.Kind == kindList:
		err = &fitError{setting, path, v.What() + ", not one plain value"}
	}
	return one(err)
}

// graphQLError is one error of an answer as a server sends it: the fields
// GraphQL names, and any other, of which nothing is known.
func graphQLError() *jqValue {
	open := func(string) *jqValue { return anyValue }
	object := func(name string, known map[string]*jqValue, other func(string) *jqValue) *jqValue {
		return &jqValue{
			Kind: kindObject, Name: name,
			Field: func(field string) *jqValue {
				if v := known[field]; v != nil {
					return v
				}
				return other(field)
			},
			Lacks: func(field string) string {
				return fmt.Sprintf("%s has no field %q; it has %s", name, field, someNames(sortedKeys(known)))
			},
		}
	}
	number := &jqValue{Kind: kindNumber}
	place := object(".locations[]", map[string]*jqValue{"line": number, "column": number}, func(string) *jqValue { return nil })
	return object("an error", map[string]*jqValue{
		"message":    {Kind: kindText, Name: ".message"},
		"path":       {Kind: kindList, Name: ".path", Elem: &jqValue{Scalar: true}},
		"locations":  {Kind: kindList, Name: ".locations", Elem: place},
		"extensions": object(".extensions", nil, open),
	}, open)
}
