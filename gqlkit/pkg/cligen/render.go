package cligen

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"go/format"
	"go/scanner"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/template"
	"unicode/utf8"

	"github.com/ubgo/gqlkit/gqlkit/pkg/templater"
	"github.com/ubgo/gqlkit/gqlkit/pkg/util"
	"github.com/ubgo/gqlkit/gqlkit/pkg/writer"
)

//go:embed template/*.tmpl
var templateFS embed.FS

// NewTemplate is an empty template with the functions of the default ones,
// for a project's or an extension's blocks:
//
//	templater.MustParse(cligen.NewTemplate("acme").ParseGlob("templates/*.tmpl"))
func NewTemplate(name string) *templater.Template {
	return templater.NewTemplate(name).Funcs((&renderer{}).funcs())
}

// renderer runs the templates; imports are those of the file being rendered.
type renderer struct {
	templates *template.Template
	defaults  map[string]bool // the names of the default blocks
	imports   map[string]string
}

func (r *renderer) funcs() template.FuncMap {
	return template.FuncMap{
		"import":        r.importPath,
		"render":        r.render,
		"xtemplate":     r.xtemplate,
		"matchTemplate": r.matchTemplate,
		"go":            goLiteral,
		// gqlkit's names for the words of a schema: hivePage is HivePage.
		"pascalCase": pascal,
		"camelCase":  func(s string) string { return util.ToCamelCase(pascal(s)) },
		"camel":      func(s string) string { _, n := utf8.DecodeRuneInString(s); return strings.ToLower(s[:n]) + s[n:] },
		"fields":     strings.Fields,
		"last":       func(words []string) string { return strings.Join(words[max(0, len(words)-1):], "") },
	}
}

// goLiteral is a value as Go source: %#v, and a multi-line text in backquotes.
func goLiteral(v any) string {
	if s, ok := v.(string); ok && strings.Contains(s, "\n") && strconv.CanBackquote(strings.ReplaceAll(s, "\n", "")) {
		return "`" + s + "`"
	}
	return fmt.Sprintf("%#v", v)
}

// importPath imports a package into the file being rendered and returns the
// name to call it by: the last word of its path ("gqlkit-commands" is
// commands), with a number behind it when another package has that name.
func (r *renderer) importPath(p string) string {
	if name, ok := r.imports[p]; ok {
		return name
	}
	base := path.Base(p)
	if len(base) > 1 && base[0] == 'v' && strings.Trim(base[1:], "0123456789") == "" {
		base = path.Base(path.Dir(p))
	}
	base = strings.ReplaceAll(base[strings.LastIndex(base, "-")+1:], ".", "")
	name := base
	for i := 2; slices.Contains(slices.Collect(maps.Values(r.imports)), name); i++ {
		name = base + strconv.Itoa(i)
	}
	r.imports[p] = name
	return name
}

// matchTemplate are the names of the blocks that match a pattern, sorted, as
// ent's function of that name: "command/flags/additional/*".
func (r *renderer) matchTemplate(pattern string) (names []string, err error) {
	for _, t := range r.templates.Templates() {
		ok, err := path.Match(pattern, t.Name())
		if err != nil {
			return nil, err
		}
		if ok {
			names = append(names, t.Name())
		}
	}
	slices.Sort(names)
	return names, nil
}

// xtemplate runs the block of a name, as ent's function of that name; the
// space around its text is cut.
func (r *renderer) xtemplate(name string, node any) (string, error) {
	var b bytes.Buffer
	err := r.templates.ExecuteTemplate(&b, name, node)
	return strings.TrimSpace(b.String()), err
}

// render runs a block for an *Operation or *Arg, the first of these that
// is defined:
//
//  1. "<block>/<operation>" or "<block>/<operation>.<argument>": for this
//     node alone ("command/print/deleteProject", "arg/value/deleteProject.id")
//  2. "<block>/<Annotation>": for the nodes that have the annotation
//  3. "<block>"
func (r *renderer) render(block string, node any) (string, error) {
	var names []string
	switch n := node.(type) {
	case *Operation:
		names = append([]string{n.Name}, slices.Sorted(maps.Keys(n.Annotations))...)
	case *Arg:
		names = append([]string{n.Op.Name + "." + n.Name}, slices.Sorted(maps.Keys(n.Annotations))...)
	}
	for _, name := range names {
		name = block + "/" + name
		// An operation called run has no block of its own at command/run.
		if t := r.templates.Lookup(name); t != nil && !r.defaults[name] {
			return r.xtemplate(name, node)
		}
	}
	return r.xtemplate(block, node)
}

// file renders one block as a whole Go file; no text, no file.
func (r *renderer) file(files Files, name, block string, g *Graph, node any) error {
	r.imports = map[string]string{}
	body, err := r.render(block, node)
	if err != nil || body == "" {
		return err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%spackage %s\n\n", writer.GeneratedHeader, g.Package)
	if len(r.imports) > 0 {
		b.WriteString("import (\n")
		for _, p := range slices.Sorted(maps.Keys(r.imports)) {
			if alias := r.imports[p]; alias != path.Base(p) {
				b.WriteString(alias + " ")
			}
			fmt.Fprintf(&b, "%q\n", p)
		}
		b.WriteString(")\n\n")
	}
	b.WriteString(body)
	src, err := format.Source([]byte(b.String()))
	if err != nil {
		line := ""
		var list scanner.ErrorList
		if errors.As(err, &list) {
			line = strings.TrimSpace(strings.Split(b.String(), "\n")[list[0].Pos.Line-1])
		}
		return fmt.Errorf("%s: block %q renders no valid Go: %w\n\t%s", name, block, err, line)
	}
	files[name] = src
	return nil
}

// addedBlock is the start of the names of the blocks that are added.
var addedBlock = regexp.MustCompile(`^(file|cli/field|cli/setup|command/\w+/additional)/`)

// load puts the templates together: the default ones, then those added, so
// a later block of the same name replaces an earlier one.
func (g *generator) load() (*renderer, error) {
	base, err := NewTemplate("cligen").ParseFS(templateFS, "template/*.tmpl")
	if err != nil {
		return nil, err
	}
	r := &renderer{templates: base.Template, defaults: map[string]bool{}}
	for _, t := range base.Templates() {
		r.defaults[t.Name()] = true
	}
	for _, t := range slices.Concat(g.extensions.templates, g.templates) {
		base.Funcs(t.FuncMap)
		for _, b := range t.Templates() {
			if b.Tree == nil {
				continue
			}
			// matchTemplate would not find it, and nothing would say so.
			if added := addedBlock.FindString(b.Name()); strings.Contains(strings.TrimPrefix(b.Name(), added), "/") && added != "" {
				return nil, fmt.Errorf("the block %q has a / in its own name, behind %s: take it out", b.Name(), added)
			}
			if _, err := base.AddParseTree(b.Name(), b.Tree); err != nil {
				return nil, err
			}
		}
	}
	base.Funcs(r.funcs())
	return r, nil
}

// render is the innermost Generator: the templates.
func (g *generator) render(graph *Graph) (Files, error) {
	if err := graph.check(); err != nil {
		return nil, err
	}
	r, err := g.load()
	if err != nil {
		return nil, err
	}
	files := Files{}
	for _, op := range graph.Operations {
		name := op.Kind + "_" + util.ToSnakeCase(op.Name)
		for files[name+suffix] != nil { // planA and plana
			name += "_2"
		}
		if err := r.file(files, name+suffix, "command", graph, op); err != nil {
			return nil, err
		}
	}
	if err := r.file(files, "root"+suffix, "root", graph, graph); err != nil {
		return nil, err
	}
	blocks, err := r.matchTemplate("file/*")
	if err != nil {
		return nil, err
	}
	for _, block := range blocks {
		name, before := strings.TrimPrefix(block, "file/"), maps.Clone(files)
		if err := r.file(files, name+suffix, block, graph, graph); err != nil {
			return nil, err
		}
		for other := range before { // some systems do not tell capitals apart
			if strings.EqualFold(other, name+suffix) {
				return nil, fmt.Errorf("the block %q is the file %s, and there is %s already: give the block another name", block, name+suffix, other)
			}
		}
		if name[0] == '_' || name[0] == '.' {
			return nil, fmt.Errorf("the block %q is the file %s, and Go does not read a file that begins with %c: give the block another name", block, name+suffix, name[0])
		}
	}
	return files, nil
}
