package commandgen

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Two hooks that give one setting two values would leave the last one, and
// nobody told. So the settings are read after each hook, and one that two of
// them changed fails.

// settings are the values of one thing of the model (the list, a command, an
// argument) by their paths: "Confirm.Message".
type settings map[string]any

// agreement follows what the hooks say.
type agreement struct {
	g *generator
	// now are the settings as the last hook left them, said the hook that
	// changed each.
	now  map[any]settings
	said map[any]map[string]int
}

func (g *generator) newAgreement(m *Model) *agreement {
	s := &agreement{g: g, now: map[any]settings{}, said: map[any]map[string]int{}}
	s.each(m, func(thing any, _ string, is settings) { s.now[thing] = is })
	return s
}

// after compares the model with the one before hook i, and names each setting
// an earlier hook gave another value.
func (s *agreement) after(m *Model, i int) error {
	var errs []error
	s.each(m, func(thing any, what string, is settings) {
		was, known := s.now[thing]
		if !known {
			was = s.g.copied[thing] // nil for a command the hook wrote itself
		}
		for _, path := range sortedKeys(joined(was, is)) {
			if reflect.DeepEqual(was[path], is[path]) {
				continue
			}
			by, before := s.said[thing][path]
			if before && by != i && !addsTo(path, was[path], is[path]) {
				errs = append(errs, fmt.Errorf("%s%s: %s and %s give it different values, and the last would win; give it in one of them",
					what, path, s.g.hookName(by), s.g.hookName(i)))
			}
			if s.said[thing] == nil {
				s.said[thing] = map[string]int{}
			}
			s.said[thing][path] = i
		}
		s.now[thing] = is
	})
	return errors.Join(errs...)
}

func joined(a, b settings) settings {
	out := settings{}
	for _, one := range []settings{a, b} {
		for path := range one {
			out[path] = nil
		}
	}
	return out
}

// hookName is a hook by its number and where it is written.
func (g *generator) hookName(i int) string {
	f := runtime.FuncForPC(reflect.ValueOf(g.opts.hooks[i]).Pointer())
	file, line := f.FileLine(f.Entry())
	return fmt.Sprintf("hook %d (%s:%d)", i+1, filepath.Base(file), line)
}

// addsTo is whether a later value leaves the earlier one as it is: a list that
// got more behind it, or a fill after a FillAll.
func addsTo(path string, was, is any) bool {
	if fill, _ := was.(commandspec.Fill); fill.All {
		return true
	}
	a, b := reflect.ValueOf(was), reflect.ValueOf(is)
	if !a.IsValid() || !b.IsValid() || a.Kind() != reflect.Slice || b.Kind() != reflect.Slice || path == "Choices" || a.Len() > b.Len() {
		return false
	}
	return reflect.DeepEqual(was, b.Slice(0, a.Len()).Interface())
}

// each calls do for every thing of the model that hooks set, with what a message
// calls it.
func (s *agreement) each(m *Model, do func(thing any, what string, is settings)) {
	g := s.g
	list := readSettingsOf(m.List, "Commands")
	list["Package"] = m.Package
	do(m.List, "m.", list)
	for _, c := range m.Commands {
		if c == nil {
			continue
		}
		what := "command " + strings.Join(strings.Fields(c.Name), " ") + ": "
		do(c, what, g.commandSettings(c))
		for _, a := range c.Args {
			if a != nil {
				do(a, what+"argument "+a.Name+": ", g.argSettings(a))
			}
		}
	}
}

// commandSettings are a command's own, with the selection as a hook gave it:
// what is written from it follows the paging too.
func (g *generator) commandSettings(c *commandspec.Command) settings {
	out := readSettingsOf(c, "Args", "Document", "Selection", "List")
	if sel := g.selects[c]; sel != "" {
		out["Select"] = sel
	}
	return out
}

// argSettings are an argument's, without a flag that is still the generator's:
// a fill takes that one away.
func (g *generator) argSettings(a *commandspec.Arg) settings {
	out := readSettingsOf(a, "Fill")
	if a.Fill != nil {
		out["Fill"] = *a.Fill
	}
	if own, ours := g.flags[a]; ours && own == a.Flag {
		delete(out, "Flag")
	}
	return out
}

// readSettingsOf reads the fields of a struct that are set, without some: a
// struct by its fields, a map by its keys, a list as a copy of itself.
func readSettingsOf(from any, without ...string) settings {
	out := settings{}
	var read func(v reflect.Value, path string)
	read = func(v reflect.Value, path string) {
		if slices.Contains(without, path) || v.IsZero() {
			return
		}
		at := func(name string) string { return strings.TrimPrefix(path+"."+name, ".") }
		switch v.Kind() {
		case reflect.Pointer:
			if path != "" {
				out[path] = true // that it is there says something by itself
			}
			if v.Elem().Kind() != reflect.Struct {
				out[path] = v.Elem().Interface()
				return
			}
			read(v.Elem(), path)
		case reflect.Struct:
			for i := range v.NumField() {
				read(v.Field(i), at(v.Type().Field(i).Name))
			}
		case reflect.Map:
			for _, k := range v.MapKeys() {
				read(v.MapIndex(k), at(k.String()))
			}
		case reflect.Slice:
			out[path] = reflect.AppendSlice(reflect.MakeSlice(v.Type(), 0, v.Len()), v).Interface()
		default:
			out[path] = v.Interface()
		}
	}
	read(reflect.ValueOf(from), "")
	return out
}
