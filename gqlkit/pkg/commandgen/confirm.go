package commandgen

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// placeholder is a {name} in a question.
var placeholder = regexp.MustCompile(`\{[A-Za-z0-9_.-]+\}`)

// checkConfirm checks a command's question: each {name} in it is one thing.
func (g *generator) checkConfirm(c *commandspec.Command) error {
	q := c.Confirm
	if q == nil {
		return nil
	}
	setDefault(&q.Message, "Run `"+strings.TrimSpace(g.list.App.Name+" "+c.Name)+"`?")
	var errs []error
	bad := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	used := map[string]bool{}
	for _, m := range placeholder.FindAllString(q.Message, -1) {
		name := strings.Trim(m, "{}")
		used[name] = true
		args := g.wordArgs(c, name)
		_, with := q.With[name]
		switch {
		case with && len(args) > 0:
			bad("Confirm.Message: {%s} is both a word of Confirm.With and the argument %s; give the word another name", name, args[0].Name)
		case with:
		case len(args) == 0:
			var names []string
			for _, a := range c.Args {
				names = append(names, a.Name)
			}
			bad("Confirm.Message: {%s} is neither an argument nor a word of Confirm.With; the command has %s", name, someNames(append(names, sortedKeys(q.With)...)))
		case len(args) > 1:
			bad("Confirm.Message: {%s} may be %s or %s; write the whole name", name, args[0].Name, args[1].Name)
		case args[0].Secret || len(args[0].SecretFields) > 0 || len(g.secretsIn(c, args[0])) > 0:
			bad("Confirm.Message: {%s} is a secret, which a question must not show", name)
		case g.pagedWord(c, args[0]) != "":
			bad("Confirm.Message: {%s} is written by the paging (Paging.%s) after the question is asked; leave the word out", name, g.pagedWord(c, args[0]))
		}
	}
	for _, name := range sortedKeys(q.With) {
		if !used[name] {
			bad("Confirm.With has the word %q, which Confirm.Message does not use", name)
		}
		if !isCodeName(q.With[name]) {
			bad("Confirm.With[%q]: %q is not an exported Go name", name, q.With[name])
		}
	}
	if q.If != "" && !isCodeName(q.If) {
		bad("Confirm.If: %q is not an exported Go name", q.If)
	}
	if q.If != "" && added(c) {
		bad("Confirm.If is for a generated command; one written in Go asks with Ctx.Confirm")
	}
	return errors.Join(errs...)
}

// wordArgs are the arguments {name} may mean: the one of that name, else
// every field with that path in its object.
func (g *generator) wordArgs(c *commandspec.Command, name string) []*commandspec.Arg {
	if i := slices.IndexFunc(c.Args, func(a *commandspec.Arg) bool { return a.Name == name }); i >= 0 {
		return c.Args[i : i+1]
	}
	var out []*commandspec.Arg
	for _, a := range c.Args {
		if a.Field == name {
			out = append(out, a)
		}
	}
	return out
}
