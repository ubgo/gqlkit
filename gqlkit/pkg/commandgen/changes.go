package commandgen

import (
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
// generator wrote last time. Command is "" for a change of every command.
type SummaryChange struct {
	// Kind is one of the Change constants.
	Kind    string `json:"kind"`
	Command string `json:"command"`
	Text    string `json:"text"`
	// Breaks says that a script that calls the app may fail or read
	// something else; without it every script runs as it did (a command
	// or an optional flag added). A table is read by its titles: one more
	// column, or another order, is no change.
	Breaks bool `json:"breaks"`
}

// Change kinds. A renamed command is one removed and one added (only added
// when its old name is an alias, which still runs it); a renamed flag is
// one removed and one added flag.
const (
	ChangeCommandRemoved = "command-removed"
	ChangeCommandAdded   = "command-added"
	ChangeFlagRemoved    = "flag-removed"
	ChangeFlagAdded      = "flag-added"
	ChangeRequired       = "required"
	ChangeType           = "type"
	ChangeValues         = "values"
	ChangeDefault        = "default"
	ChangeConfirm        = "confirm"
	ChangeAnswer         = "answer"
	ChangeFormat         = "format"
	ChangePositional     = "positional"
	ChangePaged          = "paged"
	ChangeUnpaged        = "unpaged"
	ChangeExit           = "exit"
)

// changeKinds are the kinds in the order a command's changes are listed.
var changeKinds = []string{ChangeCommandRemoved, ChangeCommandAdded, ChangePositional, ChangeFlagRemoved, ChangeFlagAdded, ChangeRequired, ChangeType, ChangeValues, ChangeDefault, ChangeConfirm, ChangeAnswer, ChangeFormat, ChangePaged, ChangeUnpaged, ChangeExit}

// The headings of the summary's two parts on the changes.
const (
	changesHeading = "changed since the previous list (scripts that call these may break):"
	keepsHeading   = "changed since the previous list (scripts keep working):"
)

// compareWithPrevious reads the list the generator wrote into dir last
// time, from the Go file of files that holds it, and lists the changes of
// cur against it. The Go file is the source because it is always written
// and holds the whole list exactly (llms.txt can be switched off or
// renamed, leaves hidden commands out and is prose). No previous file is
// no changes and no note; one that cannot be read back (a template
// replaced the list block) is a note, never a guess. mount holds the app's
// flag settings now; the previous list has its own (List.AppFlags).
func compareWithPrevious(dir string, files map[string][]byte, cur *commandspec.List, mount commandspec.MountInput) ([]SummaryChange, string) {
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
		return listChanges(old, cur, mount), ""
	}
	return nil, ""
}

// errNoList is a Go file with no command list in it.
var errNoList = errors.New("no command list")

// readList reads a generated Go file back into the list it builds: the
// &commandspec.List{...} literal, decoded field by field (the inverse of
// goLit). A Go function in it (Column.Func, Confirm.If) gets a stand-in
// that says it is there and must not be called. A field this version does not know is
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
		if id, ok := e.(*ast.Ident); !ok || id.Name != "nil" {
			v.Set(reflect.MakeFunc(v.Type(), func([]reflect.Value) []reflect.Value {
				panic("commandgen: a function of a list read back from its file")
			}))
		}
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
			return decodePointer(x.X, v)
		}
		if b, ok := x.X.(*ast.BasicLit); ok && x.Op == token.SUB {
			return decodeBasic(&ast.BasicLit{Kind: b.Kind, Value: "-" + b.Value}, v)
		}
	case *ast.CallExpr:
		if len(x.Args) != 1 {
			break
		}
		if s, ok := x.Fun.(*ast.SelectorExpr); ok && isSpecType(s, "Ptr") && v.Kind() == reflect.Pointer {
			return decodePointer(x.Args[0], v)
		}
		if _, ok := x.Fun.(*ast.Ident); ok || isSpecType(x.Fun, "Number") {
			// A conversion: int64(3), float64(2), commandspec.Number("0.1").
			return decodeExpr(x.Args[0], v)
		}
	case *ast.BasicLit:
		return decodeBasic(x, v)
	case *ast.CompositeLit:
		return decodeComposite(x, v)
	}
	return fmt.Errorf("cannot read %T into %s", e, v.Type())
}

// decodePointer sets the pointer v to a new value from the expression.
func decodePointer(e ast.Expr, v reflect.Value) error {
	p := reflect.New(v.Type().Elem())
	if err := decodeExpr(e, p.Elem()); err != nil {
		return err
	}
	v.Set(p)
	return nil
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
		} else if isSpecType(x.Fun, "Number") {
			t = numberType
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
