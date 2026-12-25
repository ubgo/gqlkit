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
	"strings"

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

func (extension) Checks() []func(*cligen.Graph) error { return []func(*cligen.Graph) error{check} }

var placeholder = regexp.MustCompile(`\{(\w+)\}`)

// check refuses a question that names an argument the operation lacks.
func check(g *cligen.Graph) error {
	for _, op := range g.Operations {
		c, ok := op.Annotations["Confirm"].(Confirm)
		if !ok {
			continue
		}
		if strings.TrimSpace(c.Question) == "" {
			return fmt.Errorf("confirm: %s has no question", op.Name)
		}
		for _, m := range placeholder.FindAllStringSubmatch(c.Question, -1) {
			if !slices.ContainsFunc(op.Args, func(a *cligen.Arg) bool { return a.Name == m[1] }) {
				return fmt.Errorf("confirm: the question of %s names {%s}, which is no argument of it", op.Name, m[1])
			}
		}
	}
	return nil
}
