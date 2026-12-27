// Package cligen generates a command line from a GraphQL schema, the way ent
// generates a client: the SDL becomes a Graph (plain data), hooks change the
// Graph, and templates render it as Go files that the project compiles.
//
//	err := cligen.Generate(cligen.Config{
//		Schema: []string{"schema/*.graphql"},
//		Output: "internal/cmdlist",
//	}, cligen.Hooks(names), cligen.Extensions(confirm.Extension()))
//
// There is no other setting. A project that needs something else changes the
// Graph in a Hook, defines a template block of the same name, or adds an
// Extension. What its own hooks and blocks do is the project's: the one check
// on the output is that the Go compiles. The generated commands run on
// github.com/ubgo/gqlkit/gqlkit-commands.
package cligen

import (
	"bytes"
	"errors"
	"fmt"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/schemagql"
	"github.com/ubgo/gqlkit/gqlkit/pkg/templater"
	"github.com/ubgo/gqlkit/gqlkit/pkg/writer"
)

// Config says what to read and where to write.
type Config struct {
	// Schema are the schema's SDL files; globs work.
	Schema []string
	// Output is the folder of the generated package, inside the project's Go
	// module. Go files of the project's own may live there too.
	Output string
	// Package is the package's name; empty: the folder's name.
	Package string
}

// Files are the generated files: name to content.
type Files map[string][]byte

// Generator renders a Graph into files. It is what a Hook wraps.
type Generator interface {
	Generate(*Graph) (Files, error)
}

// GenerateFunc is a function as a Generator.
type GenerateFunc func(*Graph) (Files, error)

// Generate calls f.
func (f GenerateFunc) Generate(g *Graph) (Files, error) { return f(g) }

// Hook wraps the generator, as in ent: change the Graph and call next, or
// change the files next returns.
type Hook func(next Generator) Generator

// Edit is the common Hook: it changes the Graph before the templates run.
func Edit(edit func(*Graph) error) Hook {
	return func(next Generator) Generator {
		return GenerateFunc(func(g *Graph) (Files, error) {
			if err := edit(g); err != nil {
				return nil, err
			}
			return next.Generate(g)
		})
	}
}

// Extension is a feature in a package of its own, as in ent: templates and
// hooks that belong together. Embed DefaultExtension and define what
// the feature needs.
type Extension interface {
	Templates() []*templater.Template
	Hooks() []Hook
}

// DefaultExtension is an Extension with nothing in it.
type DefaultExtension struct{}

// Templates returns none.
func (DefaultExtension) Templates() []*templater.Template { return nil }

// Hooks returns none.
func (DefaultExtension) Hooks() []Hook { return nil }

type parts struct {
	hooks     []Hook
	templates []*templater.Template
}

// generator has the project's own parts and those of the extensions apart:
// an extension's hooks read what the project's annotated, and a block of the
// project's replaces an extension's, in whatever order the options stand.
type generator struct {
	parts
	extensions parts
}

// Option adds hooks, templates or extensions to a generation.
type Option func(*generator) error

// Hooks adds hooks. The first one sees the Graph first; those of extensions
// come after them all.
func Hooks(hooks ...Hook) Option {
	return func(g *generator) error { g.hooks = append(g.hooks, hooks...); return nil }
}

// Templates adds templates (see NewTemplate). A block they define replaces the
// default one of the same name, and an extension's; of two that are added the
// later one counts.
func Templates(templates ...*templater.Template) Option {
	return func(g *generator) error { g.templates = append(g.templates, templates...); return nil }
}

// Extensions adds extensions.
func Extensions(extensions ...Extension) Option {
	return func(g *generator) error {
		for _, x := range extensions {
			g.extensions.templates = append(g.extensions.templates, x.Templates()...)
			g.extensions.hooks = append(g.extensions.hooks, x.Hooks()...)
		}
		return nil
	}
}

// Generate writes the generated package to cfg.Output and removes files an
// earlier run generated and this one did not. Nothing is written when the
// generated Go does not compile, or a file cannot be written. Files called *_gen.go there are cligen's.
func Generate(cfg Config, opts ...Option) error {
	files, err := Render(cfg, opts...)
	if err != nil {
		return err
	}
	changed, gone, err := compare(cfg.Output, files)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(cfg.Output, 0o755); err != nil {
		return err
	}
	if err := write(cfg.Output, files, changed); err != nil {
		return err
	}
	for _, name := range gone {
		if err := os.Remove(filepath.Join(cfg.Output, name)); err != nil {
			return err
		}
	}
	return nil
}

// write writes the named files, all of them or none: first beside the old ones,
// then in their place.
func write(dir string, files Files, names []string) error {
	temp, err := os.MkdirTemp(dir, ".cligen-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(temp) }()
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(temp, name), files[name], 0o644); err != nil { //nolint:gosec // source code, for everyone to read
			return err
		}
	}
	for _, name := range names {
		if err := os.Rename(filepath.Join(temp, name), filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}

// Stale names the files in cfg.Output that Generate would write, change or
// remove, for a test that fails when the generated code is out of date.
func Stale(cfg Config, opts ...Option) ([]string, error) {
	files, err := Render(cfg, opts...)
	if err != nil {
		return nil, err
	}
	changed, gone, err := compare(cfg.Output, files)
	return append(changed, gone...), err
}

// suffix ends the name of every file this generator writes: gqlkit's others
// have the same first line, and their files are not this one's to remove.
const suffix = "_gen.go"

// goFiles names the Go files in a folder; one that is not there yet has none.
func goFiles(dir string) (names []string, err error) {
	entries, err := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".go") {
			names = append(names, e.Name())
		}
	}
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return names, err
}

// compare names the files that are not in the folder as they should be, and
// the generated ones in it that no longer should.
func compare(dir string, files Files) (changed, gone []string, err error) {
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if have, err := os.ReadFile(filepath.Join(dir, name)); err != nil || !bytes.Equal(have, files[name]) {
			changed = append(changed, name)
		}
	}
	have, err := goFiles(dir)
	for _, name := range have {
		src, err := os.ReadFile(filepath.Join(dir, name))
		if err == nil && strings.HasSuffix(name, suffix) && files[name] == nil && bytes.HasPrefix(src, []byte(writer.BannerLine)) {
			gone = append(gone, name)
		}
	}
	return changed, gone, err
}

// Render is Generate without writing: the files, checked.
func Render(cfg Config, opts ...Option) (files Files, err error) {
	defer func() {
		if r := recover(); r != nil {
			h, ok := r.(hookError)
			if !ok {
				panic(r)
			}
			files, err = nil, h.error
		}
	}()
	if cfg.Output == "" || len(cfg.Schema) == 0 {
		return nil, errors.New("cligen: Config needs Schema and Output")
	}
	if cfg.Package == "" {
		abs, _ := filepath.Abs(cfg.Output)                                                                          // an error is that of a folder that is gone
		if cfg.Package = filepath.Base(abs); cfg.Package == "main" || cfg.Package == "init" || cfg.Package == "_" { // no program can import these
			cfg.Package += "/"
		}
	}
	if !token.IsIdentifier(cfg.Package) {
		return nil, fmt.Errorf("cligen: %q is no name for a Go package: set Package in the Config, or give the folder %s another name", cfg.Package, cfg.Output)
	}
	g := &generator{}
	for _, opt := range opts {
		if err := opt(g); err != nil {
			return nil, err
		}
	}
	schema, err := schemagql.GetSchema(cfg.Schema)
	if err != nil {
		return nil, err
	}
	var gen Generator = GenerateFunc(g.render)
	for _, h := range slices.Backward(slices.Concat(g.hooks, g.extensions.hooks)) {
		gen = h(gen)
	}
	if files, err = gen.Generate(newGraph(schema, cfg.Package)); err != nil {
		return nil, err
	}
	if err := checkGo(cfg.Output, cfg.Package, files); err != nil {
		return nil, err
	}
	return files, nil
}
