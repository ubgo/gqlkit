// Package describe gives the command line a command describe, which prints
// every command as JSON: a program or an AI agent learns the command line as
// data, not from the help text.
//
//	cligen.Extensions(describe.Extension())
//
//	$ acme describe                  # every command
//	$ acme describe projects delete  # one command, or the commands of a group
//
// Each command has its path, its help, every flag (name, type, default, the
// GraphQL argument and type, required, the values of an enum, and whether it
// takes @file or stdin), the GraphQL operation, and markers for confirm,
// dryrun and secret. Commands written by hand are listed with their flags;
// describerun.Mark adds what they send. The output is sorted, so it is the
// same each run.
package describe

import (
	"embed"

	"github.com/ubgo/gqlkit/gqlkit/pkg/cligen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/templater"
)

//go:embed describe.tmpl
var files embed.FS

type extension struct{ cligen.DefaultExtension }

// Extension is the describe extension: no annotation, every command.
func Extension() cligen.Extension { return extension{} }

func (extension) Templates() []*templater.Template {
	return []*templater.Template{templater.MustParse(cligen.NewTemplate("describe").ParseFS(files, "describe.tmpl"))}
}
