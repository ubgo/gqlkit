package commandgen

import (
	"cmp"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// SummaryChange is one change of the command surface since the list the
// generator wrote last time: what a script that calls the app may trip
// on after a regeneration.
type SummaryChange struct {
	// Kind is one of the Change constants.
	Kind    string `json:"kind"`
	Command string `json:"command"`
	Text    string `json:"text"`
}

// Change kinds. A renamed command is one removed and one added; a renamed
// flag is one removed and one added flag.
const (
	ChangeCommandRemoved = "command-removed"
	ChangeCommandAdded   = "command-added"
	ChangeFlagRemoved    = "flag-removed"
	ChangeFlagAdded      = "flag-added"
	ChangeRequired       = "required"
	ChangePositional     = "positional"
	ChangePaged          = "paged"
	ChangeUnpaged        = "unpaged"
)

// changeKinds are the kinds in the order a command's changes are listed.
var changeKinds = []string{ChangeCommandRemoved, ChangeCommandAdded, ChangePositional, ChangeFlagRemoved, ChangeFlagAdded, ChangeRequired, ChangePaged, ChangeUnpaged}

// changesHeading starts the summary's part on the changes.
const changesHeading = "changed since the previous list (scripts that call these may break):"

// compareWithPrevious reads the list the generator wrote into dir last
// time, from the Go file of files that holds it, and lists the changes of
// cur against it. The Go file is the source because it is always written
// and holds the whole list exactly (llms.txt can be switched off or
// renamed, leaves hidden commands out and is prose). No previous file is
// no changes and no note; one that cannot be read back (a template
// replaced the list block) is a note, never a guess.
func compareWithPrevious(dir string, files map[string][]byte, cur *commandspec.List) ([]SummaryChange, string) {
	if dir == "" {
		return nil, ""
	}
	for _, name := range slices.Sorted(func(yield func(string) bool) {
		for n := range files {
			if strings.HasSuffix(n, ".go") && !yield(n) {
				return
			}
		}
	}) {
		src, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		old, err := readList(src)
		if errors.Is(err, errNoList) {
			continue
		}
		if err != nil {
			return nil, fmt.Sprintf("changes since the previous list: not compared, %s cannot be read back (%v)", name, err)
		}
		return listChanges(old, cur), ""
	}
	return nil, ""
}

// errNoList is a Go file with no command list in it.
var errNoList = errors.New("no command list")

// readList reads a generated Go file back into the list it builds: the
// &commandspec.List{...} literal, decoded field by field (the inverse of
// goLit). A Go function in it (Column.Func, Confirm.If) is left nil: the
// comparison does not read it. A field this version does not know is
// skipped.
func readList(src []byte) (*commandspec.List, error) {
	f, err := parser.ParseFile(token.NewFileSet(), "", src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var lit *ast.CompositeLit
	ast.Inspect(f, func(n ast.Node) bool {
		if c, ok := n.(*ast.CompositeLit); ok && lit == nil && isSpecType(c.Type, "List") {
			lit = c
		}
		return lit == nil
	})
	if lit == nil {
		return nil, errNoList
	}
	l := &commandspec.List{}
	if err := decodeExpr(lit, reflect.ValueOf(l).Elem()); err != nil {
		return nil, err
	}
	return l, nil
}

// isSpecType reports whether a type expression is commandspec.<name>.
func isSpecType(e ast.Expr, name string) bool {
	s, ok := e.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := s.X.(*ast.Ident)
	return ok && pkg.Name == "commandspec" && s.Sel.Name == name
}

// decodeExpr sets v from a Go literal expression.
func decodeExpr(e ast.Expr, v reflect.Value) error {
	switch v.Kind() {
	case reflect.Func:
		return nil
	case reflect.Interface:
		return decodeAny(e, v)
	}
	switch x := e.(type) {
	case *ast.Ident:
		switch {
		case x.Name == "nil":
			v.SetZero()
		case v.Kind() == reflect.Bool && (x.Name == "true" || x.Name == "false"):
			v.SetBool(x.Name == "true")
		default:
			return fmt.Errorf("%s is not a literal", x.Name)
		}
		return nil
	case *ast.UnaryExpr:
		if x.Op == token.AND && v.Kind() == reflect.Pointer {
			p := reflect.New(v.Type().Elem())
			if err := decodeExpr(x.X, p.Elem()); err != nil {
				return err
			}
			v.Set(p)
			return nil
		}
		if b, ok := x.X.(*ast.BasicLit); ok && x.Op == token.SUB {
			return decodeBasic(&ast.BasicLit{Kind: b.Kind, Value: "-" + b.Value}, v)
		}
	case *ast.CallExpr:
		if len(x.Args) != 1 {
			break
		}
		if s, ok := x.Fun.(*ast.SelectorExpr); ok && isSpecType(s, "Ptr") && v.Kind() == reflect.Pointer {
			p := reflect.New(v.Type().Elem())
			if err := decodeExpr(x.Args[0], p.Elem()); err != nil {
				return err
			}
			v.Set(p)
			return nil
		}
		if _, ok := x.Fun.(*ast.Ident); ok {
			// A conversion: int64(3), float64(2).
			return decodeExpr(x.Args[0], v)
		}
	case *ast.BasicLit:
		return decodeBasic(x, v)
	case *ast.CompositeLit:
		return decodeComposite(x, v)
	}
	return fmt.Errorf("cannot read %T into %s", e, v.Type())
}

// anyTypes are the types goLit spells in an `any` (a default, a JSON
// value): a conversion's or a composite literal's type.
var anyTypes = map[string]reflect.Type{
	"string": reflect.TypeFor[string](), "bool": reflect.TypeFor[bool](), "int": reflect.TypeFor[int](),
	"int8": reflect.TypeFor[int8](), "int16": reflect.TypeFor[int16](), "int32": reflect.TypeFor[int32](), "int64": reflect.TypeFor[int64](),
	"float32": reflect.TypeFor[float32](), "float64": reflect.TypeFor[float64](),
	"[]any": reflect.TypeFor[[]any](), "[]string": reflect.TypeFor[[]string](),
	"map[string]any": reflect.TypeFor[map[string]any](), "map[string]string": reflect.TypeFor[map[string]string](),
}

// decodeAny sets an `any` from a literal: an untyped one gets Go's
// default type (string, int, float64, bool), a typed one (int64(3),
// []any{...}) its type.
func decodeAny(e ast.Expr, v reflect.Value) error {
	var t reflect.Type
	switch x := e.(type) {
	case *ast.Ident:
		switch x.Name {
		case "nil":
			v.SetZero()
			return nil
		case "true", "false":
			t = anyTypes["bool"]
		}
	case *ast.BasicLit:
		t = map[token.Token]reflect.Type{token.STRING: anyTypes["string"], token.INT: anyTypes["int"], token.FLOAT: anyTypes["float64"]}[x.Kind]
	case *ast.UnaryExpr:
		if b, ok := x.X.(*ast.BasicLit); ok && x.Op == token.SUB {
			t = map[token.Token]reflect.Type{token.INT: anyTypes["int"], token.FLOAT: anyTypes["float64"]}[b.Kind]
		}
	case *ast.CallExpr:
		if id, ok := x.Fun.(*ast.Ident); ok {
			t = anyTypes[id.Name]
		}
	case *ast.CompositeLit:
		if x.Type != nil {
			t = anyTypes[types(x.Type)]
		}
	}
	if t == nil {
		return fmt.Errorf("cannot read %T into an any", e)
	}
	n := reflect.New(t).Elem()
	if err := decodeExpr(e, n); err != nil {
		return err
	}
	v.Set(n)
	return nil
}

// types spells a type expression as goLit writes it ([]any,
// map[string]any).
func types(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.ArrayType:
		return "[]" + types(x.Elt)
	case *ast.MapType:
		return "map[" + types(x.Key) + "]" + types(x.Value)
	case *ast.InterfaceType:
		return "any"
	}
	return ""
}

// decodeBasic sets v from a string or number literal.
func decodeBasic(b *ast.BasicLit, v reflect.Value) error {
	switch {
	case b.Kind == token.STRING && v.Kind() == reflect.String:
		s, err := strconv.Unquote(b.Value)
		if err != nil {
			return err
		}
		v.SetString(s)
	case b.Kind == token.INT && v.CanInt():
		n, err := strconv.ParseInt(b.Value, 0, 64)
		if err != nil {
			return err
		}
		v.SetInt(n)
	case (b.Kind == token.INT || b.Kind == token.FLOAT) && v.CanFloat():
		n, err := strconv.ParseFloat(b.Value, 64)
		if err != nil {
			return err
		}
		v.SetFloat(n)
	default:
		return fmt.Errorf("cannot read %s into %s", b.Value, v.Type())
	}
	return nil
}

// decodeComposite sets v from a struct, slice or map literal; a pointer
// target gets a new value (a slice of pointers may leave out the &T).
func decodeComposite(c *ast.CompositeLit, v reflect.Value) error {
	if v.Kind() == reflect.Pointer {
		p := reflect.New(v.Type().Elem())
		if err := decodeComposite(c, p.Elem()); err != nil {
			return err
		}
		v.Set(p)
		return nil
	}
	switch v.Kind() {
	case reflect.Struct:
		for _, el := range c.Elts {
			kv, ok := el.(*ast.KeyValueExpr)
			if !ok {
				return fmt.Errorf("%s literal without field names", v.Type())
			}
			key, ok := kv.Key.(*ast.Ident)
			if !ok {
				return fmt.Errorf("%s literal with a key that is not a field", v.Type())
			}
			f := v.FieldByName(key.Name)
			if !f.IsValid() || !f.CanSet() {
				continue
			}
			if err := decodeExpr(kv.Value, f); err != nil {
				return fmt.Errorf("%s: %w", key.Name, err)
			}
		}
	case reflect.Slice:
		s := reflect.MakeSlice(v.Type(), len(c.Elts), len(c.Elts))
		for i, el := range c.Elts {
			if err := decodeExpr(el, s.Index(i)); err != nil {
				return err
			}
		}
		v.Set(s)
	case reflect.Map:
		m := reflect.MakeMapWithSize(v.Type(), len(c.Elts))
		for _, el := range c.Elts {
			kv, ok := el.(*ast.KeyValueExpr)
			if !ok {
				return fmt.Errorf("%s literal without keys", v.Type())
			}
			k, val := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
			if err := decodeExpr(kv.Key, k); err != nil {
				return err
			}
			if err := decodeExpr(kv.Value, val); err != nil {
				return err
			}
			m.SetMapIndex(k, val)
		}
		v.Set(m)
	default:
		return fmt.Errorf("cannot read a composite literal into %s", v.Type())
	}
	return nil
}

// surface is what a command line of one command is made of: the words it
// takes by position, its flags (spelled as typed, with whether a run needs
// each) and its paging.
type surface struct {
	words []string
	flags map[string]bool
	// needed are the positional-only words a run needs.
	needed map[string]bool
	paging string
}

// commandSurface reads a command's surface: a flag as typed (a secret's
// --<flag>-stdin), needed as help marks it "required" (Arg.Needed); a
// positional word without a flag is in words only.
func commandSurface(c *commandspec.Command) surface {
	s := surface{flags: map[string]bool{}, needed: map[string]bool{}}
	for _, a := range commandspec.PositionalArgs(c) {
		w := commandspec.EnvName(a.Name)
		if a.Variadic {
			w += "..."
		}
		s.words = append(s.words, w)
	}
	for _, a := range c.Args {
		switch {
		case a.Flag == "" && a.Positional > 0:
			s.needed[commandspec.EnvName(a.Name)] = a.Needed()
		case a.Flag == "":
		case a.Secret:
			s.flags["--"+a.Flag+"-stdin"] = a.Needed()
		default:
			s.flags["--"+a.Flag] = a.Needed()
		}
	}
	if c.Custom != nil {
		for _, p := range c.Custom.Positional {
			s.words = append(s.words, commandspec.EnvName(p))
		}
		for name, f := range c.Custom.Flags {
			s.flags["--"+name] = f != nil && f.Required
		}
	}
	if c.Paging != nil {
		s.paging = cmp.Or(c.Paging.Style, "paged")
	}
	return s
}

// listChanges lists what changed from old to cur, command by command (by
// name), each command's changes in changeKinds order.
func listChanges(old, cur *commandspec.List) []SummaryChange {
	var out []SummaryChange
	add := func(kind, cmd, text string) {
		out = append(out, SummaryChange{Kind: kind, Command: cmd, Text: cmd + ": " + text})
	}
	was := map[string]*commandspec.Command{}
	for _, c := range old.Commands {
		was[c.Name] = c
	}
	now := map[string]bool{}
	for _, c := range cur.Commands {
		now[c.Name] = true
		prev, ok := was[c.Name]
		if !ok {
			add(ChangeCommandAdded, c.Name, "added")
			continue
		}
		surfaceChanges(commandSurface(prev), commandSurface(c), func(kind, text string) { add(kind, c.Name, text) })
	}
	for _, c := range old.Commands {
		if !now[c.Name] {
			add(ChangeCommandRemoved, c.Name, "removed")
		}
	}
	slices.SortStableFunc(out, func(a, b SummaryChange) int {
		return cmp.Or(strings.Compare(a.Command, b.Command), slices.Index(changeKinds, a.Kind)-slices.Index(changeKinds, b.Kind), strings.Compare(a.Text, b.Text))
	})
	return out
}

// surfaceChanges reports how one command's surface changed.
func surfaceChanges(was, now surface, add func(kind, text string)) {
	if !slices.Equal(was.words, now.words) {
		add(ChangePositional, fmt.Sprintf("takes %s by position, was %s", wordsText(now.words), wordsText(was.words)))
	}
	for flag := range was.flags {
		if _, ok := now.flags[flag]; !ok {
			add(ChangeFlagRemoved, flag+" removed")
		}
	}
	for flag, needed := range now.flags {
		prev, ok := was.flags[flag]
		switch {
		case !ok && needed:
			add(ChangeFlagAdded, flag+" added, required")
		case !ok:
			add(ChangeFlagAdded, flag+" added")
		case needed && !prev:
			add(ChangeRequired, flag+" is now required")
		}
	}
	for word, needed := range now.needed {
		if prev, ok := was.needed[word]; ok && needed && !prev {
			add(ChangeRequired, word+" is now required")
		}
	}
	switch {
	case was.paging == "" && now.paging != "":
		add(ChangePaged, "now paged ("+now.paging+"); without --all a run sends one request, --all follows every page")
	case was.paging != "" && now.paging == "":
		add(ChangeUnpaged, "no longer paged; a run sends one request, --all is gone")
	}
}

// wordsText is positional words for the summary: `A B`, or none.
func wordsText(words []string) string {
	if len(words) == 0 {
		return "none"
	}
	return "`" + strings.Join(words, " ") + "`"
}
