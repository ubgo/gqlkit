package commandgen

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// plainValue is a value written in the schema as plain JSON, a number as it
// is written (json.Number).
func plainValue(v *ast.Value) any {
	switch v.Kind {
	case ast.IntValue, ast.FloatValue:
		return json.Number(v.Raw)
	case ast.BooleanValue:
		return v.Raw == "true"
	case ast.NullValue:
		return nil
	case ast.ListValue:
		out := make([]any, len(v.Children))
		for i, x := range v.Children {
			out[i] = plainValue(x.Value)
		}
		return out
	case ast.ObjectValue:
		out := map[string]any{}
		for _, x := range v.Children {
			out[x.Name] = plainValue(x.Value)
		}
		return out
	}
	return v.Raw
}

// readValue is the value a hook gives argument a (Default, Set) as it is
// sent. A text is read as the argument's flag reads it: JSON on an argument
// that takes JSON, an enum value in any case, a number, a day.
func (g *generator) readValue(c *commandspec.Command, a *commandspec.Arg, v any) (any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("has no JSON form: %w", err)
	}
	if !validText(v) {
		return nil, errors.New("is not UTF-8 text")
	}
	x, err := decodeJSON(b)
	if err != nil {
		return nil, err
	}
	if text, isText := x.(string); isText && !plain(a) {
		if x, err = decodeJSON([]byte(text)); err != nil {
			return nil, fmt.Errorf("%q is not JSON, which this argument takes; write a text as %q, or give a Go value", text, strconv.Quote(text))
		}
	} else if isText && a.List {
		items := []any{}
		for _, item := range g.splitItems(a, text) {
			items = append(items, item)
		}
		x = items
	}
	if x == nil {
		return nil, errors.New("is null, which is no value; leave it out")
	}
	if name := g.typeOf(c, a).Name(); a.Field == "" && plain(a) && g.anyScalar(name) && !allTexts(x) {
		return nil, fmt.Errorf("is no text, and nobody says what the scalar %s is; name its kind in Config.Scalars", name)
	}
	x, err = g.readTyped(g.typeOf(c, a), x)
	if err != nil {
		return nil, err
	}
	return x, checkChoices(a, x)
}

// validText is false for a text JSON cannot carry: json.Marshal puts another
// character for each byte that is no UTF-8, without a word.
func validText(v any) bool {
	switch t := v.(type) {
	case string:
		return utf8.ValidString(t)
	case []any:
		return !slices.ContainsFunc(t, func(x any) bool { return !validText(x) })
	case []string:
		return !slices.ContainsFunc(t, func(x string) bool { return !utf8.ValidString(x) })
	case map[string]any:
		for k, x := range t {
			if !utf8.ValidString(k) || !validText(x) {
				return false
			}
		}
	}
	return true
}

// allTexts is whether a value is a text or a list of texts.
func allTexts(v any) bool {
	items, isList := v.([]any)
	if !isList {
		items = []any{v}
	}
	return !slices.ContainsFunc(items, func(x any) bool { _, isText := x.(string); return !isText })
}

func decodeJSON(b []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, errors.New("holds more than one JSON value")
	}
	return v, nil
}

// splitItems are the items of a list written as one text, split as its flag
// is: "[]" is no item, but where an item may be any text it is that text.
func (g *generator) splitItems(a *commandspec.Arg, text string) []string {
	anyText := a.Kind == commandspec.ArgString && len(a.Choices) == 0 && commandspec.NamedType(a.Type) != "ID"
	if strings.TrimSpace(text) == "[]" && (!anyText || g.splits(a)) {
		return nil
	}
	if !g.splits(a) {
		return []string{text}
	}
	items := strings.Split(text, ",")
	for i := range items {
		items[i] = strings.TrimSpace(items[i])
	}
	return items
}

// splits is whether one word of a list argument is several items.
func (g *generator) splits(a *commandspec.Arg) bool {
	return a.List && plain(a) && (g.list.Flags.Lists.Comma == commandspec.CommaAll || a.Kind == commandspec.ArgEnum)
}

// checkChoices refuses a value a hook's Choices leave out.
func checkChoices(a *commandspec.Arg, v any) error {
	if len(a.Choices) == 0 || !plain(a) {
		return nil
	}
	items, isList := v.([]any)
	if !isList {
		items = []any{v}
	}
	for _, x := range items {
		if text, isText := x.(string); isText && !slices.Contains(a.Choices, text) {
			return fmt.Errorf("%q is not one of its choices, %s", text, strings.Join(a.Choices, ", "))
		}
	}
	return nil
}

// readTyped reads v as the GraphQL type t takes it, at every depth.
func (g *generator) readTyped(t *ast.Type, v any) (any, error) {
	if v == nil {
		if t.NonNull {
			return nil, errors.New("holds null where the type takes none")
		}
		return nil, nil
	}
	if t.Elem != nil {
		items, isList := v.([]any)
		if !isList {
			items = []any{v} // one value is a list of it
		}
		out := make([]any, len(items))
		for i, x := range items {
			y, err := g.readTyped(t.Elem, x)
			if err != nil {
				return nil, fmt.Errorf("[%d] %w", i, err)
			}
			out[i] = y
		}
		return out, nil
	}
	if in := g.inputType(t.Name()); in != nil {
		return g.readObject(in, v)
	}
	return g.readScalar(t.Name(), v)
}

func (g *generator) readObject(in *ast.Definition, v any) (any, error) {
	o, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("is not an object (%s)", in.Name)
	}
	out := map[string]any{}
	for _, k := range sortedKeys(o) {
		f := in.Fields.ForName(k)
		if f == nil {
			return nil, fmt.Errorf("has the field %s, which %s has not", k, in.Name)
		}
		x, err := g.readTyped(f.Type, o[k])
		if err != nil {
			return nil, fmt.Errorf(".%s %w", k, err)
		}
		out[k] = x
	}
	for _, f := range in.Fields {
		if _, has := out[f.Name]; !has && f.Type.NonNull && f.DefaultValue == nil {
			return nil, fmt.Errorf("lacks the field %s, which %s requires", f.Name, in.Name)
		}
	}
	return out, nil
}

// readScalar reads one plain value of a named type.
func (g *generator) readScalar(name string, v any) (any, error) {
	b, _ := json.Marshal(v)
	wrong := func(takes string) error { return fmt.Errorf("%s is not %s", b, takes) }
	text, isText := v.(string)
	number, isNumber := v.(json.Number)
	kind := g.kindOf(name)
	if isText && (kind == commandspec.ArgInt || kind == commandspec.ArgFloat || kind == commandspec.ArgBool) {
		w, ok := commandspec.ReadWord(kind, text)
		if !ok {
			return nil, wrong(kindWords[kind])
		}
		switch x := w.(type) {
		case int64:
			number, isNumber = json.Number(strconv.FormatInt(x, 10)), true
		case json.Number:
			number, isNumber = x, true
		default:
			v = w
		}
	}
	switch kind {
	case commandspec.ArgInt:
		n, err := strconv.ParseInt(number.String(), 10, 64)
		if !isNumber || strings.ContainsAny(number.String(), ".eE") || name == "Int" && (err != nil || n < math.MinInt32 || n > math.MaxInt32) {
			return nil, wrong("a whole number the type takes")
		}
		return number, nil
	case commandspec.ArgFloat:
		if !isNumber {
			return nil, wrong(kindWords[kind])
		}
		return number, nil
	case commandspec.ArgBool:
		if _, isBool := v.(bool); !isBool {
			return nil, wrong(kindWords[kind])
		}
		return v, nil
	case commandspec.ArgJSON:
		return v, nil
	case commandspec.ArgEnum:
		return g.readEnum(name, v)
	case commandspec.ArgTime, commandspec.ArgDate:
		return readMoment(kind, v)
	}
	return g.readText(name, v)
}

// readEnum reads an enum value in any case.
func (g *generator) readEnum(name string, v any) (any, error) {
	values := enumValues(g.schema.Types[name])
	if text, isText := v.(string); isText {
		if one, ok := commandspec.MatchChoice(values, text); ok {
			return one, nil
		}
	}
	b, _ := json.Marshal(v)
	return nil, fmt.Errorf("%s is not one of %s", b, strings.Join(firstNames(values), ", "))
}

// readMoment reads a time or a day. An age is another moment in every run.
func readMoment(kind string, v any) (any, error) {
	b, _ := json.Marshal(v)
	text, isText := v.(string)
	one, ok := commandspec.ReadTime(text, kind, time.Unix(0, 0))
	two, _ := commandspec.ReadTime(text, kind, time.Unix(1e9, 0))
	if !isText || !ok {
		return nil, fmt.Errorf("%s is not %s", b, kindWords[kind])
	}
	if one != two {
		return nil, fmt.Errorf("%s is an age, which is another time in every run; give it from the app's Go with m.Fill", b)
	}
	return one, nil
}

// readText reads a text, an ID or a scalar nobody named, which may be
// anything.
func (g *generator) readText(name string, v any) (any, error) {
	text, isText := v.(string)
	number, isNumber := v.(json.Number)
	switch {
	case name == "ID" && isNumber:
		return number.String(), nil
	case isText && name == "ID" && strings.TrimSpace(text) == "":
		return nil, errors.New("is empty, which is no ID")
	case isText, name != "String" && name != "ID" && !g.saidText(name):
		return v, nil // a custom scalar nobody named may be anything
	}
	b, _ := json.Marshal(v)
	return nil, fmt.Errorf("%s is not a text", b)
}

// saidText is whether Config.Scalars says that a custom scalar is a text.
func (g *generator) saidText(name string) bool { return g.cfg.Scalars[name] == commandspec.ArgString }

// kindWords says what a kind takes.
var kindWords = map[string]string{
	commandspec.ArgInt:   "a whole number",
	commandspec.ArgFloat: "a number",
	commandspec.ArgBool:  "true or false",
	commandspec.ArgTime:  "a time (RFC 3339 or a day)",
	commandspec.ArgDate:  "a day (YYYY-MM-DD)",
}

// maxNamed caps the names a message lists.
const maxNamed = 12

// firstNames are at most maxNamed names, and how many more there are.
func firstNames(names []string) []string {
	if len(names) <= maxNamed {
		return names
	}
	return append(slices.Clone(names[:maxNamed]), fmt.Sprintf("and %d more", len(names)-maxNamed))
}

// someNames lists names for a message.
func someNames(names []string) string {
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(firstNames(names), ", ")
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
