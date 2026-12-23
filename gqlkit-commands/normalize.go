package commands

import (
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// normalizeValue checks and normalises a value given as data, not as flag
// text: a Ctx.Call or CallAll variable, or a field of an input object's
// JSON (inline, @file, stdin, --<flag>-stdin). It follows the flag rules,
// so one value is accepted or refused the same way, and sends the same
// variable, whichever way it comes in: a string is read as the flag's
// text would be (an enum in any case where the list allows it, a time's
// age, "5" for a whole number); a number, bool or time.Time must fit the
// kind; a list's items are checked one by one, and a null item where the
// type's items may not be null is refused. label names the value in an
// error (input.shelves[0].label, status). nil (null) stays nil.
func (inv *invocation) normalizeValue(a *commandspec.Arg, v any, label string) (any, error) {
	if v == nil {
		return nil, nil
	}
	if s, ok := v.(string); ok && s == "" && a.Secret && a.Required {
		// As --<flag>-stdin reading nothing: an empty secret is a
		// mistake (an unset variable), not a value to send.
		return nil, usage("%s is empty; it is a required secret", label)
	}
	if !a.List || a.Kind == commandspec.ArgJSON {
		return inv.normalizeItem(a, v, label)
	}
	items, ok := asList(v)
	if !ok {
		items = []any{v} // one value where a list goes, as GraphQL takes it
	}
	nonNull := listItemsNonNull(a.Type)
	out := make([]any, 0, len(items))
	for i, x := range items {
		at := fmt.Sprintf("%s[%d]", label, i)
		if x == nil {
			if nonNull {
				return nil, usage("%s is null, and the list takes no null items", at)
			}
			out = append(out, nil)
			continue
		}
		n, err := inv.normalizeItem(a, x, at)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

// normalizeItem is normalizeValue of one value of the argument's kind.
func (inv *invocation) normalizeItem(a *commandspec.Arg, v any, label string) (any, error) {
	if a.File || a.Kind == commandspec.ArgJSON || a.Kind == commandspec.ArgObject {
		// A file argument's text, given as data, is the text; JSON is
		// sent as it is (an input object's fields are checked by field).
		return v, nil
	}
	if s, ok := v.(string); ok {
		x, _, err := inv.parseAs(a, s, label)
		return x, err
	}
	switch a.Kind {
	case commandspec.ArgInt:
		if n, ok := wholeNumber(v); ok {
			return n, nil
		}
		return nil, usage("%s takes a whole number", label)
	case commandspec.ArgFloat:
		if f, ok := anyNumber(v); ok {
			return f, nil
		}
		return nil, usage("%s takes a number", label)
	case commandspec.ArgBool:
		if b, ok := v.(bool); ok {
			return b, nil
		}
		return nil, usage("%s takes true or false", label)
	case commandspec.ArgEnum:
		return nil, usage("%s must be one of %s", label, strings.Join(a.Choices, ", "))
	case commandspec.ArgTime, commandspec.ArgDate:
		text := "" // no time: parseWhen gives its own error
		if t, ok := v.(time.Time); ok {
			text = t.Format(time.RFC3339Nano)
		}
		x, _, err := inv.parseWhen(label, text, a.Kind)
		return x, err
	}
	if len(a.Choices) > 0 {
		return nil, usage("%s must be one of %s", label, strings.Join(a.Choices, ", "))
	}
	return v, nil // an ID or a string given as a number: sent as it is
}

// wholeNumber is v as an int64 when it is a whole number that fits one.
func wholeNumber(v any) (int64, bool) {
	switch n := v.(type) {
	case json.Number:
		i, err := n.Int64()
		return i, err == nil
	case *big.Int:
		return n.Int64(), n.IsInt64()
	case float32, float64:
		f := reflect.ValueOf(n).Float()
		if f != math.Trunc(f) || math.IsInf(f, 0) || f < math.MinInt64 || f >= math.MaxInt64 {
			return 0, false
		}
		return int64(f), true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int(), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if rv.Uint() > math.MaxInt64 {
			return 0, false
		}
		return int64(rv.Uint()), true
	}
	return 0, false
}

// anyNumber is v as a finite float64 when it is a number.
func anyNumber(v any) (float64, bool) {
	var f float64
	switch n := v.(type) {
	case json.Number:
		x, err := n.Float64()
		if err != nil {
			return 0, false
		}
		f = x
	case *big.Int:
		f, _ = new(big.Float).SetInt(n).Float64()
	default:
		if i, ok := wholeNumber(v); ok {
			return float64(i), true
		}
		rv := reflect.ValueOf(v)
		if rv.Kind() != reflect.Float32 && rv.Kind() != reflect.Float64 {
			return 0, false
		}
		f = rv.Float()
	}
	return f, !math.IsNaN(f) && !math.IsInf(f, 0)
}

// asList is any Go slice or array as []any ([]string from a handler,
// []any from JSON).
func asList(v any) ([]any, bool) {
	if l, ok := v.([]any); ok {
		return l, true
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return nil, false
	}
	out := make([]any, rv.Len())
	for i := range out {
		out[i] = rv.Index(i).Interface()
	}
	return out, true
}

// listItemsNonNull reports whether a list type's items may not be null:
// "[Genre!]" and "[Genre!]!" yes, "[Genre]" no.
func listItemsNonNull(typ string) bool {
	inner := strings.TrimSuffix(typ, "!")
	inner = strings.TrimSuffix(strings.TrimPrefix(inner, "["), "]")
	return strings.HasSuffix(inner, "!")
}

// normalizeFields normalises the fields of input objects the variables
// hold, at every field argument the list has (a flattened field): a field
// the object's JSON or a Call variable gave is checked as its flag would
// be. A field a lookup or value fills is left to it.
func (inv *invocation) normalizeFields(c *commandspec.Command, vars map[string]any) error {
	for _, a := range c.Args {
		if a.Field == "" || a.Source != nil {
			continue
		}
		v, ok := getVar(vars, a)
		if !ok || v == nil {
			continue
		}
		n, err := inv.normalizeValue(a, v, a.Name)
		if err != nil {
			return err
		}
		setVar(vars, a, n)
	}
	return nil
}

// nullItemsAt walks one Arg.NonNullItems path (split at its dots; a part
// ends in [] per list level, the last [] the level whose items may not be
// null) through v, the value at at, and returns where an item is null, as
// shelves[0] or shelves[1].sections[2].
func nullItemsAt(v any, path []string, at string) []string {
	obj, ok := v.(map[string]any)
	if !ok || len(path) == 0 {
		return nil
	}
	name := strings.TrimRight(path[0], "[]")
	levels := strings.Count(path[0][len(name):], "[]")
	type item struct {
		v  any
		at string
	}
	items := []item{{obj[name], at + "." + name}}
	var out []string
	for level := 1; level <= levels; level++ {
		var next []item
		for _, it := range items {
			l, _ := it.v.([]any)
			for i, x := range l {
				here := fmt.Sprintf("%s[%d]", it.at, i)
				if x == nil && level == levels && len(path) == 1 {
					out = append(out, here)
				}
				next = append(next, item{x, here})
			}
		}
		items = next
	}
	if len(path) == 1 {
		return out
	}
	for _, it := range items {
		out = append(out, nullItemsAt(it.v, path[1:], it.at)...)
	}
	return out
}

// checkNullItems refuses a null item in a list of an input object whose
// items may not be null (Arg.NonNullItems), at every depth.
func checkNullItems(c *commandspec.Command, a *commandspec.Arg, obj any) error {
	var nulls []string
	for _, p := range a.NonNullItems {
		nulls = append(nulls, nullItemsAt(obj, strings.Split(p, "."), a.Name)...)
	}
	if len(nulls) == 0 {
		return nil
	}
	slices.Sort(nulls)
	if len(nulls) > maxMissingNamed {
		nulls = append(nulls[:maxMissingNamed], fmt.Sprintf("%d more", len(nulls)-maxMissingNamed))
	}
	return usage("%s: %s is null, and its list takes no null items: give it in %s", c.Name, strings.Join(nulls, ", "), argLabel(a))
}

// checkPageSize refuses a page size below 1 given through a paged
// command's page-size argument, as --limit 0 is refused: --all would
// otherwise replace it silently, and one page would send it as given.
func (inv *invocation) checkPageSize(c *commandspec.Command, vars map[string]any) error {
	if c.Paging == nil {
		return nil
	}
	a := c.Arg(c.Paging.Limit)
	if a == nil || a.Global != "" {
		return nil
	}
	v, ok := getVar(vars, a)
	if !ok || v == nil {
		return nil
	}
	n, isInt := toInt(v)
	if def, defInt := toInt(a.Default); a.SendDefault && defInt && n == def {
		return nil
	}
	if isInt && n < 1 {
		return usage("%s takes a whole number, 1 or more (the page size)", argLabel(a))
	}
	return nil
}
