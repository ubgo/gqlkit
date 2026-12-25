package cligen

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"go/format"
	"go/scanner"
	"go/token"
	"go/types"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/template"
	"text/template/parse"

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
	project   map[string]bool // the names of the project's blocks
	imports   map[string]string
	ran       map[string]bool // the "+" and default blocks rendered for the file, "<node> <block>"
	active    []string        // the blocks being rendered now, "<node> <block>"
	used      map[string]bool // every block rendered in this generation
}

func (r *renderer) funcs() template.FuncMap {
	return template.FuncMap{
		"import": r.importPath,
		"render": r.render,
		"blocks": r.blocks,
		// whether the runtime has something to keep for the command
		"needsGuard": func(op *Operation) bool {
			for a := range op.Annotations {
				if r.templates.Lookup("command/guard+"+a) != nil {
					return true
				}
			}
			return len(op.Hidden()) > 0
		},
		"go": goLiteral,
		// gqlkit's names for the words of a schema: hivePage is HivePage.
		"pascalCase": util.ToPascalCase,
		"camelCase":  util.ToCamelCase,
		"camel":      func(s string) string { return strings.ToLower(s[:1]) + s[1:] },
		"fields":     strings.Fields,
		"last":       func(words []string) string { return words[len(words)-1] },
	}
}

// goLiteral is a value as Go source: %#v, and a multi-line text in backquotes.
func goLiteral(v any) string {
	if s, ok := v.(string); ok && strings.Contains(s, "\n") && strconv.CanBackquote(strings.ReplaceAll(s, "\n", "")) {
		return "`" + s + "`"
	}
	return fmt.Sprintf("%#v", v)
}

// ownNames are the names the default templates and the extensions give to
// variables and types: no package is called by one.
var ownNames = []string{"all", "app", "args", "c", "cli", "cmd", "data", "err", "fill", "flags", "output", "request", "root", "value", "yes"}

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
	taken := slices.Collect(maps.Values(r.imports))
	for i := 2; slices.Contains(taken, name) || slices.Contains(ownNames, name) || token.IsKeyword(name) || types.Universe.Lookup(name) != nil; i++ {
		name = base + strconv.Itoa(i)
	}
	r.imports[p] = name
	return name
}

// blocks are the names of the defined blocks "<prefix>/<name>", sorted.
func (r *renderer) blocks(prefix string) []string {
	var names []string
	for _, t := range r.templates.Templates() {
		if strings.HasPrefix(t.Name(), prefix+"/") {
			names = append(names, t.Name())
		}
	}
	slices.Sort(names)
	return names
}

// render runs a block for a node (*Graph, *Operation or *Arg). The first of
// these that is defined is the block:
//
//  1. "<block>/<node>": the project's, for this node alone
//     ("command/deleteProject", "arg/value/deleteProject.id")
//  2. "<block>@<Annotation>": an extension's, for the nodes it annotates
//  3. "<block>": the project's, else the default
//
// After it come the "<block>+<Annotation>" blocks of the node's annotations,
// the extensions' and then the project's, each by name: a block of the project's never takes away a question or a mask.
// Two of kind 2 on one node are an error:
// extensions do not know each other, so the project decides, with 1.
func (r *renderer) render(block string, node any) (string, error) {
	name, annotations := "", Annotations(nil)
	switch n := node.(type) {
	case *Operation:
		name, annotations = n.Name, n.Annotations
	case *Arg:
		name, annotations = n.Op.Name+"."+n.Name, n.Annotations
	}
	own := block + "/" + name
	var run, added, mine []string
	for _, a := range slices.Sorted(maps.Keys(annotations)) {
		if r.templates.Lookup(block+"@"+a) != nil {
			run = append(run, block+"@"+a)
		}
		if r.templates.Lookup(block+"+"+a) != nil {
			if r.project[block+"+"+a] {
				mine = append(mine, block+"+"+a)
			} else {
				added = append(added, block+"+"+a)
			}
		}
	}
	if r.project[own] && !r.defaults[own] {
		run = []string{own}
	}
	if len(run) > 1 {
		return "", fmt.Errorf("%s: both %s: define %q in a template of your own to say what happens", name, strings.Join(run, " and "), block+"/"+name)
	}
	if len(run) == 0 {
		run = []string{block}
	}
	if r.project[block] && strings.HasPrefix(block, "command/") && run[0] != block && !r.project[run[0]] {
		return "", fmt.Errorf("%s: your block %q is for every command, and an extension has %q for this one: define %q to say what happens", name, block, run[0], own)
	}
	if block == "command/flags" {
		mine = append(mine, "guard")
	}
	var parts []string
	for _, b := range slices.Concat(run, added, mine) {
		here := name + " " + b
		r.ran[here], r.used[b] = true, true
		if slices.Contains(r.active, here) {
			return "", fmt.Errorf("%s: the block %q renders itself: the one it replaces is gone, so write out what you need of it", name, b)
		}
		r.active = append(r.active, here)
		text, err := r.execute(b, node)
		r.active = r.active[:len(r.active)-1]
		if err != nil {
			return "", err
		}
		if text = strings.TrimSpace(text); text != "" || !lines(block) {
			parts = append(parts, text)
		}
	}
	if len(parts) == 0 || !lines(block) {
		return strings.Join(parts, "\n"), nil
	}
	return ownLine + strings.Join(parts, ownLine) + ownLine, nil
}

// ownLine stands for one line break between the texts of two blocks, however
// they begin and end: a comment at the end of one is not to swallow the next.
const ownLine = "\x00"

var aroundOwnLine = regexp.MustCompile(`\s*\x00[\s\x00]*`)

// lines reports whether a block is made of lines of Go inside a function.
func lines(block string) bool {
	return strings.HasPrefix(block, "command/") || strings.HasPrefix(block, "arg/") || strings.HasPrefix(block, "cli/setup")
}

func (r *renderer) execute(block string, node any) (string, error) {
	var b bytes.Buffer
	err := r.templates.ExecuteTemplate(&b, block, node)
	return b.String(), err
}

// file renders one block as a whole Go file; no text, no file.
func (r *renderer) file(files Files, name, block string, g *Graph, node any) error {
	r.imports = map[string]string{}
	body, err := r.render(block, node)
	if err != nil {
		return err
	}
	if strings.TrimSpace(body) == "" {
		return nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%spackage %s\n\nimport (\n", writer.GeneratedHeader, g.Package)
	for _, p := range slices.Sorted(maps.Keys(r.imports)) {
		if alias := r.imports[p]; alias != path.Base(p) {
			b.WriteString(alias + " ")
		}
		fmt.Fprintf(&b, "%q\n", p)
	}
	b.WriteString(")\n\n" + body)
	text := aroundOwnLine.ReplaceAllString(strings.Replace(b.String(), "import (\n)\n\n", "", 1), "\n")
	src, err := format.Source([]byte(text))
	if err != nil {
		var list scanner.ErrorList
		if errors.As(err, &list) {
			block += "\", in the line \"" + strings.TrimSpace(strings.Split(text, "\n")[list[0].Pos.Line-1])
		}
		return fmt.Errorf("%s: block \"%s\", renders no valid Go: %w", name, block, err)
	}
	if files[name] != nil {
		return fmt.Errorf("the block %q makes %s, which is there already: give it another name", block, name)
	}
	files[name] = src
	return nil
}

// load puts the templates together: the default ones, the extensions', then
// the project's, so a later block of the same name wins.
func (g *generator) load() (*renderer, error) {
	base, err := NewTemplate("cligen").ParseFS(templateFS, "template/*.tmpl")
	if err != nil {
		return nil, err
	}
	r := &renderer{templates: base.Template, defaults: map[string]bool{}, project: map[string]bool{}}
	for _, b := range defined(base) {
		r.defaults[b.Name()] = true
	}
	extension := map[string]bool{}
	for _, t := range g.extensions {
		base.Funcs(t.FuncMap)
		for _, b := range defined(t) {
			if extension[b.Name()] {
				return nil, fmt.Errorf("two extensions define the block %q", b.Name())
			}
			extension[b.Name()] = true
			if _, err := base.AddParseTree(b.Name(), b.Tree); err != nil {
				return nil, err
			}
		}
	}
	// text/template keeps the block it has when the new one is empty.
	nothing := template.Must(template.New("").Parse(`{{ "" }}`)).Tree
	for _, t := range g.templates {
		base.Funcs(t.FuncMap)
		for _, b := range defined(t) {
			if r.project[b.Name()] {
				return nil, fmt.Errorf("two of your templates define the block %q", b.Name())
			}
			if extension[b.Name()] || b.Name() == "guard" || strings.HasPrefix(b.Name(), "command/guard") && !strings.Contains(b.Name(), "+") {
				return nil, fmt.Errorf("the block %q is an extension's: yours can stand beside it, for one operation (\"<block>/<operation>\") or with an annotation of your own", b.Name())
			}
			r.project[b.Name()] = true
			if parse.IsEmptyTree(b.Root) {
				b.Tree = nothing
			}
			if _, err := base.AddParseTree(b.Name(), b.Tree); err != nil {
				return nil, err
			}
		}
	}
	base.Funcs(r.funcs())
	return r, nil
}

// defined are the blocks a template defines, without the file they are in.
func defined(t *templater.Template) []*template.Template {
	return slices.DeleteFunc(t.Templates(), func(b *template.Template) bool {
		return b.Tree == nil || b.Name() == t.Name() || strings.HasSuffix(b.Name(), ".tmpl")
	})
}

// render is the innermost Generator: the templates.
func (g *generator) render(graph *Graph) (Files, error) {
	r, err := g.load()
	if err != nil {
		return nil, err
	}
	if err := graph.checkNodes(); err != nil {
		return nil, err
	}
	r.ran, r.used = map[string]bool{}, map[string]bool{}
	for _, op := range graph.Operations {
		if op.Query, err = r.render("query", op); err != nil {
			return nil, err
		}
		if err := op.checkQuery(); err != nil {
			return nil, err
		}
	}
	for _, check := range append(g.checks, (*Graph).check, r.checkBlocks) {
		if err := check(graph); err != nil {
			return nil, err
		}
	}
	files := Files{}
	for _, op := range graph.Operations {
		r.ran = map[string]bool{}
		name := op.Kind + "_" + util.ToSnakeCase(op.Name) + "_gen.go"
		if err := r.file(files, name, "command", graph, op); err != nil {
			return nil, err
		}
		if err := r.checkRan(op); err != nil {
			return nil, err
		}
		if err := op.checkGiven(name, files[name], func(a *Arg) bool {
			return r.ran[op.Name+"."+a.Name+" arg/value"] && !r.project["arg/value"]
		}); err != nil {
			return nil, err
		}
	}
	if err := r.file(files, "root_gen.go", "root", graph, graph); err != nil {
		return nil, err
	}
	for _, block := range r.blocks("file") {
		if err := r.file(files, strings.TrimPrefix(block, "file/")+"_gen.go", block, graph, graph); err != nil {
			return nil, err
		}
	}
	for name := range r.project {
		if base, rest := r.part(name); rest != "" && base != "" && !r.used[name] {
			return nil, fmt.Errorf("nothing renders the block %q: nothing has the annotation, or a block of yours replaces the one it would be in", name)
		}
	}
	return files, nil
}

// checkRan refuses a command that lost what an annotation adds to it: a
// command/run of the project's that does not render command/answer would
// print a secret.
func (r *renderer) checkRan(op *Operation) error {
	lost := func(node string, annotations Annotations, isArg bool) error {
		for _, t := range r.templates.Templates() {
			block, name, ok := strings.Cut(t.Name(), "+")
			if ok && block != "query" && annotations[name] != nil && strings.HasPrefix(block, "arg/") == isArg && !r.ran[node+" "+t.Name()] {
				return fmt.Errorf("%s: a block of yours leaves out %q: put {{ render %q . }} into it, or take the annotation %s away", node, t.Name(), block, name)
			}
		}
		return nil
	}
	if len(op.Hidden()) > 0 && !r.ran[op.Name+" guard"] {
		return fmt.Errorf("%s: a block of yours leaves out command/flags, and an argument is a secret: put {{ render \"command/flags\" . }} into it", op.Name)
	}
	if err := lost(op.Name, op.Annotations, false); err != nil {
		return err
	}
	for _, a := range op.Args {
		if err := lost(op.Name+"."+a.Name, a.Annotations, true); err != nil {
			return err
		}
	}
	return nil
}

// checkBlocks refuses what would be ignored in silence: an annotation that no
// template reads where it stands, and a block of the project's that nothing
// renders.
func (r *renderer) checkBlocks(g *Graph) error {
	texts := map[string]string{}
	var all strings.Builder
	for _, t := range r.templates.Templates() {
		if t.Tree != nil {
			texts[t.Name()] = t.Root.String()
			all.WriteString(texts[t.Name()])
		}
	}
	for name := range texts {
		if block, after, _ := strings.Cut(name, "+"); after != "" && (block == "command/print" || block == "command/run") {
			return fmt.Errorf("nothing runs after command/print, so the block %q would not: use %q, or command/before", name, "command/answer+"+after)
		}
	}
	// Two kinds of node: operations, and arguments (true).
	nodes := map[bool]map[string]int{false: {}, true: {}}
	add := func(isArg bool, node string, annotations Annotations) error {
		nodes[isArg][node]++
		for name := range annotations {
			if !reads(texts, name, isArg) {
				return fmt.Errorf("%s has the annotation %s, and no template reads it there: add its extension, or annotate what it is for (an operation, or an argument)", node, name)
			}
		}
		return nil
	}
	for _, op := range g.Operations {
		if err := add(false, op.Name, op.Annotations); err != nil {
			return err
		}
		for _, a := range op.Args {
			if err := add(true, op.Name+"."+a.Name, a.Annotations); err != nil {
				return err
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(r.project)) {
		base, rest := r.part(name)
		if base == name || strings.Contains(all.String(), strconv.Quote(name)) {
			continue
		}
		if base == "" {
			return fmt.Errorf("nothing renders the block %q", name)
		}
		isArg := strings.HasPrefix(base, "arg/")
		switch on := nodes[isArg][rest]; {
		case name[len(base)] != '/': // by annotation: that it was rendered is seen at the end
		case on == 0:
			return fmt.Errorf("the block %q is for %q, which the graph does not have", name, rest)
		case on > 1:
			return fmt.Errorf("the block %q is for a query and a mutation: annotate the one you mean and name the block %q", name, base+"@<Annotation>")
		}
	}
	return nil
}

// part splits the name of a block into the default block it is for and the
// rest; a block that is rendered under its own name is its own base, and a
// helper has none.
func (r *renderer) part(name string) (base, rest string) {
	if r.defaults[name] || strings.HasPrefix(name, "file/") || strings.HasPrefix(name, "cli/field/") || strings.HasPrefix(name, "cli/setup/") {
		return name, ""
	}
	for d := range r.defaults {
		if len(d) > len(base) && strings.HasPrefix(name, d) && strings.ContainsAny(name[len(d):len(d)+1], "/@+") {
			base, rest = d, name[len(d)+1:]
		}
	}
	if base == "root" { // there is one
		return "", ""
	}
	return base, rest
}

// reads reports whether a template reads an annotation on this kind of node.
// Blocks named for it say for which kind it is; without any, its name in the
// text of a block will do.
func reads(texts map[string]string, annotation string, isArg bool) bool {
	inText := regexp.MustCompile(`\.` + regexp.QuoteMeta(annotation) + `\b|"` + regexp.QuoteMeta(annotation) + `"`)
	kinds, mentioned := map[bool]bool{}, false
	for block, text := range texts {
		if strings.HasSuffix(block, "@"+annotation) || strings.HasSuffix(block, "+"+annotation) {
			kinds[strings.HasPrefix(block, "arg/")] = true
		}
		mentioned = mentioned || inText.MatchString(text)
	}
	return kinds[isArg] || len(kinds) == 0 && mentioned
}
