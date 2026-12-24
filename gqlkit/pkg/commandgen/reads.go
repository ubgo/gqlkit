package commandgen

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/template"

	"github.com/itchyny/gojq"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// What an output setting reads must be in the answer. The check runs the
// setting on an answer made up from the schema and the selection: every field
// has a value, and each list has an item for every enum value and for true
// and false. A custom scalar may hold anything, so each kind of value is
// tried in its place, and one that works is enough.

// anyValues stand for a custom scalar.
var anyValues = []any{"text", 1, map[string]any{}, []any{}, true}

// sampler makes up an answer.
type sampler struct {
	g      *generator
	scalar any  // what a custom scalar holds
	custom bool // there was one
}

// maxItems caps the items of a made-up list.
const maxItems = 40

// value is the i-th made-up value of a field.
func (s *sampler) value(t *ast.Type, set ast.SelectionSet, i int) any {
	if t.Elem != nil {
		items := []any{}
		for n := range max(2, min(maxItems, s.widest(t, set))) {
			items = append(items, s.value(t.Elem, set, n))
		}
		return items
	}
	if len(set) > 0 {
		o := map[string]any{}
		eachField(set, func(f *ast.Field, _ ast.SelectionSet) {
			switch {
			case f.Name == typenameField:
				o[f.Alias] = "Text"
			case f.Definition != nil:
				o[f.Alias] = s.value(f.Definition.Type, f.SelectionSet, i)
			}
		})
		return o
	}
	switch t.Name() {
	case "Int":
		return i + 1
	case "Float":
		return float64(i) + 0.5
	case "Boolean":
		return i%2 == 0
	case "String", "ID":
		return fmt.Sprintf("text%d", i+1)
	}
	if values := enumValues(s.g.schema.Types[t.Name()]); len(values) > 0 {
		return values[i%len(values)]
	}
	s.custom = true
	return s.scalar
}

// widest is the most values an enum of an item has.
func (s *sampler) widest(t *ast.Type, set ast.SelectionSet) int {
	n := len(enumValues(s.g.schema.Types[t.Name()]))
	eachField(set, func(f *ast.Field, _ ast.SelectionSet) {
		if f.Definition != nil && f.Definition.Type.Elem == nil {
			n = max(n, s.widest(f.Definition.Type, f.SelectionSet))
		}
	})
	return n
}

// checkReads checks what a generated command's Output reads.
func (g *generator) checkReads(c *commandspec.Command) []error {
	root := g.rootOf(c)
	checks := g.readsOf(c)
	faults := make([]error, len(checks))
	for _, scalar := range anyValues {
		s := &sampler{g: g, scalar: scalar}
		answer := s.value(root.Definition.Type, root.SelectionSet, 0)
		for _, path := range g.unprinted(c) {
			dropAt(answer, strings.Split(path, "."))
		}
		for i, check := range checks {
			if err := check(answer); err == nil {
				checks[i] = func(any) error { return nil }
				faults[i] = nil
			} else if faults[i] == nil {
				faults[i] = err
			}
		}
		if !s.custom {
			break
		}
	}
	return faults
}

// dropAt takes a field out of a made-up answer.
func dropAt(answer any, path []string) {
	o, _ := answer.(map[string]any)
	if len(path) > 1 {
		dropAt(o[path[0]], path[1:])
		return
	}
	delete(o, path[0])
}

// readsOf is one check for each thing the output reads.
func (g *generator) readsOf(c *commandspec.Command) []func(answer any) error {
	o := c.Output
	from := rowsPath(c, g.itemsPath(c))
	rows := func(answer any) ([]any, any, error) {
		v, err := rowsIn(answer, from)
		if err != nil {
			return nil, nil, fmt.Errorf("Output.From %q does not fit the answer: %w", from, err)
		}
		items, isList := v.([]any)
		if !isList {
			items = []any{v}
		}
		if len(items) == 0 {
			return nil, nil, fmt.Errorf("Output.From %q finds no rows in an answer made up from the schema; the answer has %s", from, someNames(g.selected(c)))
		}
		return items, v, nil
	}
	checks := []func(any) error{func(answer any) error { _, _, err := rows(answer); return err }}
	eachRow := func(what, path string) {
		checks = append(checks, func(answer any) error {
			items, _, err := rows(answer)
			if err != nil {
				return nil // told already
			}
			return fitsRows(items, what, path)
		})
	}
	for _, col := range o.Columns {
		if col.Code == "" {
			eachRow("Output.Columns: "+col.Title, col.Path)
		}
	}
	for _, name := range sortedKeys(o.Define) {
		f := o.Define[name]
		what := fmt.Sprintf("Output.Define[%q]", name)
		switch f.Kind {
		case commandspec.FormatKeyValue:
			eachRow(what+".Key", commandspec.FieldPath(f.Key))
			eachRow(what+".Value", commandspec.FieldPath(f.Value))
		case commandspec.FormatTemplate:
			checks = append(checks, func(answer any) error {
				_, v, err := rows(answer)
				if err != nil {
					return nil
				}
				if err := runTemplate(f.Text, v); err != nil {
					return fmt.Errorf("%s does not fit the answer: %w", what, err)
				}
				return nil
			})
		}
	}
	return checks
}

// selected are the fields a command asks for at the top of its answer.
func (g *generator) selected(c *commandspec.Command) []string {
	var out []string
	eachField(g.rootOf(c).SelectionSet, func(f *ast.Field, _ ast.SelectionSet) { out = append(out, f.Alias) })
	return out
}

// rowsIn is what jq finds the rows to be, as the library reads them: one
// result is the rows, several are a row each.
func rowsIn(answer any, from string) (any, error) {
	if from == "" {
		return answer, nil
	}
	found, err := runJQ(from, answer)
	if err != nil {
		return nil, err
	}
	if len(found) == 1 {
		if found[0] == nil {
			return nil, errors.New("there is no such field")
		}
		return found[0], nil
	}
	return found, nil
}

// fitsRows checks a path on every row: it fails on none, and finds a value
// in one of them at least.
func fitsRows(rows []any, what, path string) error {
	found := false
	for _, r := range rows {
		values, err := runJQ(path, r)
		if err != nil {
			return fmt.Errorf("%s reads %s, which does not fit a row: %w", what, path, err)
		}
		found = found || slices.ContainsFunc(values, func(v any) bool { return v != nil })
	}
	if !found {
		has := "a plain value"
		if o, isObject := rows[0].(map[string]any); isObject {
			has = someNames(sortedKeys(o))
		}
		return fmt.Errorf("%s reads %s, which the selection does not ask for; a row has %s", what, path, has)
	}
	return nil
}

func runJQ(expr string, v any) ([]any, error) {
	q, err := gojq.Parse(expr)
	if err != nil {
		return nil, fmt.Errorf("it is no jq: %w", err)
	}
	outside := false // gojq asks for the environment where the program reads it
	code, err := gojq.Compile(q, gojq.WithEnvironLoader(func() []string { outside = true; return nil }))
	if err != nil {
		return nil, err
	}
	if outside {
		return nil, errors.New("it reads the environment ($ENV or env), which the library does not give")
	}
	var out []any
	for iter := code.Run(v); len(out) < 10000; {
		x, more := iter.Next()
		if !more {
			break
		}
		if err, failed := x.(error); failed {
			return nil, err
		}
		out = append(out, x)
	}
	return out, nil
}

// templateFuncs stand for the library's, which compare numbers of any kind.
var templateFuncs = template.FuncMap{
	"eq": func(a any, more ...any) bool {
		return slices.ContainsFunc(more, func(b any) bool { return fmt.Sprint(a) == fmt.Sprint(b) })
	},
	"ne": func(a, b any) bool { return fmt.Sprint(a) != fmt.Sprint(b) },
	"lt": func(_, _ any) bool { return true },
	"le": func(_, _ any) bool { return true },
	"gt": func(_, _ any) bool { return true },
	"ge": func(_, _ any) bool { return true },
}

func runTemplate(text string, v any) error {
	t, err := template.New("format").Option("missingkey=error").Funcs(templateFuncs).Parse(text)
	if err != nil {
		return err
	}
	return t.Execute(io.Discard, v)
}

// checkTexts parses the jq and the templates of a command written in Go,
// whose answer nobody knows.
func checkTexts(c *commandspec.Command) error {
	var errs []error
	if from := outputOf(c).From; from != "" {
		if _, err := gojq.Parse(commandspec.FieldPath(from)); err != nil {
			errs = append(errs, fmt.Errorf("Output.From %q is no jq: %w", from, err))
		}
	}
	for _, col := range outputOf(c).Columns {
		if _, err := gojq.Parse(col.Path); col.Code == "" && err != nil {
			errs = append(errs, fmt.Errorf("Output.Columns: %s: %q is no jq: %w", col.Title, col.Path, err))
		}
	}
	for _, name := range sortedKeys(outputOf(c).Define) {
		if f := c.Output.Define[name]; f != nil && f.Kind == commandspec.FormatTemplate {
			if _, err := template.New(name).Funcs(templateFuncs).Parse(f.Text); err != nil {
				errs = append(errs, fmt.Errorf("Output.Define[%q]: %s", name, strings.TrimPrefix(err.Error(), "template: ")))
			}
		}
	}
	return errors.Join(errs...)
}
