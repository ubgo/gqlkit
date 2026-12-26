// Package secret keeps secrets off the command line.
//
//	g.Op("setPin").Arg("pin").Annotate(secret.Stdin())
//
//	cligen.Extensions(secret.Extension())
//
// Stdin takes an argument from stdin (--pin-stdin) or a hidden prompt:
// the flag never holds the value, and --dry-run and a question show it as ****.
// What the server answers is printed as it came.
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

type extension struct{ cligen.DefaultExtension }

// Extension is the secret extension.
func Extension() cligen.Extension { return extension{} }

func (extension) Templates() []*templater.Template {
	return []*templater.Template{templater.MustParse(cligen.NewTemplate("secret").ParseFS(files, "secret.tmpl"))}
}
