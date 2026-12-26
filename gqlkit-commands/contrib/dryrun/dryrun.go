// Package dryrun gives every command --dry-run, which prints the request and
// sends nothing.
//
//	cligen.Extensions(dryrun.Extension())
package dryrun

import (
	"embed"

	"github.com/ubgo/gqlkit/gqlkit/pkg/cligen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/templater"
)

//go:embed dryrun.tmpl
var files embed.FS

type extension struct{ cligen.DefaultExtension }

// Extension is the dryrun extension.
func Extension() cligen.Extension { return extension{} }

func (extension) Templates() []*templater.Template {
	return []*templater.Template{templater.MustParse(cligen.NewTemplate("dryrun").ParseFS(files, "dryrun.tmpl"))}
}
