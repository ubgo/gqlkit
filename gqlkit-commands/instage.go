package commands

import (
	"bytes"
	"encoding/json"
	"math"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The input stage. Every value a run takes comes through here once,
// whichever way it comes in: a flag, a positional word, a named value, a
// resolver's hidden flag, an input object's JSON (inline, @file, a path,
// stdin), a secret's --<flag>-stdin or prompt, a Ctx.Call or CallAll
// variable, a field of an input object, the runner's --limit and a custom
// command's declared flags (an int or bool one's text included) and api
// graphql's --var. Its contract:
//
//   - admit checks and normalises one value of one argument. Text (argv
//     words, a value's text) is read as the argument's kind; data (a Call
//     variable, a JSON field) follows the same rules, so one value is
//     accepted or refused, and sends the same variable, whichever way it
//     comes in. An empty or blank required secret or required ID is
//     refused, by every way.
//   - admitCall checks a call's variables once they are gathered: every
//     input object and list of them against its type in List.Inputs at
//     every depth (admitInputs), every input-object field as its flag
//     would be, required arguments and fields at every depth, null where
//     the type takes none, and a page size below 1.
//   - admitTyped (instage_walk.go) is the one walk of a value over its
//     GraphQL type, for an argument, an input object's field and an api
//     graphql variable alike: list levels, input objects, null, required
//     fields and the scalar at the end.
//   - admitArgv refuses a secret given on the command line before anything
//     is read; itemCount is --limit (1 or more); admitCustom checks a
//     custom command's declared flags, its int and bool ones read here
//     as an argument's are (Flags.Int and Flags.Bool read them the same
//     way); admitVars reads api graphql's --var NAME=VALUE and
//     --var-stdin NAME (text where the document declares the variable a
//     String or ID, else JSON when it parses, else text; a variable passed
//     to a secret argument of the list only from stdin; one the document
//     declares a built-in scalar or an input object of List.Inputs is
//     admitted as a field of that type, admitVarTypes); admitSelect
//     checks --select is the contents of one selection set.
//   - A replaced or wrapped command's words and variables go through the
//     same checks as the generated command's, before its Go code runs
//     (runEntry, admitGenerated).
//
// Nothing outside the stage's files parses an argument's text (strconv,
// time), matches an enum or a choice, or walks List.Inputs:
// TestInputStageHasNoBypass refuses it.

// inWay is the way a value came in.
type inWay int

const (
	// inText is text from argv or a named value: a flag's text, a
	// positional word, the items of a list flag or a variadic positional.
	inText inWay = iota
	// inStdin is a secret's text read by --<flag>-stdin.
	inStdin
	// inPrompt is a secret's text typed at the no-echo prompt.
	inPrompt
	// inData is a value given as data: a Ctx.Call or CallAll variable, or
	// a field of an input object's JSON.
	inData
)

// inValue is one value coming in for an argument.
type inValue struct {
	way inWay
	// words is the text (inText, inStdin, inPrompt): one word, or a list's
	// items when items is set.
	words []string
	items bool
	// data is the value of inData.
	data any
	// label names the value in an error; "" is the argument's flag.
	label specText
}

// admit checks and normalises one value of argument a (see the stage's
// contract above).
func (inv *invocation) admit(a *commandspec.Arg, in inValue) (any, error) {
	label := in.label
	if label == "" {
		label = specText(argLabel(a))
	}
	var v any
	var err error
	switch in.way {
	case inData:
		return inv.admitData(a, in.data, label)
	case inStdin, inPrompt:
		v, err = admitSecret(a, in.words[0], in.way, label)
	default:
		v, err = inv.admitText(a, in, label)
	}
	if err == nil && v == nil {
		return inv.admitData(a, v, label) // JSON null: where the type takes it
	}
	return v, err
}

// admitText is admit of text: argv words or a named value's.
func (inv *invocation) admitText(a *commandspec.Arg, in inValue, label specText) (any, error) {
	switch {
	case a.Bool != nil || a.Invert != nil || a.Kind == commandspec.ArgBool && !a.List && !in.items:
		b, err := inv.admitWord(&commandspec.Arg{Kind: commandspec.ArgBool}, in.words[0], label)
		if err != nil {
			return nil, err
		}
		switch {
		case a.Bool != nil && b.(bool):
			return a.Bool.True, nil
		case a.Bool != nil:
			return a.Bool.False, nil
		case a.Invert != nil:
			return !b.(bool), nil
		}
		return b, nil
	case in.items:
		return inv.admitItems(a, in.words, label)
	}
	if err := emptySecret(a, in.words[0], in.way, label); err != nil {
		return nil, err
	}
	return inv.admitWord(a, in.words[0], label)
}

// admitItems reads a list's items, one text each: an inner list of a list
// of lists is walked as its type (an input object's items once the call is
// gathered: admitInputs), and an empty required ID is refused.
func (inv *invocation) admitItems(a *commandspec.Arg, words []string, label specText) (any, error) {
	out := []any{} // no items is an empty list, never null
	item := itemType(listType(a))
	at := place{at: label}
	if label == specText(argLabel(a)) && a.Positional > 0 {
		at.at = specText(commandspec.EnvName(a.Name)) // IDS[1], not "IDS (or --ids)[1]"
	}
	w := &typeWalk{}
	if a.Kind != commandspec.ArgJSON { // the commas inside JSON are its own
		words = commaItems(inv.list.Flags.Lists.Comma, words, a.Kind == commandspec.ArgEnum)
	}
	for i, s := range words {
		if err := emptySecret(&commandspec.Arg{Type: item, Required: strings.HasSuffix(item, "!")}, s, inText, at.nth(i).at); err != nil {
			return nil, err
		}
		v, err := inv.admitWord(a, s, label)
		if err == nil && a.Kind == commandspec.ArgJSON && !inv.walkedLater(a) {
			v, err = inv.admitTyped(w, leafOf(a), item, v, at.nth(i))
		}
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, w.nullHere()
}

// commaItems splits the items of a list flag at commas as
// List.Flags.Lists.Comma (comma) says: CommaAll splits every list, CommaEnums
// only a list of choices (enum).
func commaItems(comma string, items []string, choices bool) []string {
	switch comma {
	case commandspec.CommaAll:
	case commandspec.CommaEnums:
		if !choices {
			return items
		}
	default:
		return items
	}
	var out []string
	for _, it := range items {
		for _, p := range strings.Split(it, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

// admitSecret takes a secret's text read from stdin or a prompt. An empty
// one, when required, is a mistake (an unset variable piped in, Enter at
// the prompt), not a secret to send. A JSON or input-object one is
// decoded; a text that is not JSON is refused without showing it.
func admitSecret(a *commandspec.Arg, s string, way inWay, label specText) (any, error) {
	if err := emptySecret(a, s, way, label); err != nil {
		return nil, err
	}
	if !takesJSON(a) {
		return s, nil
	}
	v, err := decodeInput([]byte(s))
	if err != nil {
		return nil, secretNotJSON(label)
	}
	if err := objectOnly(a, v); err != nil {
		return nil, err
	}
	return v, nil
}

// takesJSON reports whether an argument's text is JSON.
func takesJSON(a *commandspec.Arg) bool {
	return a.Kind == commandspec.ArgJSON || a.Kind == commandspec.ArgObject
}

// secretNotJSON refuses a secret that is not the JSON its argument takes.
func secretNotJSON(label specText) error {
	return usage("%s takes JSON; what it read is not JSON (not shown: it is secret)", label)
}

// jsonHead is how much of a JSON input is looked at before the rest is
// read.
const jsonHead = 512

// admitStart looks at the start of stdin before a's JSON is read from it,
// and refuses one whose first character cannot begin a JSON value: no more
// is read (a stream may be big, or never end). Any other start is let
// through: it may be JSON, or another message says better what is wrong.
func (inv *invocation) admitStart(a *commandspec.Arg, label specText) error {
	if !takesJSON(a) || inv.stdinTaken != nil {
		return nil
	}
	head, err := inv.await(func() (string, error) {
		// What stops it (the end, a read error) is met again by readStdin.
		b, _ := inv.reader().Peek(jsonHead)
		return string(b), nil
	})
	if err != nil {
		return err
	}
	start := strings.TrimLeft(strings.TrimPrefix(head, byteOrderMark), " \t\r\n")
	for i, r := range start {
		if r == utf8.RuneError && (len(head) < jsonHead || len(start)-i >= utf8.UTFMax) {
			return nil // not UTF-8, unless the look cut a character
		}
	}
	if start == "" || strings.IndexByte("{[\"-0123456789tfn", start[0]) >= 0 {
		return nil
	}
	if a.Secret {
		return secretNotJSON(label)
	}
	_, size := utf8.DecodeRuneInString(start)
	_, err = decodeInput([]byte(head[:len(head)-len(start)+size]))
	return notJSON(label, err)
}

// emptySecret refuses a required secret that came empty or only spaces,
// in the words of the way it came in, and a required ID that did: an
// unset variable piped in, Enter at the prompt or `--id=` is a mistake,
// not a value to send.
func emptySecret(a *commandspec.Arg, s string, way inWay, label specText) error {
	if strings.TrimSpace(s) != "" || !a.Required {
		return nil
	}
	if !a.Secret {
		if strings.TrimSuffix(a.Type, "!") != idType {
			return nil
		}
		return usage("%s is empty; it is a required ID", label)
	}
	switch way {
	case inStdin:
		return usage("--%s-stdin read nothing (or only spaces); %s is required", specText(a.Flag), specText(secretLabel(a)))
	case inPrompt:
		return usage("nothing typed for the %s (or only spaces); it is required", specText(secretLabel(a)))
	}
	return usage("%s is empty (or only spaces); it is a required secret", label)
}

// idType is GraphQL's ID scalar.
const idType = "ID"

// admitWord converts one text to the argument's kind.
func (inv *invocation) admitWord(a *commandspec.Arg, s string, label specText) (any, error) {
	if a.File {
		text, err := inv.readFileArg(a, s)
		if err != nil {
			return nil, err
		}
		return text, utf8Text(label, text)
	}
	if !takesJSON(a) { // which may name a file
		if err := utf8Text(label, s); err != nil {
			return nil, err
		}
	}
	switch a.Kind {
	case commandspec.ArgInt, commandspec.ArgFloat, commandspec.ArgBool:
		v, ok := wordAs(a.Kind, s)
		if !ok && a.Kind == commandspec.ArgInt && a.Type != "" {
			// A GraphQL argument (not a custom command's Go int flag): a
			// whole number past int64 is a BigInt's, sent exactly.
			v, ok = bigWhole(s)
		}
		if !ok {
			return nil, usage("%s takes %s", label, kindNoun[a.Kind])
		}
		return v, intRange(a, v, label)
	case commandspec.ArgEnum:
		if ch, ok := matchChoice(a.Choices, s, commandspec.IsTrue(inv.list.Flags.Enums.CaseInsensitive)); ok {
			return ch, nil
		}
		return nil, notAChoice(label, a.Choices)
	case commandspec.ArgTime, commandspec.ArgDate:
		return inv.admitWhen(label, s, a.Kind)
	case commandspec.ArgJSON, commandspec.ArgObject:
		text, err := inv.readRef(a, s)
		if err != nil {
			return nil, err
		}
		if err := utf8Text(label, text); err != nil {
			return nil, err
		}
		v, err := decodeInput([]byte(text))
		if err != nil {
			return nil, notJSON(label, err)
		}
		if err := objectOnly(a, v); err != nil {
			return nil, err
		}
		return v, nil
	}
	if _, ok := matchChoice(a.Choices, s, false); len(a.Choices) > 0 && !ok {
		return nil, notAChoice(label, a.Choices)
	}
	return s, nil
}

// kindNoun is what a whole number, a number and a bool take, in words.
var kindNoun = map[string]specText{commandspec.ArgInt: "a whole number", commandspec.ArgFloat: "a number", commandspec.ArgBool: "true or false"}

// wordAs reads one text as a whole number (int64), a finite number
// (the exact json.Number typed) or a bool, the spaces around it ignored; ok is false when it
// is not one.
func wordAs(kind, s string) (any, bool) {
	s = strings.TrimSpace(s)
	switch kind {
	case commandspec.ArgInt:
		n, err := strconv.ParseInt(s, 10, 64)
		return n, err == nil
	case commandspec.ArgFloat:
		// Checked as a float64, sent with the digits typed: a long decimal
		// keeps them (the server's scalar decides its own precision).
		n, ok := decimal(s)
		_, err := strconv.ParseFloat(s, 64)
		return n, ok && err == nil
	case commandspec.ArgBool:
		b, err := strconv.ParseBool(s)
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

// byteOrderMark is U+FEFF at the start of a text.
const byteOrderMark = "\ufeff"

// decodeInput reads a JSON value given as input with every number exact
// (a json.Number), so a long decimal or a big id goes out as typed. A
// byteOrderMark before it, which some editors and shells write, is
// skipped.
func decodeInput(raw []byte) (any, error) {
	v, err := output.Decode(bytes.TrimPrefix(raw, []byte(byteOrderMark)))
	if err != nil {
		return nil, err
	}
	return output.Exact(v), nil
}

// matchChoice is the choice s names: exactly, or in any case with fold.
func matchChoice(choices []string, s string, fold bool) (string, bool) {
	for _, ch := range choices {
		if ch == s || fold && strings.EqualFold(ch, s) {
			return ch, true
		}
	}
	return "", false
}

// notAChoice refuses a value outside an argument's or a flag's choices.
func notAChoice(label specText, choices []string) error {
	choices, more := commandspec.ShownChoices(choices)
	if more > 0 {
		// The words of commandspec.ChoicesMore, as help says them.
		return usage("%s must be one of %s, ... (%s more; shell completion or describe --json lists them all)", label, joined(choices, ", "), figure(more))
	}
	return usage("%s must be one of %s", label, joined(choices, ", "))
}

// objectOnly refuses an input object's JSON that is not an object (null
// is the object left out).
func objectOnly(a *commandspec.Arg, v any) error {
	if _, ok := v.(map[string]any); ok || v == nil || a.Kind != commandspec.ArgObject {
		return nil
	}
	return usage("%s takes a JSON object", specText(argLabel(a)))
}

// admitWhen reads a time or a date. A time takes RFC 3339, a date or an
// age: "24h", "7d", "2w" (or "-7d") mean that long before now, "+7d" that
// long after it. A date takes the same and sends the day (YYYY-MM-DD).
func (inv *invocation) admitWhen(label specText, s, kind string) (any, error) {
	layout, noun := time.RFC3339, specText("time")
	if kind == commandspec.ArgDate {
		layout, noun = time.DateOnly, specText("date")
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		if kind == commandspec.ArgTime {
			layout = time.RFC3339Nano
		}
		return t.Format(layout), nil
	}
	if t, err := time.Parse(time.DateOnly, s); err == nil {
		return t.Format(layout), nil
	}
	if t, ok := inv.relativeTime(s); ok {
		return t.Format(layout), nil
	}
	return nil, usage("%s takes a %s (%s)", label, noun, specText(commandspec.TimeForms(inv.list, kind)))
}

// relativeTime reads an age when List.Flags.Time.Relative is on: no sign
// or "-" is that long ago, "+" that long ahead. A negative age is refused,
// so "--24h" cannot mean the future.
func (inv *invocation) relativeTime(s string) (time.Time, bool) {
	if !commandspec.IsTrue(inv.list.Flags.Time.Relative) {
		return time.Time{}, false
	}
	sign := time.Duration(-1)
	switch {
	case strings.HasPrefix(s, "+"):
		sign, s = 1, s[1:]
	case strings.HasPrefix(s, "-"):
		s = s[1:]
	}
	d, ok := parseAge(s)
	if !ok || d < 0 || strings.HasPrefix(s, "+") || strings.HasPrefix(s, "-") {
		return time.Time{}, false
	}
	return inv.app.now().Add(sign * d).UTC(), true
}

// Units of an age ("7d", "2w") that time.ParseDuration does not know.
const (
	day  = 24 * time.Hour
	week = 7 * day
)

// ageUnits are the suffixes of an age that time.ParseDuration does not know.
var ageUnits = map[string]time.Duration{"d": day, "w": week}

// parseAge reads a Go duration or a number of days ("7d") or weeks ("2w").
// A number of days that is not finite or does not fit a time.Duration is
// refused: converting it would give an arbitrary time.
func parseAge(s string) (time.Duration, bool) {
	if d, err := time.ParseDuration(s); err == nil {
		return d, true
	}
	for suffix, unit := range ageUnits {
		n, ok := strings.CutSuffix(s, suffix)
		if !ok {
			continue
		}
		v, err := strconv.ParseFloat(n, 64)
		if err != nil || math.IsNaN(v) || math.Abs(v*float64(unit)) > math.MaxInt64 {
			return 0, false
		}
		return time.Duration(v * float64(unit)), true
	}
	return 0, false
}

// admitData checks and normalises a value given as data, not as text: a
// string is read as the flag's text would be (an enum in any case where
// the list allows it, a time's age, "5" for a whole number); a number,
// bool or time.Time must fit the kind; a list's items are checked one by
// one, at every level, and null is refused where the type takes none
// (admitTyped). label names the value in an error
// (input.shelves[0].label, status).
func (inv *invocation) admitData(a *commandspec.Arg, v any, label specText) (any, error) {
	if inv.walkedLater(a) {
		return v, nil
	}
	w := &typeWalk{}
	if v == nil {
		if strings.HasSuffix(a.Type, "!") {
			w.nulls = []place{{at: label}}
		}
		return nil, w.nullHere()
	}
	if s, ok := v.(string); ok {
		if err := emptySecret(a, s, inData, label); err != nil {
			return nil, err
		}
	}
	if !a.List {
		return inv.admitDataItem(a, v, label)
	}
	n, err := inv.admitTyped(w, leafOf(a), listType(a), v, place{at: label})
	if err != nil {
		return nil, err
	}
	return n, w.nullHere()
}

// walkedLater reports whether an argument's value is walked over its type
// once the call is gathered (admitInputs), so the error can name the flag
// that gave each part: an input object, a list of them, and a field that
// is a list of lists.
func (inv *invocation) walkedLater(a *commandspec.Arg) bool {
	return inv.isInput(a) || a.Field != "" && a.List && a.Kind == commandspec.ArgJSON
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

// itemCount is the runner's --limit: 1 or more, so "--limit 0" is an
// error and not silently every item. A page-size argument takes the same
// (pageSizeOK).
type itemCount int

func (n *itemCount) String() string { return strconv.Itoa(int(*n)) }

func (n *itemCount) Set(s string) error {
	v, err := strconv.Atoi(s)
	if err != nil || !pageSizeOK(v) {
		return takesError{pageSizeNoun}
	}
	*n = itemCount(v)
	return nil
}

func (n *itemCount) Type() string { return commandspec.ArgInt }

// pageSizeNoun is what --limit and a page-size argument take.
const pageSizeNoun = "a whole number, 1 or more"

// pageSizeOK reports whether n is a page size: 1 or more.
func pageSizeOK(n int) bool { return n >= 1 }
