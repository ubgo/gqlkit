package commands

import (
	"bytes"
	"cmp"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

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
//     words, a value's text) is read as the argument's kind, and names a
//     file or stdin only where a person typed it (typedText); data (a Call
//     variable, a JSON field, what a lookup found) follows the same rules, so one value is
//     accepted or refused, and sends the same variable, whichever way it
//     comes in. An empty or blank required secret or required ID is
//     refused, by every way.
//   - admitCall checks a call's variables once they are gathered: every
//     input object and list of them against its type in List.Inputs at
//     every depth (admitInputs), every input-object field as its flag
//     would be, required arguments and fields at every depth, null where
//     the type takes none, and a page size below 1.
//     It runs before anything is looked up, and again on what a lookup
//     adds (gatherInTurns, turns.go).
//   - admitTyped (instage_walk.go) is the one walk of a value over its
//     GraphQL type, for an argument, an input object's field and an api
//     graphql variable alike: list levels, input objects, null, required
//     fields and the scalar at the end.
//   - admitSelect reads --select's text, and admitSelectPaged refuses one
//     the pages of a paged run cannot be read by.
//   - admitArgv refuses a secret given on the command line before anything
//     is read; itemCount is --limit (1 or more); admitCustom checks a
//     custom command's declared flags, its int and bool ones read here
//     as an argument's are (Flags.Int and Flags.Bool read them the same
//     way); admitVars reads api graphql's --var NAME=VALUE and
//     --var-stdin NAME (varValue reads the text as a flag of the type the
//     document declares, where the list knows it, else as JSON when it
//     parses, else as text; admitVarTypes checks it as a field of that type;
//     a variable passed to a secret argument only from stdin); admitSelect
//     checks --select is the contents of one selection set.
//   - asServed (instage_served.go) is the call as the server acts on it,
//     its defaults in place at every depth, for a confirmation to judge.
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
	// inText is text a person typed: a flag's (a named value's too), a
	// positional word, the items of a list flag or a variadic positional.
	// Only it may name a file or stdin (typedText).
	inText inWay = iota
	// inReadText is a value's flag whose file or stdin is read already, its
	// list items apart (admitTypedValues).
	inReadText
	// inValueText is a named value's text no person typed: the app's
	// setting, a default, what a lookup found. It is the value itself: an
	// answer that could name a file would have it read and sent.
	inValueText
	// inStdin is a secret's text read by --<flag>-stdin.
	inStdin
	// inPrompt is a secret's text typed at the no-echo prompt.
	inPrompt
	// inData is a value given as data: a Ctx.Call or CallAll variable, a
	// field of an input object's JSON, a default. Go code may have made it
	// (goValue).
	inData
	// inPicked is the data a list lookup found for the argument: as inData,
	// and text is read as the flag's is (pickedValue).
	inPicked
)

// inValue is one value coming in for an argument.
type inValue struct {
	way inWay
	// words is the text (every way but inData and inPicked): one word, or a list's
	// items when items is set.
	words []string
	items bool
	// data is the value of inData and inPicked.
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
	case inData, inPicked:
		if v, err = goValue(a.Name, in.data, 0); err != nil {
			return nil, err
		}
		if in.way == inPicked {
			if v, err = inv.pickedValue(a, v, label); err != nil {
				return nil, err
			}
		}
		return inv.admitData(a, v, label)
	case inStdin, inPrompt:
		v, err = admitSecret(a, in.words[0], in.way, label)
	default:
		v, err = inv.admitText(a, in, label)
	}
	if err == nil && (v == nil || !in.items && a.List && takesJSON(a)) {
		// Null, or the JSON of a whole list: checked over its type as data
		// is, each item and null.
		return inv.admitData(a, v, label)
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
		return inv.admitItems(a, in, label)
	}
	s := in.words[0]
	if err := emptySecret(a, s, in.way, label); err != nil {
		return nil, err
	}
	s, err := inv.typedText(a, in.way, s)
	if err != nil {
		return nil, err
	}
	return inv.admitWord(a, s, label)
}

// typedText is the text a word stands for: what its file or stdin holds,
// where a person typed the name of one for an argument that takes it.
func (inv *invocation) typedText(a *commandspec.Arg, way inWay, s string) (string, error) {
	switch {
	case way != inText:
		return s, nil
	case a.File:
		return inv.readFileArg(a, s)
	case takesJSON(a):
		return inv.readRef(a, s)
	}
	return s, nil
}

// admitItems reads a list's items, one text each: an inner list of a list
// of lists is walked as its type (an input object's items once the call is
// gathered: admitInputs), a list of input objects gives its items, and an
// empty required ID is refused.
func (inv *invocation) admitItems(a *commandspec.Arg, in inValue, label specText) (any, error) {
	out := []any{} // no items is an empty list, never null
	item := itemType(listType(a))
	at := place{at: label}
	if label == specText(argLabel(a)) && a.Positional > 0 {
		at.at = specText(commandspec.EnvName(a.Name)) // IDS[1], not "IDS (or --ids)[1]"
	}
	w := &typeWalk{}
	words := in.words
	if in.way != inReadText {
		words = commandspec.ListItems(inv.list, a, words)
	}
	if slices.ContainsFunc(in.words, func(s string) bool { return commandspec.ListForID(a, s) }) {
		return nil, usage("%s takes one ID at a time, not a JSON list of them; give each on its own", label)
	}
	for i, s := range words {
		if err := emptySecret(&commandspec.Arg{Type: item, Required: strings.HasSuffix(item, "!")}, s, inText, at.nth(i).at); err != nil {
			return nil, err
		}
		if in.way != inReadText && commandspec.EmptyItem(inv.list, a, s) {
			return nil, emptyItem(label)
		}
		s, err := inv.typedText(a, in.way, s)
		if err != nil {
			return nil, err
		}
		v, err := inv.admitWord(a, s, label)
		if err == nil && a.Kind == commandspec.ArgJSON && !inv.walkedLater(a) {
			v, err = inv.admitTyped(w, leafOf(a), item, v, at.nth(i))
		}
		if err != nil {
			return nil, err
		}
		if list, ok := v.([]any); ok && inv.list.ObjectItems(a) {
			out = append(out, list...) // a list can be no object: its items are
			continue
		}
		out = append(out, v)
	}
	return out, w.nullHere()
}

// emptyItem refuses a list's item with no text where that is no value: sent
// or dropped, an unset variable would change what a filter or a mutation is
// about.
func emptyItem(label specText) error {
	return usage("%s has an empty item: take it out, or give %s alone for an empty list", label, specText(commandspec.EmptyList))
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
		return nil, secretNotJSON(label, err)
	}
	if err := objectOnly(a, v, label); err != nil {
		return nil, err
	}
	return v, nil
}

// takesJSON reports whether an argument's text is JSON.
func takesJSON(a *commandspec.Arg) bool {
	return a.Kind == commandspec.ArgJSON || a.Kind == commandspec.ArgObject
}

// secretNotJSON refuses a secret that is not the JSON its argument takes.
func secretNotJSON(label specText, err error) error {
	if errors.Is(err, output.ErrHalf) {
		return halfText(label)
	}
	return usage("%s takes JSON; what it read is not JSON (not shown: it is secret)", label)
}

// admitStart looks at the start of stdin before a's JSON is read from it,
// and refuses one whose first character cannot begin a JSON value: no more
// is read (a stream may be big, never end, or be a terminal's).
func (inv *invocation) admitStart(a *commandspec.Arg, label specText) error {
	if !takesJSON(a) {
		return nil
	}
	head, starts, err := inv.jsonStart()
	if err != nil || starts {
		return err
	}
	if a.Secret {
		return cmp.Or(utf8Text(specText("--"+a.Flag+"-stdin"), head), secretNotJSON(label, nil))
	}
	if err := utf8Text(label, head); err != nil {
		return err
	}
	_, err = decodeInput([]byte(head))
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
	if err := utf8Text(label, s); err != nil {
		return nil, err
	}
	if a.File {
		return s, nil
	}
	switch a.Kind {
	case commandspec.ArgInt, commandspec.ArgFloat, commandspec.ArgBool:
		v, ok := commandspec.ReadWord(a.Kind, s)
		if !ok && a.Kind == commandspec.ArgInt && a.Type != "" {
			// A GraphQL argument (not a custom command's Go int flag): a
			// whole number past int64 is a BigInt's, sent exactly.
			v, ok = bigWhole(s)
		}
		if !ok {
			return nil, usage("%s takes %s", label, kindNoun[a.Kind])
		}
		return v, cmp.Or(intRange(a, v, label), inv.amongChoices(a, s, label))
	case commandspec.ArgTime, commandspec.ArgDate:
		v, err := inv.admitWhen(label, s, a.Kind)
		return v, cmp.Or(err, inv.amongChoices(a, s, label))
	case commandspec.ArgJSON, commandspec.ArgObject:
		v, err := decodeInput([]byte(s))
		if err != nil {
			return nil, notJSON(label, err)
		}
		if err := objectOnly(a, v, label); err != nil {
			return nil, err
		}
		return v, nil
	}
	return inv.choice(a, s, label)
}

// choice is the choice a text or an enum value names, as the app wrote it
// (the text itself where the argument has none).
func (inv *invocation) choice(a *commandspec.Arg, s string, label specText) (any, error) {
	ch, ok := commandspec.TakesChoice(inv.list, a, s, inv.clock())
	if !ok || a.Kind == commandspec.ArgEnum && len(a.Choices) == 0 {
		return nil, notAChoice(label, a.Choices)
	}
	return ch, nil
}

// amongChoices refuses a number or a time that is none of the argument's
// choices (Arg.Choices); s is the text it was given as.
func (inv *invocation) amongChoices(a *commandspec.Arg, s string, label specText) error {
	_, err := inv.choice(a, s, label)
	return err
}

// kindNoun is what a whole number, a number and a bool take, in words.
var kindNoun = map[string]specText{commandspec.ArgInt: "a whole number", commandspec.ArgFloat: "a number", commandspec.ArgBool: "true or false"}

// byteOrderMark is U+FEFF at the start of a text.
const byteOrderMark = "\ufeff"

// decodeInput reads a JSON value given as input with every number exact
// (a json.Number), so a long decimal or a big id goes out as typed. A
// byteOrderMark before it, which some editors and shells write, is
// skipped. Half of a surrogate pair is output.ErrHalf.
func decodeInput(raw []byte) (any, error) {
	v, err := output.Decode(bytes.TrimPrefix(raw, []byte(byteOrderMark)))
	if err != nil {
		return nil, err
	}
	if commandspec.HalfPair(raw) {
		return nil, output.ErrHalf
	}
	return output.Exact(v), nil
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
func objectOnly(a *commandspec.Arg, v any, label specText) error {
	if _, ok := v.(map[string]any); ok || v == nil || a.Kind != commandspec.ArgObject {
		return nil
	}
	return usage("%s takes a JSON object", label)
}

// clock is a call's one "now" (buildVars reads it): an age means the same
// time wherever it is read, as it comes in, as a choice and once the call
// is gathered.
func (inv *invocation) clock() time.Time {
	if at, ok := inv.now.held(); ok {
		return at
	}
	return inv.app.now()
}

// admitWhen reads a time or a date (commandspec.ReadTime).
func (inv *invocation) admitWhen(label specText, s, kind string) (any, error) {
	if t, ok := commandspec.ReadTime(s, kind, commandspec.IsTrue(inv.list.Flags.Time.Relative), inv.clock()); ok {
		return t, nil
	}
	noun := specText("time")
	if kind == commandspec.ArgDate {
		noun = "date"
	}
	return nil, usage("%s takes a %s (%s)", label, noun, specText(commandspec.TimeForms(inv.list, kind)))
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

// itemCount is the runner's --limit: 1 or more, so "--limit 0" is an
// error and not silently every item. A page-size argument takes the same
// (pageSizeOK).
type itemCount int

func (n *itemCount) String() string { return strconv.Itoa(int(*n)) }

func (n *itemCount) Set(s string) error {
	v, ok := commandspec.ReadWord(commandspec.ArgInt, s)
	whole, _ := v.(int64)
	if size := int(whole); !ok || int64(size) != whole || !pageSizeOK(size) {
		return takesError{pageSizeNoun}
	}
	*n = itemCount(whole)
	return nil
}

func (n *itemCount) Type() string { return commandspec.ArgInt }

// pageSizeNoun is what --limit and a page-size argument take.
const pageSizeNoun = "a whole number, 1 or more"

// pageSizeOK reports whether n is a page size: 1 or more.
func pageSizeOK(n int) bool { return n >= 1 }
