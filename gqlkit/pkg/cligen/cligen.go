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
// Extension. The generated commands run on
// github.com/ubgo/gqlkit/gqlkit-commands.
package cligen

import (
	"bytes"
	"errors"
	"fmt"
	"go/token"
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

// Extension is a feature in a package of its own: templates, hooks, checks and
// options that belong together. Checks run when every hook has run and every
// query is known, so the order of extensions does not matter to them. Embed DefaultExtension and define what the
// feature needs.
type Extension interface {
	Templates() []*templater.Template
	Hooks() []Hook
	Checks() []func(*Graph) error
	Options() []Option
}

// DefaultExtension is an Extension with nothing in it.
type DefaultExtension struct{}

// Templates returns none.
func (DefaultExtension) Templates() []*templater.Template { return nil }

// Hooks returns none.
func (DefaultExtension) Hooks() []Hook { return nil }

// Checks returns none.
func (DefaultExtension) Checks() []func(*Graph) error { return nil }

// Options returns none.
func (DefaultExtension) Options() []Option { return nil }

type generator struct {
	hooks      []Hook                // the project's
	extHooks   []Hook                // the extensions', run after the project's
	templates  []*templater.Template // the project's
	extensions []*templater.Template // the extensions'
	checks     []func(*Graph) error
	queries    []string
}

// Option adds hooks, templates, extensions or query files to a generation.
type Option func(*generator) error

// Hooks adds hooks. They run in the order given, before any extension's, so
// an extension sees the Graph as the project wants it.
func Hooks(hooks ...Hook) Option {
	return func(g *generator) error { g.hooks = append(g.hooks, hooks...); return nil }
}

// Templates adds the project's own templates (see NewTemplate). A block they
// define replaces the default block, or an extension's, of the same name.
func Templates(templates ...*templater.Template) Option {
	return func(g *generator) error { g.templates = append(g.templates, templates...); return nil }
}

// Extensions adds extensions.
func Extensions(extensions ...Extension) Option {
	return func(g *generator) error {
		for _, x := range extensions {
			if x == nil {
				return errors.New("cligen.Extensions got nil")
			}
			g.extensions = append(g.extensions, x.Templates()...)
			g.extHooks = append(g.extHooks, x.Hooks()...)
			g.checks = append(g.checks, x.Checks()...)
			for _, opt := range x.Options() {
				if err := opt(g); err != nil {
					return err
				}
			}
		}
		return nil
	}
}

// QueryFiles adds .graphql files (globs work) of the project's own queries.
// Each file holds one operation with one root field, and replaces the
// generated query of that field.
func QueryFiles(globs ...string) Option {
	return func(g *generator) error {
		for _, glob := range globs {
			files, err := filepath.Glob(glob)
			if err != nil {
				return err
			}
			if len(files) == 0 {
				return fmt.Errorf("no query files match %s", glob)
			}
			g.queries = append(g.queries, files...)
		}
		return nil
	}
}

// Generate writes the generated package to cfg.Output and removes files an
// earlier run generated and this one did not. Nothing is written when
// anything is wrong, the generated Go not compiling included.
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
	// Every file is written beside its place first, so a full disk or a folder
	// in the way leaves the old ones whole.
	written := map[string]string{}
	defer func() {
		for _, temp := range written {
			_ = os.Remove(temp)
		}
	}()
	for _, name := range changed {
		path := filepath.Join(cfg.Output, name)
		if st, err := os.Stat(path); err == nil && st.IsDir() {
			return fmt.Errorf("%s is a folder, and a generated file has to go there", path)
		}
		f, err := os.CreateTemp(cfg.Output, ".cligen-*")
		if err != nil {
			return err
		}
		written[path] = f.Name()
		_, err = f.Write(files[name])
		if err = errors.Join(err, f.Chmod(0o644), f.Close()); err != nil {
			return err
		}
	}
	for path, temp := range written {
		if err := os.Rename(temp, path); err != nil {
			return err
		}
	}
	for _, name := range gone {
		if err := os.Remove(filepath.Join(cfg.Output, name)); err != nil {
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

// compare names the files that are not in the folder as they should be, and
// the generated ones in it that no longer should.
func compare(dir string, files Files) (changed, gone []string, err error) {
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if have, err := os.ReadFile(filepath.Join(dir, name)); err != nil || !bytes.Equal(have, files[name]) {
			changed = append(changed, name)
		}
	}
	have, err := filepath.Glob(filepath.Join(dir, "*.go"))
	for _, path := range have {
		src, err := os.ReadFile(path)
		if name := filepath.Base(path); err == nil && strings.HasSuffix(name, suffix) && files[name] == nil && bytes.HasPrefix(src, []byte(writer.BannerLine)) {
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
		abs, _ := filepath.Abs(cfg.Output) // an error is that of a folder that is gone
		cfg.Package = filepath.Base(abs)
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
	if slices.Contains(g.templates, nil) || slices.ContainsFunc(g.hooks, func(h Hook) bool { return h == nil }) {
		return nil, errors.New("cligen.Hooks or cligen.Templates got nil")
	}
	schema, err := schemagql.GetSchema(cfg.Schema)
	if err != nil {
		return nil, err
	}
	graph := newGraph(schema, cfg.Package)
	if err := graph.readQueries(g.queries); err != nil {
		return nil, err
	}
	var gen Generator = GenerateFunc(g.render)
	hooks := slices.Concat(g.hooks, []Hook{Edit((*Graph).checkNodes)}, g.extHooks)
	for _, h := range slices.Backward(hooks) {
		if gen = h(gen); gen == nil {
			return nil, errors.New("a hook returned nil and no generator")
		}
	}
	if files, err = gen.Generate(graph); err != nil {
		return nil, err
	}
	if err := checkFiles(cfg.Output, files); err != nil {
		return nil, err
	}
	if err := checkGo(cfg.Output, cfg.Package, files); err != nil {
		return nil, err
	}
	return files, nil
}
