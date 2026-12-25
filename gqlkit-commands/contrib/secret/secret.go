// Package secret keeps secrets off the command line and off the screen.
//
//	g.Op("setPin").Arg("pin").Annotate(secret.Stdin())
//	g.Op("createToken").Annotate(secret.Fields("token"))
//
//	cligen.Extensions(secret.Extension())
//
// Stdin takes an argument from stdin (--pin-stdin) or a hidden prompt:
// the flag never holds the value, and --dry-run shows it as ****. Fields
// prints fields of the answer as ****.
package secret

import (
	"embed"
	"fmt"

	"github.com/ubgo/gqlkit/gqlkit/pkg/cligen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/templater"
)

//go:embed secret.tmpl
var files embed.FS

// FromStdin is the annotation of an argument; make one with Stdin.
type FromStdin struct {
	// Name is what the prompt calls the secret; the extension sets it.
	Name string
}

// AnnotationName is "SecretStdin".
func (FromStdin) AnnotationName() string { return "SecretStdin" }

// Stdin takes a text argument from stdin or a hidden prompt.
func Stdin() FromStdin { return FromStdin{} }

// Masked is the annotation of an operation; make one with Fields.
type Masked struct{ Paths []string }

// AnnotationName is "SecretFields".
func (Masked) AnnotationName() string { return "SecretFields" }

// Fields shows fields of the answer as ****. Each is a path below the root
// field; a list on the way means every element ("values.value").
func Fields(paths ...string) Masked { return Masked{Paths: paths} }

type extension struct{ cligen.DefaultExtension }

// Extension is the secret extension.
func Extension() cligen.Extension { return extension{} }

func (extension) Templates() []*templater.Template {
	return []*templater.Template{templater.MustParse(cligen.NewTemplate("secret").ParseFS(files, "secret.tmpl"))}
}

func (extension) Checks() []func(*cligen.Graph) error { return []func(*cligen.Graph) error{check} }

// check refuses what would leak: a field the query does not ask for by that
// path, and an argument that is no text.
func check(g *cligen.Graph) error {
	for _, op := range g.Operations {
		if m, ok := op.Annotations["SecretFields"].(Masked); ok {
			if len(m.Paths) == 0 {
				return fmt.Errorf("secret: %s has no fields to mask", op.Name)
			}
			for _, path := range m.Paths {
				if err := op.Mask(path); err != nil {
					return fmt.Errorf("secret: %w", err)
				}
			}
		}
		for _, a := range op.Args {
			if _, ok := a.Annotations["SecretStdin"]; !ok {
				continue
			}
			a.Annotations["SecretStdin"] = FromStdin{Name: a.Flag}
			a.Flag, a.Hidden = a.Flag+"-stdin", true
			if a.GoType != "string" || len(a.Enum) > 0 {
				return fmt.Errorf("secret: %s of %s is a %s; only a text can come from stdin", a.Name, op.Name, a.Type)
			}
		}
	}
	return nil
}
