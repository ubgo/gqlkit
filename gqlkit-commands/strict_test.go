package commands_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"strings"
	"testing"
)

// sources are the parsed files of a folder that are no tests.
func sources(t *testing.T, dir string) (*token.FileSet, map[string]*ast.File) {
	t.Helper()
	set := token.NewFileSet()
	pkgs, err := parser.ParseDir(set, dir, func(f fs.FileInfo) bool { return !strings.HasSuffix(f.Name(), "_test.go") }, 0) //nolint:staticcheck // no build tags matter here
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]*ast.File{}
	for _, p := range pkgs {
		for name, f := range p.Files {
			files[name] = f
		}
	}
	return set, files
}

// untyped finds any and interface{} in a node, but in constraints.
func untyped(n ast.Node, found func(ast.Node)) {
	ast.Inspect(n, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncType:
			if x.TypeParams != nil {
				untyped(x.Params, found)
				if x.Results != nil {
					untyped(x.Results, found)
				}
				return false
			}
		case *ast.TypeSpec:
			if x.TypeParams != nil {
				untyped(x.Type, found)
				return false
			}
		case *ast.StructType:
			for _, f := range x.Fields.List { // an unexported field is nobody's API
				if len(f.Names) == 0 || f.Names[0].IsExported() {
					untyped(f.Type, found)
				}
			}
			return false
		case *ast.Ident:
			if x.Name == "any" {
				found(x)
			}
		case *ast.InterfaceType:
			if len(x.Methods.List) == 0 {
				found(x)
			}
		}
		return true
	})
}

// exported is whether a function is part of the API.
func exported(f *ast.FuncDecl) bool {
	if !f.Name.IsExported() {
		return false
	}
	if f.Recv == nil {
		return true
	}
	name := ""
	ast.Inspect(f.Recv.List[0].Type, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && name == "" {
			name = id.Name
		}
		return name == ""
	})
	return ast.IsExported(name)
}

// The API and generated code have no any: a mistake with a type must not
// compile. Only a type parameter's constraint may be one.
func TestNoAnyInTheAPI(t *testing.T) {
	set, files := sources(t, ".")
	report := func(n ast.Node) { t.Errorf("%s: any in the API", set.Position(n.Pos())) }
	for _, f := range files {
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if exported(d) {
					untyped(d.Type, report)
				}
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					if ts, ok := spec.(*ast.TypeSpec); ok && ts.Name.IsExported() {
						untyped(ts, report)
					}
				}
			}
		}
	}
	set, files = sources(t, "internal/sample/cmdlist")
	for _, f := range files {
		untyped(f, func(n ast.Node) { t.Errorf("%s: any in generated code", set.Position(n.Pos())) })
	}
}

// A secret's text is taken out in two places: the body of a request, and what
// Show allows.
func TestRevealIsRare(t *testing.T) {
	allowed := map[string]bool{"sent": true, "Show": true}
	for _, dir := range []string{".", "internal/sample/cmdlist", "internal/output"} {
		set, files := sources(t, dir)
		for _, f := range files {
			for _, d := range f.Decls {
				fn, _ := d.(*ast.FuncDecl)
				ast.Inspect(d, func(n ast.Node) bool {
					if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "Reveal" && (fn == nil || !allowed[fn.Name.Name]) {
						t.Errorf("%s: Reveal is called", set.Position(n.Pos()))
					}
					return true
				})
			}
		}
	}
}
