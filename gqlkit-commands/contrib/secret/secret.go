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

	"github.com/ubgo/gqlkit/gqlkit/pkg/cligen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/templater"
)

//go:embed secret.tmpl
var files embed.FS

// FromStdin is the annotation of an argument; make one with Stdin.
type FromStdin struct{}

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
