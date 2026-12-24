// Package fakeapi is an in-memory stand-in for the widgets API of
// ../schema.graphqls, for the example's tests and for trying the example
// by hand (go run ./cmd/fakeapi). It answers the root field of each
// request from fixed data: no real account, no network beyond localhost.
//
// It is a fake, not a GraphQL server: it reads the operation's first root
// field and its arguments, and answers from fixed objects, with the fields
// the selection asks for (the runner refuses any other).
package fakeapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// The fixed data's names, for the tests.
const (
	WorkspaceAcme = "ws_acme"
	WorkspaceLabs = "ws_labs"
	UserAlice     = "usr_alice"
)

// Request is one request the fake answered.
type Request struct {
	Field     string         `json:"field"`
	Variables map[string]any `json:"variables"`
	Headers   http.Header    `json:"-"`
}

// Widget is a widget as the API answers it.
type Widget struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Color     string  `json:"color"`
	PaintedBy *string `json:"paintedBy"`
	project   string
	key       string
}

// Server is the fake API; its zero value is not usable, call New.
type Server struct {
	mu       sync.Mutex
	widgets  map[string]map[string]*Widget // workspace id, widget id
	projects map[string]map[string]string  // workspace id, slug: project id
	names    map[string]string             // workspace id: name
	reqs     []Request
}

// New returns a fake with two workspaces: ws_acme (projects main and
// docs) and ws_labs (project main).
func New() *Server {
	w := func(id, name, color, project string) *Widget {
		return &Widget{ID: id, Name: name, Color: color, project: project, key: "key-of-" + id}
	}
	return &Server{
		names: map[string]string{WorkspaceAcme: "Acme", WorkspaceLabs: "Labs"},
		projects: map[string]map[string]string{
			WorkspaceAcme: {"main": "prj_main", "docs": "prj_docs"},
			WorkspaceLabs: {"main": "prj_lab"},
		},
		widgets: map[string]map[string]*Widget{
			WorkspaceAcme: {
				"w1": w("w1", "Sprocket", "red", "prj_main"),
				"w2": w("w2", "Gear", "gray", "prj_main"),
				"w3": w("w3", "Cog", "blue", "prj_docs"),
			},
			WorkspaceLabs: {"w4": w("w4", "Spring", "green", "prj_lab")},
		},
	}
}

// Requests are the requests answered so far, in order.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.reqs...)
}

// ServeHTTP answers one POST of {query, variables}.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	root, args, err := rootField(body.Query, body.Variables)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	field := root.Name
	s.mu.Lock()
	s.reqs = append(s.reqs, Request{Field: field, Variables: body.Variables, Headers: r.Header.Clone()})
	data, gqlErr := s.answer(field, args)
	data = selected(root.SelectionSet, data)
	s.mu.Unlock()
	out := map[string]any{"data": map[string]any{field: data}}
	if gqlErr != "" {
		out = map[string]any{"data": nil, "errors": []map[string]any{{"message": gqlErr, "path": []string{field}}}}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

// rootField is the first root field of the document and its arguments
// with the variables put in.
func rootField(query string, vars map[string]any) (*ast.Field, map[string]any, error) {
	doc, err := parser.ParseQuery(&ast.Source{Input: query})
	if err != nil {
		return nil, nil, err
	}
	if len(doc.Operations) == 0 || len(doc.Operations[0].SelectionSet) == 0 {
		return nil, nil, fmt.Errorf("no root field")
	}
	f, ok := doc.Operations[0].SelectionSet[0].(*ast.Field)
	if !ok {
		return nil, nil, fmt.Errorf("the first selection is not a field")
	}
	args := map[string]any{}
	for _, a := range f.Arguments {
		v, err := a.Value.Value(vars)
		if err != nil {
			return nil, nil, err
		}
		args[a.Name] = v
	}
	return f, args, nil
}

// selected is data with only the fields a selection asks for.
func selected(set ast.SelectionSet, data any) any {
	if len(set) == 0 {
		return data
	}
	b, _ := json.Marshal(data)
	var v any
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	_ = dec.Decode(&v)
	return pick(set, v)
}

// pick keeps the selected fields of a decoded value.
func pick(set ast.SelectionSet, v any) any {
	switch x := v.(type) {
	case []any:
		for i := range x {
			x[i] = pick(set, x[i])
		}
	case map[string]any:
		out := map[string]any{}
		for _, sel := range set {
			if f, ok := sel.(*ast.Field); ok {
				out[f.Alias] = pick(f.SelectionSet, x[f.Name])
			}
		}
		return out
	}
	return v
}

// answer is the data for one root field; the string is a GraphQL error.
func (s *Server) answer(field string, args map[string]any) (any, string) {
	str := func(name string) string { v, _ := args[name].(string); return v }
	ws := str("workspaceId")
	switch field {
	case "currentAccessKey":
		return map[string]string{"workspaceId": WorkspaceAcme}, ""
	case "me":
		return map[string]string{"id": UserAlice, "login": "alice"}, ""
	case "workspace":
		if name, ok := s.names[str("id")]; ok {
			return map[string]string{"id": str("id"), "name": name}, ""
		}
		return nil, ""
	case "projectBySlug":
		if id, ok := s.projects[ws][str("slug")]; ok {
			return map[string]string{"id": id, "slug": str("slug"), "name": str("slug")}, ""
		}
		return nil, ""
	case "widgets":
		return s.list(ws, str("projectId")), ""
	case "widget":
		if wd := s.widgets[ws][str("id")]; wd != nil {
			return wd, ""
		}
		return nil, ""
	case "widgetKey":
		if wd := s.widgets[ws][str("id")]; wd != nil {
			return map[string]string{"widgetId": wd.ID, "key": wd.key}, ""
		}
		return nil, ""
	}
	return s.mutate(field, ws, str)
}

// list is a project's widgets, ordered by id.
func (s *Server) list(ws, project string) []*Widget {
	out := []*Widget{}
	for _, id := range []string{"w1", "w2", "w3", "w4"} {
		if wd := s.widgets[ws][id]; wd != nil && wd.project == project {
			out = append(out, wd)
		}
	}
	return out
}

// mutate answers exportWidget and the mutations.
func (s *Server) mutate(field, ws string, str func(string) string) (any, string) {
	wd := s.widgets[ws][str("id")]
	if wd == nil {
		return nil, "widget " + str("id") + " not found"
	}
	switch field {
	case "exportWidget":
		if str("output") == "csv" {
			return "id,name,color\n" + wd.ID + "," + wd.Name + "," + wd.Color + "\n", ""
		}
		b, _ := json.Marshal(wd)
		return string(b), ""
	case "paintWidget":
		by := str("paintedBy")
		wd.Color, wd.PaintedBy = str("color"), &by
		return wd, ""
	case "renameWidget":
		refusals := []map[string]string{} // in the answer, not a GraphQL error
		for _, other := range s.widgets[ws] {
			if other != wd && other.Name == str("name") {
				return map[string]any{"widget": nil, "userErrors": append(refusals, map[string]string{"message": "the name is taken"})}, ""
			}
		}
		wd.Name = str("name")
		return map[string]any{"widget": wd, "userErrors": refusals}, ""
	case "deleteWidget":
		delete(s.widgets[ws], wd.ID)
		return true, ""
	case "setWidgetKey":
		wd.key = str("key")
		return true, ""
	}
	return nil, "unknown field " + field
}
