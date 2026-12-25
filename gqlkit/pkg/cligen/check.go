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
)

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
