package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	// pending marks a dry run's stand-in ("$fallback") for a value a real run
	// looks up. It is printed as it is, never read as the argument's kind.
	pending bool
	// asked marks a value that is not set and that the app was asked for: it
	// is asked once.
	asked bool
}

// value resolves a named value: its flag, the app's Value, its default,
// its fallback query. With required, a missing value is exit 2
// naming every source tried.
func (inv *invocation) value(name string, required bool) (resolvedValue, error) {
	rv, tried, err := inv.findValue(name, required)
	if err != nil || rv.set || !required {
		return rv, err
	}
	if v := inv.list.Values[name]; len(tried) == 0 && commandspec.OrDefault(v.Flag, "") != "" {
		return rv, usage("%s is not set, and nothing can give it here: this command does not take --%s, and the app has no default or lookup for it and answers none in Options.Value", specText(name), specText(*v.Flag))
	}
	if len(tried) == 0 {
		return rv, usage("%s is not set, and nothing can give it: the app declares no flag, default or lookup for it and answers none in Options.Value", specText(name))
	}
	return rv, usage("%s is not set; give it with %s", specText(name), joinedTexts(tried, ", or "))
}

// findValue is value without the not-set error: rv.set is false when no
// source gave the value, and tried names the sources asked. The fallback
// lookup runs only withFallback. An error is a real failure (the app's
// Value failed, the lookup failed).
func (inv *invocation) findValue(name string, withFallback bool) (rv resolvedValue, tried []specText, err error) {
	if rv, ok := kept(inv.cache, inv.cache.values, name); ok && (rv.set || !withFallback) {
		return rv, nil, nil
	}
	v := inv.list.Values[name]
	if v == nil {
		return resolvedValue{}, nil, internal(`the list has no value "%s"`, codeName(name))
	}
	if withFallback {
		unlock, err := inv.busy.lock(inv.ctx, waitKey{waitValue, name})
		if err != nil {
			return resolvedValue{}, nil, err
		}
		defer unlock()
		if rv, ok := kept(inv.cache, inv.cache.values, name); ok && rv.set {
			return rv, nil, nil // another goroutine found it meanwhile
		}
	}
	if f := commandspec.OrDefault(v.Flag, ""); f != "" && inv.flags.lookup(f) != nil {
		tried = append(tried, "--"+specText(*v.Flag))
		if rv, err := inv.valueOfFlag(v); err != nil || rv.set {
			if err == nil {
				inv.cache.keepValue(name, rv)
			}
			return rv, tried, err
		}
	}
	if inv.app.opts.Value != nil {
		tried = append(tried, "the app's settings")
		if rv, _ := kept(inv.cache, inv.cache.values, name); !rv.asked {
			if rv, err := inv.appValue(name); err != nil || rv.set {
				return rv, tried, err
			}
			inv.cache.keepValue(name, resolvedValue{asked: true})
		}
	}
	if v.Default != nil {
		rv := resolvedValue{v: *v.Default, source: ValueFromDefault, set: true}
		inv.cache.keepValue(name, rv)
		return rv, tried, nil
	}
	if v.Fallback != nil && withFallback {
		tried = append(tried, "a lookup")
		if rv, err := inv.fallbackValue(name, v.Fallback); err != nil || rv.set {
			return rv, tried, err
		}
	}
	inv.cache.keepValue(name, resolvedValue{asked: inv.app.opts.Value != nil})
	return resolvedValue{}, tried, nil
}

// fallbackValue looks a value up with its Fallback and keeps what it finds;
// set is false when the lookup answered nothing. A dry run lists the lookup
// and gives a stand-in.
func (inv *invocation) fallbackValue(name string, f *commandspec.Fallback) (resolvedValue, error) {
	if err := checkLookupDocument("the Fallback of the value", name, f.Query); err != nil {
		return resolvedValue{}, err
	}
	if inv.g.dryRun {
		inv.cache.list(dryLookup{Fallback: name, Document: inv.shownDocument(f.Query, nil)})
		rv := resolvedValue{v: inv.standIn("fallback:" + name), source: ValueFromFallback, set: true, pending: true}
		inv.cache.keepValue(name, rv)
		return rv, nil
	}
	s, ok, err := inv.runFallback(f)
	if err != nil || !ok {
		return resolvedValue{}, err
	}
	rv := resolvedValue{v: s, source: ValueFromFallback, set: true}
	inv.cache.keepValue(name, rv)
	return rv, nil
}

// appValue asks the app's Options.Value for a value; set is false when it
// has none. Its ErrDryRun says the app looks it up with Query: listed, not
// sent.
func (inv *invocation) appValue(name string) (resolvedValue, error) {
	unlock, err := inv.busy.lock(inv.ctx, waitKey{waitApp, name})
	if err != nil {
		return resolvedValue{}, err
	}
	defer unlock()
	if rv, ok := kept(inv.cache, inv.cache.values, name); ok && rv.set {
		return rv, nil
	}
	s, ok, err := inv.app.opts.Value(context.WithValue(inv.ctx, queryKey{}, &queryScope{inv: inv, value: name}), inv.cmd, name)
	rv := resolvedValue{v: s, source: ValueFromApp, set: true}
	switch {
	case errors.Is(err, ErrDryRun):
		rv.v, rv.pending = inv.standIn("lookup:"+name), true
	case err != nil || !ok || s == "":
		return resolvedValue{}, err
	default:
		if err := utf8Text(specText("value "+name), s); err != nil {
			return resolvedValue{}, err
		}
	}
	inv.cache.keepValue(name, rv)
	return rv, nil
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
		if b, err := json.Marshal(v); err == nil {
			return string(b)
		}
	}
	return fmt.Sprint(x)
}

// valueVars is every value already resolved, for $vars in jq and
// {placeholders} in messages.
func (inv *invocation) valueVars() map[string]any { return inv.cache.known() }

// runFallback runs a value's lookup query; ok is false unless pick yields
// exactly one value.
func (inv *invocation) runFallback(fb *commandspec.Fallback) (string, bool, error) {
	vars, err := inv.docVars(fb.Query, nil)
	if err != nil {
		return "", false, err
	}
	data, err := inv.lookup(fb.Query, vars)
	if err != nil {
		return "", false, err
	}
	known := inv.valueVars()
	for name := range inv.list.Values {
		if _, ok := known[name]; !ok {
			known[name] = nil // a value that is not set is null, not an unknown variable
		}
	}
	x, ok, err := jqx.One(fb.Pick, data, known)
	if err != nil || !ok {
		return "", false, err
	}
	s := scalarString(x)
	return s, s != "", nil
}

// lookup sends a value's lookup query once per run for each document and
// variables: values whose fallbacks share a query (the key's workspace,
// project and environment from one currentAccessKey) cost one request.
func (inv *invocation) lookup(doc string, vars map[string]any) (any, error) {
	vb, err := json.Marshal(vars)
	if err != nil {
		return nil, err
	}
	key := doc + "\x00" + string(vb)
	unlock, err := inv.busy.lock(inv.ctx, waitKey{waitDocument, key})
	if err != nil {
		return nil, err
	}
	defer unlock()
	if data, ok := kept(inv.cache, inv.cache.answers, key); ok {
		return data, nil
	}
	ans, err := inv.send(inv.admitRaw(commandspec.LookupCommand, doc, vars))
	if err != nil {
		return nil, err
	}
	data := output.Plain(ans.data)
	keep(inv.cache, inv.cache.answers, key, data)
	return data, nil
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
	inv   *invocation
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
	if q.inv.g.dryRun {
		q.inv.cache.list(dryLookup{Value: q.value, Document: q.inv.shownDocument(document, nil), Variables: q.inv.shownRaw(document, nonNil(vars))})
		return nil, ErrDryRun
	}
	data, err := q.inv.lookup(document, nonNil(vars))
	if err != nil {
		return nil, err
	}
	return json.Marshal(data)
}
