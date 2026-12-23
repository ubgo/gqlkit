package commandgen

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

// validateDocuments checks every command, resolver and fallback document
// against the schema, and finds the secret fields of each command's real selection.
func (g *generator) validateDocuments() error {
	var errs []string
	check := func(where, doc string) *ast.QueryDocument {
		q, list := gqlparser.LoadQueryWithRules(g.schema, doc, nil)
		if len(list) > 0 {
			errs = append(errs, fmt.Sprintf("%s: invalid document: %v\n  %s", where, list, doc))
			return nil
		}
		g.docs[doc] = q
		return q
	}
	for _, c := range g.list.Commands {
		c.SecretPaths, c.SecretWhen, c.SelectSecrets, c.Answer = nil, nil, nil, nil
		if c.Document == "" {
			continue
		}
		if q := check("command "+c.Name, c.Document); q != nil && len(q.Operations) > 0 {
			g.findSecrets(c, q.Operations[0])
			c.Answer = answerTypes(g.schema, q.Operations[0])
			if err := checkPagingPaths(c, q.Operations[0]); err != nil {
				errs = append(errs, err.Error())
			}
		}
	}
	for _, key := range slices.Sorted(maps.Keys(g.list.Arguments)) {
		if r := g.list.Arguments[key].Resolve; r != nil {
			check("resolver "+key, r.Query)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(g.list.Values)) {
		if fb := g.list.Values[name].Fallback; fb != nil {
			check("value "+name+" fallback", fb.Query)
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "\n"))
	}
	return nil
}

// checkPagingPaths checks that the document asks for what the paging paths
// read. A path that is misspelt, or whose field a filter dropped, answers
// null at run time, which reads as "no more pages": the list would be cut
// short without a word. Only field paths are checked (.a.b, [.a[].b]);
// other jq is taken as written.
func checkPagingPaths(c *commandspec.Command, op *ast.OperationDefinition) error {
	if c.Paging == nil || len(op.SelectionSet) == 0 {
		return nil
	}
	root, ok := op.SelectionSet[0].(*ast.Field)
	if !ok {
		return nil
	}
	p := c.Paging
	for _, part := range [][2]string{{"Items", p.Items}, {"Next", p.Next}, {"HasNext", p.HasNext}, {"TotalPages", p.TotalPages}} {
		path := strings.ReplaceAll(part[1], "[]", "")
		if inner, ok := strings.CutPrefix(path, "["); ok {
			path = strings.TrimSuffix(inner, "]")
		}
		if path == "" || path == "." || !fieldPath.MatchString(path) {
			continue
		}
		at := root
		for _, key := range strings.Split(path[1:], ".") {
			if at = selected(at.SelectionSet, key); at == nil {
				return fmt.Errorf("command %s: Paging.%s %s: the document does not select %q", c.Name, part[0], part[1], key)
			}
		}
	}
	return nil
}

// fieldPath is a jq path of plain field names.
var fieldPath = regexp.MustCompile(`^(\.[_A-Za-z][_0-9A-Za-z]*)+$`)

// selected is the field a selection answers under key, or nil.
func selected(set ast.SelectionSet, key string) *ast.Field {
	for _, s := range set {
		switch v := s.(type) {
		case *ast.Field:
			if v.Alias == key {
				return v
			}
		case *ast.InlineFragment:
			if f := selected(v.SelectionSet, key); f != nil {
				return f
			}
		}
	}
	return nil
}

// maxExact is the largest whole number a float64 holds with all before it.
const maxExact = 1 << 53

// plainValue turns a default into the plain JSON types (string, float64,
// bool, []any, map[string]any, nil) the runner reads and the generated
// code can spell. A whole number too large for a float64 is an int64.
func plainValue(v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}
	return plainNumbers(out)
}

func plainNumbers(v any) (any, error) {
	var err error
	switch x := v.(type) {
	case json.Number:
		if n, nerr := x.Int64(); nerr == nil && (n > maxExact || n < -maxExact) {
			return n, nil
		}
		return x.Float64()
	case []any:
		for i := range x {
			if x[i], err = plainNumbers(x[i]); err != nil {
				return nil, err
			}
		}
	case map[string]any:
		for k := range x {
			if x[k], err = plainNumbers(x[k]); err != nil {
				return nil, err
			}
		}
	}
	return v, nil
}
