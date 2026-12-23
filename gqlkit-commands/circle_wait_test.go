package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// waitLimit is how long a run of these tests may take: a longer one waits
// for ever.
const waitLimit = 10 * time.Second

// circleApp is parallelList's app with the values v0, v1..., which "run"
// uses; edit changes the list and the options.
func circleApp(t *testing.T, list []byte, values int, edit func(l *commandspec.List, o *Options)) (a *App, errOut *bytes.Buffer) {
	t.Helper()
	l := decodeList(t, list)
	for i := range values {
		l.Values[fmt.Sprint("v", i)] = &commandspec.Value{}
	}
	errOut = &bytes.Buffer{}
	var n atomic.Int32
	o := Options{Send: parallelSend(&n, &n), Stdin: strings.NewReader(""), Stdout: io.Discard, Stderr: errOut}
	edit(l, &o)
	a = MustMount(appRoot(), l, o)
	registerParallel(a)
	return a, errOut
}

// endsInTime runs the app and fails when it does not end.
func endsInTime(t *testing.T, at string, a *App, args ...string) (code int, ok bool) {
	t.Helper()
	done := make(chan int, 1)
	go func() { done <- a.Run(args) }()
	select {
	case code = <-done:
		return code, true
	case <-time.After(waitLimit):
		t.Errorf("%s: the run waits for ever", at)
		return 0, false
	}
}

// together calls use from n goroutines and joins what they give.
func together(n int, use func(n int) error) error {
	var all sync.WaitGroup
	failed := make([]error, n)
	for i := range n {
		all.Go(func() { failed[i] = use(i) })
	}
	all.Wait()
	return errors.Join(failed...)
}

// A circle the list cannot show (Options.Value that asks for another
// value, a fallback on the way, a hook of the lookup) ends in one internal
// line naming it, from one goroutine or many, whichever value each starts
// with; it recursed until the stack was full, or waited for itself.
func TestCircleAtRunTimeEnds(t *testing.T) {
	t.Parallel()
	list := parallelList(t)
	for size := 1; size <= 4; size++ {
		for _, way := range []string{"Value", "RequireValue", "fallback", "hook", "Call"} {
			for _, goroutines := range []int{1, 2, 16} {
				at := fmt.Sprintf("%s, circle of %d, %d goroutines", way, size, goroutines)
				var ctx *Ctx
				next := func(name string) string {
					var i int
					_, _ = fmt.Sscanf(name, "v%d", &i)
					return fmt.Sprint("v", (i+1)%size)
				}
				a, errOut := circleApp(t, list, size, func(l *commandspec.List, o *Options) {
					if way == "fallback" || way == "hook" {
						// v0 is looked up; the rest comes from the app.
						doc := "query { settings { shop team } }"
						if way == "fallback" && size > 1 {
							doc = "query($v1: ID!) { settings(by: $v1) { shop team } }"
						}
						l.Values["v0"].Fallback = &commandspec.Fallback{Query: doc, Pick: ".settings.shop"}
					}
					if way == "Call" {
						for _, arg := range l.Command("key").Args {
							if arg.Name == "shop" {
								arg.Source = &commandspec.ArgSource{Value: "v0"}
							}
						}
					}
					o.Value = func(_ context.Context, _ *cobra.Command, name string) (string, bool, error) {
						if !strings.HasPrefix(name, "v") || name == "v0" && (way == "fallback" || way == "hook") {
							return "", false, nil
						}
						ask := ctx.Value
						if way == "RequireValue" {
							ask = func(name string) (string, string, error) { v, err := ctx.RequireValue(name); return v, "", err }
						}
						v, _, err := ask(next(name))
						return v, true, err
					}
				})
				if way == "fallback" && size == 1 {
					continue // the list shows that one
				}
				if way == "hook" {
					a.Hook("look", func(h *HookCtx) error {
						if h.Phase == PhaseAfter {
							return nil
						}
						_, _, err := ctx.Value(next("v0"))
						return err
					})
				}
				a.Handle("run", func(c *Ctx) error {
					ctx = c
					return together(goroutines, func(n int) error {
						if way == "Call" {
							_, err := c.Call("key", map[string]any{"id": "k"})
							return err
						}
						_, _, err := c.Value(fmt.Sprint("v", n%size))
						if err == nil {
							return errors.New("a value came out of the circle")
						}
						return err
					})
				})
				code, ok := endsInTime(t, at, a, "run")
				if !ok {
					return
				}
				if e := (result{stderr: errOut.String()}).errLine(t); code != commandspec.ExitAPIError || e.Code != commandspec.CodeInternal || !strings.Contains(e.Message, "needs itself") || !strings.Contains(e.Message, "v0") {
					t.Errorf("%s: exit %d %s", at, code, errOut.String())
				}
			}
		}
	}
}

// Two values that each offer a place for the other (nullable variables) are
// no circle: either one given leads to the other, and with neither, both
// lookups are sent, from any number of goroutines.
func TestValuesThatMayUseEachOther(t *testing.T) {
	t.Parallel()
	list := parallelList(t)
	for _, given := range []string{"", "v0", "v1"} {
		a, errOut := circleApp(t, list, 2, func(l *commandspec.List, o *Options) {
			for i, name := range []string{"v0", "v1"} {
				other := fmt.Sprint("v", 1-i)
				l.Values[name].Fallback = &commandspec.Fallback{Query: "query($" + other + ": ID, $" + name + ": ID) { settings(by: $" + other + ", own: $" + name + ") { shop team } }", Pick: ".settings.shop"}
			}
			o.Value = func(_ context.Context, _ *cobra.Command, name string) (string, bool, error) {
				return "s1", name == given, nil
			}
		})
		a.Handle("run", func(c *Ctx) error {
			return together(16, func(n int) error {
				v, err := c.RequireValue(fmt.Sprint("v", n%2))
				return cmpErr(err, notNil("value "+v, v == "s1"))
			})
		})
		if code, ok := endsInTime(t, "given "+given, a, "run"); ok && code != 0 {
			t.Errorf("given %q: exit %d %s", given, code, errOut.String())
		}
	}
}

// A wait no one can see through (Options.Value waits for a goroutine of its
// own that asks for the same value) ends with the run: Ctrl-C.
func TestCancelledRunEndsAWait(t *testing.T) {
	t.Parallel()
	var ctx *Ctx
	asked := make(chan struct{}, 1)
	a, errOut := circleApp(t, parallelList(t), 1, func(_ *commandspec.List, o *Options) {
		o.Value = func(context.Context, *cobra.Command, string) (string, bool, error) {
			got := make(chan error, 1)
			go func() {
				asked <- struct{}{}
				_, _, err := ctx.Value("v0")
				got <- err
			}()
			return "", false, <-got
		}
	})
	a.Handle("run", func(c *Ctx) error {
		ctx = c
		run, cancel := context.WithCancel(c.inv.ctx)
		c.inv.ctx = run
		go func() { <-asked; time.Sleep(20 * time.Millisecond); cancel() }()
		_, _, err := c.Value("v0")
		return err
	})
	if code, ok := endsInTime(t, "cancelled", a, "run"); ok && code != commandspec.ExitInterrupted {
		t.Errorf("exit %d %s", code, errOut.String())
	}
}

// A Go format or a column's Func that prints with c.Print, inside the print
// that calls it, is the app's mistake, said in one internal line whether or
// not it passes the error on; it waited for itself.
func TestPrintInsideAPrintEnds(t *testing.T) {
	t.Parallel()
	list := parallelList(t)
	for _, way := range []string{"renderer", "renderer drops the error", "column"} {
		for _, goroutines := range []int{1, 8} {
			at := fmt.Sprintf("%s, %d goroutines", way, goroutines)
			var ctx *Ctx
			a, errOut := circleApp(t, list, 0, func(l *commandspec.List, _ *Options) {
				l.Command("run").Output = &commandspec.CommandOutput{Columns: []commandspec.Column{{Title: "ID", Func: func(map[string]any) string {
					_ = ctx.Print("inside")
					return "x"
				}}}}
			})
			a.Format("pair", func(_ io.Writer, _ any) error {
				err := ctx.Print(&Result{Raw: json.RawMessage(`{"id":"inside"}`)})
				if way == "renderer" {
					return err
				}
				return nil
			})
			a.Handle("run", func(c *Ctx) error {
				ctx = c
				return together(goroutines, func(int) error { return c.Print(map[string]any{"id": "k"}) })
			})
			format := "pair"
			if way == "column" {
				format = "table"
			}
			code, ok := endsInTime(t, at, a, "run", "-o", format)
			if !ok {
				return
			}
			if e := (result{stderr: errOut.String()}).errLine(t); code != commandspec.ExitAPIError || e.Code != commandspec.CodeInternal || !strings.Contains(e.Message, "c.Print") {
				t.Errorf("%s: exit %d %s", at, code, errOut.String())
			}
		}
	}
}
