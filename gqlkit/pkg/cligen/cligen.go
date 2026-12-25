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
	"maps"
	"os"
	"path/filepath"
	"slices"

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

// Extension is a feature in a package of its own: templates, hooks and
// options that belong together. Embed DefaultExtension and define what the
// feature needs.
type Extension interface {
	Templates() []*templater.Template
	Hooks() []Hook
	Options() []Option
}

// DefaultExtension is an Extension with nothing in it.
type DefaultExtension struct{}

// Templates returns none.
func (DefaultExtension) Templates() []*templater.Template { return nil }

// Hooks returns none.
func (DefaultExtension) Hooks() []Hook { return nil }

// Options returns none.
func (DefaultExtension) Options() []Option { return nil }

type generator struct {
	hooks      []Hook                // the project's
	extHooks   []Hook                // the extensions', run after the project's
	templates  []*templater.Template // the project's
	extensions []*templater.Template // the extensions'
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
			g.extensions = append(g.extensions, x.Templates()...)
			g.extHooks = append(g.extHooks, x.Hooks()...)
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
	w := writer.NewWriter(cfg.Output)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if err := w.WriteFile(name, string(files[name])); err != nil {
			return err
		}
	}
	_, err = w.Prune(false)
	return err
}

// Stale names the files in cfg.Output that Generate would write, change or
// remove, for a test
// that fails when the generated code is out of date.
func Stale(cfg Config, opts ...Option) ([]string, error) {
	files, err := Render(cfg, opts...)
	if err != nil {
		return nil, err
	}
	var stale []string
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if have, err := os.ReadFile(filepath.Join(cfg.Output, name)); err != nil || !bytes.Equal(have, files[name]) {
			stale = append(stale, name)
		}
	}
	have, err := filepath.Glob(filepath.Join(cfg.Output, "*.go"))
	if err != nil {
		return nil, err
	}
	for _, path := range have {
		src, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if name := filepath.Base(path); files[name] == nil && bytes.HasPrefix(src, []byte(writer.BannerLine)) {
			stale = append(stale, name)
		}
	}
	return stale, nil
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
		abs, err := filepath.Abs(cfg.Output)
		if err != nil {
			return nil, err
		}
		cfg.Package = filepath.Base(abs)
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
	graph := newGraph(schema, cfg.Package)
	if err := graph.readQueries(g.queries); err != nil {
		return nil, err
	}
	var gen Generator = GenerateFunc(g.render)
	hooks := slices.Concat(g.hooks, g.extHooks)
	for _, h := range slices.Backward(hooks) {
		gen = h(gen)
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
