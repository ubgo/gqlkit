package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/spf13/cobra"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/validator"
	"github.com/vektah/gqlparser/v2/validator/rules"
)

// answerSecret starts every value the model server gives a field called
// token: found in an output, a secret answer was printed.
const answerSecret = "answer-secret-"

// modelServer answers any document of any schema: it refuses what the
// schema does not accept (the document and the variables, as a real server
// does) and gives every field a value made from its type, its name and the
// position of its object. A root field whose answer is a page (see pages)
// is served from a list of total items, by the arguments it is given.
type modelServer struct {
	schema *ast.Schema
	total  int // items behind a paged field
	cap    int // the most items one page gives; more is refused (0: no limit)

	mu       sync.Mutex
	requests []Request
	refused  []string // what the schema did not accept
	last     any      // the last answer's root value, as sent

	// fail, when set, changes the answer of request n (1 for the first).
	fail func(n int, req Request, ok *Response) (*Response, error)
}

func (s *modelServer) send(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, req)
	resp := s.answer(req)
	if s.fail != nil {
		return s.fail(len(s.requests), req, resp)
	}
	return resp, nil
}

func (s *modelServer) refuse(req Request, err any) *Response {
	s.refused = append(s.refused, fmt.Sprintf("%v\n%s\n%v", err, req.Document, req.Variables))
	return &Response{Errors: []GraphQLError{{Message: fmt.Sprint(err), Extensions: map[string]any{"code": "GRAPHQL_VALIDATION_FAILED"}}}}
}

func (s *modelServer) answer(req Request) *Response {
	doc, errs := gqlparser.LoadQueryWithRules(s.schema, req.Document, rules.NewDefaultRules())
	if errs != nil {
		return s.refuse(req, errs)
	}
	// Through JSON, as the variables travel.
	b, err := json.Marshal(req.Variables)
	if err != nil {
		return s.refuse(req, err)
	}
	var sent map[string]any
	if err := json.Unmarshal(b, &sent); err != nil {
		return s.refuse(req, err)
	}
	op := doc.Operations[0]
	vars, verr := validator.VariableValues(s.schema, op, sent)
	if verr != nil {
		return s.refuse(req, verr)
	}
	root := s.schema.Query
	if op.Operation == ast.Mutation {
		root = s.schema.Mutation
	}
	data := map[string]any{}
	for _, sel := range op.SelectionSet {
		f := sel.(*ast.Field)
		def := root.Fields.ForName(f.Name)
		args := f.ArgumentMap(vars)
		v, err := s.page(def, f, args)
		if err != nil {
			return s.refuse(req, err)
		}
		if v == nil {
			v = s.value(def.Type, f.Name, f.SelectionSet, 1)
		}
		data[f.Alias], s.last = v, v
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return s.refuse(req, err)
	}
	return &Response{Data: raw}
}

// value is a value of type t for the object at position i.
func (s *modelServer) value(t *ast.Type, name string, set ast.SelectionSet, i int) any {
	if t.Elem != nil {
		return []any{s.value(t.Elem, name, set, i), s.value(t.Elem, name, set, i+1)}
	}
	def := s.schema.Types[t.NamedType]
	switch def.Kind {
	case ast.Enum:
		return def.EnumValues[i%len(def.EnumValues)].Name
	case ast.Object, ast.Interface, ast.Union:
		possible := s.schema.GetPossibleTypes(def)
		slices.SortFunc(possible, func(a, b *ast.Definition) int { return strings.Compare(a.Name, b.Name) })
		return s.object(possible[i%len(possible)], set, i)
	}
	switch def.Name {
	case "Int":
		return i
	case "Float":
		return float64(i) + 0.5
	case "Boolean":
		return i%2 == 1
	case "DateTime":
		return fmt.Sprintf("2026-01-%02dT03:04:05Z", i%28+1)
	case "Blob":
		return map[string]any{"at": i, "in": []any{"x", nil}}
	}
	if name == "token" {
		return fmt.Sprint(answerSecret, i)
	}
	return fmt.Sprint(name, "-", i)
}

func (s *modelServer) object(def *ast.Definition, set ast.SelectionSet, i int) map[string]any {
	out := map[string]any{}
	var walk func(set ast.SelectionSet)
	walk = func(set ast.SelectionSet) {
		for _, sel := range set {
			switch v := sel.(type) {
			case *ast.Field:
				if v.Name == "__typename" {
					out[v.Alias] = def.Name
					continue
				}
				if f := def.Fields.ForName(v.Name); f != nil {
					out[v.Alias] = s.value(f.Type, v.Name, v.SelectionSet, i)
				}
			case *ast.InlineFragment:
				if v.TypeCondition == def.Name || slices.Contains(def.Interfaces, v.TypeCondition) {
					walk(v.SelectionSet)
				}
			}
		}
	}
	walk(set)
	return out
}

// intArg is a whole-number argument, or def when it is not given.
func intArg(args map[string]any, name string, def int) int {
	switch v := args[name].(type) {
	case int64:
		return int(v)
	case float64:
		return int(v)
	case json.Number:
		n, _ := v.Int64()
		return int(n)
	case int:
		return v
	}
	return def
}

// serverPage is how many items the model server gives when it is not told.
const serverPage = 3

// page serves a paged root field, by the name of its answer's type:
// ThingConnection and ThingEdges (first, after), ThingCursorPage (limit, cursor),
// ThingNumberPage and ThingZeroPage (page, perPage; the latter from page 0)
// and any list field with an offset argument. Items is at most cap a page.
// It returns nil for a field that is not paged.
func (s *modelServer) page(def *ast.FieldDefinition, f *ast.Field, args map[string]any) (any, error) {
	if s.schema.Types["Thing"] == nil {
		return nil, nil // a random schema: nothing in it is paged
	}
	if in, ok := args["pagination"].(map[string]any); ok {
		args = in
	}
	size, at := serverPage, 0
	kind := def.Type.Name()
	switch {
	case kind == "ThingConnection", kind == "ThingEdges":
		size = intArg(args, "first", size)
		if after, _ := args["after"].(string); after != "" {
			if _, err := fmt.Sscanf(after, "cursor-%d", &at); err != nil {
				return nil, fmt.Errorf("unknown cursor %q", after)
			}
		}
	case kind == "ThingCursorPage":
		size = intArg(args, "limit", size)
		if c, _ := args["cursor"].(string); c != "" {
			if _, err := fmt.Sscanf(c, "cursor-%d", &at); err != nil {
				return nil, fmt.Errorf("unknown cursor %q", c)
			}
		}
	case kind == "ThingNumberPage", kind == "ThingZeroPage", kind == "ThingMorePage":
		size = intArg(args, "perPage", size)
		first := 1
		if kind == "ThingZeroPage" {
			first = 0
		}
		at = (intArg(args, "page", first) - first) * size
	case def.Arguments.ForName("offset") != nil, def.Arguments.ForName("pagination") != nil:
		size, at = intArg(args, "limit", size), intArg(args, "offset", 0)
	default:
		return nil, nil
	}
	if size < 1 || at < 0 || s.cap > 0 && size > s.cap {
		return nil, fmt.Errorf("a page of %d items from %d is refused", size, at)
	}
	from, to := min(at, s.total), min(at+size, s.total)
	pages := (s.total + size - 1) / size
	list := func(set ast.SelectionSet) []any {
		out := []any{}
		for i := from; i < to; i++ {
			out = append(out, s.object(s.schema.Types["Thing"], set, i+1))
		}
		return out
	}
	if kind == "Thing" {
		return list(f.SelectionSet), nil
	}
	next := any(nil)
	if to < s.total {
		next = fmt.Sprintf("cursor-%d", to)
	}
	out := map[string]any{}
	for _, sel := range f.SelectionSet {
		part := sel.(*ast.Field)
		switch part.Name {
		case "nodes", "items", "rows":
			out[part.Alias] = list(part.SelectionSet)
		case "edges":
			edges := []any{}
			for i := from; i < to; i++ {
				edge := map[string]any{}
				for _, x := range part.SelectionSet {
					if e := x.(*ast.Field); e.Name == "node" {
						edge[e.Alias] = s.object(s.schema.Types["Thing"], e.SelectionSet, i+1)
					} else {
						edge[e.Alias] = fmt.Sprintf("cursor-%d", i+1)
					}
				}
				edges = append(edges, edge)
			}
			out[part.Alias] = edges
		case "pageInfo":
			out[part.Alias] = map[string]any{"hasNextPage": next != nil, "endCursor": next}
		case "next":
			out[part.Alias] = next
		case "totalPages":
			out[part.Alias] = pages
		case "hasMore":
			out[part.Alias] = next != nil
		}
	}
	return out, nil
}
