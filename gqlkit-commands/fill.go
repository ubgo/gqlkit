package commands

import (
	"errors"
	"reflect"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// ErrNotSet is what a Code function returns when it has no value. An optional
// argument is then not sent; a required one is exit 2 with the error's text,
// so wrap it: fmt.Errorf("pass --workspace: %w", commands.ErrNotSet). An empty
// text without an error means the same.
var ErrNotSet = errors.New("not set")

// lookupMark starts the text that stands on a dry run for a value a lookup
// would find.
const lookupMark = "$lookup:"

// Fill is the app's value for a required argument, which stands at path in the
// request. On a dry run a value that needs a lookup is the zero value, and the
// request printed has "$lookup:<path>" there.
//
// A value is held to checks as a typed one is: an enum's values, a hook's
// choices, the form of a time.
func Fill[T any](c *Ctx, path string, f func(*Ctx) (T, error), checks ...Check) (T, error) {
	v, err := FillOptional(c, path, func(c *Ctx) (T, error) {
		v, err := given(c, f)
		if err == nil && isBlank(v) {
			err = ErrNotSet
		}
		if errors.Is(err, ErrNotSet) {
			return v, notSet(path, err)
		}
		return v, err
	}, checks...)
	if v == nil {
		return *new(T), err
	}
	return *v, err
}

// FillOptional is Fill for an argument that may be left out: nil when the app
// has no value, which a nil list or nil JSON is too.
func FillOptional[T any](c *Ctx, path string, f func(*Ctx) (T, error), checks ...Check) (*T, error) {
	v, err := given(c, f)
	switch {
	case errors.Is(err, ErrDryRun):
		if !c.DryRun() {
			return nil, internal("%s: the app says it is a dry run, and it is not", path)
		}
		c.run.planning.Lock()
		defer c.run.planning.Unlock()
		c.run.awaited = append(c.run.awaited, path)
		return new(T), nil // there, so that its object is, as in the run
	case noValue(v, err):
		return nil, nil
	case err != nil:
		return nil, err
	}
	for _, check := range checks {
		x, err := encode(reflect.ValueOf(v), Secret.sent)
		if err == nil {
			x, err = check.value(output.Plain(x), "the value the app gives for "+path)
		}
		if err == nil {
			v, err = decode[T](x, path)
		}
		if err != nil {
			return nil, err
		}
	}
	return &v, nil
}

// given is what a function of the app gives. Where a lookup of its own failed,
// "no value" is that error: a list would lose its scope without a word. That
// the lookup found nothing is an answer.
func given[T any](c *Ctx, f func(*Ctx) (T, error)) (T, error) {
	c.run.missed.Store(nil)
	v, err := f(c)
	if failed := c.run.missed.Load(); failed != nil && noValue(v, err) {
		err = *failed
	}
	return v, err
}

func noValue[T any](v T, err error) bool {
	return errors.Is(err, ErrNotSet) || err == nil && (isBlank(v) || reflect.TypeFor[T]().Kind() == reflect.Slice && reflect.ValueOf(v).IsNil())
}

func isBlank[T any](v T) bool {
	r := reflect.ValueOf(v)
	return r.Kind() == reflect.String && strings.TrimSpace(r.String()) == ""
}

func notSet(name string, err error) error {
	if err == ErrNotSet { //nolint:errorlint // a wrapped one says more
		return usage("%s is not set", name)
	}
	return usage("%v", err)
}

// FillWord is what a function of the app gives for a word of a question.
func FillWord[T any](c *Ctx, name string, f func(*Ctx) (T, error)) (string, error) {
	path := "the question's " + name // no path of a variable has a space
	v, err := Fill(c, path, f)
	if err != nil {
		return "", err
	}
	return strings.Replace(Word(c, path, v), path, name, 1), nil
}

// When is whether the app wants its question asked. args hold the schema's
// defaults of what was left out. On a dry run whose request waits for a lookup
// the app is not asked: the answer is yes, and the request printed says
// "confirmUnsure".
func When[A any](c *Ctx, args A, asks func(A) bool) bool {
	if c.DryRun() {
		c.run.planning.Lock()
		defer c.run.planning.Unlock()
		if len(c.run.awaited) > 0 {
			c.run.unsure = true
			return true
		}
	}
	return asks(args)
}

// showAwaited puts "$lookup:<path>" in the variables of a dry run for what a
// lookup would give, where the document has that variable.
func (r *run) showAwaited(document string, vars map[string]any) map[string]any {
	doc, err := parser.ParseQuery(&ast.Source{Input: document})
	if err != nil || len(doc.Operations) == 0 {
		return vars
	}
	r.planning.Lock()
	defer r.planning.Unlock()
	for _, path := range slices.Compact(slices.Sorted(slices.Values(r.awaited))) {
		name, _, _ := strings.Cut(path, ".")
		if doc.Operations[0].VariableDefinitions.ForName(name) != nil {
			vars = withAt(vars, path, lookupMark+path)
		}
	}
	return vars
}

// varsOf are the variables of a request as decoded JSON: with real values to be
// sent, or for a dry run as encoding/json writes them, which hides a Secret.
func varsOf[V any](c *Ctx, document string, vars V) (map[string]any, error) {
	o, err := body(vars)
	if err != nil {
		return nil, err
	}
	if !c.DryRun() {
		plain, _ := output.Plain(o).(map[string]any)
		return plain, nil
	}
	v, err := plainOf(vars)
	plain, ok := v.(map[string]any)
	if err != nil || !ok {
		return nil, internal("the variables are no JSON object")
	}
	return c.run.showAwaited(document, plain), nil
}
