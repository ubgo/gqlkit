package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/store"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/ubgo/gqlkit/gqlkit/pkg/schemagql"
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

// shopConfig is the config the runner tests generate from.
const shopConfig = `{
  "app": { "name": "acme", "summary": "Acme shop", "envPrefix": "ACME" },
  "server": { "retries": { "backoff": "1ms", "maxBackoff": "2ms" }, "headers": { "X-Acme-Client": "cli/{version}" } },
  "auth": {
    "login": { "verify": { "operation": "me", "select": "id name workspaceId" }, "save": { "workspaceId": ".workspaceId" } },
    "whoami": { "operation": "me" },
    "legacy": { "file": "{configDir}/config.json", "token": ".token", "host": ".host" }
  },
  "profiles": { "fields": { "workspaceId": { "set": "login" }, "region": { "set": "user" } } },
  "projectFile": { "name": "acme.json" },
  "values": {
    "workspaceId": { "flag": "", "env": "", "profile": "workspaceId" },
    "project": { "flag": "project", "short": "p", "projectFile": ".project" },
    "environment": { "flag": "env", "short": "e", "projectFile": ".environment", "default": "dev" }
  },
  "arguments": {
    "workspaceId": { "value": "workspaceId" },
    "environmentId": { "resolve": {
      "uses": ["workspaceId", "project", "environment"],
      "query": "query($workspaceId: ID!, $project: String!) { project(workspaceId: $workspaceId, slug: $project) { environments { id slug } } }",
      "pick": ".project.environments[] | select(.slug == $environment) | .id",
      "notFound": "Project {project} has no environment {environment}." } }
  },
  "commands": {
    "$groups": { "var": ["vars"] },
    "orders": { "name": "order list", "output": { "columns": ["number", "status", { "title": "CUSTOMER", "path": ".customer.email" }] } },
    "order": { "positional": ["id"] },
    "cancelOrder": { "name": "order cancel", "positional": ["id"], "confirm": { "message": "Cancel order {id}?" } },
    "variables": { "name": "var list" },
    "setVariable": { "name": "var set", "positional": ["key"], "args": { "value": { "secret": true } } },
    "deleteVariable": { "name": "var delete", "positional": ["key"], "confirm": { "message": "Delete {key} from {project}/{environment}?" } },
    "exportEnvironment": { "name": "export", "args": { "project": { "value": "project" }, "environment": { "value": "environment" } },
      "secrets": "show", "sensitive": true,
      "output": { "default": "env", "formatFlag": "format", "formats": ["env", "docker", "json", "yaml", "table"], "from": ".values" } },
    "importEnv": { "name": "import", "positional": ["text"],
      "args": { "text": { "file": true }, "mode": { "bool": { "flag": "replace", "true": "replace", "false": "merge" } }, "apply": { "invert": { "flag": "preview" }, "default": true } },
      "confirm": { "message": "Replace every key?", "when": ".mode == \"replace\" and .apply" } },
    "project": { "hidden": true },
    "me": { "name": "key current", "hidden": true }
  },
  "output": { "formats": {
    "env": { "kind": "keyvalue", "from": ".values", "key": "key", "value": "value", "style": "dotenv" },
    "docker": { "kind": "keyvalue", "from": ".values", "key": "key", "value": "value", "style": "plain" },
    "emails": { "kind": "lines", "path": ".customer.email" }
  } },
  "secrets": { "fields": ["Variable.value", "Entry.value"] },
  "errors": { "exact": { "ORDER_ALREADY_SHIPPED": 6, "record.not_found": 5 }, "prefix": { "auth.": 3 } }
}`

// genList generates a command list in memory.
func genList(t *testing.T, sdl, config string) []byte {
	t.Helper()
	return genFiles(t, sdl, config)[commandspec.ListFile]
}

// genFiles generates every file (the list and llms.txt) in memory.
func genFiles(t *testing.T, sdl, config string) map[string][]byte {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "schema.graphql")
	if err := os.WriteFile(p, []byte(sdl), 0o600); err != nil {
		t.Fatal(err)
	}
	schema, err := schemagql.GetSchema([]string{p})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := commandspec.ParseConfig([]byte(config))
	if err != nil {
		t.Fatal(err)
	}
	out, err := commandgen.Generate(commandgen.Input{Schema: schema, SchemaText: []byte(sdl), Config: cfg, ConfigText: []byte(config), Generator: "test"})
	if err != nil {
		t.Fatal(err)
	}
	return out.Files
}

// gqlReq is one request the fake server got.
type gqlReq struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables"`
	Header    http.Header    `json:"-"`
}

// fakeServer answers GraphQL requests by root field name.
type fakeServer struct {
	t        *testing.T
	mu       sync.Mutex
	reqs     []gqlReq
	handlers map[string]func(r gqlReq) (status int, body string, hdr map[string]string)
	paths    map[string]http.HandlerFunc // non-GraphQL routes (device login)
	srv      *httptest.Server
}

// rootFieldRe finds the first field of a document's selection.
var rootFieldRe = regexp.MustCompile(`^\s*(?:query|mutation)?\s*(?:\([^)]*\))?\s*\{\s*(\w+)`)

func newFake(t *testing.T) *fakeServer {
	f := &fakeServer{t: t, handlers: map[string]func(gqlReq) (int, string, map[string]string){}, paths: map[string]http.HandlerFunc{}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h, ok := f.paths[r.URL.Path]; ok {
			h(w, r)
			return
		}
		var req gqlReq
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &req)
		req.Header = r.Header.Clone()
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
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(f.srv.Close)
	return f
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

// memKeyring is an in-memory keychain.
type memKeyring struct {
	mu sync.Mutex
	m  map[string]string
}

func (k *memKeyring) Get(s, u string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if v, ok := k.m[s+"/"+u]; ok {
		return v, nil
	}
	return "", store.ErrNotFound
}
func (k *memKeyring) Set(s, u, v string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.m == nil {
		k.m = map[string]string{}
	}
	k.m[s+"/"+u] = v
	return nil
}
func (k *memKeyring) Delete(s, u string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.m, s+"/"+u)
	return nil
}

// env is a test environment: a temp home and config dir, a fake keychain,
// a fake server and a recorded clock.
type env struct {
	t       *testing.T
	list    []byte
	fake    *fakeServer
	keyring *memKeyring
	home    string
	cfgDir  string
	cwd     string
	vars    map[string]string
	tty     [3]bool
	sleeps  []time.Duration
	setup   func(a *App)
}

func newEnv(t *testing.T, list []byte) *env {
	home := t.TempDir()
	e := &env{t: t, list: list, fake: newFake(t), keyring: &memKeyring{}, home: home, cfgDir: filepath.Join(home, ".config", "acme"), cwd: home}
	e.vars = map[string]string{"HOME": home, "ACME_HOST": e.fake.srv.URL}
	return e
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
	a := New(e.list,
		WithVersion("v1.2.3"),
		WithStdio(strings.NewReader(stdin), &out, &errOut),
		WithEnv(e.vars),
		WithKeyring(e.keyring),
		WithConfigDir(e.cfgDir),
		WithDir(e.cwd),
		WithTerminal(e.tty[0], e.tty[1], e.tty[2]),
		WithClock(func() time.Time { return now }, func(_ context.Context, d time.Duration) error { e.sleeps = append(e.sleeps, d); return nil }),
		WithBrowser(func(string) error { return nil }),
	)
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

// login saves a token for the default profile through the store.
func (e *env) login(token string, fields map[string]string) {
	e.t.Helper()
	st := &store.Store{Dir: e.cfgDir, Mode: commandspec.StoreAuto, Service: "acme", Keyring: e.keyring}
	if _, err := st.SetToken("default", e.fake.srv.URL, token); err != nil {
		e.t.Fatal(err)
	}
	p, _ := st.LoadProfiles()
	f := map[string]string{"host": e.fake.srv.URL}
	for k, v := range fields {
		f[k] = v
	}
	p.Profiles["default"] = f
	if err := st.SaveProfiles(p); err != nil {
		e.t.Fatal(err)
	}
}
