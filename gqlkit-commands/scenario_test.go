package commands

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"
	"github.com/vektah/gqlparser/v2/validator"
	"github.com/vektah/gqlparser/v2/validator/rules"
)

// The scenario suite keeps the app of every blind test round as a test
// that replays the round: its schema (testdata/scenarios/<app>/), its
// generator settings and Go code (scenario_<round>_test.go), a fake GraphQL
// server that answers from memory and logs every request, and every command
// line of the round's findings and of its "checked and right" list. Each
// app's transcript (exit code, stdout, stderr and the requests the server
// got, per command line) is compared with testdata/scenarios/<app>.golden;
// go test -run TestScenarios -update rewrites the transcripts (review the
// diff: a golden records the fixed behaviour, never a bug). Every run also
// checks, apart from the golden, that no sentinel secret reaches stdout,
// stderr (hook output included) or a request where it must not travel.
// Hermetic: in-process runs, a loopback server, temporary folders only.

// scenario is one blind round's app.
type scenario struct {
	// name is the golden's name under testdata/scenarios, and the app's
	// folder there unless dir names another.
	name, dir string
	// app is the root command's name.
	app string
	// cfg is the generator config; Schema, Output and Package are filled
	// from the app's folder (schema files are named in schemas, default
	// schema.graphql).
	cfg     commandgen.Config
	schemas []string
	opts    []commandgen.Option
	// flags and clashPrefix go to Mount (and cfg, so the generated llms.txt
	// agrees).
	flags       map[string]FlagName
	clashPrefix string
	// root adds the app's own flags and commands to its root.
	root func(root *cobra.Command)
	// edit binds what the list's JSON does not carry (Go functions).
	edit func(l *commandspec.List)
	// setup registers handlers, wrappers, hooks and formats.
	setup func(a *App, r *scenRun)
	// resolve answers a root field from memory.
	resolve func(c *scenCall) any
	// secrets are the sentinel values by name: input secrets (given on
	// stdin, never on argv), answer secrets (the fake server's) and the
	// token.
	inSecrets, outSecrets map[string]string
	token                 string
	// probes run the generator with deliberate mistakes.
	probes []scenProbe
	steps  []step
}

// step is one command line; scenario files build it with ln and its
// methods.
type step struct {
	// note names the finding (B1, C2...) or what a "checked and right"
	// line checks.
	note string
	// line is the command line after the app's name, split as a shell
	// would (quotes, backslash, $'...'). «name» stands for the sentinel
	// value of that name, «tmp» for the run's temporary folder.
	line  string
	stdin string
	// tty is which streams are terminals: any of "in", "out", "err".
	tty string
	// envs is the app's environment (mask mode, trace, ...).
	envs map[string]string
	// fakeMode is what the fake server does in this step: an error or shape
	// the command line cannot ask for.
	fakeMode string
	// hostURL replaces the server's address; ADDR in it is a loopback
	// address nothing listens on (host:port), «name» a sentinel and
	// USERINFO(name,password) the URL's user part.
	hostURL string
	// revealed lets answer secrets print on stdout (--show-secrets).
	revealed bool
	// echoed lets input secrets print on stdout: the server answers with
	// the value it was given (an echo field), so stdout holds it as data.
	echoed bool
	// closedAfter, when above 0, closes stdout after that many bytes (a
	// reader that went away: head -1).
	closedAfter int
	// files are written into «tmp» before the run.
	files map[string]string
	// list, when set, edits this run's list.
	list func(l *commandspec.List)
	// setup, when set, runs after the scenario's setup.
	setup func(a *App, r *scenRun)
}

// ln is a step.
func ln(note, line string) step { return step{note: note, line: line} }

// input sets stdin.
func (s step) input(stdin string) step { s.stdin = stdin; return s }

// term sets which streams are terminals.
func (s step) term(tty string) step { s.tty = tty; return s }

// with switches an environment variable of the app on (=1).
func (s step) with(k string) step {
	m := map[string]string{k: "1"}
	for k2, v2 := range s.envs {
		m[k2] = v2
	}
	s.envs = m
	return s
}

// mode sets the fake server's mode.
func (s step) mode(m string) step { s.fakeMode = m; return s }

// host sets the server's address.
func (s step) host(u string) step { s.hostURL = u; return s }

// reveal lets answer secrets print.
func (s step) reveal() step { s.revealed = true; return s }

// echoes lets input secrets print on stdout, as the answer's data.
func (s step) echoes() step { s.echoed = true; return s }

// closeAfter closes stdout after n bytes.
func (s step) closeAfter(n int) step { s.closedAfter = n; return s }

// file writes a file into «tmp».
func (s step) file(name, content string) step {
	m := map[string]string{name: content}
	for k, v := range s.files {
		m[k] = v
	}
	s.files = m
	return s
}

// edited edits this run's list.
func (s step) edited(f func(l *commandspec.List)) step { s.list = f; return s }

// registered adds Go registrations for this run.
func (s step) registered(f func(a *App, r *scenRun)) step { s.setup = f; return s }

// scenProbe is one generator run with an extra hook; run reports what
// came back (an error, notes, files).
type scenProbe struct {
	note string
	opts []commandgen.Option
	// cfg changes the config of this run.
	cfg func(c *commandgen.Config)
	// report formats the outcome; nil prints the error or "built".
	report func(res *commandgen.Result, err error) string
}

// positionalProbe is a probe that makes an argument of field positional.
func positionalProbe(note, field, arg string) scenProbe {
	return scenProbe{note: note, opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error {
		return m.Edit(field, func(c *commandspec.Command) error { return m.Positional(c, arg) })
	})}}
}

// scenRun is one run's environment, for the app's Go code.
type scenRun struct {
	env    map[string]string
	stderr io.Writer
	app    *App
}

func (r *scenRun) getenv(name string) string { return r.env[name] }

// scenCall is one root field the fake server resolves.
type scenCall struct {
	Field string
	Args  map[string]any
	// Vars are the request's variables; Mode is the step's fake mode.
	Vars   map[string]any
	Mode   string
	Header http.Header
	// N counts the requests for this field in the run (1 for the first).
	N int
}

// scenRaw is a whole HTTP answer that replaces the GraphQL one.
type scenRaw struct {
	Status int
	Body   string
	Type   string
}

// scenPartial is data with errors beside it.
type scenPartial struct {
	Data   any
	Errors []map[string]any
}

// scenErr is a GraphQL error answer with no data.
func scenErr(msg, code string) scenPartial {
	e := map[string]any{"message": msg}
	if code != "" {
		e["extensions"] = map[string]any{"code": code}
	}
	return scenPartial{Errors: []map[string]any{e}}
}

// scenLogged is one request the fake server got.
type scenLogged struct {
	Auth     string
	Document string
	Vars     string
	// Body is the request as sent.
	Body string
}

// scenServer answers any document of a schema from a resolver, as a real
// server: it refuses a document or variables the schema does not accept,
// and returns only the selected fields (aliases, fragments, __typename).
type scenServer struct {
	schema  *ast.Schema
	resolve func(c *scenCall) any
	srv     *httptest.Server

	mu     sync.Mutex
	log    []scenLogged
	counts map[string]int
	// mode is the step's fakeMode; no header of the request, whose values
	// are secrets of the run.
	mode string
}

func newScenServer(t *testing.T, schema *ast.Schema, resolve func(c *scenCall) any) *scenServer {
	s := &scenServer{schema: schema, resolve: resolve, counts: map[string]int{}}
	s.srv = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.srv.Close)
	return s
}

// reset clears the log and the counts before a step.
func (s *scenServer) reset() []scenLogged {
	s.mu.Lock()
	defer s.mu.Unlock()
	log := s.log
	s.log, s.counts = nil, map[string]int{}
	return log
}

func (s *scenServer) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var req struct {
		Query     string          `json:"query"`
		Variables json.RawMessage `json:"variables"`
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	_ = dec.Decode(&req)
	vars := map[string]any{}
	if len(req.Variables) > 0 && string(req.Variables) != "null" {
		d := json.NewDecoder(bytes.NewReader(req.Variables))
		d.UseNumber()
		_ = d.Decode(&vars)
	}
	s.mu.Lock()
	s.log = append(s.log, scenLogged{Auth: r.Header.Get("Authorization"), Document: req.Query, Vars: compactJSON(req.Variables), Body: string(body)})
	s.mu.Unlock()
	s.mu.Lock()
	mode := s.mode
	s.mu.Unlock()
	reply := func(v any) {
		w.Header().Set("Content-Type", "application/json")
		b, _ := json.Marshal(v)
		_, _ = w.Write(b)
	}
	doc, errs := gqlparser.LoadQueryWithRules(s.schema, req.Query, rules.NewDefaultRules())
	if errs != nil {
		reply(map[string]any{"errors": validationErrors(errs)})
		return
	}
	op := doc.Operations[0]
	coerced, err := validator.VariableValues(s.schema, op, jsonVars(vars))
	if err != nil {
		var ge *gqlerror.Error
		if !errors.As(err, &ge) {
			ge = gqlerror.Errorf("%s", err.Error())
		}
		reply(map[string]any{"errors": validationErrors(gqlerror.List{ge})})
		return
	}
	data := orderedMap{}
	var allErrs []map[string]any
	nullData := false
	for _, sel := range op.SelectionSet {
		f, ok := sel.(*ast.Field)
		if !ok {
			continue
		}
		key := f.Alias
		if key == "" {
			key = f.Name
		}
		if f.Name == "__typename" {
			data.set(key, "Query")
			continue
		}
		s.mu.Lock()
		s.counts[f.Name]++
		n := s.counts[f.Name]
		s.mu.Unlock()
		v := s.resolve(&scenCall{Field: f.Name, Args: f.ArgumentMap(coerced), Vars: vars, Mode: mode, Header: r.Header, N: n})
		switch a := v.(type) {
		case scenRaw:
			if a.Type == "" {
				a.Type = "application/json"
			}
			w.Header().Set("Content-Type", a.Type)
			if a.Status == 0 {
				a.Status = 200
			}
			w.WriteHeader(a.Status)
			_, _ = io.WriteString(w, a.Body)
			return
		case scenPartial:
			allErrs = append(allErrs, a.Errors...)
			if a.Data == nil {
				nullData = true
				data.set(key, nil)
				continue
			}
			data.set(key, s.project(a.Data, f.Definition.Type, f.SelectionSet, doc))
		default:
			data.set(key, s.project(v, f.Definition.Type, f.SelectionSet, doc))
		}
	}
	out := orderedMap{}
	switch {
	case nullData && len(op.SelectionSet) == 1:
		out.set("data", nil)
	default:
		out.set("data", data)
	}
	if allErrs != nil {
		out.set("errors", allErrs)
	}
	reply(out)
}

// jsonVars turns json.Number back into what the validator takes.
func jsonVars(v map[string]any) map[string]any {
	b, _ := json.Marshal(v)
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	return out
}

func validationErrors(errs gqlerror.List) []map[string]any {
	var out []map[string]any
	for _, e := range errs {
		m := map[string]any{"message": e.Message, "extensions": map[string]any{"code": "GRAPHQL_VALIDATION_FAILED"}}
		if len(e.Path) > 0 {
			var p []any
			for _, el := range e.Path {
				switch x := el.(type) {
				case ast.PathName:
					p = append(p, string(x))
				case ast.PathIndex:
					p = append(p, int(x))
				}
			}
			m["path"] = p
		}
		out = append(out, m)
	}
	return out
}

// project keeps the selected fields of v, in the selection's order.
func (s *scenServer) project(v any, typ *ast.Type, set ast.SelectionSet, doc *ast.QueryDocument) any {
	if v == nil {
		return nil
	}
	if typ.Elem != nil {
		items, ok := v.([]any)
		if !ok {
			return v
		}
		out := make([]any, len(items))
		for i, it := range items {
			out[i] = s.project(it, typ.Elem, set, doc)
		}
		return out
	}
	def := s.schema.Types[typ.NamedType]
	if def == nil || def.Kind == ast.Scalar || def.Kind == ast.Enum || len(set) == 0 {
		return v
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return v
	}
	concrete := typ.NamedType
	if tn, ok := obj["__typename"].(string); ok {
		concrete = tn
	}
	out := orderedMap{}
	s.selectInto(&out, obj, concrete, set, doc)
	return out
}

func (s *scenServer) selectInto(out *orderedMap, obj map[string]any, concrete string, set ast.SelectionSet, doc *ast.QueryDocument) {
	for _, sel := range set {
		switch x := sel.(type) {
		case *ast.Field:
			key := x.Alias
			if key == "" {
				key = x.Name
			}
			if x.Name == "__typename" {
				out.set(key, concrete)
				continue
			}
			def := s.schema.Types[concrete]
			if def == nil {
				continue
			}
			fd := def.Fields.ForName(x.Name)
			if fd == nil {
				continue
			}
			nv := s.project(obj[x.Name], fd.Type, x.SelectionSet, doc)
			if prev, ok := out.get(key); ok {
				if pm, ok := prev.(orderedMap); ok {
					if nm, ok := nv.(orderedMap); ok {
						for _, kv := range nm {
							pm.set(kv.k, kv.v)
						}
						out.set(key, pm)
						continue
					}
				}
			}
			out.set(key, nv)
		case *ast.InlineFragment:
			if s.matches(concrete, x.TypeCondition) {
				s.selectInto(out, obj, concrete, x.SelectionSet, doc)
			}
		case *ast.FragmentSpread:
			fr := doc.Fragments.ForName(x.Name)
			if fr != nil && s.matches(concrete, fr.TypeCondition) {
				s.selectInto(out, obj, concrete, fr.SelectionSet, doc)
			}
		}
	}
}

func (s *scenServer) matches(concrete, cond string) bool {
	if cond == "" || cond == concrete {
		return true
	}
	def := s.schema.Types[cond]
	if def == nil {
		return false
	}
	for _, p := range s.schema.GetPossibleTypes(def) {
		if p.Name == concrete {
			return true
		}
	}
	return false
}

// orderedMap is a JSON object that keeps its keys' order.
type orderedMap []struct {
	k string
	v any
}

func (m *orderedMap) set(k string, v any) {
	for i := range *m {
		if (*m)[i].k == k {
			(*m)[i].v = v
			return
		}
	}
	*m = append(*m, struct {
		k string
		v any
	}{k, v})
}

func (m orderedMap) get(k string) (any, bool) {
	for _, kv := range m {
		if kv.k == k {
			return kv.v, true
		}
	}
	return nil, false
}

func (m orderedMap) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, kv := range m {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(kv.k)
		v, err := json.Marshal(kv.v)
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

func compactJSON(raw json.RawMessage) string {
	if len(raw) == 0 {
		return "null"
	}
	var b bytes.Buffer
	if err := json.Compact(&b, raw); err != nil {
		return string(raw)
	}
	return b.String()
}

// scenarios lists every round's apps.
func scenarios() []*scenario {
	return slices.Concat(round1Scenarios(), round2Scenarios(), round3Scenarios(), round4Scenarios())
}

// TestScenarios replays every blind round's app (see the top of this file).
func TestScenarios(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for _, sc := range scenarios() {
		if seen[sc.name+".golden"] {
			t.Fatalf("two scenarios named %s", sc.name)
		}
		seen[sc.name+".golden"], seen[sc.folder()] = true, true
		t.Run(sc.name, func(t *testing.T) {
			t.Parallel()
			sc.replay(t)
		})
	}
	// Every folder under testdata/scenarios belongs to a scenario, and
	// every golden too: a renamed app leaves nothing stale behind.
	entries, err := os.ReadDir(filepath.Join("testdata", "scenarios"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !seen[e.Name()] {
			t.Errorf("testdata/scenarios/%s belongs to no scenario", e.Name())
		}
	}
}

// replay generates the app's list, runs every probe and step, checks the
// sentinels and compares the transcript with the golden.
func (sc *scenario) replay(t *testing.T) {
	dir := filepath.Join("testdata", "scenarios", sc.folder())
	tmp := t.TempDir()
	cfg := sc.config(dir, tmp)
	res, err := commandgen.Build(cfg, sc.opts...)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	listBytes := listJSON(t, res.Model.List)

	var tx strings.Builder
	fmt.Fprintf(&tx, "# Scenario %s: rewritten by go test -run TestScenarios/%s -update; review every change.\n\n", sc.name, sc.name)
	fmt.Fprintf(&tx, "## generator summary\n%s\n", indent(res.Summary.Text()))
	for _, p := range sc.probes {
		pcfg := sc.config(dir, tmp)
		if p.cfg != nil {
			p.cfg(&pcfg)
		}
		pres, perr := commandgen.Build(pcfg, append(slices.Clone(sc.opts), p.opts...)...)
		var got string
		switch {
		case p.report != nil:
			got = p.report(pres, perr)
		case perr != nil:
			got = "error: " + perr.Error()
		default:
			got = "built"
		}
		fmt.Fprintf(&tx, "## probe %s\n%s\n", p.note, indent(strings.ReplaceAll(got, tmp, "«tmp»")))
	}

	srv := newScenServer(t, res.Model.Schema, sc.resolve)
	for i, st := range sc.steps {
		work := filepath.Join(tmp, "run"+strconv.Itoa(i+1))
		if err := os.MkdirAll(work, 0o700); err != nil {
			t.Fatal(err)
		}
		for name, content := range st.files {
			if err := os.WriteFile(filepath.Join(work, name), []byte(sc.fill(content, work)), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		res, log := sc.runStep(t, srv, listBytes, st, work)
		sc.checkSentinels(t, i, st, res, log)
		sc.write(&tx, srv, st, res, log, work)
	}
	golden(t, filepath.Join("scenarios", sc.name+".golden"), []byte(tx.String()))
}

// folder is the app's folder under testdata/scenarios.
func (sc *scenario) folder() string {
	if sc.dir != "" {
		return sc.dir
	}
	return sc.name
}

// config fills the generator config from the app's folder.
func (sc *scenario) config(dir, tmp string) commandgen.Config {
	cfg := sc.cfg
	files := sc.schemas
	if len(files) == 0 {
		files = []string{"schema.graphql"}
	}
	cfg.Schema = nil
	for _, f := range files {
		cfg.Schema = append(cfg.Schema, filepath.Join(dir, f))
	}
	cfg.Output, cfg.Package = filepath.Join(tmp, "cmdlist"), "cmdlist"
	if cfg.Flags == nil {
		cfg.Flags = sc.flags
	}
	if cfg.ClashPrefix == "" {
		cfg.ClashPrefix = sc.clashPrefix
	}
	return cfg
}

// fill puts the sentinel values and the run's folder into a line or stdin.
func (sc *scenario) fill(s, work string) string {
	for _, m := range []map[string]string{sc.inSecrets, sc.outSecrets} {
		for name, v := range m {
			s = strings.ReplaceAll(s, "«"+name+"»", v)
		}
	}
	return strings.ReplaceAll(s, "«tmp»", work)
}

// scenTTY reads a step's tty list.
func scenTTY(s string) Terminal {
	var term Terminal
	for _, w := range strings.Split(s, ",") {
		switch strings.TrimSpace(w) {
		case "in":
			term.In = true
		case "out":
			term.Out = true
		case "err":
			term.Err = true
		}
	}
	return term
}

// closedAddr is a loopback address nothing listens on.
func closedAddr(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	return addr
}

// runStep runs one command line in-process with a fresh list.
func (sc *scenario) runStep(t *testing.T, srv *scenServer, listBytes []byte, st step, work string) (result, []scenLogged) {
	t.Helper()
	srv.reset()
	args, err := shellWords(sc.fill(st.line, work))
	if err != nil {
		t.Fatalf("%s: %v", st.line, err)
	}
	var out, errOut bytes.Buffer
	var stdout io.Writer = &out
	if st.closedAfter > 0 {
		stdout = &closedPipe{w: &out, left: st.closedAfter}
	}
	root := &cobra.Command{Use: sc.app, Short: "The " + sc.app + " app"}
	if sc.root != nil {
		sc.root(root)
	}
	url := srv.srv.URL + "/graphql"
	if st.hostURL != "" {
		url = userinfoRe.ReplaceAllString(sc.fill(st.hostURL, work), "$1:$2@")
		url = strings.Replace(url, "ADDR", closedAddr(t), 1)
	}
	run := &scenRun{env: st.envs, stderr: &errOut}
	token := sc.token
	srv.mu.Lock()
	srv.mode = st.fakeMode
	srv.mu.Unlock()
	send := HTTPSender(url, func(r *http.Request) error {
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		return nil
	})
	list := decodeList(t, listBytes)
	if sc.edit != nil {
		sc.edit(list)
	}
	if st.list != nil {
		st.list(list)
	}
	term := scenTTY(st.tty)
	a, err := Mount(root, list, Options{
		Send:        send,
		Flags:       sc.flags,
		ClashPrefix: sc.clashPrefix,
		MaskSecrets: func() bool { return run.getenv("AGENT") == "1" },
		Version:     "v1.0.0",
		Stdin:       strings.NewReader(sc.fill(st.stdin, work)),
		Stdout:      stdout,
		Stderr:      &errOut,
		Terminal:    &term,
		Now:         func() time.Time { return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		return result{code: -1, stderr: "mount: " + err.Error() + "\n"}, srv.reset()
	}
	run.app = a
	if sc.setup != nil {
		sc.setup(a, run)
	}
	if st.setup != nil {
		st.setup(a, run)
	}
	done := make(chan result, 1)
	go func() {
		defer func() {
			if p := recover(); p != nil {
				done <- result{code: -2, stdout: out.String(), stderr: errOut.String() + fmt.Sprintf("PANIC: %v\n", p)}
			}
		}()
		code := a.Run(args)
		done <- result{code: code, stdout: out.String(), stderr: errOut.String()}
	}()
	select {
	case r := <-done:
		return r, srv.reset()
	case <-time.After(20 * time.Second):
		t.Fatalf("%s %s did not finish: it blocks (a prompt with no input?)", sc.app, st.line)
		return result{}, nil
	}
}

// closedPipe is stdout whose reader goes away after some bytes: later
// writes fail with EPIPE, as a write to a closed pipe does once SIGPIPE is
// ignored.
type closedPipe struct {
	w    io.Writer
	left int
}

func (p *closedPipe) Write(b []byte) (int, error) {
	if p.left <= 0 {
		return 0, &os.PathError{Op: "write", Path: "/dev/stdout", Err: syscall.EPIPE}
	}
	n := min(len(b), p.left)
	p.left -= n
	if _, err := p.w.Write(b[:n]); err != nil {
		return 0, err
	}
	if n < len(b) {
		return n, &os.PathError{Op: "write", Path: "/dev/stdout", Err: syscall.EPIPE}
	}
	return n, nil
}

// checkSentinels fails the run when a secret shows where it must not:
// an input secret or the token on stdout or stderr, an answer secret on
// stderr (or on stdout without reveal), the token anywhere but the
// Authorization header, an input secret in a document's text.
func (sc *scenario) checkSentinels(t *testing.T, i int, st step, r result, log []scenLogged) {
	t.Helper()
	where := fmt.Sprintf("step %d (%s) `%s %s`", i+1, st.note, sc.app, st.line)
	for _, name := range sortedKeys(sc.inSecrets) {
		v := sc.inSecrets[name]
		if !st.echoed && strings.Contains(r.stdout, v) {
			t.Errorf("%s: the input secret %s is on stdout", where, name)
		}
		if strings.Contains(r.stderr, v) {
			t.Errorf("%s: the input secret %s is on stderr", where, name)
		}
		for _, l := range log {
			if strings.Contains(l.Document, v) || strings.Contains(l.Auth, v) {
				t.Errorf("%s: the input secret %s travels outside the variables", where, name)
			}
		}
	}
	for _, name := range sortedKeys(sc.outSecrets) {
		v := sc.outSecrets[name]
		if strings.Contains(r.stderr, v) {
			t.Errorf("%s: the answer secret %s is in stderr", where, name)
		}
		if !st.revealed && strings.Contains(r.stdout, v) {
			t.Errorf("%s: the answer secret %s is printed without --show-secrets", where, name)
		}
	}
	if sc.token != "" {
		if strings.Contains(r.stdout, sc.token) || strings.Contains(r.stderr, sc.token) {
			t.Errorf("%s: the token is printed", where)
		}
		for _, l := range log {
			if strings.Contains(l.Body, sc.token) {
				t.Errorf("%s: the token travels in a request body", where)
			}
		}
	}
}

// write appends a step to the transcript, sentinels replaced by their
// names, the server's address by «server» and the run's folder by «tmp».
func (sc *scenario) write(tx *strings.Builder, srv *scenServer, st step, r result, log []scenLogged, work string) {
	clean := func(s string) string {
		s = strings.ReplaceAll(s, srv.srv.URL, "«server»")
		s = strings.ReplaceAll(s, work, "«tmp»")
		s = closedRe.ReplaceAllString(s, "«closed»")
		for _, m := range []map[string]string{sc.inSecrets, sc.outSecrets} {
			for _, name := range sortedKeys(m) {
				s = strings.ReplaceAll(s, m[name], "«"+name+"»")
			}
		}
		if sc.token != "" {
			s = strings.ReplaceAll(s, sc.token, "«token»")
		}
		return s
	}
	fmt.Fprintf(tx, "## %s\n$ %s %s\n", st.note, sc.app, st.line)
	if st.stdin != "" {
		fmt.Fprintf(tx, "stdin: %s\n", strconv.Quote(st.stdin))
	}
	if st.tty != "" {
		fmt.Fprintf(tx, "tty: %s\n", st.tty)
	}
	for _, k := range sortedKeys(st.envs) {
		fmt.Fprintf(tx, "env: %s=%s\n", k, st.envs[k])
	}
	if st.fakeMode != "" {
		fmt.Fprintf(tx, "server mode: %s\n", st.fakeMode)
	}
	if st.hostURL != "" {
		fmt.Fprintf(tx, "host: %s\n", st.hostURL)
	}
	if st.closedAfter > 0 {
		fmt.Fprintf(tx, "stdout closes after %d bytes\n", st.closedAfter)
	}
	switch r.code {
	case -1:
		fmt.Fprintf(tx, "exit: (mount refused)\n")
	case -2:
		fmt.Fprintf(tx, "exit: (panic)\n")
	default:
		fmt.Fprintf(tx, "exit: %d\n", r.code)
	}
	if r.stdout != "" {
		fmt.Fprintf(tx, "stdout:\n%s", indent(clean(r.stdout)))
	}
	if r.stderr != "" {
		fmt.Fprintf(tx, "stderr:\n%s", indent(clean(r.stderr)))
	}
	for i, l := range log {
		fmt.Fprintf(tx, "request %d: %s\n  variables: %s\n", i+1, clean(oneLine(l.Document)), clean(l.Vars))
		if want := "Bearer " + sc.token; sc.token != "" && l.Auth != want {
			fmt.Fprintf(tx, "  authorization: %s\n", clean(l.Auth))
		}
	}
	tx.WriteString("\n")
}

// userinfoRe is USERINFO(name,password) in a step's host: the URL's user
// part, written so the step's text holds no URL with a password in it.
var userinfoRe = regexp.MustCompile(`USERINFO\(([^,]*),([^)]*)\)`)

// closedRe is the refused loopback address in an error.
var closedRe = regexp.MustCompile(`127\.0\.0\.1:\d+`)

// indent prefixes every line with "  | ", so blank lines and trailing
// spaces show; a text without a final newline is marked.
func indent(s string) string {
	if s == "" {
		return ""
	}
	end := "\n"
	if !strings.HasSuffix(s, "\n") {
		end = " ⏎(no newline)\n"
	} else {
		s = strings.TrimSuffix(s, "\n")
	}
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = "  | " + l
	}
	return strings.Join(lines, "\n") + end
}

// oneLine folds a document's whitespace.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// shellWords splits a command line as a POSIX shell does for quotes and
// backslashes, plus bash's $'...' (\n, \t, \xHH, \e, \\, \').
func shellWords(s string) ([]string, error) {
	var words []string
	var cur strings.Builder
	in := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == ' ' || c == '\t':
			if in {
				words = append(words, cur.String())
				cur.Reset()
				in = false
			}
		case c == '\'':
			in = true
			j := strings.IndexByte(s[i+1:], '\'')
			if j < 0 {
				return nil, errors.New("unclosed '")
			}
			cur.WriteString(s[i+1 : i+1+j])
			i += j + 1
		case c == '$' && i+1 < len(s) && s[i+1] == '\'':
			in = true
			i += 2
			for ; i < len(s) && s[i] != '\''; i++ {
				if s[i] != '\\' || i+1 >= len(s) {
					cur.WriteByte(s[i])
					continue
				}
				i++
				switch s[i] {
				case 'n':
					cur.WriteByte('\n')
				case 't':
					cur.WriteByte('\t')
				case 'e':
					cur.WriteByte(0x1b)
				case 'x':
					v, err := strconv.ParseUint(s[i+1:i+3], 16, 8)
					if err != nil {
						return nil, err
					}
					cur.WriteByte(byte(v))
					i += 2
				default:
					cur.WriteByte(s[i])
				}
			}
		case c == '"':
			in = true
			for i++; i < len(s) && s[i] != '"'; i++ {
				if s[i] == '\\' && i+1 < len(s) && strings.IndexByte(`"\$`+"`", s[i+1]) >= 0 {
					i++
				}
				cur.WriteByte(s[i])
			}
			if i >= len(s) {
				return nil, errors.New(`unclosed "`)
			}
		case c == '\\' && i+1 < len(s):
			in = true
			i++
			cur.WriteByte(s[i])
		default:
			in = true
			cur.WriteByte(c)
		}
	}
	if in {
		words = append(words, cur.String())
	}
	return words, nil
}

// TestShellWords: the scenario lines split as a shell splits them.
func TestShellWords(t *testing.T) {
	t.Parallel()
	for line, want := range map[string][]string{
		`a b  c`:                  {"a", "b", "c"},
		`--q '{ a { b } }' x`:     {"--q", "{ a { b } }", "x"},
		`"--password hunter" -n`:  {"--password hunter", "-n"},
		`--id=`:                   {"--id="},
		`''`:                      {""},
		`$'a\x1b[31mred' b\ c`:    {"a\x1b[31mred", "b c"},
		`"say \"hi\"" ok`:         {`say "hi"`, "ok"},
		`--jq '.[0].key' -o ids`:  {"--jq", ".[0].key", "-o", "ids"},
		`x --select "a { b }"`:    {"x", "--select", "a { b }"},
		`--input-json '{"a":1}' `: {"--input-json", `{"a":1}`},
	} {
		got, err := shellWords(line)
		if err != nil {
			t.Errorf("%s: %v", line, err)
			continue
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", line, got, want)
		}
	}
}

// argInt reads an Int argument the fake server got (def when absent).
func argInt(args map[string]any, name string, def int) int {
	switch v := args[name].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case int32:
		return int(v)
	case float64:
		return int(v)
	case json.Number:
		n, _ := v.Int64()
		return int(n)
	}
	return def
}

// argStr reads a string-like argument ("" when absent).
func argStr(args map[string]any, name string) string {
	if v, ok := args[name]; ok && v != nil {
		return fmt.Sprint(v)
	}
	return ""
}

// obj is a JSON object for the fake servers' data.
type obj = map[string]any

// window is items[offset:offset+limit], clamped.
func window[T any](items []T, offset, limit int) []T {
	if offset > len(items) {
		offset = len(items)
	}
	end := len(items)
	if limit >= 0 && offset+limit < end {
		end = offset + limit
	}
	return items[offset:end]
}

// anys turns a typed slice into []any for the projection.
func anys[T any](items []T) []any {
	out := make([]any, len(items))
	for i, it := range items {
		out[i] = it
	}
	return out
}
