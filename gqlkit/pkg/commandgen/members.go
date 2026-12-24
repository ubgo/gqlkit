package commandgen

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// GraphQL refuses a document that asks two members of a union for one name with
// two types (String and String! are two). Each of them is then called
// <Member>_<field> in the answer: were the plain name given to the first, a new
// member before it would take it away, and what reads it would find nothing.

// membersOf selects the plain fields of a union's members.
func (g *generator) membersOf(def *ast.Definition) string {
	parts := []string{typenameField}
	types, taken := map[string]string{}, map[string]bool{}
	shared := map[string]bool{} // the names with two types
	var members []*ast.Definition
	for _, name := range def.Types {
		if d := g.schema.Types[name]; d != nil {
			members = append(members, d)
		}
	}
	for _, d := range members {
		for _, f := range d.Fields {
			taken[f.Name] = true
		}
		for _, f := range g.leaves(d) {
			if is := f.Type.String(); types[f.Name] != "" && types[f.Name] != is {
				shared[f.Name] = true
			} else {
				types[f.Name] = is
			}
		}
	}
	for _, d := range members {
		var fields []string
		for _, f := range g.leaves(d) {
			if !shared[f.Name] {
				fields = append(fields, f.Name)
				continue
			}
			key := d.Name + "_" + f.Name
			for taken[key] {
				key += "_"
			}
			taken[key] = true
			fields = append(fields, key+": "+f.Name)
		}
		if len(fields) > 0 {
			parts = append(parts, "... on "+d.Name+" { "+strings.Join(fields, " ")+" }")
		}
	}
	return strings.Join(parts, " ")
}

// leaves are a union member's scalar and enum fields.
func (g *generator) leaves(def *ast.Definition) []*ast.FieldDefinition {
	return slices.DeleteFunc(g.selectable(def), func(f *ast.FieldDefinition) bool { return g.isObject(f.Type) })
}

// noteMembers tells the names membersOf made, a line for each field.
func (g *generator) noteMembers(c *commandspec.Command) {
	root := g.rootOf(c)
	if root == nil || g.selects[c] != "" {
		return
	}
	var walk func(set ast.SelectionSet)
	walk = func(set ast.SelectionSet) {
		of, called := map[string][]string{}, map[string][]string{}
		for _, s := range set {
			switch x := s.(type) {
			case *ast.Field:
				walk(x.SelectionSet)
			case *ast.InlineFragment:
				eachField(x.SelectionSet, func(f *ast.Field, _ ast.SelectionSet) {
					if f.Alias != f.Name {
						of[f.Name], called[f.Name] = append(of[f.Name], x.TypeCondition), append(called[f.Name], f.Alias)
					}
				})
			}
		}
		for _, name := range sortedKeys(of) {
			slices.Sort(of[name])
			slices.Sort(called[name])
			line := fmt.Sprintf("%s has different types in %s, so an answer calls it %s (m.Select can name them)", name, joinAnd(of[name]), joinAnd(called[name]))
			if by := g.shared[line]; !slices.Contains(by, c.Name) {
				g.shared[line] = append(by, c.Name)
			}
		}
	}
	walk(root.SelectionSet)
}

// answerName is a field of an answer by the names of the schema.
type answerName struct{ path, of, field string }

// answerNames is what a document's answer calls each of its fields.
func answerNames(document string) map[answerName][]string {
	doc, err := parser.ParseQuery(&ast.Source{Input: document})
	if err != nil {
		return nil
	}
	out := map[answerName][]string{}
	var walk func(set ast.SelectionSet, path, of string)
	walk = func(set ast.SelectionSet, path, of string) {
		for _, s := range set {
			switch x := s.(type) {
			case *ast.Field:
				key := answerName{path, of, x.Name}
				out[key] = append(out[key], x.Alias)
				walk(x.SelectionSet, path+"."+x.Name, "")
			case *ast.InlineFragment:
				walk(x.SelectionSet, path, x.TypeCondition)
			}
		}
	}
	for _, op := range doc.Operations {
		walk(op.SelectionSet, "", "")
	}
	return out
}

// writtenDocument is a generated command's request in the files of a package.
var writtenDocument = regexp.MustCompile(`Command: ("(?:[^"\\]|\\.)*"), Field: "(\w+)", Kind: commands\.Kind(\w+),\s*Document:\s*("(?:[^"\\]|\\.)*")`)

// documentsIn are the requests in the files of a package, by the command and the
// field.
func documentsIn(dir string) map[[2]string]string {
	out := map[[2]string]string{}
	files, _ := filepath.Glob(filepath.Join(dir, "*_gen.go")) // the pattern is a good one
	for _, file := range files {
		text, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		for _, m := range writtenDocument.FindAllStringSubmatch(string(text), -1) {
			name, _ := strconv.Unquote(m[1])
			document, _ := strconv.Unquote(m[4])
			out[[2]string{name, m[2]}] = document
		}
	}
	return out
}

// checkAnswerNames refuses a field that the answer called something else in the
// package it replaces, unless the hook wrote the selection.
func (g *generator) checkAnswerNames(c *commandspec.Command, before string) error {
	if g.selects[c] != "" || before == "" {
		return nil
	}
	was, now := answerNames(before), answerNames(c.Document)
	var errs []error
	for key, names := range was {
		for _, name := range names {
			if is := now[key]; len(is) > 0 && !slices.Contains(is, name) {
				errs = append(errs, fmt.Errorf("command %s: the answer's %s of %s was called %s and would be %s, since members of the union give it different types; what reads the old name would find nothing. The old meaning: m.Select with your own selection, which can hold \"... on %s { %s }\" beside other names for the rest. The new one: remove %s in the output folder once",
					c.Name, key.field, key.of, name, is[0], key.of, aliased(name, key.field), describeFile))
			}
		}
	}
	slices.SortFunc(errs, func(a, b error) int { return strings.Compare(a.Error(), b.Error()) })
	return errors.Join(errs...)
}

// aliased asks for a field under a name.
func aliased(name, field string) string {
	if name == field {
		return field
	}
	return name + ": " + field
}
