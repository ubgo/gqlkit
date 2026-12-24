package harness

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"
	"github.com/vektah/gqlparser/v2/validator"
	"github.com/vektah/gqlparser/v2/validator/rules"
)

// Call is one root field the fake server resolves.
type Call struct {
	Field string
	Args  map[string]any
	// Vars are the request's variables, Mode is the step's.
	Vars   map[string]any
	Mode   string
	Header http.Header
	// N counts the requests for this field in the run, from 1.
	N int
	// Shape is the shape of the server's secrets, "" the plain one.
	Shape string
	// Body is the request as sent, Host the server's address, for an answer
	// that names it.
	Body, Host string
}

// Secret is the server's secret of that name, in the step's shape.
func (c *Call) Secret(name string) string { return Sentinel(c.Shape, name) }

// Request is one request the fake server got.
type Request struct {
	Auth, Document string
	// Vars are the variables as compact JSON, Body the whole request.
	Vars, Body string
	// Refused is why the schema does not take a request that got a step's
	// own answer.
	Refused string
}

// server answers any document of a schema from a resolver, as a real server
// does: it refuses what the schema refuses and returns only the fields asked
// for. Its log is what the steps' Sends reads.
type server struct {
	schema  *ast.Schema
	resolve func(c *Call) any
	bend    func(c *Call, data OrderedMap) any
	srv     *httptest.Server

	mu     sync.Mutex
	log    []Request
	counts map[string]int
	// mode, answers and shape are the running step's.
	mode    string
	answers []string
	shape   string
}

func newServer(schema *ast.Schema, resolve func(c *Call) any, bend func(c *Call, data OrderedMap) any) *server {
	s := &server{schema: schema, resolve: resolve, bend: bend, counts: map[string]int{}}
	s.srv = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

// Serve is the fake server for a program in a process of its own: its address,
// what forgets the last run, and the requests since.
func Serve(t *testing.T, schema *ast.Schema, resolve func(c *Call) any) (url string, begin func(), requests func() []Request) {
	t.Helper()
	s := newServer(schema, resolve, nil)
	t.Cleanup(s.srv.Close)
	return s.srv.URL, func() { s.begin("", nil, "") }, s.requests
}

// begin forgets the last run and takes what the next one is answered with.
func (s *server) begin(mode string, answers []string, shape string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.log, s.counts = nil, map[string]int{}
	s.mode, s.answers, s.shape = mode, answers, shape
}

// requests are the run's requests so far.
func (s *server) requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.log...)
}

// query is a request read from its body.
type query struct {
	body string
	vars map[string]any
	doc  *ast.QueryDocument
	// args are the variables as the schema types them.
	args map[string]any
	// errs say why the schema refuses it.
	errs gqlerror.List
}

func (s *server) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	q := s.read(r)
	if body, ok := s.canned(q); ok {
		Raw{Body: body}.write(w)
		return
	}
	if q.errs != nil {
		reply(w, Obj{"errors": refusals(q.errs)})
		return
	}
	s.answer(w, r, q)
}

// read logs a request and checks it against the schema.
func (s *server) read(r *http.Request) query {
	body, _ := io.ReadAll(r.Body)
	var req struct {
		Query     string          `json:"query"`
		Variables json.RawMessage `json:"variables"`
	}
	_ = json.Unmarshal(body, &req)
	q := query{body: string(body), vars: map[string]any{}}
	if len(req.Variables) > 0 && string(req.Variables) != "null" {
		_ = decodeExact(req.Variables, &q.vars)
	}
	s.mu.Lock()
	s.log = append(s.log, Request{Auth: r.Header.Get("Authorization"), Document: req.Query, Vars: compactJSON(req.Variables), Body: string(body)})
	s.mu.Unlock()
	if q.doc, q.errs = gqlparser.LoadQueryWithRules(s.schema, req.Query, rules.NewDefaultRules()); q.errs != nil {
		return q
	}
	args, err := s.coerce(q.doc.Operations[0], q.vars)
	if err != nil {
		var ge *gqlerror.Error
		if !errors.As(err, &ge) {
			ge = gqlerror.Errorf("%s", err.Error())
		}
		q.errs = gqlerror.List{ge}
	}
	q.args = args
	return q
}

// canned is the step's own answer to the request just logged, if it has any.
func (s *server) canned(q query) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.answers) == 0 {
		return "", false
	}
	n := len(s.log)
	if q.errs != nil {
		s.log[n-1].Refused = q.errs[0].Message
	}
	return s.answers[min(n, len(s.answers))-1], true
}

// coerce reads the variables as the schema types them; the validator panics
// on some wrong shapes, which is one more refusal.
func (s *server) coerce(op *ast.OperationDefinition, vars map[string]any) (out map[string]any, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = gqlerror.Errorf("the variables have a wrong shape")
		}
	}()
	plain, _ := floats(vars).(map[string]any)
	return validator.VariableValues(s.schema, op, plain)
}

// floats is a value with its numbers as float64, which is what the validator
// knows. One past its range is infinite there; resolvers read the exact text.
func floats(v any) any {
	switch v := v.(type) {
	case json.Number:
		f, _ := v.Float64()
		return f
	case []any:
		out := make([]any, len(v))
		for i := range v {
			out[i] = floats(v[i])
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for k := range v {
			out[k] = floats(v[k])
		}
		return out
	}
	return v
}

// call is the resolver's view of one root field.
func (s *server) call(r *http.Request, q query, f *ast.Field) *Call {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.counts[f.Name]++
	return &Call{
		Field: f.Name, Args: f.ArgumentMap(q.args), Vars: q.vars, Mode: s.mode, Header: r.Header,
		N: s.counts[f.Name], Shape: s.shape, Body: q.body, Host: r.Host,
	}
}

// answer resolves every root field of a request the schema takes.
func (s *server) answer(w http.ResponseWriter, r *http.Request, q query) {
	set := q.doc.Operations[0].SelectionSet
	data := OrderedMap{}
	var errs []map[string]any
	null, last := false, &Call{}
	for _, sel := range set {
		f, ok := sel.(*ast.Field)
		if !ok {
			continue
		}
		if f.Name == "__typename" {
			data.Set(f.Alias, "Query")
			continue
		}
		last = s.call(r, q, f)
		v := s.resolve(last)
		if raw, ok := v.(Raw); ok {
			raw.write(w)
			return
		}
		if part, ok := v.(Partial); ok {
			errs = append(errs, part.Errors...)
			null = null || part.Data == nil
			v = part.Data
		}
		data.Set(f.Alias, s.project(v, f.Definition.Type, f.SelectionSet, q.doc))
	}
	if last.Mode != "" && s.bend != nil {
		if raw, ok := s.bend(last, data).(Raw); ok {
			raw.write(w)
			return
		}
	}
	out := OrderedMap{}
	if null && len(set) == 1 {
		out.Set("data", nil)
	} else {
		out.Set("data", data)
	}
	if errs != nil {
		out.Set("errors", errs)
	}
	reply(w, out)
}

func reply(w http.ResponseWriter, v any) {
	var b bytes.Buffer
	_ = json.NewEncoder(&b).Encode(v)
	Raw{Body: b.String()}.write(w)
}

// refusals are the errors of a request the schema refuses, as servers write
// them.
func refusals(errs gqlerror.List) []map[string]any {
	var out []map[string]any
	for _, e := range errs {
		m := map[string]any{"message": e.Message, "extensions": Obj{"code": "GRAPHQL_VALIDATION_FAILED"}}
		if len(e.Path) > 0 {
			m["path"] = e.Path
		}
		out = append(out, m)
	}
	return out
}
