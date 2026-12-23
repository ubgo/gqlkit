package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// caseError is an app's error type of the usual kind: a nil one panics in
// Error and in Unwrap.
type caseError struct {
	text string
	err  error
}

func (e *caseError) Error() string { return e.text }
func (e *caseError) Unwrap() error { return e.err }

// listError is a validation library's kind: nil is "no mistakes".
type listError []string

func (e listError) Error() string { return strings.Join(e, "; ") }

// wordyError is an error type whose nil pointer has words, as a careful
// Error method gives them.
type wordyError struct{ text string }

func (e *wordyError) Error() string {
	if e == nil {
		return "no error"
	}
	return e.text
}

// brokenError has no text to give though it is not nil.
type brokenError struct{ inner *caseError }

func (e brokenError) Error() string { return e.inner.text }

// The errors app code gives by mistake.
var (
	nilOurs  = func() error { var e *Error; return e }
	nilExec  = func() error { var e *exec.ExitError; return e }
	nilApp   = func() error { var e *caseError; return e }
	nilList  = func() error { var e listError; return e }
	nilNet   = func() error { var e *net.OpError; return e }
	nilWordy = func() error { var e *wordyError; return e }
	realGone = func() error { return Exit(commandspec.ExitNotFound, "gone", "the case is gone") }
)

// asNil are errors that mean no error at all.
var asNil = map[string]func() error{
	"nil *commands.Error": nilOurs,
	"nil *exec.ExitError": nilExec,
	"nil *app.Error":      nilApp,
	"nil list":            nilList,
	"nil *net.OpError":    nilNet,
	"nil *app.Wordy":      nilWordy,
	"join of nil ones":    func() error { return errors.Join(nilOurs(), nilApp(), nilWordy()) },
}

// asReal are errors with a real one inside, which decides.
var asReal = map[string]func() error{
	"the error":               realGone,
	"nil ones joined with it": func() error { return errors.Join(nilOurs(), nilApp(), realGone()) },
	"it joined with nil ones": func() error { return errors.Join(realGone(), nilExec(), nilWordy()) },
	"wrapped join":            func() error { return fmt.Errorf("case: %w", errors.Join(nilApp(), realGone())) },
}

// asLine are errors that end the run in one clean line.
var asLine = map[string]func() error{
	"wrapped nil *commands.Error": func() error { return fmt.Errorf("saving: %w", nilOurs()) },
	"wrapped nil *app.Error":      func() error { return fmt.Errorf("saving: %w", nilApp()) },
	"nil one in a *url.Error":     func() error { return &url.Error{Op: "Get", URL: "https://api.example.com", Err: nilOurs()} },
	"nil one in an app error":     func() error { return &caseError{text: "saving", err: nilApp()} },
	"no text":                     func() error { return brokenError{} },
}

// nilPlace is one place the runner takes an error of the app's from.
type nilPlace struct {
	args []string
	// set edits the list and what env registers (setup, value).
	set func(e *env, l *commandspec.List, give func() error)
	// sender replaces the Send that answers a key.
	sender func(give func() error) Sender
	root   func(root *cobra.Command, give func() error)
	// stdout: the app's writer gives the error once it wrote.
	stdout bool
}

// givingWriter writes, and gives an app's error with it.
type givingWriter struct {
	io.Writer
	give func() error
}

func (w givingWriter) Write(p []byte) (int, error) {
	n, _ := w.Writer.Write(p)
	return n, w.give()
}

// run runs the place with an app whose code gives that error; a panic that
// leaves App.Run is the result's code -2.
func (p nilPlace) run(t *testing.T, list []byte, give func() error) (r result) {
	t.Helper()
	l, root, e := decodeList(t, list), appRoot(), &env{}
	if p.set != nil {
		p.set(e, l, give)
	}
	if p.root != nil {
		p.root(root, give)
	}
	var out, errOut bytes.Buffer
	opts := Options{Value: e.value, Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut, Send: func(context.Context, *cobra.Command, Request) (*Response, error) {
		return &Response{Data: []byte(`{"key":{"id":"k"}}`)}, nil
	}}
	if p.sender != nil {
		opts.Send = p.sender(give)
	}
	if p.stdout {
		opts.Stdout = givingWriter{&out, give}
	}
	a := MustMount(root, l, opts)
	if e.setup != nil {
		e.setup(a)
	}
	defer func() {
		if x := recover(); x != nil {
			r = result{code: -2, stderr: fmt.Sprint(x)}
		}
	}()
	code := a.Run(p.args)
	return result{code: code, stdout: out.String(), stderr: errOut.String()}
}

// declared is the place in an app whose list declares "run", which every app
// then registers.
func (p nilPlace) declared() nilPlace {
	set := p.set
	p.set = func(e *env, l *commandspec.List, give func() error) {
		if set != nil {
			set(e, l, give)
		}
		next := e.setup
		e.setup = func(a *App) {
			a.Handle("run", func(*Ctx) error { return nil })
			if next != nil {
				next(a)
			}
		}
	}
	return p
}

func nilPlaces() map[string]nilPlace {
	key := []string{"key", "--id", "k"}
	custom := func(mode string) *commandspec.CustomSpec { return &commandspec.CustomSpec{Mode: mode} }
	setup := func(f func(a *App, give func() error)) func(*env, *commandspec.List, func() error) {
		return func(e *env, _ *commandspec.List, give func() error) { e.setup = func(a *App) { f(a, give) } }
	}
	mode := func(name, m string, next func(*env, *commandspec.List, func() error)) func(*env, *commandspec.List, func() error) {
		return func(e *env, l *commandspec.List, give func() error) {
			l.Command(name).Custom = custom(m)
			next(e, l, give)
		}
	}
	hooked := func(after bool) func(*env, *commandspec.List, func() error) {
		return func(e *env, l *commandspec.List, give func() error) {
			refs := []commandspec.HookRef{{Hook: "h", Commands: []string{"*"}}}
			if after {
				l.Hooks.After = refs
			} else {
				l.Hooks.Before = refs
			}
			e.setup = func(a *App) { a.Hook("h", func(*HookCtx) error { return give() }) }
		}
	}
	app := func(set func(c *cobra.Command, give func(*cobra.Command, []string) error)) func(*cobra.Command, func() error) {
		return func(root *cobra.Command, give func() error) {
			c := &cobra.Command{Use: "own", RunE: func(c *cobra.Command, _ []string) error {
				_, _ = fmt.Fprintln(c.OutOrStdout(), "ran")
				return nil
			}}
			set(c, func(*cobra.Command, []string) error { return give() })
			root.AddCommand(c)
		}
	}
	return map[string]nilPlace{
		"handler":         {args: []string{"run"}, set: mode("run", commandspec.ModeAdd, setup(func(a *App, give func() error) { a.Handle("run", func(*Ctx) error { return give() }) }))},
		"replace handler": {args: key, set: mode("key", commandspec.ModeReplace, setup(func(a *App, give func() error) { a.Handle("key", func(*Ctx) error { return give() }) }))},
		"wrapper": {args: key, set: mode("key", commandspec.ModeWrap, setup(func(a *App, give func() error) {
			a.Wrap("key", func(_ *Ctx, next func() (*Result, error)) (*Result, error) {
				r, _ := next()
				return r, give()
			})
		}))},
		"PassExit":    {args: []string{"run"}, set: mode("run", commandspec.ModeAdd, setup(func(a *App, give func() error) { a.Handle("run", func(*Ctx) error { return PassExit(give()) }) }))},
		"before hook": {args: key, set: hooked(false)},
		"after hook":  {args: key, set: hooked(true)},
		"renderer": {args: append([]string{"-o", "g"}, key...), set: func(e *env, l *commandspec.List, give func() error) {
			l.Output.Formats = map[string]*commandspec.Format{"g": {Name: "g", Kind: commandspec.FormatGo}}
			e.setup = func(a *App) {
				a.Format("g", func(w io.Writer, _ any) error {
					_, _ = io.WriteString(w, "drawn\n")
					return give()
				})
			}
		}},
		"Send with an answer": {args: key, sender: func(give func() error) Sender {
			return func(context.Context, *cobra.Command, Request) (*Response, error) {
				return &Response{Data: []byte(`{"key":{"id":"k"}}`)}, give()
			}
		}},
		"Send without one": {args: key, sender: func(give func() error) Sender {
			return func(context.Context, *cobra.Command, Request) (*Response, error) { return nil, give() }
		}},
		"HTTPSender's prepare": {args: key, sender: func(give func() error) Sender {
			client := &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"data":{"key":{"id":"k"}}}`))}, nil
			})}
			return HTTPSenderWith(client, "https://api.example.com/graphql", func(*http.Request) error { return give() })
		}},
		"Value": {args: []string{"run"}, set: func(e *env, l *commandspec.List, give func() error) {
			l.Values = map[string]*commandspec.Value{"shop": {Default: commandspec.Ptr("d")}}
			e.setup = func(a *App) {
				a.Handle("run", func(c *Ctx) error {
					v, _, err := c.Value("shop")
					if err == nil {
						_, err = io.WriteString(c.Stdout, v)
					}
					return err
				})
			}
			e.value = func(context.Context, *cobra.Command, string) (string, bool, error) { return "v", true, give() }
		}},
		"Options.Stdout":     {args: key, stdout: true},
		"RunE":               {args: []string{"own"}, root: app(func(c *cobra.Command, f func(*cobra.Command, []string) error) { c.RunE = f })},
		"PreRunE":            {args: []string{"own"}, root: app(func(c *cobra.Command, f func(*cobra.Command, []string) error) { c.PreRunE = f })},
		"PersistentPreRunE":  {args: []string{"own"}, root: app(func(c *cobra.Command, f func(*cobra.Command, []string) error) { c.PersistentPreRunE = f })},
		"PostRunE":           {args: []string{"own"}, root: app(func(c *cobra.Command, f func(*cobra.Command, []string) error) { c.PostRunE = f })},
		"PersistentPostRunE": {args: []string{"own"}, root: app(func(c *cobra.Command, f func(*cobra.Command, []string) error) { c.PersistentPostRunE = f })},
		"Args":               {args: []string{"own"}, root: app(func(c *cobra.Command, f func(*cobra.Command, []string) error) { c.Args = f })},
	}
}

// H22: a handler that returned a nil *commands.Error as its error made
// App.Run itself panic. A nil pointer of any error type, from every place
// the runner takes an error of the app's, is no error, alone or joined
// with a real one, which then decides; wrapped, or with no text to give,
// it is one clean line.
func TestTypedNilErrorOfTheApp(t *testing.T) {
	t.Parallel()
	list := genListWith(t, resultSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Add(runCommand(nil))
		return nil
	}))
	for at, p := range nilPlaces() {
		p = p.declared()
		none, gone := p.run(t, list, func() error { return nil }), p.run(t, list, realGone)
		if at != "Send without one" && none.code != 0 || gone.code == 0 {
			t.Errorf("%s: exits %d %q without an error, %d with one", at, none.code, none.stderr, gone.code)
		}
		for name, give := range asNil {
			if r := p.run(t, list, give); r != none {
				t.Errorf("%s, %s: %+v, want what no error gives: %+v", at, name, r, none)
			}
		}
		for name, give := range asReal {
			if r := p.run(t, list, give); r != gone {
				t.Errorf("%s, %s: %+v, want what the error alone gives: %+v", at, name, r, gone)
			}
		}
		for name, give := range asLine {
			r := p.run(t, list, give)
			var line Error
			if r.code <= 0 || json.Unmarshal([]byte(r.stderr), &line) != nil || line.Message == "" || line.Exit != r.code {
				t.Errorf("%s, %s: exit %d, stderr %q, want one error line", at, name, r.code, r.stderr)
			}
		}
	}
}

// H22: a nil handler, wrapper, hook or renderer passed App.Check and
// panicked when its command ran. Check names it, and so does the one line
// of every run, before anything is sent.
func TestNilRegistrationFailsCheck(t *testing.T) {
	t.Parallel()
	list := genList(t, shopSDL, custom...)
	nils := map[string]func(a *App){
		"[add var rotate]":     func(a *App) { a.Handle("var rotate", nil) },
		"[replace order show]": func(a *App) { a.Handle("order show", nil) },
		"[wrap var list]":      func(a *App) { a.Wrap("var list", nil) },
		"[hook stamp]":         func(a *App) { a.Hook("stamp", nil, NeedsSecrets) },
		"[format count]":       func(a *App) { a.Format("count", nil) },
		"[format count hook stamp wrap var list]": func(a *App) {
			a.Wrap("var list", nil)
			a.Hook("stamp", nil)
			a.Format("count", nil)
		},
	}
	for want, set := range nils {
		want = "registered as nil: " + want
		e := newEnv(t, list)
		e.appValues = map[string]string{"workspaceId": "ws_7", "project": "shop-api"}
		var check error
		e.setup = func(a *App) { register(a); set(a); check = a.Check() }
		for _, args := range [][]string{{"order", "get", "1"}, {"var", "list"}, {"describe"}, {"login"}, {}} {
			r := e.run("", args...)
			if check == nil || !strings.Contains(check.Error(), want) {
				t.Errorf("Check gives %v, want %q", check, want)
			}
			if el := r.errLine(t); r.code != commandspec.ExitAPIError || el.Code != commandspec.CodeInternal || !strings.Contains(el.Message, want) || r.stdout != "" || e.sent != 0 {
				t.Errorf("%v: exit %d %q, sent %d, want one internal line with %q", args, r.code, r.stderr, e.sent, want)
			}
		}
	}
}
