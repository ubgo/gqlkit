package commandgen

import (
	"errors"
	"fmt"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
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
	{"Confirm.When", (*generator).confirmFits},
}

// checkFits runs the table.
func (g *generator) checkFits() error {
	var errs []error
	for _, c := range g.list.Commands {
		for _, f := range fits {
			for _, err := range f.check(g, c) {
				errs = append(errs, fmt.Errorf("command %s: %w", c.Name, err))
			}
		}
	}
	return errors.Join(errs...)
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
	out, why := jqMisses(text, in, either)
	if why != "" {
		return anyValue, fmt.Errorf("%s %s: %s", setting, text, why)
	}
	return out, nil
}

// confirmFits checks that Confirm.When reads variables the command sends:
// one it lacks (the schema renamed the argument) is null at every run, so
// the question would never be asked. If wins over When, and an added
// command has no variables.
func (g *generator) confirmFits(c *commandspec.Command) []error {
	if c.Confirm == nil || c.Confirm.If != nil || c.Document == "" {
		return nil
	}
	_, err := jqFits("Confirm.When", c.Confirm.When, g.variables(c), false)
	return one(err)
}
