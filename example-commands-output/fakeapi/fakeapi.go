// Package fakeapi is the in-memory GraphQL API of the acme-env example: a
// project's variables (some secret) and API tokens. It validates each
// document against schema.graphqls and answers with exactly the fields the
// document selects, aliases included, so --select and aliases behave as
// they would against a real server. It keeps no state between requests
// beyond the fixed data below; createToken answers a new token without
// storing it.
package fakeapi

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

// Schema is the API's schema; gen/main.go generates the commands from it.
//
//go:embed schema.graphqls
var Schema string

// SchemaFile is the schema's path from the example's root folder.
const SchemaFile = "fakeapi/schema.graphqls"

// Project is the one project the data holds.
const Project = "widgets"

// Environment names of the project.
const (
	EnvProduction = "production"
	EnvStaging    = "staging"
)

// Root field names the API answers.
const (
	fieldVariables       = "variables"
	fieldVariable        = "variable"
	fieldExportVariables = "exportVariables"
	fieldTokens          = "tokens"
	fieldCreateToken     = "createToken"
	fieldTypename        = "__typename"
)

// object is one answer object, keyed by field name.
type object = map[string]any

// Server answers GraphQL requests at any path.
type Server struct {
	schema *ast.Schema
	// now is the clock the token times are made from, so a table's
	// relative times ("3d ago") are the same on every run.
	now func() time.Time
}

// New builds the server; now is its clock (time.Now when nil).
func New(now func() time.Time) *Server {
	if now == nil {
		now = time.Now
	}
	return &Server{schema: gqlparser.MustLoadSchema(&ast.Source{Name: SchemaFile, Input: Schema}), now: now}
}

// request is the body of a GraphQL POST.
type request struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables"`
}

// gqlError is one error of an answer.
type gqlError struct {
	Message string `json:"message"`
}

// answer is the body the server writes.
type answer struct {
	Data   map[string]any `json:"data"`
	Errors []gqlError     `json:"errors,omitempty"`
}

// ServeHTTP answers one request: a validation error for a bad document,
// else the selected data.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var req request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	doc, errs := gqlparser.LoadQueryWithRules(s.schema, req.Query, nil) // nil: the default rules
	if len(errs) > 0 {
		out := answer{}
		for _, e := range errs {
			out.Errors = append(out.Errors, gqlError{Message: e.Message})
		}
		_ = json.NewEncoder(w).Encode(out)
		return
	}
	data := map[string]any{}
	for _, op := range doc.Operations {
		for _, sel := range op.SelectionSet {
			f, ok := sel.(*ast.Field)
			if !ok {
				continue
			}
			v, err := s.resolve(f.Name, f.ArgumentMap(req.Variables))
			if err != nil {
				_ = json.NewEncoder(w).Encode(answer{Errors: []gqlError{{Message: err.Error()}}})
				return
			}
			data[f.Alias] = project(v, f.SelectionSet)
		}
	}
	_ = json.NewEncoder(w).Encode(answer{Data: data})
}

// resolve answers one root field from the fixed data.
func (s *Server) resolve(field string, args map[string]any) (any, error) {
	switch field {
	case fieldVariables:
		return variablesOf(args["project"], ""), nil
	case fieldExportVariables:
		return variablesOf(args["project"], fmt.Sprint(args["environment"])), nil
	case fieldVariable:
		for _, v := range variablesOf(args["project"], "") {
			if v["key"] == args["key"] {
				return v, nil
			}
		}
		return nil, nil
	case fieldTokens:
		return s.tokens(), nil
	case fieldCreateToken:
		return object{"id": "t3", "name": args["name"], "token": "tok_demo_not_real_3", "createdAt": s.at(0)}, nil
	}
	return nil, fmt.Errorf("no resolver for %s", field)
}

// project keeps the fields a selection asks for, under their aliases.
func project(v any, set ast.SelectionSet) any {
	switch t := v.(type) {
	case []object:
		out := make([]any, len(t))
		for i, o := range t {
			out[i] = project(o, set)
		}
		return out
	case object:
		out := ordered{}
		for _, sel := range set {
			f, ok := sel.(*ast.Field)
			if !ok {
				continue
			}
			if f.Name == fieldTypename {
				out = append(out, pair{f.Alias, f.ObjectDefinition.Name})
				continue
			}
			out = append(out, pair{f.Alias, project(t[f.Name], f.SelectionSet)})
		}
		return out
	}
	return v
}

// pair is one field of an answer object.
type pair struct {
	key   string
	value any
}

// ordered is an answer object that keeps the document's field order, as a
// GraphQL server does (a Go map would sort the keys).
type ordered []pair

// MarshalJSON writes the fields in order.
func (o ordered) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, p := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		k, err := json.Marshal(p.key)
		if err != nil {
			return nil, err
		}
		v, err := json.Marshal(p.value)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// at is a time days before the server's clock, to the second.
func (s *Server) at(days int) string {
	return s.now().Add(-time.Duration(days) * 24 * time.Hour).UTC().Truncate(time.Second).Format(time.RFC3339)
}

// tokens are the API tokens: one made three days ago, one forty days ago.
func (s *Server) tokens() []object {
	return []object{
		{"id": "t1", "name": "deploy", "token": "tok_demo_not_real_1", "createdAt": s.at(3)},
		{"id": "t2", "name": "ci", "token": "tok_demo_not_real_2", "createdAt": s.at(40)},
	}
}

// variablesOf lists a project's variables, only those an environment sees
// when env is set. An unknown project has none.
func variablesOf(project any, env string) []object {
	if project != Project {
		return []object{}
	}
	prod := object{"id": "e1", "name": EnvProduction}
	stag := object{"id": "e2", "name": EnvStaging}
	all := []object{
		{"key": "API_URL", "value": "https://api.example.com", "secret": false, "environments": []object{prod, stag}},
		{"key": "DB_PASSWORD", "value": "pg-2f9c1e", "secret": true, "environments": []object{prod}},
		{"key": "LOG_LEVEL", "value": "info", "secret": false, "environments": []object{prod, stag}},
		{"key": "SIGNING_KEY", "value": "hmac $alt 7", "secret": true, "environments": []object{prod}},
		{"key": "feature.beta", "value": "on", "secret": false, "environments": []object{stag}},
	}
	if env == "" {
		return all
	}
	out := []object{}
	for _, v := range all {
		envs, _ := v["environments"].([]object)
		for _, e := range envs {
			if e["name"] == env {
				out = append(out, v)
			}
		}
	}
	return out
}
