package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const parallelSDL = `
type Query {
  key(id: ID!, shop: String!, team: ID, zone: ID!): Key
  page(limit: Int, offset: Int, shop: String!): Page
  settings: Settings!
  zones(shop: String!): [ID!]!
}
type Mutation { enter(id: ID!, phrase: String!): Boolean! }
type Key { id: ID! token: String! note: String! }
type Page { items: [Key!]! total: Int! }
type Settings { shop: String! team: ID! }
`

// longNote is long enough that a print is more than one write of a table.
var longNote = strings.Repeat("n", 300)

// ctxUse is one thing a handler does with its Ctx: k tells the goroutines
// apart. A returned error fails the test.
type ctxUse func(c *Ctx, shared *Result, k string) error

func notNil(what string, ok bool) error {
	if ok {
		return nil
	}
	return errors.New("wrong " + what)
}

// ctxUses are every method of Ctx, and what else a handler shares between
// goroutines. TestCtxFromSeveralGoroutines runs every pair.
var ctxUses = map[string]ctxUse{
	"Value": func(c *Ctx, _ *Result, _ string) error {
		v, _, err := c.Value("shop")
		return cmpErr(err, notNil("value "+v, v == "s1" || c.DryRun()))
	},
	"RequireValue": func(c *Ctx, _ *Result, _ string) error {
		v, err := c.RequireValue("team")
		return cmpErr(err, notNil("value "+v, v == "t1" || c.DryRun()))
	},
	"Call": func(c *Ctx, _ *Result, k string) error {
		r, err := c.Call("key", map[string]any{"id": k})
		if err != nil || c.DryRun() {
			return err
		}
		var got struct{ ID string }
		return cmpErr(r.Decode(&got), notNil("answer "+got.ID, got.ID == k))
	},
	"CallAll": func(c *Ctx, _ *Result, _ string) error {
		r, err := c.CallAll("page", nil)
		if err != nil || c.DryRun() {
			return err
		}
		var got []any
		return cmpErr(r.Decode(&got), notNil("items", len(got) == 3))
	},
	"Query": func(c *Ctx, _ *Result, k string) error {
		var got struct{ Key struct{ Mine string } }
		err := c.Query(`query($id: ID!, $shop: String!) { key(id: $id, shop: $shop) { mine: id t: token } }`, map[string]any{"id": k, "shop": "s1"}, &got)
		return cmpErr(err, notNil("answer", got.Key.Mine == k || c.DryRun()))
	},
	"Print": func(c *Ctx, _ *Result, k string) error {
		return c.Print(map[string]any{"id": k, "token": "tok-" + k, "note": longNote})
	},
	"Print a Result": func(c *Ctx, shared *Result, _ string) error { return c.Print(shared) },
	"ReadSecret": func(c *Ctx, _ *Result, _ string) error {
		s, err := c.ReadSecret("Phrase:", "phrase-stdin")
		return cmpErr(err, notNil("secret "+s, s == "yes"))
	},
	"Confirm":     func(c *Ctx, _ *Result, _ string) error { return c.Confirm("Go on?") },
	"DryRun":      func(c *Ctx, _ *Result, _ string) error { c.DryRun(); return nil },
	"IsTerminal":  func(c *Ctx, _ *Result, _ string) error { return notNil("terminal", c.IsTerminal()) },
	"Mask":        func(c *Ctx, _ *Result, _ string) error { return notNil("mask", c.Mask() != "") },
	"MaskSecrets": func(c *Ctx, _ *Result, _ string) error { return notNil("mode", !c.MaskSecrets()) },
	"Name":        func(c *Ctx, _ *Result, _ string) error { return notNil("name", c.Name() != "") },
	"Now":         func(c *Ctx, _ *Result, _ string) error { return notNil("time", !c.Now().IsZero()) },
	"Flags": func(c *Ctx, _ *Result, _ string) error {
		return notNil("flag", c.Flags.String("label") == "l" && c.Flags.Changed("label"))
	},
	"Stderr": func(c *Ctx, _ *Result, _ string) error { _, err := io.WriteString(c.Stderr, "note\n"); return err },
	"Stdout": func(c *Ctx, _ *Result, k string) error {
		// Whole, but between the writes of a print: JSON prints are one.
		if c.Flags.Changed("output") {
			return nil
		}
		_, err := io.WriteString(c.Stdout, `{"id":"`+k+`"}`+"\n")
		return err
	},
	"failed Call": func(c *Ctx, _ *Result, _ string) error {
		_, err := c.Call("key", map[string]any{"id": "gone"})
		var e *Error
		return notNil(fmt.Sprintf("error %v", err), c.DryRun() || errors.As(err, &e) && e.Code == "GONE")
	},
	"mutation": func(c *Ctx, _ *Result, k string) error {
		_, err := c.Call("enter", map[string]any{"id": k, "phrase": "phrase-" + k})
		return err
	},
	"MarkSecret": func(c *Ctx, _ *Result, k string) error { MarkSecret(c.Context, "marked-"+k); return nil },
}

func cmpErr(errs ...error) error { return errors.Join(errs...) }

// parallelSend answers parallelSDL, and counts the lookups.
func parallelSend(lookups, zones *atomic.Int32) Sender {
	return func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
		row := func(id string) string {
			return `{"id":"` + id + `","mine":"` + id + `","token":"tok-` + id + `","t":"tok-` + id + `","note":"` + longNote + `"}`
		}
		data := `{"enter":true}`
		switch {
		case strings.Contains(req.Document, "settings"):
			lookups.Add(1)
			time.Sleep(time.Millisecond) // another goroutine asks meanwhile
			data = `{"settings":{"shop":"s1","team":"t1"}}`
		case strings.Contains(req.Document, "zones"):
			zones.Add(1)
			data = `{"zones":["z1"]}`
		case strings.Contains(req.Document, "page"):
			data = `{"page":{"items":[` + row("a") + `,` + row("b") + `],"total":3}}`
			if n, _ := toInt(req.Variables["offset"]); n > 0 {
				data = `{"page":{"items":[` + row("c") + `],"total":3}}`
			}
		case strings.Contains(req.Document, "key"):
			id := req.Variables["id"].(string)
			if id == "gone" {
				return &Response{Data: []byte(`{"key":null}`), Errors: []GraphQLError{{Message: "no key gone", Extensions: map[string]any{"code": "GONE"}}}}, nil
			}
			data = `{"key":` + row(id) + `}`
		}
		return &Response{Data: picked(req.Document, []byte(data))}, nil
	}
}

// registerParallel registers parallelList's hook and its Go format, whose
// two writes another print must not come between.
func registerParallel(a *App) {
	a.Hook("look", func(*HookCtx) error { return nil })
	a.Format("pair", func(w io.Writer, _ any) error {
		_, err := io.WriteString(w, "first\n")
		runtime.Gosched()
		_, err2 := io.WriteString(w, "second\n")
		return errors.Join(err, err2)
	})
}

// parallelList is parallelSDL's list: a fallback for two values from one
// document, hooks on every request, a handler to add and one to replace.
func parallelList(t *testing.T) []byte {
	return genListWith(t, parallelSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Secrets.Fields = []string{"Key.token"}
		const doc = "query { settings { shop team } }"
		m.Values["shop"] = &commandspec.Value{Fallback: &commandspec.Fallback{Query: doc, Pick: ".settings.shop"}}
		m.Values["team"] = &commandspec.Value{Fallback: &commandspec.Fallback{Query: doc, Pick: ".settings.team"}}
		resolveAll(m, "zone", &commandspec.Resolve{Query: "query($shop: String!) { zones(shop: $shop) }", Uses: []string{"shop"}, Pick: ".zones[0]"})
		for _, c := range m.Commands {
			for _, a := range c.Args {
				if a.Name == "shop" || a.Name == "team" {
					a.Source = &commandspec.ArgSource{Value: a.Name}
				}
			}
		}
		m.Hooks.Before = []commandspec.HookRef{{Hook: "look", Commands: []string{"*"}}}
		m.Hooks.After = m.Hooks.Before
		m.Output.Formats = map[string]*commandspec.Format{"pair": {Name: "pair", Kind: commandspec.FormatGo}}
		m.Add(runCommand(map[string]*commandspec.CustomFlag{
			"label": {Type: commandspec.CustomFlagString, Doc: "A label"}, "phrase-stdin": {Type: commandspec.CustomFlagBool, Doc: "Read the phrase"},
		}))
		return m.Page(m.Field("page"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: ".items", Max: 2})
	}))
}

// H6: a handler that called c.Call from several goroutines with a value of
// a lookup died in a Go "fatal error: concurrent map writes". Every pair of
// the Ctx methods runs at once, each from several goroutines, in a run, a
// dry run and with a table, on an added and a replaced command: no race
// (go test -race), no error, every print whole, one lookup for the run.
func TestCtxFromSeveralGoroutines(t *testing.T) {
	t.Parallel()
	ctx := reflect.TypeFor[*Ctx]()
	for i := range ctx.NumMethod() {
		name := ctx.Method(i).Name
		if _, promoted := reflect.TypeFor[context.Context]().MethodByName(name); !promoted && ctxUses[name] == nil {
			t.Errorf("Ctx.%s is not in ctxUses: say how it is used from several goroutines", name)
		}
	}
	list := parallelList(t)
	names := sortedKeys(ctxUses)
	modes := map[string][]string{"run": nil, "dry run": {"--dry-run"}, "table": {"-o", "table"}, "yaml": {"-o", "yaml"}, "go": {"-o", "pair"}}
	for i, a := range names {
		for _, b := range names[i:] {
			for mode, flags := range modes {
				parallelPair(t, list, mode, flags, a, b)
			}
		}
	}
}

func parallelPair(t *testing.T, list []byte, mode string, flags []string, names ...string) {
	t.Helper()
	const each = 3
	at := mode + ": " + strings.Join(names, " with ")
	var out, errOut bytes.Buffer
	var lookups, zones atomic.Int32
	answers := strings.Repeat("yes\n", 4*each)
	a := MustMount(appRoot(), decodeList(t, list), Options{
		Send: parallelSend(&lookups, &zones), Stdin: strings.NewReader(answers), Stdout: &out, Stderr: &errOut, Terminal: &Terminal{In: true},
	})
	registerParallel(a)
	a.Handle("run", func(c *Ctx) error {
		shared := &Result{Raw: json.RawMessage(`{"id":"shared","token":"tok-shared","note":"` + longNote + `"}`)}
		if !c.DryRun() && slices.Contains(names, "Print a Result") {
			// Only then: it does the lookups before the goroutines start.
			r, err := c.Call("key", map[string]any{"id": "shared", "shop": "s0"})
			if err != nil {
				return err
			}
			shared = r
		}
		var all sync.WaitGroup
		var mu sync.Mutex
		var failed []error
		start := make(chan struct{})
		for _, name := range names {
			for n := range each {
				all.Go(func() {
					<-start
					if err := ctxUses[name](c, shared, fmt.Sprintf("k%d", n)); err != nil {
						mu.Lock()
						failed = append(failed, fmt.Errorf("%s: %w", name, err))
						mu.Unlock()
					}
				})
			}
		}
		close(start)
		all.Wait()
		return errors.Join(failed...)
	})
	code := a.Run(append([]string{"run", "--label", "l"}, flags...))
	if code != 0 {
		t.Errorf("%s: exit %d %s", at, code, errOut.String())
		return
	}
	if n, z := lookups.Load(), zones.Load(); n > 1 || z > 1 {
		t.Errorf("%s: %d and %d lookups of one document in one run", at, n, z)
	}
	prints := 0
	for _, name := range names {
		if strings.HasPrefix(name, "Print") {
			prints += each
		}
	}
	checkWholePrints(t, at, mode, out.String(), prints)
}

// checkWholePrints fails when two prints mixed: what stands there is not
// the prints one after another.
func checkWholePrints(t *testing.T, at, mode, out string, prints int) {
	t.Helper()
	if strings.Contains(out, "tok-") {
		t.Errorf("%s: a secret printed", at)
	}
	switch mode {
	case "table":
		// Each print is a header and its row.
		lines := strings.Split(strings.TrimSpace(out), "\n")
		if prints > 0 && len(lines)%2 != 0 {
			t.Errorf("%s: %d lines", at, len(lines))
		}
		for i := 0; prints > 0 && i+1 < len(lines); i += 2 {
			if !strings.Contains(lines[i], "ID") || !strings.Contains(lines[i+1], "shared") && !strings.Contains(lines[i+1], "k") {
				t.Errorf("%s: mixed prints:\n%.200s", at, out)
				return
			}
		}
	case "go":
		if out != strings.Repeat("first\nsecond\n", prints) {
			t.Errorf("%s: mixed prints:\n%.200s", at, out)
		}
	case "yaml":
		if docs := strings.Count("\n"+out, "\n---\n"); prints > 0 && docs != prints-1 {
			t.Errorf("%s: %d separators for %d prints", at, docs, prints)
		}
	default:
		dec, got := json.NewDecoder(strings.NewReader(out)), 0
		for {
			var v map[string]any
			err := dec.Decode(&v)
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Errorf("%s: mixed prints (%v)", at, err)
				return
			}
			got++
		}
		if got < prints {
			t.Errorf("%s: %d values, want %d", at, got, prints)
		}
	}
}

// H6: the command a handler replaces, and a wrapper's next, from several
// goroutines: each call starts from the run's own arguments.
func TestReplacedAndWrappedFromSeveralGoroutines(t *testing.T) {
	t.Parallel()
	list := parallelList(t)
	for _, mode := range []string{commandspec.ModeReplace, commandspec.ModeWrap} {
		for _, flags := range [][]string{nil, {"--dry-run"}, {"--select", "id token"}} {
			l := decodeList(t, list)
			l.Command("key").Custom = &commandspec.CustomSpec{Mode: mode}
			var out, errOut bytes.Buffer
			var lookups, zones atomic.Int32
			a := MustMount(appRoot(), l, Options{Send: parallelSend(&lookups, &zones), Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut})
			registerParallel(a)
			a.Handle("run", func(*Ctx) error { return nil })
			const each = 8
			at := fmt.Sprint(mode, " ", flags)
			share := func(c *Ctx, call func(n int) (*Result, error)) error {
				var all sync.WaitGroup
				failed := make([]error, each)
				for n := range each {
					all.Go(func() {
						r, err := call(n)
						if err == nil && r != nil {
							err = c.Print(r)
						}
						failed[n] = err
					})
				}
				all.Wait()
				return errors.Join(failed...)
			}
			if mode == commandspec.ModeReplace {
				a.Handle("key", func(c *Ctx) error {
					return share(c, func(n int) (*Result, error) {
						if n%2 == 0 {
							return c.Call("key", nil)
						}
						return c.Call("key", map[string]any{"id": fmt.Sprint("k", n)})
					})
				})
			} else {
				a.Wrap("key", func(c *Ctx, next func() (*Result, error)) (*Result, error) {
					return nil, share(c, func(int) (*Result, error) { return next() })
				})
			}
			code := a.Run(append([]string{"key", "--id", "mine"}, flags...))
			if code != 0 || lookups.Load() > 1 || zones.Load() > 1 {
				t.Errorf("%s: exit %d %s, %d and %d lookups", at, code, errOut.String(), lookups.Load(), zones.Load())
			}
			if n := strings.Count(out.String(), `"mine"`); mode == commandspec.ModeWrap && n != each || mode == commandspec.ModeReplace && n != each/2 {
				t.Errorf("%s: %d answers of the run's own arguments", at, n)
			}
			checkWholePrints(t, at, "json", out.String(), each)
		}
	}
}

// A value whose fallback needs that value itself, directly or through
// another one, is the list's mistake, said in one line: the run neither
// recurses until it crashes nor waits for itself.
func TestFallbackThatNeedsItself(t *testing.T) {
	t.Parallel()
	for _, uses := range [][2]string{{"shop", "team"}, {"team", "shop"}} {
		l := decodeList(t, parallelList(t))
		for i, name := range []string{"shop", "team"} {
			l.Values[name].Fallback.Query = "query($" + uses[i] + ": ID!) { settings(by: $" + uses[i] + ") { shop team } }"
		}
		var out, errOut bytes.Buffer
		var n atomic.Int32
		a := MustMount(appRoot(), l, Options{Send: parallelSend(&n, &n), Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut})
		registerParallel(a)
		a.Handle("run", func(c *Ctx) error { _, _, err := c.Value("shop"); return err })
		if code := a.Run([]string{"run"}); code != commandspec.ExitAPIError || !strings.Contains(errOut.String(), `the fallback of the value \"shop\" needs that value`) || n.Load() != 0 {
			t.Errorf("%v: exit %d %s", uses, code, errOut.String())
		}
	}
}
