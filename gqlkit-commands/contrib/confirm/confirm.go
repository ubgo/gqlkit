// Package confirm makes a command ask before it runs. Annotate an operation
// in a hook, and add the extension:
//
//	g.Op("deleteProject").Annotate(confirm.Ask("Delete project {id}?"))
//
//	cligen.Extensions(confirm.Extension())
//
// The command gets -y/--yes, which answers the question. Without a terminal
// and without -y nothing is sent (code confirmation_required).
package confirm

import (
	"embed"
	"fmt"
	"regexp"
	"slices"

	"github.com/ubgo/gqlkit/gqlkit/pkg/cligen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/templater"
)

//go:embed confirm.tmpl
var files embed.FS

// Confirm is the annotation; make one with Ask.
type Confirm struct {
	// Question is the text; {name} is the value of that argument.
	Question string
	// Condition is a Go expression; empty asks always.
	Condition string
}

// AnnotationName is "Confirm".
func (Confirm) AnnotationName() string { return "Confirm" }

// Ask asks the question before every run. {name} in it is the value of that
// argument.
func Ask(question string) Confirm { return Confirm{Question: question} }

// If asks only when a Go expression is true, over the variables of the
// generated command: "*argForce" is the value of the argument force.
func (c Confirm) If(condition string) Confirm { c.Condition = condition; return c }

type extension struct{ cligen.DefaultExtension }

// Extension is the confirm extension.
func Extension() cligen.Extension { return extension{} }

func (extension) Templates() []*templater.Template {
	return []*templater.Template{templater.MustParse(cligen.NewTemplate("confirm").ParseFS(files, "confirm.tmpl"))}
}

func (extension) Hooks() []cligen.Hook { return []cligen.Hook{cligen.Edit(check)} }

var placeholder = regexp.MustCompile(`\{(\w+)\}|\{[^{}]*\}?|\}`)

// check refuses a question on an argument, which nobody would be asked, and a
// {name} that is no argument, or not written as one: the person would not see
// the value.
func check(g *cligen.Graph) error {
	for _, op := range g.Operations {
		for _, a := range op.Args {
			if a.Annotations["Confirm"] != nil {
				return fmt.Errorf("confirm: the question stands on the argument %s of %s: annotate the operation", a.Name, op.Name)
			}
		}
		c, _ := op.Annotations["Confirm"].(Confirm)
		for _, name := range placeholder.FindAllStringSubmatch(c.Question, -1) {
			if !slices.ContainsFunc(op.Args, func(a *cligen.Arg) bool { return a.Name == name[1] }) {
				return fmt.Errorf("confirm: %s has no argument for %q in the question %q: write {name}, with the name the argument has in the schema", op.Name, name[0], c.Question)
			}
		}
	}
	return nil
}
