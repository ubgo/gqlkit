package commands

import (
	"cmp"
	"encoding/json"
	"math"
	"math/big"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The input stage's reading of one value given as data (see instage.go
// for the contract): a Call variable, a field of an input object's JSON.

// admitDataItem is admitData of one value of the argument's kind.
func (inv *invocation) admitDataItem(a *commandspec.Arg, v any, label specText) (any, error) {
	if a.Kind == commandspec.ArgJSON || a.Kind == commandspec.ArgObject {
		// Sent as it is (an input object's fields are checked by field).
		return asJSONText(v), nil
	}
	if s, ok := v.(string); ok {
		return inv.admitWord(a, s, label)
	}
	switch a.Kind {
	case commandspec.ArgInt:
		if n, ok := wholeNumber(v); ok {
			return n, cmp.Or(intRange(a, n, label), inv.amongChoices(a, strconv.FormatInt(n, 10), label))
		}
		if n, ok := bigWhole(v); ok {
			return n, cmp.Or(intRange(a, n, label), inv.amongChoices(a, n.String(), label))
		}
		return nil, usage("%s takes %s", label, kindNoun[a.Kind])
	case commandspec.ArgFloat:
		if n, isNum := v.(json.Number); isNum {
			return inv.admitWord(a, n.String(), label) // exact, as given
		}
		if n, whole := goWhole(v); whole {
			return n, inv.amongChoices(a, n.String(), label) // a float64 would round it
		}
		if f, ok := anyNumber(v); ok {
			return f, inv.amongChoices(a, strconv.FormatFloat(f, 'g', -1, 64), label)
		}
		return nil, usage("%s takes %s", label, kindNoun[a.Kind])
	case commandspec.ArgBool:
		if b, ok := v.(bool); ok {
			return b, nil
		}
		return nil, usage("%s takes %s", label, kindNoun[a.Kind])
	case commandspec.ArgEnum:
		return nil, notAChoice(label, a.Choices)
	case commandspec.ArgTime, commandspec.ArgDate:
		text := "" // no time: admitWhen gives its own error
		if t, ok := v.(time.Time); ok {
			text = t.Format(time.RFC3339Nano)
		}
		return inv.admitWord(a, text, label)
	}
	if len(a.Choices) > 0 {
		return nil, notAChoice(label, a.Choices)
	}
	switch name := commandspec.NamedType(a.Type); {
	case inv.list.IsText(name):
		if b, isBytes := v.([]byte); isBytes && name != "String" {
			return asJSONText(b), nil // a scalar of the app's own may be base64
		}
		return nil, usage("%s takes text", label)
	case name == idType:
		// GraphQL takes a whole number for an ID; it is sent as its text,
		// which every server reads as the same ID.
		if n, ok := wholeNumber(v); ok {
			return strconv.FormatInt(n, 10), nil
		}
		if n, ok := bigWhole(v); ok {
			return n.String(), nil
		}
		return nil, usage("%s takes text or a whole number (an ID)", label)
	}
	return asJSONText(v), nil // a custom scalar's value: the server reads it
}

// pickedValue is what a lookup found, read as a value's fallback and the
// argument's flag read it: text is JSON for an argument that takes JSON, and
// so is each item of a list of it.
func (inv *invocation) pickedValue(a *commandspec.Arg, x any, label specText) (any, error) {
	if !takesJSON(a) {
		return pickedText(a, x), nil
	}
	switch v := x.(type) {
	case string:
		if err := emptySecret(a, v, inData, label); err != nil {
			return nil, err
		}
		return inv.admitWord(a, v, label)
	case []any:
		if !a.List {
			return x, nil // a list is a value of the scalar
		}
		out := slices.Clone(v)
		for i := range v {
			s, isText := v[i].(string)
			if !isText {
				continue
			}
			item, err := inv.admitWord(a, s, label)
			if err != nil {
				return nil, err
			}
			out[i] = item
		}
		return out, nil
	}
	return x, nil
}

// pickedText is what a lookup found for a String as text: a number there
// is as the server writes it, as a value's fallback gives it.
func pickedText(a *commandspec.Arg, x any) any {
	if takesJSON(a) || commandspec.NamedType(a.Type) != stringType {
		return x
	}
	switch v := x.(type) {
	case nil, map[string]any, bool:
		return x
	case []any:
		out := make([]any, len(v))
		for i := range v {
			out[i] = pickedText(a, v[i])
		}
		return out
	}
	return textOf(x)
}

// stringType is GraphQL's String scalar.
const stringType = "String"

// The range of GraphQL's Int: a signed 32-bit whole number.
const (
	graphQLIntMin = math.MinInt32
	graphQLIntMax = math.MaxInt32
)

// intRange refuses a whole number outside GraphQL's Int range for an
// argument or field of type Int; a custom scalar mapped to ArgInt (a
// BigInt) and a custom command's int flag take any whole number.
func intRange(a *commandspec.Arg, v any, label specText) error {
	if commandspec.NamedType(a.Type) != intType {
		return nil
	}
	if n, ok := v.(int64); ok && n >= graphQLIntMin && n <= graphQLIntMax {
		return nil
	}
	return usage("%s takes a whole number from -2147483648 to 2147483647 (a GraphQL Int)", label)
}

// intType is GraphQL's Int scalar.
const intType = "Int"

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

// goWhole is the digits of a whole number of a Go type that is no float.
func goWhole(v any) (json.Number, bool) {
	switch v.(type) {
	case float32, float64, string:
		return "", false
	}
	if n, ok := wholeNumber(v); ok {
		return json.Number(strconv.FormatInt(n, 10)), true
	}
	return bigWhole(v)
}

// bigWhole is a whole number past int64 (a BigInt scalar mapped to
// ArgInt) as the exact JSON number to send; the scalar's own range is the
// server's to check. ok is false for anything but a whole number.
func bigWhole(v any) (json.Number, bool) {
	var i *big.Int
	switch n := v.(type) {
	case string:
		i, _ = new(big.Int).SetString(strings.TrimSpace(n), 10)
	case json.Number:
		i, _ = new(big.Int).SetString(n.String(), 10)
	case *big.Int:
		i = n
	}
	if i == nil {
		return "", false
	}
	return json.Number(i.String()), true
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
