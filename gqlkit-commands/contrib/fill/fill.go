// Package fill gives an argument its value from a Go function of the
// project, in place of a flag: the workspace of the signed-in key, the
// project of the current folder.
//
//	cligen.Extensions(fill.Extension(fill.Every("workspaceId", "WorkspaceID")))
//
// The generated package then has an interface Fill with one method per
// function, and AddTo takes one, so a missing function does not compile:
//
//	type Fill interface {
//		WorkspaceID(cmd *cobra.Command) (string, error)
//	}
//
// A filled argument has no flag. Its function runs each time the command
// does, --dry-run included.
package fill

import (
	"embed"
	"fmt"
	"go/token"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/cligen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/templater"
)

//go:embed fill.tmpl
var files embed.FS

// Fill is the annotation; make one with With.
type Fill struct {
	// Method is the method of the generated interface Fill.
	Method string

	every bool // from Every, which leaves the arguments of With alone
}

// AnnotationName is "Fill".
func (Fill) AnnotationName() string { return "Fill" }

// With fills one argument with a method:
//
//	g.Op("exportProject").Arg("project").Annotate(fill.With("Project"))
func With(method string) Fill { return Fill{Method: method} }

// Every fills every argument called name, of all operations, with a method; one
// that has a method by With keeps it.
func Every(name, method string) cligen.Hook {
	return cligen.Edit(func(g *cligen.Graph) error {
		found := false
		for _, op := range g.Operations {
			for _, a := range op.Args {
				if a.Name != name {
					continue
				}
				found = true
				if have, ok := a.Annotations["Fill"].(Fill); !ok || have.every {
					a.Annotate(Fill{Method: method, every: true})
				}
			}
		}
		if !found {
			return fmt.Errorf("fill: no operation has an argument %q", name)
		}
		return nil
	})
}

type extension struct {
	cligen.DefaultExtension
	hooks []cligen.Hook
}

// Extension is the fill extension; hooks are Every calls.
func Extension(hooks ...cligen.Hook) cligen.Extension { return extension{hooks: hooks} }

func (extension) Templates() []*templater.Template {
	return []*templater.Template{templater.MustParse(cligen.NewTemplate("fill").ParseFS(files, "fill.tmpl"))}
}

func (x extension) Hooks() []cligen.Hook { return x.hooks }

func (extension) Checks() []func(*cligen.Graph) error { return []func(*cligen.Graph) error{collect} }

// Method is one method of the generated interface.
type Method struct{ Name, GoType, For string }

// Methods is the annotation of the Graph: the interface's methods.
type Methods []Method

// AnnotationName is "FillMethods".
func (Methods) AnnotationName() string { return "FillMethods" }

// collect lists the methods for the interface, one per name.
func collect(g *cligen.Graph) error {
	var methods Methods
	for _, op := range g.Operations {
		for _, a := range op.Args {
			f, ok := a.Annotations["Fill"].(Fill)
			if !ok {
				continue
			}
			if !token.IsIdentifier(f.Method) || !token.IsExported(f.Method) {
				return fmt.Errorf("fill: %q, for %s of %s, is no method name: it starts with a capital letter", f.Method, a.Name, op.Name)
			}
			i := slices.IndexFunc(methods, func(m Method) bool { return m.Name == f.Method })
			if i < 0 {
				methods = append(methods, Method{Name: f.Method, GoType: a.GoType, For: a.Name})
			} else if methods[i].GoType != a.GoType {
				return fmt.Errorf("fill: %s fills %s (%s) and %s of %s (%s): use two methods", f.Method, methods[i].For, methods[i].GoType, a.Name, op.Name, a.GoType)
			}
		}
	}
	slices.SortFunc(methods, func(a, b Method) int { return strings.Compare(a.Name, b.Name) })
	if len(methods) > 0 {
		g.Annotations["FillMethods"] = methods
	}
	return nil
}
