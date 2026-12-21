package commandgen

import (
	"fmt"
	"go/token"
	"reflect"
	"runtime"
	"sort"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// GoImport is one import the generated code needs for a Go function a
// hook put in the list (a computed column, a confirm condition).
type GoImport struct {
	// Alias is the name the generated code uses for the package.
	Alias string
	// Path is the package's import path.
	Path string
}

// funcRef is a Go function's package path and name, read from the running
// program: the generator writes a reference to it, so it must be a
// top-level function of an importable package (not package main, not a
// closure, a method value or a generic instance).
func funcRef(v reflect.Value) (path, name string, err error) {
	full := runtime.FuncForPC(v.Pointer()).Name()
	slash := strings.LastIndex(full, "/")
	dot := strings.Index(full[slash+1:], ".")
	if dot < 0 {
		return "", "", fmt.Errorf("commandgen: cannot name the Go function %q", full)
	}
	path, name = full[:slash+1+dot], full[slash+1+dot+1:]
	if path == "main" || !token.IsIdentifier(name) || !token.IsExported(name) {
		return "", "", fmt.Errorf("commandgen: the Go function %s cannot be written into the generated code; use an exported top-level function of an importable package (not main, not a closure or method)", full)
	}
	return path, name, nil
}

// importAlias is the generated code's name for a package: its last path
// element, made an identifier.
func importAlias(path string) string {
	last := path[strings.LastIndex(path, "/")+1:]
	b := []rune(last)
	for i, r := range b {
		if !(r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' && i > 0) {
			b[i] = '_'
		}
	}
	return string(b)
}

// Imports lists the packages of the Go functions in the list (column
// functions, confirm conditions), sorted by path. Two packages with the
// same alias, or one named like the generated package's own imports,
// fail.
func (m *Model) Imports() ([]GoImport, error) {
	paths := map[string]bool{}
	var firstErr error
	walkFuncs(reflect.ValueOf(m.List), func(f reflect.Value) {
		p, _, err := funcRef(f)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			return
		}
		paths[p] = true
	})
	if firstErr != nil {
		return nil, firstErr
	}
	out := make([]GoImport, 0, len(paths))
	byAlias := map[string]string{"commandspec": "github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"}
	for p := range paths {
		a := importAlias(p)
		if other, ok := byAlias[a]; ok && other != p {
			return nil, fmt.Errorf("commandgen: Go functions from %s and %s: both packages would be %q in the generated code; move one", other, p, a)
		}
		byAlias[a] = p
		out = append(out, GoImport{Alias: a, Path: p})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

// walkFuncs calls fn for every non-nil func value reachable from v.
func walkFuncs(v reflect.Value, fn func(reflect.Value)) {
	switch v.Kind() {
	case reflect.Func:
		if !v.IsNil() {
			fn(v)
		}
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			walkFuncs(v.Elem(), fn)
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				walkFuncs(v.Field(i), fn)
			}
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			walkFuncs(v.Index(i), fn)
		}
	case reflect.Map:
		iter := v.MapRange()
		for iter.Next() {
			walkFuncs(iter.Value(), fn)
		}
	}
}

// SameList reports whether two command lists are the same, as
// reflect.DeepEqual does, except that Go functions (a column's Func, a
// confirm's If) are the same when they are the same function. A
// freshness test compares the compiled cmdlist.List() with the model the
// hooks built through it (reflect.DeepEqual never finds two non-nil
// functions equal).
func SameList(a, b *commandspec.List) bool {
	return sameValue(reflect.ValueOf(a), reflect.ValueOf(b))
}

func sameValue(a, b reflect.Value) bool {
	if a.IsValid() != b.IsValid() {
		return false
	}
	if !a.IsValid() {
		return true
	}
	if a.Type() != b.Type() {
		return false
	}
	switch a.Kind() {
	case reflect.Func:
		if a.IsNil() || b.IsNil() {
			return a.IsNil() == b.IsNil()
		}
		return a.Pointer() == b.Pointer()
	case reflect.Pointer, reflect.Interface:
		if a.IsNil() || b.IsNil() {
			return a.IsNil() == b.IsNil()
		}
		return sameValue(a.Elem(), b.Elem())
	case reflect.Struct:
		for i := 0; i < a.NumField(); i++ {
			if !a.Type().Field(i).IsExported() {
				continue
			}
			if !sameValue(a.Field(i), b.Field(i)) {
				return false
			}
		}
		return true
	case reflect.Slice:
		if a.IsNil() != b.IsNil() || a.Len() != b.Len() {
			return false
		}
		for i := 0; i < a.Len(); i++ {
			if !sameValue(a.Index(i), b.Index(i)) {
				return false
			}
		}
		return true
	case reflect.Map:
		if a.IsNil() != b.IsNil() || a.Len() != b.Len() {
			return false
		}
		iter := a.MapRange()
		for iter.Next() {
			bv := b.MapIndex(iter.Key())
			if !bv.IsValid() || !sameValue(iter.Value(), bv) {
				return false
			}
		}
		return true
	}
	return reflect.DeepEqual(a.Interface(), b.Interface())
}
