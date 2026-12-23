package commands

import (
	"context"
	"io"
	"reflect"
	"strings"

	"github.com/spf13/cobra"
)

// Every error the app's code gives comes in through appError: the
// functions it registers (Handle, Wrap, Hook, Format, Options.Send,
// Options.Value) are wrapped where they are registered, those of its own
// cobra commands when the app runs (soundCommands). So the rest of the
// package may ask any error for its text and its chain.

// appError is an error of the app's as the runner may use it. A nil pointer
// (map, slice...) of an error type is what Go code gives by mistake for no
// error (`var e *Error; return e`): no error, alone or joined with others.
// Deeper in a chain, where errors.As would find it and its methods panic,
// it is dropped, and the error keeps its text and the rest of its chain.
// An error whose text cannot be had is an internal one.
func appError(err error) error {
	out, _ := sound(err)
	return out
}

// sound is appError, and whether it gave another error than err.
func sound(err error) (out error, changed bool) {
	if err == nil {
		return nil, false
	}
	text, readable := errText(err)
	if isNil(err) {
		// A nil pointer is no error, whatever its Error says of itself. A nil
		// list or map with words of its own is a value the app means.
		pointer := reflect.ValueOf(err).Kind() == reflect.Pointer
		if t := strings.TrimSpace(text); pointer || !readable || t == "" || t == "<nil>" {
			return nil, true
		}
		return &soundError{text: text}, true
	}
	inner, joined, walked := unwrap(err)
	changed = !walked
	var kept []error
	var texts []string
	for _, e := range inner {
		s, other := sound(e)
		changed = changed || other
		if s != nil {
			kept, texts = append(kept, s), append(texts, s.Error())
		}
	}
	switch {
	case readable && !changed:
		return err, false
	case joined && changed && len(kept) == 0:
		return nil, true
	case joined && !readable && len(kept) > 0:
		text = strings.Join(texts, "\n") // as errors.Join writes them
	case !readable:
		return internal("the app's code gave an error that cannot be read (a nil error inside it?)"), true
	}
	return &soundError{text: text, inner: kept}, true
}

// soundError stands for an error of the app's with a nil one in its chain.
type soundError struct {
	text  string
	inner []error
}

func (e *soundError) Error() string   { return e.text }
func (e *soundError) Unwrap() []error { return e.inner }

// isNil reports whether an error is a nil value of its type.
func isNil(err error) bool {
	switch v := reflect.ValueOf(err); v.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan:
		return v.IsNil()
	default:
		return false
	}
}

// errText is an error's text; ok is false when asking for it panics.
func errText(err error) (text string, ok bool) {
	defer func() {
		if recover() != nil {
			text, ok = "", false
		}
	}()
	return err.Error(), true
}

// unwrap is the errors err wraps, and whether it is a join of them; ok is
// false when asking panics.
func unwrap(err error) (inner []error, joined, ok bool) {
	defer func() {
		if recover() != nil {
			inner, joined, ok = nil, false, false
		}
	}()
	switch e := err.(type) { //nolint:errorlint // the walk of the chain itself
	case interface{ Unwrap() error }:
		if one := e.Unwrap(); one != nil {
			inner = []error{one}
		}
	case interface{ Unwrap() []error }:
		inner, joined = e.Unwrap(), true
	}
	return inner, joined, true
}

// soundSender is the app's Send with its error sound.
func soundSender(f Sender) Sender {
	return func(ctx context.Context, cmd *cobra.Command, req Request) (*Response, error) {
		resp, err := f(ctx, cmd, req)
		return resp, appError(err)
	}
}

// soundValue is the app's Value with its error sound; nil stays nil.
func soundValue(f ValueFunc) ValueFunc {
	if f == nil {
		return nil
	}
	return func(ctx context.Context, cmd *cobra.Command, name string) (string, bool, error) {
		v, ok, err := f(ctx, cmd, name)
		return v, ok, appError(err)
	}
}

// soundHandler, soundWrapper, soundHook and soundRenderer are what the app
// registers with their errors sound; nil stays nil, which Check reports.
func soundHandler(f Handler) Handler {
	if f == nil {
		return nil
	}
	return func(c *Ctx) error { return appError(f(c)) }
}

func soundWrapper(f Wrapper) Wrapper {
	if f == nil {
		return nil
	}
	return func(c *Ctx, next func() (*Result, error)) (*Result, error) {
		r, err := f(c, next)
		return r, appError(err)
	}
}

func soundHook(f Hook) Hook {
	if f == nil {
		return nil
	}
	return func(c *HookCtx) error { return appError(f(c)) }
}

func soundRenderer(f Renderer) Renderer {
	if f == nil {
		return nil
	}
	return func(w io.Writer, data any) error { return appError(f(w, data)) }
}

// soundCommands makes the errors of every cobra command's own functions
// sound: a nil one from a pre-run or an argument check would stop the
// command, and cobra reads its chain.
func soundCommands(c *cobra.Command) {
	for _, sub := range c.Commands() {
		soundCommands(sub)
	}
	for _, f := range []*func(*cobra.Command, []string) error{&c.PersistentPreRunE, &c.PreRunE, &c.RunE, &c.PostRunE, &c.PersistentPostRunE} {
		if run := *f; run != nil {
			*f = func(cmd *cobra.Command, args []string) error { return appError(run(cmd, args)) }
		}
	}
	if check := c.Args; check != nil {
		c.Args = func(cmd *cobra.Command, args []string) error { return appError(check(cmd, args)) }
	}
}
