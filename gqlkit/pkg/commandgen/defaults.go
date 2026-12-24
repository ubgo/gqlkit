package commandgen

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"reflect"
	"strconv"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// settleDefault turns a default into plain JSON values. One that is not the
// schema's was set by a hook and the server does not know it, so the runner
// sends it, and its text is read here as the argument's flag reads it: help,
// describe, --dry-run and the request then show one value. inDocument are the
// defaults of the command's document.
func (g *generator) settleDefault(inDocument map[string]any, a *commandspec.Arg) error {
	d, err := plainValue(a.Default)
	if err != nil {
		return fmt.Errorf("has no JSON form: %w", err)
	}
	schema, err := plainValue(g.defaults[a])
	if err != nil {
		return err
	}
	if d == nil {
		a.SendDefault = false // a nil with a type (json.RawMessage("null"))
	}
	if d != nil && !reflect.DeepEqual(d, schema) {
		a.SendDefault = true
		if at, bad := commandspec.NotUTF8(a.Default); bad { // plainValue changed it in d
			return fmt.Errorf("%sis not UTF-8 text; convert it first (text not shown)", strings.TrimPrefix(at+" ", " "))
		}
		if d, err = g.asFlagText(a, d); err != nil {
			return err
		}
	}
	a.Default = d
	if def, has := inDocument[a.Var]; has && a.Field == "" && !a.SendDefault && !a.Required {
		own, err := plainValue(def)
		if err == nil && !reflect.DeepEqual(own, schema) {
			a.Default = own // a document a hook wrote: the server uses its default
		}
	}
	return nil
}

// asFlagText is a hook's default with its texts read as the argument's
// flag reads them: a JSON argument's (each item's of a list) is JSON, a
// list's is split at its commas as the flag's is, and any other is read by
// its type (typed).
func (g *generator) asFlagText(a *commandspec.Arg, d any) (any, error) {
	if a.File {
		return d, nil // the text the file would hold
	}
	if s, isText := d.(string); isText && a.PlainList() {
		words := commandspec.ListItems(g.list, a, []string{s})
		for _, w := range words {
			if commandspec.EmptyItem(g.list, a, w) {
				return nil, fmt.Errorf("%s has an empty item (%s is an empty list)", strconv.Quote(s), commandspec.EmptyList)
			}
		}
		if len(words) != 1 {
			items := make([]any, len(words))
			for i, w := range words {
				items[i] = w
			}
			d = items
		}
	}
	if a.Kind == commandspec.ArgJSON || a.Kind == commandspec.ArgObject {
		items, isList := d.([]any)
		if _, isText := d.(string); isText && a.List {
			items, isList = []any{d}, true
		}
		if !a.List || !isList {
			items = []any{d}
		}
		for i, x := range items {
			s, isText := x.(string)
			if !isText {
				continue
			}
			v, err := jsonDefault(s)
			if err != nil {
				if !a.Secret {
					err = fmt.Errorf("%s %w", strconv.Quote(s), err)
				}
				return nil, err
			}
			items[i] = v
		}
		if d = any(items); !a.List || !isList {
			d = items[0]
		}
	}
	kind := a.Kind
	if a.Items != nil {
		kind = a.Items.Kind // a list of lists: what is inside
	}
	return heldNumbers(g.typed(parseType(a.Type), kind, d)), nil
}

// jsonDefault reads the text of a JSON argument's default, its numbers as
// written (json.Number).
func jsonDefault(s string) (any, error) {
	if !json.Valid([]byte(s)) {
		return nil, errors.New(`is not JSON: a JSON argument's default is read as its flag's text; write text as "\"draft\"", or give a Go value (a map, a slice)`)
	}
	if commandspec.HalfPair([]byte(s)) {
		return nil, errHalf
	}
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	var v any
	err := dec.Decode(&v)
	if err == nil && v == nil {
		err = errors.New("is null, which is no default: leave it out")
	}
	return v, err
}

// typed is a default with the texts in it that stand for a value of
// another kind (a whole number, true, an enum's value in another case) as
// that value, at every depth of an input object. What cannot be read stays:
// commandspec.ValidateList says what is wrong with it. A time keeps its
// text, which is read at each run (7d).
func (g *generator) typed(t *ast.Type, kind string, v any) any {
	if t == nil {
		return v
	}
	switch x := v.(type) {
	case []any:
		if t.Elem == nil {
			return v
		}
		for i := range x {
			x[i] = g.typed(t.Elem, kind, x[i])
		}
		return x
	case map[string]any:
		def := g.schema.Types[t.Name()]
		if t.Elem != nil || def == nil || def.Kind != ast.InputObject {
			return v
		}
		for k := range x {
			if f := def.Fields.ForName(k); f != nil {
				x[k] = g.typed(f.Type, g.typeKind(f.Type.Name()), x[k])
			}
		}
		return x
	case json.Number:
		if kind == commandspec.ArgInt && strings.ContainsAny(x.String(), ".eE") {
			return x.String() // 5.0: what the flag refuses, ValidateList does
		}
	case string:
		return g.typedText(t.Name(), kind, x)
	}
	return v
}

// heldNumbers is a default with each number of its JSON text as the Go
// number that holds it, and one that none holds as it is written.
func heldNumbers(v any) any {
	switch x := v.(type) {
	case json.Number:
		if p, err := plainValue(x); err == nil && sameNumber(x, p) {
			return p
		}
	case []any:
		for i := range x {
			x[i] = heldNumbers(x[i])
		}
	case map[string]any:
		for k := range x {
			x[k] = heldNumbers(x[k])
		}
	}
	return v
}

// typedText is one text of typed.
func (g *generator) typedText(name, kind, s string) any {
	switch kind {
	case commandspec.ArgEnum:
		if v, ok := commandspec.MatchChoice(enumValues(g.schema.Types[name]), s, commandspec.IsTrue(g.list.Flags.Enums.CaseInsensitive)); ok {
			return v
		}
	case commandspec.ArgInt, commandspec.ArgFloat, commandspec.ArgBool:
		v, ok := commandspec.ReadWord(kind, s)
		if !ok {
			return s
		}
		p, err := plainValue(v)
		if n, isNumber := v.(json.Number); err != nil || isNumber && !sameNumber(n, p) {
			return s // digits a float64 does not hold: the runner sends them as written
		}
		return p
	}
	return s
}

// sameNumber reports whether a plain value holds a number exactly.
func sameNumber(n json.Number, p any) bool {
	f, isFloat := p.(float64)
	if !isFloat {
		_, isWhole := p.(int64)
		return isWhole // else the digits, as text
	}
	want, ok := new(big.Rat).SetString(n.String())
	got, _ := new(big.Rat).SetString(strconv.FormatFloat(f, 'g', -1, 64))
	return ok && got != nil && want.Cmp(got) == 0
}
