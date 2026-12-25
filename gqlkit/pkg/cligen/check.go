package cligen

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/build"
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
		op := g.Operations[i]
		if op.file != "" {
			return fmt.Errorf("%s and %s are two query files for %s", op.file, file, op.Name)
		}
		op.file, op.query = file, strings.TrimSpace(string(text))
		op.Query = op.query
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
	if o.file != "" && o.Query != o.query {
		return fmt.Errorf("%s has the query file %s, and a hook or a block sets its query too: keep one", o.Name, o.file)
	}
	def, err := o.parse()
	if err != nil {
		return err
	}
	args := map[string]bool{}
	for _, a := range o.Args {
		args[a.Name] = true
		v := def.VariableDefinitions.ForName(a.Name)
		if v != nil && v.Type.NonNull && v.DefaultValue == nil && !a.Required {
			return fmt.Errorf("the query of %s cannot do without $%s (%s), and --%s may be left out: declare it without !, or set Required on the argument", o.Name, a.Name, v.Type, a.Flag)
		}
		if v == nil {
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

// checkFiles refuses a file a hook made that the next run could not know as
// its own: it would take it for one the project wrote. And it refuses to
// write over a file the project did write.
func checkFiles(dir string, files Files) error {
	for name, src := range files {
		if filepath.Base(name) != name || !strings.HasSuffix(name, suffix) {
			return fmt.Errorf("%s: only Go files called *%s, in no folder of their own, can be generated", name, suffix)
		}
		if !bytes.HasPrefix(src, []byte(writer.GeneratedHeader[:len(writer.BannerLine)+1])) {
			return fmt.Errorf("%s: the first line must stay %q: it tells the next run that the file is generated", name, writer.BannerLine)
		}
		if have, err := os.ReadFile(filepath.Join(dir, name)); err == nil && !bytes.HasPrefix(have, []byte(writer.BannerLine)) {
			return fmt.Errorf("%s is written by hand (it has no line %q), and a generated file would replace it: rename yours", filepath.Join(dir, name), writer.BannerLine)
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
		if takes, err := build.Default.MatchFile(dir, filepath.Base(path)); err != nil || !takes {
			continue // for another system, or a build tag
		}
		if strings.HasSuffix(path, "_test.go") || strings.HasSuffix(path, suffix) && bytes.HasPrefix(src, []byte(writer.BannerLine)) {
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

// checkGiven refuses a command that asks whether an argument's flag was given
// and declares no flag of that name: a block of the project's named it
// otherwise, and what a person types would never be sent.
//
// And it refuses a flag that lost its "required" that way: mustMark tells for
// which arguments the default arg/value counts on it.
func (o *Operation) checkGiven(name string, src []byte, mustMark func(*Arg) bool) error {
	f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	asked, declared, marked := map[string]bool{}, map[string]bool{}, map[string]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok && len(call.Args) > 0 {
			if lit, ok := call.Args[len(call.Args)-1].(*ast.BasicLit); ok {
				s, _ := strconv.Unquote(lit.Value)
				asked[s] = asked[s] || sel.Sel.Name == "Changed" || sel.Sel.Name == "Given"
				marked[s] = marked[s] || sel.Sel.Name == "MarkFlagRequired"
			}
		}
		for _, name := range declaredFlags(call) {
			declared[strings.TrimPrefix(name, "--")] = true
		}
		return true
	})
	for _, a := range o.Args {
		if asked[a.Flag] && !declared[a.Flag] {
			return fmt.Errorf("%s: the command reads --%s for %s, and no block declares a flag of that name: declare it as {{ go .Flag }}, or set Flag on the argument in a hook", o.Name, a.Flag, a.Name)
		}
		if a.Required && mustMark(a) && !marked[a.Flag] {
			return fmt.Errorf("%s: a block of yours declares --%s and leaves out that it is required: add _ = cmd.MarkFlagRequired({{ go .Flag }}), or set Required to false in a hook", o.Name, a.Flag)
		}
	}
	return nil
}

// checkFlags refuses a command that declares a flag twice: an argument called
// output beside a table's --output. pflag would panic when the program
// starts.
func checkFlags(fset *token.FileSet, f *ast.File) (err error) {
	for _, decl := range f.Decls {
		seen := map[string]bool{"--help": true, "-h": true}
		ast.Inspect(decl, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			for _, name := range declaredFlags(call) {
				if seen[name] && err == nil {
					err = fmt.Errorf("%s: the command has two flags %s: set another Flag on the argument in a hook", fset.Position(call.Pos()).Filename, name)
				}
				seen[name] = true
			}
			return true
		})
	}
	return err
}

// declaredFlags are the flags a call declares, with their dashes. It knows
// the calls flags.<Type>("name", ...), cmd.Flags().<Type>("name", ...) and
// <function>(flags, "name", ...); a function whose name ends in P takes the
// short name next, as pflag's do.
func declaredFlags(call *ast.CallExpr) []string {
	fun := call.Fun
	if generic, ok := fun.(*ast.IndexExpr); ok {
		fun = generic.X
	}
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	if sel.Sel.Name == "DryRunFlag" {
		return []string{"--dry-run"}
	}
	isFlags := func(e ast.Expr) bool {
		if c, ok := e.(*ast.CallExpr); ok {
			s, ok := c.Fun.(*ast.SelectorExpr)
			return ok && s.Sel.Name == "Flags"
		}
		x, ok := e.(*ast.Ident)
		return ok && x.Name == "flags"
	}
	reads := slices.ContainsFunc([]string{"Changed", "Given", "Lookup", "Set", "Get", "Mark"}, func(p string) bool { return strings.HasPrefix(sel.Sel.Name, p) })
	if reads || !isFlags(sel.X) && (len(call.Args) == 0 || !isFlags(call.Args[0])) {
		return nil
	}
	var texts []string
	for _, arg := range call.Args {
		if lit, ok := arg.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			s, _ := strconv.Unquote(lit.Value)
			texts = append(texts, s)
		}
	}
	switch {
	case len(texts) > 1 && strings.HasSuffix(sel.Sel.Name, "P") && texts[1] != "":
		return []string{"--" + texts[0], "-" + texts[1]}
	case len(texts) > 0:
		return []string{"--" + texts[0]}
	}
	return nil
}
