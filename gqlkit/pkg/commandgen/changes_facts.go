package commandgen

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// flagFacts is what one flag, word or field of an input object takes.
type flagFacts struct {
	arg    string // the argument's name, "" for a flag of the list's own
	of     string // the argument of the API it belongs to
	field  string // its path in that argument, an input object
	word   string // the word or the value it also gives (surface.given)
	needed need
	sent   bool // a whole object every run sends, by its own flag or its fields'
	fields bool // a whole object whose fields have flags too
	typ    string
	reads  string // how a plain value of it is read (readKind)
	enum   bool
	object bool   // its named type is an input object
	splits bool   // each value is cut at its commas
	how    string // how its value is given: a switch, a file, or ""
	sends  string // what a switch sends when it is on
	off    string // what one with two values sends when it is false
	values []string
	def    string // its default as JSON, "" for none
	// appFills says that the app's own settings may give it (Options.Value).
	appFills bool
	unsaid   bool // it has a default the list does not give
	noEmpty  bool // an empty text is refused: a required ID (needsID)
	json     bool // its value is JSON, which has numbers and nulls
}

// need is when a run needs a flag: never (""), always, or " when x is
// given".
type need string

const always need = "always"

// when is the condition of a need, "" for none.
func (n need) when() string {
	if n == always {
		return ""
	}
	return string(n)
}

// factDiff is one difference of what a flag, word or field takes; what
// names the difference alike for the flag and for the JSON of one field.
type factDiff struct {
	kind, what, text string
	breaks           bool
	scalar           string // the type that is read another way, for that change
}

// factDiffs are the differences of one flag, word or field. A type an
// older list does not give says nothing.
func factDiffs(was, now flagFacts) []factDiff {
	var out []factDiff
	add := func(kind, what string, breaks bool, format string, args ...any) {
		out = append(out, factDiff{kind: kind, what: what, breaks: breaks, text: fmt.Sprintf(format, args...)})
	}
	if text := nowNeeded(was, now); text != "" {
		add(ChangeRequired, "required", true, "%s", text)
	}
	before, after := typeText(was), typeText(now)
	same, takesOld := sameType(was, now)
	switch {
	case before == "" || after == "":
	case was.how != now.how:
		add(ChangeType, before+" > "+after, true, "takes %s, was %s", cmp.Or(now.how, after), cmp.Or(was.how, before))
	case !same:
		add(ChangeType, before+" > "+after, !takesOld, "takes %s, was %s", after, before)
	case was.sends != now.sends:
		add(ChangeValues, "sends", true, "sends %s, was %s", now.sends, was.sends)
	case was.off != now.off && was.off != "" && now.off != "":
		add(ChangeValues, "sends", true, "sends %s when false, was %s", now.off, was.off)
	case readOtherwise(was, now):
		add(ChangeType, "reads", was.reads != commandspec.ArgInt || now.reads != commandspec.ArgFloat, "is read as %s, was %s", readText(now.reads), readText(was.reads))
		out[len(out)-1].scalar = commandspec.NamedType(now.typ)
	}
	if before != "" && after != "" && was.how == now.how && (same || takesOld) {
		if text := goneValues(was, now); text != "" {
			add(ChangeValues, "values", true, "%s", text)
		}
		for _, d := range goneForms(was, now) {
			add(ChangeValues, d.what, true, "%s", d.text)
		}
	}
	// A run that had to give a value, or has to now, never leaves it out.
	if was.def != now.def && !was.unsaid && was.needed == "" && now.needed == "" {
		add(ChangeDefault, "default", true, "is %s when left out, was %s", cmp.Or(now.def, "not sent"), cmp.Or(was.def, "not sent"))
	}
	return out
}

// The whats of goneForms.
const (
	whatEmpty  = "empty"
	whatNumber = "number"
	whatNull   = "null"
)

// goneForms are the values of a type that reads as text or a list as it did
// and takes less: an empty text where a required ID is now, and in JSON a
// number where an ID was, and null for an item of a list.
func goneForms(was, now flagFacts) []factDiff {
	var out []factDiff
	named := func(f flagFacts) string { return commandspec.NamedType(f.typ) }
	text := func(name string) bool { return name == idType || name == "String" }
	if now.noEmpty && !was.noEmpty && text(named(was)) && nowNeeded(was, now) == "" {
		out = append(out, factDiff{what: whatEmpty, text: "no longer takes an empty value: it is a required ID"})
	}
	if was.json && now.json && named(was) == idType && named(now) == "String" {
		out = append(out, factDiff{what: whatNumber, text: "takes text, no longer a number: it is a String, was an ID"})
	}
	a, b := nullItems(was.typ), nullItems(now.typ)
	for i := range a {
		if was.json && now.json && len(a) == len(b) && a[i] && !b[i] {
			return append(out, factDiff{what: whatNull, text: "no longer takes null as an item"})
		}
	}
	return out
}

// nullItems is whether the items of each list level of a type may be null.
func nullItems(typ string) []bool {
	var out []bool
	for {
		inner, ok := strings.CutPrefix(typ, "[")
		if !ok {
			return out
		}
		typ = strings.TrimSuffix(strings.TrimSuffix(inner, "!"), "]")
		out = append(out, !strings.HasSuffix(typ, "!"))
	}
}

// needsID is whether the innermost value of a type is an ID that must be
// there: the runner refuses an empty one.
func needsID(typ string) bool {
	return commandspec.NamedType(typ) == idType && strings.Contains(typ, "ID!")
}

// readOtherwise reports whether a flag of one type is read as another kind.
func readOtherwise(was, now flagFacts) bool {
	return was.how == "" && was.reads != now.reads && was.reads != "" && now.reads != "" && typeText(was) == typeText(now)
}

// nowNeeded says that a value is required now, "" where it is not or was.
func nowNeeded(was, now flagFacts) string {
	if now.needed == was.needed || was.sent || now.needed != always && (now.needed == "" || was.needed != "" || was.typ == "") {
		return ""
	}
	text := "is now required" + now.needed.when()
	if now.fields {
		text += ": it or its field flags"
	}
	if now.appFills {
		text += ", unless the app's settings give it"
	}
	return text
}

// typeText is a fact's type without the marks that say it is required,
// which are a change of their own.
func typeText(f flagFacts) string { return strings.ReplaceAll(f.typ, "!", "") }

// sameType is whether a value written for one type is read alike for the
// other: the same type, text and ID, enums (whose values are compared) or
// input objects (whose fields are). takesOld is whether the new type reads
// every value of the old one: a list takes one value as its one item, and
// a Float or an ID a whole number.
func sameType(was, now flagFacts) (same, takesOld bool) {
	norm := func(f flagFacts) (named string, lists int) {
		t := typeText(f)
		named = commandspec.NamedType(t)
		switch {
		case f.enum:
			named = "an enum"
		case f.object:
			named = "an object"
		case named == "ID":
			named = "String"
		}
		return named, strings.Count(t, "[")
	}
	a, m := norm(was)
	b, n := norm(now)
	wider := a == b || a == "Int" && (b == "Float" || commandspec.NamedType(now.typ) == "ID")
	return a == b && m == n, wider && (m == n || m == 0 && n == 1 && !now.splits)
}

// goneValues says which values are no longer taken, "" for none. An enum
// of an older list that does not give its values says nothing.
func goneValues(was, now flagFacts) string {
	if len(now.values) == 0 || len(was.values) == 0 && was.enum {
		return ""
	}
	if len(was.values) == 0 {
		return "takes only " + someNames(now.values)
	}
	var gone []string
	for _, v := range was.values {
		if !slices.Contains(now.values, v) {
			gone = append(gone, v)
		}
	}
	if len(gone) == 0 {
		return ""
	}
	return "no longer takes " + someNames(gone)
}
