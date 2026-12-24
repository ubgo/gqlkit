package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Where a value came from (Ctx.Value and describe).
const (
	ValueFromFlag     = "flag"
	ValueFromApp      = "app"
	ValueFromDefault  = "default"
	ValueFromFallback = "fallback"
)

// dryLookup is one lookup a dry run lists instead of sending: a value's
// fallback, a lookup the app made with Query for a value, or a resolver.
// Exactly one of Fallback, Value and Resolve names it.
type dryLookup struct {
	Document  string         `json:"document"`
	Fallback  string         `json:"fallback,omitempty"`
	Resolve   string         `json:"resolve,omitempty"`
	Value     string         `json:"value,omitempty"`
	Variables map[string]any `json:"variables,omitempty"`
}

// pendingPrefix starts the stand-in a dry run sends for a value or an
// argument a real run looks up: "$fallback:<value>", "$lookup:<value>",
// "$resolved:<resolver>".
const pendingPrefix = "$"

// standIn is a dry run's stand-in for what a real run looks up, recorded
// so the input stage does not read it as the argument's kind (isPending).
func (inv *invocation) standIn(what string) string {
	s := pendingPrefix + what
	keep(inv.cache, inv.cache.standIns, s, true)
	return s
}

// isPending reports whether v is a stand-in this dry run made, or stands
// for a value still to be asked for (withAwaited).
func (inv *invocation) isPending(v any) bool {
	if _, waits := v.(awaited); waits {
		return true
	}
	s, ok := v.(string)
	if !ok || !strings.HasPrefix(s, pendingPrefix) {
		return false
	}
	_, made := kept(inv.cache, inv.cache.standIns, s)
	return made
}

// resolvedValue is a value with its source; set is false when missing.
type resolvedValue struct {
	v string
	// words are the texts of a flag given several times (a value that fills
	// a list), which v holds joined with commas.
	words  []string
	source string
	set    bool
	// read says that what a flag's text names, a file or stdin, is read:
	// v and words are what it holds (admitTypedValues).
	read bool
	// pending marks a dry run's stand-in ("$fallback") for a value a real run
	// looks up. It is printed as it is, never read as the argument's kind.
	pending bool
	// label names the argument the value was given for (valueScope.given).
	label specText
}

// value resolves a named value: its flag, the app's Value, its default,
// its fallback query. A missing value is exit 2
// naming what a person can give it with (lacksValue).
func (sc *valueScope) value(name string) (resolvedValue, error) {
	rv, tried, err := sc.findValue(name, true)
	if err != nil || rv.set {
		return rv, err
	}
	if g, ok := sc.given[name]; ok {
		return rv, usage("%s is not set: %s, which it fills, is given as null", specText(name), g.label)
	}
	return rv, sc.lacksValue(name, tried)
}

// findValue is value without the not-set error: rv.set is false when no
// source gave the value, and tried names those a person can use. The fallback
// lookup runs only withFallback. An error is a real failure (the app's
// Value failed, the lookup failed).
func (sc *valueScope) findValue(name string, withFallback bool) (rv resolvedValue, tried []specText, err error) {
	_, given := sc.given[name]
	if rv, ok := sc.known(name); given || ok && (rv.set || !withFallback) {
		return rv, nil, nil
	}
	v := sc.list.Values[name]
	if v == nil {
		return resolvedValue{}, nil, internal(`the list has no value "%s"`, codeName(name))
	}
	if withFallback {
		done, waitErr := sc.busy.share(sc.ctx, waitKey{waitValue, name, sc.with(name)})
		if waitErr != nil {
			return resolvedValue{}, nil, waitErr
		}
		defer func() { done(err) }()
		if rv, ok := sc.known(name); ok && rv.set {
			return rv, nil, nil // another goroutine found it meanwhile
		}
	}
	if sc.valueFlag(name) != "" {
		tried = append(tried, "--"+specText(sc.valueFlag(name)))
		if rv, err := sc.valueOfFlag(v); err != nil || rv.set {
			if err == nil {
				sc.cache.keepValue(name, rv)
			}
			return rv, tried, err
		}
	}
	if sc.app.opts.Value != nil {
		tried = append(tried, "the app's settings")
		if done, _ := kept(sc.cache, sc.cache.asked, name); !done {
			if rv, err := sc.appValue(name); err != nil || rv.set {
				return rv, tried, err
			}
			keep(sc.cache, sc.cache.asked, name, true)
		}
	}
	if v.Default != nil {
		rv := resolvedValue{v: *v.Default, source: ValueFromDefault, set: true}
		sc.cache.keepValue(name, rv)
		return rv, tried, nil
	}
	if v.Fallback != nil && withFallback {
		if rv, err := sc.fallbackValue(name, v.Fallback); err != nil || rv.set {
			return rv, tried, err
		}
	}
	sc.cache.keepValue(name, resolvedValue{})
	return resolvedValue{}, tried, nil
}

// fallbackValue looks a value up with its Fallback and keeps what it finds;
// set is false when the lookup answered nothing. A dry run lists the lookup
// and gives a stand-in.
func (sc *valueScope) fallbackValue(name string, f *commandspec.Fallback) (resolvedValue, error) {
	if err := checkLookupDocument("the Fallback of the value", name, f.Query); err != nil {
		return resolvedValue{}, err
	}
	vars, picks, err := sc.fallbackInput(name, f)
	if err != nil {
		return resolvedValue{}, err
	}
	if sc.g.dryRun {
		if err := sc.listLookup(dryLookup{Fallback: name}, f.Query, vars); err != nil {
			return resolvedValue{}, err
		}
		rv := resolvedValue{v: sc.standIn("fallback:" + name), source: ValueFromFallback, set: true, pending: true}
		sc.cache.keepValue(name+sc.with(name), rv)
		return rv, nil
	}
	s, ok, err := sc.runFallback(name, f, vars, picks)
	if err != nil || !ok {
		return resolvedValue{}, err
	}
	rv := resolvedValue{v: s, source: ValueFromFallback, set: true}
	sc.cache.keepValue(name+sc.with(name), rv)
	return rv, nil
}

// appValue asks the app's Options.Value for a value; set is false when it
// has none. Its ErrDryRun says the app looks it up with Query: listed, not
// sent.
func (sc *valueScope) appValue(name string) (rv resolvedValue, err error) {
	done, err := sc.busy.share(sc.ctx, waitKey{kind: waitApp, name: name})
	if err != nil {
		return resolvedValue{}, err
	}
	defer func() { done(err) }()
	if rv, ok := kept(sc.cache, sc.cache.values, name); ok && rv.set && rv.source != ValueFromFallback {
		return rv, nil
	}
	s, ok, err := sc.app.opts.Value(context.WithValue(sc.ctx, queryKey{}, &queryScope{sc: sc, value: name}), sc.cmd, name)
	rv = resolvedValue{v: s, source: ValueFromApp, set: true}
	switch {
	case errors.Is(err, ErrDryRun) && !sc.g.dryRun:
		return resolvedValue{}, internal("Options.Value returned ErrDryRun for the value %s outside a dry run; only commands.Query returns it, under --dry-run", codeName(name))
	case errors.Is(err, ErrDryRun):
		rv.v, rv.pending = sc.standIn("lookup:"+name), true
	case err != nil || !ok || s == "":
		return resolvedValue{}, err
	default:
		if err := utf8Text(specText("value "+name), s); err != nil {
			return resolvedValue{}, err
		}
	}
	sc.cache.keepValue(name, rv)
	return rv, nil
}

// valueFlag is the flag that gives the value called name on the running
// command, "" for none. An argument's own flag of the same name gives the
// argument; where the value fills that argument it gives both (sharedFlag).
func (inv *invocation) valueFlag(name string) string {
	v, c := inv.list.Values[name], inv.flags.command
	if v == nil {
		return ""
	}
	flag := commandspec.OrDefault(v.Flag, "")
	ownArg := func(a *commandspec.Arg) bool { return a.Flag == flag }
	if flag == "" || inv.flags.lookup(flag) == nil || c != nil && !slices.Contains(c.Values, name) && slices.ContainsFunc(c.Args, ownArg) && !inv.sharedFlag(name) {
		return ""
	}
	return flag
}

// sharedFlag reports whether the value's flag on the running command is that
// of an argument it fills: typed, it gives the argument, and so the value.
func (inv *invocation) sharedFlag(name string) bool {
	c := inv.flags.command
	return c != nil && !slices.Contains(c.Values, name) && slices.ContainsFunc(c.Args, func(a *commandspec.Arg) bool { return inv.list.SharesFlag(a, name) })
}

// valueOfFlag is a value given with its flag, which repeats where the value
// fills a list (commandspec.Command.ValueRepeats); admitValueFlags refused
// an empty one.
func (inv *invocation) valueOfFlag(v *commandspec.Value) (resolvedValue, error) {
	flag := *v.Flag
	words := inv.flags.Strings(flag)
	if words == nil {
		words = []string{inv.flags.String(flag)}
	}
	s := strings.Join(words, ",")
	if !inv.flags.Changed(flag) {
		return resolvedValue{}, nil
	}
	if err := utf8Text("--"+specText(*v.Flag), s); err != nil {
		return resolvedValue{}, err
	}
	return resolvedValue{v: s, words: words, source: ValueFromFlag, set: true}, nil
}

// scalarString renders a jq result as a value string; "" for null and for
// anything that is not one value.
func scalarString(x any) string {
	switch x.(type) {
	case nil, map[string]any, []any:
		return ""
	}
	return textOf(x)
}

// textOf is a value as text in messages and values: a number in full,
// where fmt writes the float64 123456789 as 1.23456789e+08.
func textOf(x any) string {
	switch v := x.(type) {
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case map[string]any, []any, *output.Object:
		// An input object or a list reads as its JSON, not Go's map syntax.
		if b, err := output.Marshal(v); err == nil {
			return string(b)
		}
	}
	return fmt.Sprint(x)
}

// valueVars is every value already resolved, for {placeholders} in messages.
func (sc *valueScope) valueVars() map[string]any {
	out := map[string]any{}
	for name := range sc.list.Values {
		if rv, _ := sc.known(name); rv.set {
			out[name] = rv.v
		}
	}
	return out
}

// runFallback runs the lookup query of the value name; ok is false unless pick yields
// exactly one value.
func (sc *valueScope) runFallback(name string, fb *commandspec.Fallback, vars, picks map[string]any) (string, bool, error) {
	data, err := sc.lookup(name, fb.Query, vars)
	if err != nil {
		return "", false, err
	}
	x, ok, err := jqx.One(fb.Pick, data, picks)
	if err != nil || !ok {
		return "", false, err
	}
	s := scalarString(x)
	return s, s != "", nil
}

// lookup sends the lookup query of the value name once per run for each document and
// variables: values whose fallbacks share a query (the key's workspace,
// project and environment from one currentAccessKey) cost one request.
func (inv *invocation) lookup(name, doc string, vars map[string]any) (found any, err error) {
	key, err := lookupKey(doc, vars)
	if err != nil {
		return nil, err
	}
	done, err := inv.busy.share(inv.ctx, waitKey{kind: waitDocument, name: key})
	if err != nil {
		return nil, err
	}
	defer func() { done(err) }()
	if data, ok := kept(inv.cache, inv.cache.answers, key); ok {
		return data, nil
	}
	ans, err := inv.sendLookup(name, inv.admitRaw(commandspec.LookupCommand, doc, vars))
	if err != nil {
		return nil, err
	}
	data := output.Kept(ans.data)
	keep(inv.cache, inv.cache.answers, key, data)
	return data, nil
}

// lookupKey is what a lookup's answer is kept by.
func lookupKey(doc string, vars map[string]any) (string, error) {
	vb, err := json.Marshal(nonNil(vars))
	return doc + "\x00" + string(vb), err
}

// listLookup lists a lookup a dry run does not send, once for each document
// and variables, as a real run sends it (lookup). l says what it is for.
func (inv *invocation) listLookup(l dryLookup, doc string, vars map[string]any) error {
	key, err := lookupKey(doc, vars)
	if err != nil {
		return err
	}
	if _, listed := kept(inv.cache, inv.cache.answers, key); listed {
		return nil
	}
	keep(inv.cache, inv.cache.answers, key, any(true))
	l.Document, l.Variables = inv.shownDocument(doc, nil), inv.shownRaw(doc, nonNil(vars))
	inv.cache.list(l)
	return nil
}

// decodeJSON reads JSON with every whole number exact: encoding/json makes
// each number a float64, which rounds an id above 2^53.
func decodeJSON(raw []byte) (any, error) {
	v, err := output.Decode(raw)
	if err != nil {
		return nil, err
	}
	return output.Plain(v), nil
}

// ErrDryRun is what Query returns in a dry run: the lookup is listed under
// "lookups" and not sent. Options.Value returns it as it is.
var ErrDryRun = errors.New(errPrefix + "dry run: the lookup is listed, not sent")

// queryKey carries the run into the context Options.Value gets.
type queryKey struct{}

// queryScope is the run and the value being asked for.
type queryScope struct {
	sc    *valueScope
	value string
}

// Query sends a lookup from inside Options.Value through the runner: the
// app's Send (with the running command), the before and after hooks, the
// error mapping (a GraphQL error comes back as a *Error with its mapped
// exit code) and one request per document and variables per run, shared
// with the list's own fallbacks. It returns the answer's data object. In
// a dry run it sends nothing and returns ErrDryRun. ctx must be the one
// the runner handed to Value.
func Query(ctx context.Context, document string, vars map[string]any) (json.RawMessage, error) {
	q, _ := ctx.Value(queryKey{}).(*queryScope)
	if q == nil {
		return nil, internal("Query needs the context the runner gives Options.Value")
	}
	if err := checkLookupDocument("commands.Query for the value", q.value, document); err != nil {
		return nil, err
	}
	if q.sc.g.dryRun {
		if err := q.sc.listLookup(dryLookup{Value: q.value}, document, vars); err != nil {
			return nil, err
		}
		return nil, ErrDryRun
	}
	data, err := q.sc.lookup(q.value, document, nonNil(vars))
	if err != nil {
		return nil, err
	}
	return output.Marshal(data)
}
