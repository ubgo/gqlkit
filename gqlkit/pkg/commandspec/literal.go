package commandspec

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vektah/gqlparser/v2/ast"
)

// How a text is read as a kind. The runner reads what a person gives with
// these, and ValidateList what the app wrote into the list, so a default
// the list takes is one every run can send.

// ReadWord reads one text as a whole number (int64), a finite number (the
// exact json.Number typed) or a bool, the spaces around it ignored; ok is
// false when it is not one. Any other kind is the text.
func ReadWord(kind, s string) (v any, ok bool) {
	word := strings.TrimSpace(s)
	switch kind {
	case ArgInt:
		n, err := strconv.ParseInt(word, 10, 64)
		return n, err == nil
	case ArgFloat:
		// Checked as a float64, sent with the digits typed: a long decimal
		// keeps them (the server's scalar decides its own precision).
		n, ok := decimal(word)
		_, err := strconv.ParseFloat(word, 64)
		return n, ok && err == nil
	case ArgBool:
		b, err := strconv.ParseBool(word)
		return b, err == nil
	}
	return s, true
}

// decimalText is a decimal number as people write one: a sign, leading
// zeros, and a point with digits on either side of it.
var decimalText = regexp.MustCompile(`^([+-]?)0*(\d*)(?:\.(\d*))?([eE][+-]?\d+)?$`)

// decimal is a decimal number's text as the JSON number it means, with
// every digit after the leading zeros kept: ".5" is 0.5, "5." is 5, "+1.5"
// is 1.5 and "007" is 7, as a whole number's text takes "+5" and "007".
// Another notation (hex, 1_000) is not one; the caller checks that there
// is a digit and the range (strconv.ParseFloat).
func decimal(s string) (json.Number, bool) {
	m := decimalText.FindStringSubmatch(s)
	if m == nil {
		return "", false
	}
	sign, whole, part, exp := strings.TrimPrefix(m[1], "+"), m[2], m[3], m[4]
	if whole == "" {
		whole = "0"
	}
	if part != "" {
		part = "." + part
	}
	return json.Number(sign + whole + part + exp), true
}

// ReadTime reads a time (ArgTime) or a date (ArgDate) as the text to send.
// A time takes RFC 3339, a date or, with relative (List.Flags.Time), an
// age: "24h", "7d", "2w" (or "-7d") mean that long before now, "+7d" that
// long after it. A date takes the same and sends the day (YYYY-MM-DD).
func ReadTime(s, kind string, relative bool, now time.Time) (string, bool) {
	layout := time.RFC3339
	if kind == ArgDate {
		layout = time.DateOnly
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		if kind == ArgTime {
			layout = time.RFC3339Nano
		}
		return t.Format(layout), true
	}
	if t, err := time.Parse(time.DateOnly, s); err == nil {
		return t.Format(layout), true
	}
	if !relative {
		return "", false
	}
	t, ok := relativeTime(s, now)
	return t.Format(layout), ok
}

// ageText is an age as TimeForms names it: hours, minutes and seconds
// ("1h30m"), or a number of days or weeks alone. A Go duration takes more: a
// bare 0 (an unset counter would mean now) and units below a second.
var ageText = regexp.MustCompile(`^(?:(?:(?:\d+\.?\d*|\.\d+)[hms])+|(?:\d+\.?\d*|\.\d+)[dw])$`)

// relativeTime reads an age: no sign or "-" is that long ago, "+" that long
// ahead. A second sign is refused, so "--24h" cannot mean the future.
func relativeTime(s string, now time.Time) (time.Time, bool) {
	sign := time.Duration(-1)
	switch {
	case strings.HasPrefix(s, "+"):
		sign, s = 1, s[1:]
	case strings.HasPrefix(s, "-"):
		s = s[1:]
	}
	d, ok := ReadAge(s)
	if !ok || !ageText.MatchString(s) {
		return time.Time{}, false
	}
	return now.Add(sign * d).UTC(), true
}

// ageUnits are the suffixes of an age that time.ParseDuration does not know.
var ageUnits = map[string]time.Duration{"d": 24 * time.Hour, "w": 7 * 24 * time.Hour}

// ReadAge reads a length of time: a Go duration (0 and "500ms" too) or a
// number of days ("7d") or weeks ("2w"). An age (ReadTime) takes fewer forms.
// A number of days that is not finite or does not fit a time.Duration is
// refused: converting it would give an arbitrary time.
func ReadAge(s string) (time.Duration, bool) {
	if d, err := time.ParseDuration(s); err == nil {
		return d, true
	}
	for suffix, unit := range ageUnits {
		n, ok := strings.CutSuffix(s, suffix)
		if !ok {
			continue
		}
		v, err := strconv.ParseFloat(n, 64)
		if err != nil || math.IsNaN(v) || math.Abs(v*float64(unit)) >= math.MaxInt64 {
			return 0, false
		}
		return time.Duration(v * float64(unit)), true
	}
	return 0, false
}

// literals checks what the app wrote into the list for argument a: its
// Choices, its Default where the runner sends it, and the Default of a
// value that fills it. One that no run could send fails here, not on every
// plain run of every person.
func (ck *checker) literals(key string, c *Command, a *Arg) {
	if a.File && a.Kind == ArgEnum { // its Choices are the enum's, not the app's
		ck.bad("%s: File: it sends the file's text, which an enum does not take", key)
		return
	}
	if len(a.Choices) > 0 && (a.File || a.Kind == ArgBool || a.Kind == ArgJSON || a.Kind == ArgObject) {
		ck.bad("%s: Choices are for text, numbers, times and enums; this argument is %s", key, map[bool]string{true: "read from a file", false: a.Kind}[a.File])
		return
	}
	plain := *a
	plain.Choices = nil
	for i, ch := range a.Choices {
		if a.Kind == ArgEnum {
			break // its choices are its values
		}
		if why := ck.word(&plain, ch); why != "" {
			ck.bad("%s: Choices[%d] %s", key, i, why)
		}
	}
	typ := a.Type
	if a.List && !strings.HasPrefix(typ, "[") {
		typ = "[" + typ + "]" // a list made by hand
	}
	leaf := &InputField{Kind: a.Kind, Choices: a.Choices}
	if a.Items != nil {
		leaf = a.Items
	}
	if a.SendDefault && a.Default != nil {
		if why := cmp.Or(ck.literal(a, leaf, typ, a.Default), ck.filesOf(c, a, a.Default)); why != "" {
			ck.bad("%s: Default %s", key, why)
		}
	}
	if s := a.Source; s != nil && ck.list.Values[s.Value] != nil && ck.list.Values[s.Value].Default != nil {
		text := *ck.list.Values[s.Value].Default
		var v any
		_ = json.Unmarshal([]byte(text), &v) // a text that is not JSON holds no field
		if why := cmp.Or(ck.valueText(a, text), ck.filesOf(c, a, v)); why != "" {
			ck.bad("Values[%q].Default %s (it fills %s)", s.Value, why, key)
		}
	}
}

// literal says why v, a plain JSON value, can not be sent for a as a value
// of the GraphQL type typ ("" when it can); leaf is how its innermost
// values are read. A path in front names the place in a list or an object.
func (ck *checker) literal(a *Arg, leaf *InputField, typ string, v any) string {
	inner, required := strings.CutSuffix(typ, "!")
	if v == nil {
		if required {
			return "is null, where the type takes none"
		}
		return ""
	}
	if strings.HasPrefix(inner, "[") {
		item := strings.TrimSuffix(strings.TrimPrefix(inner, "["), "]")
		items := reflect.ValueOf(v)
		if items.Kind() != reflect.Slice {
			return ck.literal(a, leaf, item, v) // one value is a list of it
		}
		for i := range items.Len() {
			if why := ck.literal(a, leaf, item, items.Index(i).Interface()); why != "" {
				return fmt.Sprintf("[%d] %s", i, why)
			}
		}
		return ""
	}
	if in := ck.list.Inputs[inner]; in != nil {
		obj, ok := v.(map[string]any)
		if !ok {
			return "is not an input object (" + inner + ")"
		}
		for _, name := range slices.Sorted(maps.Keys(obj)) {
			f := in.Field(name)
			if f == nil {
				return "has the field " + name + ", which " + inner + " has not"
			}
			if why := ck.literal(a, f, f.Type, obj[name]); why != "" {
				return "." + name + " " + why
			}
		}
		return ""
	}
	one := &Arg{Type: typ, Kind: leaf.Kind, Choices: leaf.Choices, Required: required, Secret: a.Secret, File: a.File}
	if s, ok := v.(string); ok {
		return ck.word(one, s)
	}
	return data(ck.list, one, v)
}

// word says why the text s can not be sent for a, one value of its kind.
func (ck *checker) word(a *Arg, s string) string {
	shown := strconv.Quote(s) + " "
	if a.Secret {
		shown = ""
	}
	switch {
	case a.File:
		return ck.fileText(s, shown)
	case a.Kind == ArgJSON || a.Kind == ArgObject:
		return ""
	case strings.TrimSpace(s) == "" && a.Required && (a.Secret || NamedType(a.Type) == "ID"):
		return "is empty"
	case a.Kind == ArgInt:
		n, ok := ReadWord(a.Kind, s)
		if !ok && NamedType(a.Type) != "Int" && wholeText.MatchString(strings.TrimSpace(s)) {
			break // past int64: a BigInt's
		}
		if !ok {
			return shown + "is not a whole number"
		}
		return data(ck.list, a, n)
	case a.Kind == ArgFloat:
		if _, ok := ReadWord(a.Kind, s); !ok {
			return shown + "is not a number"
		}
	case a.Kind == ArgBool:
		if _, ok := ReadWord(a.Kind, s); !ok {
			return shown + "is not true or false"
		}
	case a.Kind == ArgTime || a.Kind == ArgDate:
		if _, ok := ReadTime(s, a.Kind, IsTrue(ck.list.Flags.Time.Relative), time.Unix(0, 0)); !ok {
			return shown + "is not a " + a.Kind + " (" + TimeForms(ck.list, a.Kind) + ")"
		}
	}
	if _, ok := TakesChoice(ck.list, a, s, time.Unix(0, 0)); !ok {
		return shown + "is not one of its choices"
	}
	return ""
}

// filesOf is fileText of each file argument that is a field of the input
// object v, the default of a.
func (ck *checker) filesOf(c *Command, a *Arg, v any) string {
	for _, f := range c.Args {
		path, under := f.Field, a.Field == ""
		if !under {
			path, under = strings.CutPrefix(f.Field, a.Field+".")
		}
		if !f.File || f.Var != a.Var || !under || path == "" {
			continue
		}
		at := v
		for _, name := range strings.Split(path, ".") {
			obj, _ := at.(map[string]any)
			at = obj[name]
		}
		items, isList := at.([]any)
		if !isList {
			items = []any{at}
		}
		for _, x := range items {
			if s, ok := x.(string); ok {
				if why := ck.word(&Arg{File: true, Secret: a.Secret || f.Secret}, s); why != "" {
					return "." + path + " " + why
				}
			}
		}
	}
	return ""
}

// fileText says why the text s can not be the default of a file argument: a
// default is the text the file would hold, and one that can only be meant
// as the name of a file, or stdin, would be sent as it is without a word.
func (ck *checker) fileText(s, shown string) string {
	name := s == "-"
	if !strings.ContainsAny(s, "\r\n") {
		for _, start := range []string{OrDefault(ck.list.Flags.FileRef, ""), "/", "./", "../", "~/"} {
			name = name || start != "" && strings.HasPrefix(s, start)
		}
	}
	if !name {
		return ""
	}
	return shown + "names a file or stdin, and a default is the text itself, sent as it is; to send a file's, read it in the app's Options.Value and return its text"
}

// wholeText is a whole number of any length.
var wholeText = regexp.MustCompile(`^[+-]?\d+$`)

// MatchChoice is the choice s names: the one written exactly so, else, with
// fold, the one it is in another case. A word that could be two of them
// (Low, of low and LOW) names none.
func MatchChoice(choices []string, s string, fold bool) (string, bool) {
	if slices.Contains(choices, s) {
		return s, true
	}
	found := ""
	for _, ch := range choices {
		if !fold || ch == found || !strings.EqualFold(ch, s) {
			continue
		}
		if found != "" {
			return "", false
		}
		found = ch
	}
	return found, found != ""
}

// TakesChoice is the choice of argument a that s, a text of its kind, names
// (s itself where it has none), and whether there is one: a text's or an
// enum's in any case where the list says so (MatchChoice), any other kind's
// by its value, however it is written (05 and 5, an age and the time it
// means at now).
func TakesChoice(l *List, a *Arg, s string, now time.Time) (choice string, ok bool) {
	if len(a.Choices) == 0 {
		return s, true
	}
	var same func(string) bool
	switch a.Kind {
	case ArgTime, ArgDate:
		relative := IsTrue(l.Flags.Time.Relative)
		t, isTime := ReadTime(s, a.Kind, relative, now)
		same = func(ch string) bool {
			u, ok := ReadTime(ch, a.Kind, relative, now)
			return isTime && ok && t == u
		}
	case ArgInt, ArgFloat:
		v, isNumber := ReadWord(a.Kind, s)
		same = func(ch string) bool {
			w, ok := ReadWord(a.Kind, ch)
			if !isNumber || !ok {
				return false
			}
			if n, exact := v.(json.Number); exact {
				x, _ := n.Float64()
				y, _ := w.(json.Number).Float64()
				return x == y
			}
			return v == w
		}
	default:
		return MatchChoice(a.Choices, s, IsTrue(l.Flags.Enums.CaseInsensitive))
	}
	for _, ch := range a.Choices {
		if ch == s || same(ch) {
			return ch, true
		}
	}
	return "", false
}

// data says why v, a value that is no text, can not be sent for a.
func data(l *List, a *Arg, v any) string {
	if a.Secret || a.File || a.Kind == ArgJSON || a.Kind == ArgObject {
		return ""
	}
	b, _ := json.Marshal(v)
	n, isNumber := v.(float64)
	if i, ok := v.(int64); ok {
		n, isNumber = float64(i), true
	}
	_, isBool := v.(bool)
	isWhole, named := isNumber && n == math.Trunc(n), NamedType(a.Type)
	takes := ""
	switch a.Kind {
	case ArgInt:
		if !isWhole {
			takes = "a whole number"
		} else if named == "Int" && (n < math.MinInt32 || n > math.MaxInt32) {
			takes = "in the range of a GraphQL Int"
		}
	case ArgFloat:
		if !isNumber {
			takes = "a number"
		}
	case ArgBool:
		if !isBool {
			takes = "true or false"
		}
	case ArgString:
		if named == "ID" && !isWhole {
			takes = "text or a whole number"
		} else if l.IsText(named) {
			takes = "text"
		}
	default: // an enum, a time or a date
		takes = "text"
	}
	if takes != "" {
		return string(b) + " is not " + takes
	}
	if _, ok := TakesChoice(&List{}, a, string(b), time.Time{}); !ok {
		return string(b) + " is not one of its choices"
	}
	return ""
}

// TextFits reports whether argument a takes the text of a named value that
// no person typed, as a run reads it.
func TextFits(l *List, a *Arg, text string) bool { return (&checker{list: l}).valueText(a, text) == "" }

// valueText says why the text of a named value that no person typed (its
// Default) can not fill a ("" when it can): it is read as the argument's
// flag would be, but is the value itself, never a file's name or "-".
func (ck *checker) valueText(a *Arg, s string) string {
	switch {
	case a.Bool != nil || a.Invert != nil:
		return ck.word(&Arg{Kind: ArgBool}, s)
	case a.Kind == ArgJSON || a.Kind == ArgObject:
		var v any
		if json.Unmarshal([]byte(s), &v) != nil {
			return strconv.Quote(s) + " is not JSON (a value's text is the value itself, never a file or stdin to read)"
		}
		if HalfPair([]byte(s)) {
			return strconv.Quote(s) + " " + HalfPairFault
		}
		if _, ok := v.(map[string]any); !ok && v != nil && a.Kind == ArgObject {
			return strconv.Quote(s) + " is not a JSON object"
		}
		return ""
	}
	one := *a
	one.Type, one.Required = NamedType(a.Type), a.Required && !a.List
	for _, item := range ListItems(ck.list, a, []string{s}) {
		if EmptyItem(ck.list, a, item) {
			return strconv.Quote(s) + " has an empty item (" + EmptyList + " is an empty list)"
		}
		if why := ck.word(&one, item); why != "" {
			return why
		}
	}
	return ""
}

// PlainList reports whether an argument is a list whose items are words,
// not JSON: its flag repeats, and a value that fills it gives its items.
func (a *Arg) PlainList() bool {
	return a.List && a.Kind != ArgJSON && a.Kind != ArgObject
}

// ValueRepeats reports whether the flag of a value takes several on c: all
// it fills there are plain lists.
func (c *Command) ValueRepeats(value string) bool {
	repeats := false
	for _, a := range c.Args {
		if a.Source == nil || a.Source.Value != value {
			continue
		}
		if !a.PlainList() {
			return false
		}
		repeats = true
	}
	return repeats
}

// EmptyList is the text that gives a list flag or word no items ("[]"),
// where no item may be that text (ListItems).
const EmptyList = "[]"

// ListItems are the items of argument a's words: for a list, each word
// split at its commas as List.Flags.Lists.Comma says (CommaAll every list,
// CommaEnums only a list of enum values). The commas inside JSON are its
// own. An empty item stays one, for the caller to refuse (EmptyItem).
func ListItems(l *List, a *Arg, words []string) []string {
	if !a.List || a.Kind == ArgJSON {
		return words
	}
	return SplitItems(l.Flags.Lists.Comma, words, a.Kind == ArgEnum, a.anyText())
}

// SplitItems is ListItems of a list of the given comma rule; choices says
// whether it is a list of choices, anyText whether an item may be any text.
func SplitItems(comma string, words []string, choices, anyText bool) []string {
	splits := comma == CommaAll || comma == CommaEnums && choices
	switch {
	case len(words) == 1 && strings.TrimSpace(words[0]) == EmptyList && (splits || !anyText):
		return []string{}
	case !splits:
		return words
	}
	var out []string
	for _, w := range words {
		for _, p := range strings.Split(w, ",") {
			out = append(out, strings.TrimSpace(p))
		}
	}
	return out
}

// EmptyItem reports whether an item of ListItems is a mistake for being
// empty, not a value (an unset variable, "a,,b"): any where the list splits
// at commas or takes no text of any kind. Only where one word is one item of
// text is "" the text it is.
func EmptyItem(l *List, a *Arg, item string) bool {
	comma := l.Flags.Lists.Comma
	return strings.TrimSpace(item) == "" && a.PlainList() && (comma == CommaAll || !a.anyText())
}

// anyText reports whether an argument's value may be any text.
func (a *Arg) anyText() bool { return a.Kind == ArgString && len(a.Choices) == 0 }

// PlainValue is a value written in a schema or a document (a default) as a
// plain JSON value: an empty list is an empty list, never nil (no value),
// and a whole number past int64 keeps its digits (json.Number).
func PlainValue(v *ast.Value) any {
	if v == nil {
		return nil
	}
	switch v.Kind {
	case ast.ListValue:
		out := make([]any, len(v.Children))
		for i, x := range v.Children {
			out[i] = PlainValue(x.Value)
		}
		return out
	case ast.ObjectValue:
		out := make(map[string]any, len(v.Children))
		for _, x := range v.Children {
			out[x.Name] = PlainValue(x.Value)
		}
		return out
	}
	if x, err := v.Value(nil); err == nil {
		return x
	}
	if v.Kind == ast.IntValue {
		return json.Number(v.Raw)
	}
	return v.Raw // a number no float64 holds
}
