package commands

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
)

// Operation is one request of the generated code: V are its variables, R is its
// answer, the value of the root field.
type Operation[V, R any] operation

// operation is what an Operation holds, whatever its types.
type operation struct {
	// Command is the command's name, "widget get".
	Command string
	// Field is the root field, "" for a document whose answer is all of its
	// root fields. Kind is KindQuery or KindMutation.
	Field, Kind string
	Document    string
	// Selection is the part of Document --select replaces, without its outer
	// braces; "" for an answer without fields. SelectAt is the path below the
	// root field where it stands: "rows" for a page's items, "" for the root
	// field's own.
	Selection, SelectAt string
	// Nullable says that null means there is no such thing: exit 5.
	Nullable bool
	// NullAnswer says that the answer is a list or JSON of any shape that may be
	// null, which their Go types do not say.
	NullAnswer bool
	// Unprinted are the fields Document asks for only since the paging reads
	// them.
	Unprinted []string
	// Samples are made-up answers of a mutation, which tell a --jq that can fit
	// none before anything is sent.
	Samples []string
	// AnyJSON says that Samples lack a part that may be any JSON.
	AnyJSON bool
	// Secrets are the secret fields Document asks for.
	Secrets []SecretField
	// ShowSecrets prints them unmasked (but in a table): the command is made
	// to show them. Options.MaskSecrets still wins.
	ShowSecrets bool
	// Sensitive is given to the Sender as Request.Sensitive.
	Sensitive bool
}

// SecretField is one secret field of an answer.
type SecretField struct {
	// Path leads from the root field's value to the field, through lists,
	// by the names in the answer: "rows.value". "" is the whole answer.
	Path string
	// When is the Boolean field beside it that says whether it is secret; it
	// is one too where that is missing. "" is always.
	When string
}

// Do sends an operation for the app's Go. An answer that came with data and
// errors is the result and the exit-11 error. On a dry run it prints the
// request and returns ErrDryRun, which a handler returns as it is.
func Do[V, R any](c *Ctx, op *Operation[V, R], vars V) (out R, err error) {
	o := operation(*op)
	defer func() { err = c.changed(o.Kind, false, err) }()
	if c.wrapping != nil && !c.wrapping.Load() && (c.flags.sel.given || c.flags.showSecrets.given) {
		return out, usage("%s takes no --%s and no --%s: its wrapper sends a request of its own (a hook says so with Custom.OwnRequest)", c.app.nameOf(c.Cmd), FlagSelect, FlagShowSecrets)
	}
	sent, err := varsOf(c, o.Document, vars)
	if err != nil {
		return out, err
	}
	a, err := c.ask(&o, sent, false)
	if err != nil {
		return out, err
	}
	return read[R](a, &o)
}

// Lookup is Do for a value a command needs: a query, sent once a run for the
// same variables. An answer with an error beside its data is that error, by its
// own exit code: 11 would say that the command had run. On a dry run the request
// printed lists the lookup, and it returns ErrDryRun.
func Lookup[V, R any](c *Ctx, op *Operation[V, R], vars V) (out R, err error) {
	defer func() {
		if e := c.run.asError(err); e != nil && e.Exit != ExitNotFound {
			c.run.missed.Store(&err)
		}
	}()
	o := operation(*op)
	sent, err := varsOf(c, o.Document, vars)
	if err != nil {
		return out, err
	}
	a, err := c.lookup(&o, sent)
	if err != nil {
		return out, err
	}
	if a.partial != nil {
		return out, c.app.lookupFailed(a.partial, o.Command)
	}
	return read[R](a, &o)
}

// failedChange is why a mutation failed, or a query whose answer was to be
// printed. seen is whether the app asked what it is, with errors.As.
type failedChange struct {
	error
	query bool
	seen  atomic.Bool
}

// As gives the error itself.
func (f *failedChange) As(target any) bool {
	f.seen.Store(true)
	return errors.As(f.error, target)
}

// changed notes how an operation of the app's Go ended: a failure, unless it is a
// query's that prints nothing itself, or a success that makes up for one.
func (c *Ctx) changed(kind string, prints bool, err error) error {
	query := kind != KindMutation
	switch last := c.run.lastChange.Load(); {
	case err == nil && last != nil && (!query || last.query):
		c.run.lastChange.Store(nil)
	case err != nil && !errors.Is(err, ErrDryRun) && (prints || !query):
		f := &failedChange{error: err, query: query}
		c.run.lastChange.Store(f)
		return f
	}
	return err
}

func read[R any](a *answer, op *operation) (out R, err error) {
	if a.v == nil && a.mayBeNull {
		return out, orNil(a.partial)
	}
	out, err = readInto[R](a.v, op.Secrets, op.ShowSecrets)
	if a.partial != nil {
		return out, a.partial // it says more than a hole in the data
	}
	return out, err
}

// orNil is e as an error, which a nil *Error is not.
func orNil(e *Error) error {
	if e == nil {
		return nil
	}
	return e
}

// Run ends a generated command: it sends the operation and prints the answer.
// --select applies to it. An answer that came with errors prints, and is exit
// 11. On a dry run it prints the request and returns ErrDryRun.
func Run[V, R any](c *Ctx, _ *Output, op *Operation[V, R], vars V) (err error) {
	o := operation(*op)
	defer func() { err = c.changed(o.Kind, true, err) }()
	sent, err := varsOf(c, o.Document, vars)
	if err != nil {
		return err
	}
	return c.runOnce(&o, sent, reflect.TypeFor[R]())
}

func (c *Ctx) runOnce(op *operation, vars map[string]any, answer reflect.Type) error {
	a, err := c.ask(op, vars, true)
	if err != nil {
		return err
	}
	if err := c.fits(a, answer); err != nil {
		return err
	}
	for _, path := range op.Unprinted {
		at, name, _ := cutLast(path)
		if o, is := output.At(a.v, at).(*output.Object); is {
			o.Keys = slices.DeleteFunc(o.Keys, func(k string) bool { return k == name })
			delete(o.Values, name)
		}
	}
	if err := c.printAnswer(a.v, a.secrets, op.ShowSecrets); err != nil {
		return err
	}
	return orNil(a.partial)
}

// Fits refuses a --jq that fits no answer of a mutation, before it is sent: its
// result would be lost once the change ran, and one that reads a field no answer
// has. --select asks for another answer, of which only the names are known.
func Fits[V, R any](c *Ctx, op *Operation[V, R]) (err error) {
	defer func() {
		if err != nil {
			err = c.changed(op.Kind, true, err)
		}
	}()
	if !c.flags.jq.given || len(op.Samples) == 0 {
		return nil
	}
	sample, _ := output.Decode([]byte(op.Samples[0]))
	names, _ := jqx.Run(c.run.ctx, "[..|objects|keys[]]|unique[]", output.Plain(sample))
	if c.flags.sel.given {
		var own []any
		for _, m := range selectedName.FindAllStringSubmatch(c.flags.sel.text, -1) {
			if own = append(own, m[1]); m[2] == "" && !slices.Contains(names, any(m[1])) {
				return nil // a field of another answer, which may be any JSON
			}
		}
		names = own
	}
	if name := jqx.Misspelt(c.flags.jq.text, names); name != "" && len(names) > 0 && !op.AnyJSON && op.SelectAt == "" {
		return usage("--%s: there is no field %s; there are %s", c.flags.jq.name, name, strings.Trim(strings.ReplaceAll(fmt.Sprint(names), " ", ", "), "[]"))
	}
	if c.flags.sel.given {
		return nil
	}
	ctx, stop := context.WithTimeout(c.run.ctx, time.Second) // it may never end
	defer stop()
	for _, text := range op.Samples {
		v, _ := output.Decode([]byte(text))
		if err = jqx.Misfit(ctx, c.flags.jq.text, output.Plain(c.masked(v, op.Secrets, op.ShowSecrets, c.format())), strings.Contains(text, ":null")); err == nil {
			return nil
		}
	}
	return usage("--%s fits no answer of this command: %v", c.flags.jq.name, err)
}

// selectedName finds the names in a selection; one with a colon behind it is an alias.
var selectedName = regexp.MustCompile(`([A-Za-z_]\w*)(\s*:)?`)

// fits refuses an answer with a hole where the schema allows none. One that
// came with errors says itself what it lacks, and --select has no type.
func (c *Ctx) fits(a *answer, t reflect.Type) error {
	switch {
	case a.partial != nil, a.v == nil && a.mayBeNull:
		return nil
	case c.flags.sel.given && a.v == nil && t.Kind() != reflect.Pointer:
		return wrongAnswer("data is null, and must not be")
	case c.flags.sel.given:
		return nil
	}
	if why := misfitAnswer(a.v, t); why != "" {
		return wrongAnswer(why)
	}
	return nil
}

// Print writes a value of the app's own in the chosen format, after --jq. A
// Secret in it is the mask; print Ctx.Show of one where the command may show
// it.
func Print[T any](c *Ctx, v T) error {
	if err := c.ready(); err != nil {
		return err
	}
	tree, err := encode(reflect.ValueOf(v), func(Secret) any { return c.Mask() })
	if err != nil {
		return err
	}
	return c.show(tree, c.format(), "")
}

// printAnswer writes an answer in the chosen format, its secret fields masked
// unless the command, or the person, shows them.
func (c *Ctx) printAnswer(v any, fields []SecretField, show bool) error {
	f := c.format()
	rows := ""
	if out := c.flags.out; out != nil {
		rows = out.spec.Rows
	}
	return c.show(c.masked(v, fields, show, f), f, rows)
}

// rowAs reads what a table's column or a Go format of the app gets.
func rowAs[Row any](v any) (Row, error) {
	return readInto[Row](output.Ordered(v), nil, false)
}
