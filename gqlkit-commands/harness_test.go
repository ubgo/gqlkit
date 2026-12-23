package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// shopSDL is a synthetic shop schema used across the runner tests.
const shopSDL = `
scalar Time
enum OrderStatus { PENDING PAID SHIPPED CANCELLED }
type Order { id: ID! number: String! status: OrderStatus! total: Float! customer: Customer! createdAt: Time! }
type Customer { id: ID! email: String! name: String! }
type OrderEdge { node: Order! cursor: String! }
type PageInfo { hasNextPage: Boolean! endCursor: String }
type OrderConnection { edges: [OrderEdge!]! pageInfo: PageInfo! }
type CustomerPage { customers: [Customer!]! next: String }
input ProductInput { title: String! priceCents: Int! tags: [String!] }
type Product { id: ID! title: String! priceCents: Int! tags: [String!]! }
type Variable { id: ID! key: String! secret: Boolean! value: String note: String updatedAt: Time }
type Entry { key: String! value: String! }
type Export { project: String! environment: String! values: [Entry!]! }
type Env { id: ID! slug: String! }
type Project { slug: String! environments: [Env!]! }
type Me { id: ID! name: String! workspaceId: ID! }
type Query {
  orders(status: [OrderStatus!], first: Int, after: String): OrderConnection!
  order(id: ID!): Order
  customers(limit: Int, cursor: String): CustomerPage!
  products(limit: Int, offset: Int): [Product!]!
  variables(workspaceId: ID!, environmentId: ID!): [Variable!]!
  project(workspaceId: ID!, slug: String!): Project
  me: Me!
}
type Mutation {
  createProduct(input: ProductInput!): Product!
  cancelOrder(id: ID!): Order!
  setVariable(workspaceId: ID!, environmentId: ID!, key: String!, value: String, secret: Boolean, note: String): Variable!
  deleteVariable(workspaceId: ID!, environmentId: ID!, key: String!): Boolean!
  exportEnvironment(workspaceId: ID!, project: String!, environment: String!): Export!
  importEnv(workspaceId: ID!, environmentId: ID!, text: String!, mode: String, apply: Boolean): Int!
}
`

// gqlReq is one request the fake server got.
type gqlReq struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables"`
	Header    http.Header    `json:"-"`
	// Raw is the body as sent; Variables rounds big numbers to float64.
	Raw string `json:"-"`
}

// fakeServer answers GraphQL requests by root field name.
type fakeServer struct {
	t        *testing.T
	mu       sync.Mutex
	reqs     []gqlReq
	handlers map[string]func(r gqlReq) (status int, body string, hdr map[string]string)
	srv      *httptest.Server
}

// rootFieldRe finds the first field of a document's selection.
var rootFieldRe = regexp.MustCompile(`^\s*(?:query|mutation)?\s*(?:\([^)]*\))?\s*\{\s*(\w+)`)

func newFake(t *testing.T) *fakeServer {
	f := &fakeServer{t: t, handlers: map[string]func(gqlReq) (int, string, map[string]string){}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req gqlReq
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &req)
		req.Header, req.Raw = r.Header.Clone(), string(b)
		f.mu.Lock()
		f.reqs = append(f.reqs, req)
		f.mu.Unlock()
		m := rootFieldRe.FindStringSubmatch(req.Query)
		if m == nil {
			http.Error(w, "no field", 400)
			return
		}
		h, ok := f.handlers[m[1]]
		if !ok {
			w.WriteHeader(200)
			_, _ = io.WriteString(w, `{"errors":[{"message":"no handler for `+m[1]+`","extensions":{"code":"GRAPHQL_VALIDATION_FAILED"}}]}`)
			return
		}
		status, body, hdr := h(req)
		for k, v := range hdr {
			w.Header().Set(k, v)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, pickedBody(req.Query, body))
	}))
	t.Cleanup(f.srv.Close)
	return f
}

// picked is data (a JSON object) with only the fields the document asks
// for, as a GraphQL server answers: the tests' fakes give whole rows. Data
// that is no object, or a document that does not parse, stays as it is.
func picked(doc string, data json.RawMessage) json.RawMessage {
	q, err := parser.ParseQuery(&ast.Source{Input: doc})
	v, derr := output.Decode(data)
	if err != nil || derr != nil {
		return data
	}
	var pick func(n *answerNode, v any) any
	pick = func(n *answerNode, v any) any {
		switch t := v.(type) {
		case []any:
			for i := range t {
				t[i] = pick(n, t[i])
			}
		case *output.Object:
			if len(n.sets) == 0 {
				return v
			}
			out := newObject()
			for _, key := range t.Keys {
				if k := n.kid(key); k != nil {
					out.Set(key, pick(k, t.Values[key]))
				}
			}
			return out
		}
		return v
	}
	n := &answerNode{frags: q.Fragments}
	for _, op := range q.Operations {
		n.sets = append(n.sets, op.SelectionSet)
	}
	b, err := json.Marshal(pick(n, v))
	if err != nil {
		return data
	}
	return b
}

// pickedBody is an answer's body with its data picked.
func pickedBody(doc, body string) string {
	v, err := output.Decode(json.RawMessage(body))
	o, ok := v.(*output.Object)
	if err != nil || !ok || o.Values["data"] == nil {
		return body
	}
	b, err := json.Marshal(o.Values["data"])
	if err != nil {
		return body
	}
	o.Set("data", picked(doc, b))
	if b, err = json.Marshal(o); err != nil {
		return body
	}
	return string(b)
}

// on sets a handler that answers 200 with data {field: value}.
func (f *fakeServer) on(field, valueJSON string) {
	f.handlers[field] = func(gqlReq) (int, string, map[string]string) {
		return 200, `{"data":{"` + field + `":` + valueJSON + `}}`, nil
	}
}

func (f *fakeServer) requests() []gqlReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]gqlReq(nil), f.reqs...)
}

// env is a test environment: a fake server, the app's settings (its
// token and the values it gives through Options.Value), and terminal
// state.
type env struct {
	t    *testing.T
	list []byte
	fake *fakeServer
	// token is what the test app's Send puts in Authorization ("" none).
	token string
	// appValues answer Options.Value; value, when set, answers instead.
	appValues map[string]string
	value     ValueFunc
	tty       [3]bool
	// flags are Options.Flags.
	flags map[string]FlagName
	// edit changes the decoded list before Mount: Go functions (a
	// column's Func, a confirm's If) do not travel through the JSON.
	edit  func(l *commandspec.List)
	setup func(a *App)
	// sent counts the app's Send calls.
	sent int
	// sendHost records the app's --host flag as Send saw it.
	sendHost string
	// maskSecrets is Options.MaskSecrets.
	maskSecrets func() bool
	// sendErr, when set, is what the app's Send returns instead of sending.
	sendErr error
	// sendErrFor, when set, is what the app's Send returns for a request
	// (nil sends it).
	sendErrFor func(req Request) error
}

func newEnv(t *testing.T, list []byte) *env {
	return &env{t: t, list: list, fake: newFake(t), token: "tok_test", appValues: map[string]string{}}
}

// runCommand is a command the app adds, "run", with these flags.
func runCommand(flags map[string]*commandspec.CustomFlag) *commandspec.Command {
	return &commandspec.Command{Name: "run", Kind: commandspec.KindCustom, Summary: "Run a case", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: flags}}
}

// appRoot is the test app's own root command: it has its own persistent
// --host and --profile flags and a login command, as a real app would.
func appRoot() *cobra.Command {
	root := &cobra.Command{Use: "acme", Short: "Acme shop"}
	root.PersistentFlags().String("host", "", "server URL (the app's own flag)")
	root.PersistentFlags().String("profile", "", "profile (the app's own flag)")
	root.AddCommand(&cobra.Command{Use: "login", Short: "Sign in (the app's own command)", RunE: func(*cobra.Command, []string) error { return nil }})
	return root
}

// withCommand is appRoot with one more command of the app's own.
func withCommand(use string) *cobra.Command {
	root := appRoot()
	root.AddCommand(&cobra.Command{Use: use, RunE: func(*cobra.Command, []string) error { return nil }})
	return root
}

// result is one run's outcome.
type result struct {
	code           int
	stdout, stderr string
}

// run runs the app with stdin text (closed stdin when empty).
func (e *env) run(stdin string, args ...string) result {
	e.t.Helper()
	var out, errOut bytes.Buffer
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	root := appRoot()
	http := HTTPSender(e.fake.srv.URL+"/graphql", func(r *http.Request) error {
		r.Header.Set("User-Agent", "acme/v1.2.3")
		if e.token != "" {
			r.Header.Set("Authorization", "Bearer "+e.token)
		}
		return nil
	})
	list := decodeList(e.t, e.list)
	if e.edit != nil {
		e.edit(list)
	}
	a, err := Mount(root, list, Options{
		Send: func(ctx context.Context, cmd *cobra.Command, req Request) (*Response, error) {
			e.sent++
			if e.sendErr != nil {
				return nil, e.sendErr
			}
			if e.sendErrFor != nil {
				if err := e.sendErrFor(req); err != nil {
					return nil, err
				}
			}
			if cmd != nil {
				e.sendHost, _ = cmd.Flags().GetString("host")
			}
			return http(ctx, cmd, req)
		},
		Value: func(ctx context.Context, cmd *cobra.Command, name string) (string, bool, error) {
			if e.value != nil {
				return e.value(ctx, cmd, name)
			}
			v, ok := e.appValues[name]
			return v, ok, nil
		},
		Flags:       e.flags,
		MaskSecrets: e.maskSecrets,
		Version:     "v1.2.3",
		Stdin:       strings.NewReader(stdin),
		Stdout:      &out,
		Stderr:      &errOut,
		Terminal:    &Terminal{e.tty[0], e.tty[1], e.tty[2]},
		Now:         func() time.Time { return now },
	})
	if err != nil {
		return result{code: -1, stderr: err.Error()}
	}
	if e.setup != nil {
		e.setup(a)
	}
	done := make(chan int, 1)
	go func() { done <- a.Run(args) }()
	select {
	case code := <-done:
		return result{code: code, stdout: out.String(), stderr: errOut.String()}
	case <-time.After(10 * time.Second):
		e.t.Fatalf("%v did not finish: it blocks (a prompt with no terminal?)", args)
		return result{}
	}
}

// errLine decodes the last stderr line as the JSON error.
func (r result) errLine(t *testing.T) Error {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(r.stderr), "\n")
	var e Error
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &e); err != nil {
		t.Fatalf("stderr's last line is not a JSON error: %q", r.stderr)
	}
	return e
}

// rootAnswer is an answer to doc: {"id":"1"} at each root field, of which
// the fields the document asks for are picked.
func rootAnswer(doc string) json.RawMessage {
	q, err := parser.ParseQuery(&ast.Source{Input: doc})
	if err != nil {
		return json.RawMessage(`null`)
	}
	out := map[string]any{}
	for _, op := range q.Operations {
		eachField(op.SelectionSet, q.Fragments, func(f *ast.Field) {
			out[responseKey(f)] = map[string]string{"id": "1"}
			if len(f.SelectionSet) == 0 {
				out[responseKey(f)] = "1"
			}
		})
	}
	b, _ := json.Marshal(out)
	return picked(doc, b)
}
