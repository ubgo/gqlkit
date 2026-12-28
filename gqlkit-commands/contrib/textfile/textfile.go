// Package textfile lets a text argument be read from a file or stdin: a long
// text, such as Markdown, need not stand on the command line.
//
//	g.Op("createPage").Arg("markdown").Annotate(textfile.File())
//
//	cligen.Extensions(textfile.Extension())
//
// The flag keeps its name and takes the text as it is, @path for the text of
// a file, or - (also @-) for all of stdin. A text that really begins with @
// is written with one more: --title @@home sends @home.
package textfile

import (
	"embed"
	"fmt"

	"github.com/ubgo/gqlkit/gqlkit/pkg/cligen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/templater"
)

//go:embed textfile.tmpl
var files embed.FS

// FromFile is the annotation of an argument; make one with File.
type FromFile struct{}

// AnnotationName is "TextFile".
func (FromFile) AnnotationName() string { return "TextFile" }

// File lets a text argument be given as @path or - for stdin, beside the text
// itself.
func File() FromFile { return FromFile{} }

type extension struct{ cligen.DefaultExtension }

// Extension is the textfile extension.
func Extension() cligen.Extension { return extension{} }

func (extension) Templates() []*templater.Template {
	return []*templater.Template{templater.MustParse(cligen.NewTemplate("textfile").ParseFS(files, "textfile.tmpl"))}
}

func (extension) Hooks() []cligen.Hook { return []cligen.Hook{cligen.Edit(check)} }

// check refuses the annotation where it would not be read: on an operation,
// on an argument that is no single text (a number, a list, JSON), and beside
// another annotation that gives the argument its value.
func check(g *cligen.Graph) error {
	for _, op := range g.Operations {
		if op.Annotations["TextFile"] != nil {
			return fmt.Errorf("textfile: the annotation stands on %s itself: annotate the text argument", op.Name)
		}
		for _, a := range op.Args {
			if a.Annotations["TextFile"] == nil {
				continue
			}
			if a.GoType != "string" {
				return fmt.Errorf("textfile: the argument %s of %s is %s, sent as %s: annotate a text argument", a.Name, op.Name, a.Type, a.GoType)
			}
			for _, other := range []string{"SecretStdin", "Fill"} {
				if a.Annotations[other] != nil {
					return fmt.Errorf("textfile: the argument %s of %s has the annotation %s too: keep one", a.Name, op.Name, other)
				}
			}
		}
	}
	return nil
}
