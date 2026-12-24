package cligen

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/writer"
	"github.com/vektah/gqlparser/v2"
	gql "github.com/vektah/gqlparser/v2/ast"
	gqlparse "github.com/vektah/gqlparser/v2/parser"
)

// readQueries puts the project's query files in place of the generated ones.
func (g *Graph) readQueries(files []string) error {
	for _, file := range files {
		text, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		doc, err := gqlparse.ParseQuery(&gql.Source{Name: file, Input: string(text)})
		if err != nil {
			return err
		}
		var root *gql.Field
		if len(doc.Operations) == 1 && len(doc.Operations[0].SelectionSet) == 1 {
			root, _ = doc.Operations[0].SelectionSet[0].(*gql.Field)
		}
		if root == nil {
			return fmt.Errorf("%s: a query file holds one operation with one root field", file)
		}
		kind := string(doc.Operations[0].Operation)
		i := slices.IndexFunc(g.Operations, func(op *Operation) bool { return op.Name == root.Name && op.Kind == kind })
		if i < 0 {
			return fmt.Errorf("%s: the schema has no %s %s", file, kind, root.Name)
		}
		g.Operations[i].Query = strings.TrimSpace(string(text))
	}
	return nil
}

// parse reads the operation's Query and checks it against the schema.
func (o *Operation) parse() (*gql.OperationDefinition, error) {
	doc, errs := gqlparser.LoadQueryWithRules(o.graph.Schema, o.Query, nil)
	if len(errs) > 0 {
		return nil, fmt.Errorf("the query of %s: %w\n%s", o.Name, errs, o.Query)
	}
	if len(doc.Operations) == 1 && string(doc.Operations[0].Operation) == o.Kind && len(doc.Operations[0].SelectionSet) == 1 {
		if f, ok := doc.Operations[0].SelectionSet[0].(*gql.Field); ok && f.Name == o.Name {
			return doc.Operations[0], nil
		}
	}
	return nil, fmt.Errorf("the query of %s must be one %s with the one root field %s:\n%s", o.Name, o.Kind, o.Name, o.Query)
}

func (o *Operation) rootField() (*gql.Field, error) {
	def, err := o.parse()
	if err != nil {
		return nil, err
	}
	return def.SelectionSet[0].(*gql.Field), nil
}

// checkQuery refuses a query that does not fit the arguments: a flag whose
// value the server would never see, or a variable that nothing sets.
func (o *Operation) checkQuery() error {
	def, err := o.parse()
	if err != nil {
		return err
	}
	args := map[string]bool{}
	for _, a := range o.Args {
		args[a.Name] = true
		if def.VariableDefinitions.ForName(a.Name) == nil {
			return fmt.Errorf("the query of %s has no variable $%s for its argument %s: --%s would do nothing", o.Name, a.Name, a.Name, a.Flag)
		}
	}
	for _, v := range def.VariableDefinitions {
		if !args[v.Variable] && v.Type.NonNull && v.DefaultValue == nil {
			return fmt.Errorf("the query of %s needs $%s, and no argument sets it", o.Name, v.Variable)
		}
	}
	return nil
}

// checkGo type-checks the generated files together with the project's own Go
// files in the folder, as the compiler would.
func checkGo(dir, pkg string, files Files) error {
	fset := token.NewFileSet()
	var parsed []*ast.File
	for _, name := range slices.Sorted(maps.Keys(files)) {
		f, err := parser.ParseFile(fset, name, files[name], parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		if err := checkFlags(fset, f); err != nil {
			return err
		}
		parsed = append(parsed, f)
	}
	own, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return err
	}
	for _, path := range own {
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.HasSuffix(path, "_test.go") || bytes.HasPrefix(src, []byte(writer.BannerLine)) {
			continue
		}
		f, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		parsed = append(parsed, f)
	}
	imp, err := goImporter(fset, dir, parsed)
	if err != nil {
		return err
	}
	var errs []error
	conf := types.Config{Importer: imp, Error: func(err error) {
		var te types.Error
		if errors.As(err, &te) {
			pos := fset.Position(te.Pos)
			lines := strings.Split(string(files[pos.Filename]), "\n")
			if pos.Line <= len(lines) {
				err = fmt.Errorf("%w\n\t%s", err, strings.TrimSpace(lines[max(pos.Line-1, 0)]))
			}
		}
		errs = append(errs, err)
	}}
	_, _ = conf.Check(pkg, fset, parsed, nil)
	if len(errs) > 0 {
		return fmt.Errorf("the generated Go does not compile, nothing was written:\n%w", errors.Join(errs[:min(len(errs), 10)]...))
	}
	return nil
}

// goImporter reads the packages the files import from the Go build cache, in
// the module dir belongs to.
func goImporter(fset *token.FileSet, dir string, files []*ast.File) (types.Importer, error) {
	paths := map[string]bool{}
	for _, f := range files {
		for _, i := range f.Imports {
			if p, err := strconv.Unquote(i.Path.Value); err == nil {
				paths[p] = true
			}
		}
	}
	for { // the folder may not exist before the first generation
		if st, err := os.Stat(dir); err == nil && st.IsDir() || filepath.Dir(dir) == dir {
			break
		}
		dir = filepath.Dir(dir)
	}
	cmd := exec.Command("go", append([]string{"list", "-export", "-deps", "-f", "{{.ImportPath}}={{.Export}}", "--"}, slices.Sorted(maps.Keys(paths))...)...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("the packages the generated Go imports: %w\n%s", err, stderr.String())
	}
	export := map[string]string{}
	for line := range strings.Lines(string(out)) {
		path, file, _ := strings.Cut(strings.TrimSpace(line), "=")
		export[path] = file
	}
	return importer.ForCompiler(fset, "gc", func(path string) (io.ReadCloser, error) {
		if export[path] == "" {
			return nil, fmt.Errorf("no compiled package %s", path)
		}
		return os.Open(export[path])
	}), nil
}

// checkFlags refuses a command that declares a flag twice: an argument called
// output beside a table's --output. pflag would panic when the program
// starts. It reads the calls flags.<Type>("name", ...) of the file.
func checkFlags(fset *token.FileSet, f *ast.File) (err error) {
	for _, decl := range f.Decls {
		seen := map[string]bool{"--help": true, "-h": true}
		ast.Inspect(decl, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			var names []string
			if x, ok := sel.X.(*ast.Ident); ok && x.Name == "flags" && !slices.Contains([]string{"Changed", "Lookup"}, sel.Sel.Name) {
				for _, arg := range call.Args {
					if lit, ok := arg.(*ast.BasicLit); ok && lit.Kind == token.STRING {
						s, _ := strconv.Unquote(lit.Value)
						names = append(names, s)
					}
				}
			}
			switch {
			case sel.Sel.Name == "DryRunFlag":
				names = []string{"--dry-run"}
			case len(names) > 1 && strings.HasSuffix(sel.Sel.Name, "P"):
				names = []string{"--" + names[0], "-" + names[1]}
			case len(names) > 0:
				names = []string{"--" + names[0]}
			}
			for _, name := range names {
				if seen[name] && err == nil && name != "-" {
					err = fmt.Errorf("%s: the command has two flags %s: set another Flag on the argument in a hook", fset.Position(call.Pos()).Filename, name)
				}
				seen[name] = true
			}
			return true
		})
	}
	return err
}
