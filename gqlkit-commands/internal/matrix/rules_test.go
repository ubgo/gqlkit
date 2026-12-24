package matrix

import (
	"slices"
	"strings"
)

// clash is one reason why a combination must be refused: what the message
// names beside the command and the argument.
type clash []string

// sources are the ways the app gives a value itself.
const sources = fill | whenGiven | set | byDefault | sameDefault

// shapes change what a flag means.
const shapes = choices | boolMap | invert | file

// clashing are the settings that cannot stand on one argument together: rows
// C3, C4 and C5 of the design, and two shapes of one flag. A default that is
// the schema's own is a default as any other.
var clashing = []struct{ one, others setting }{
	{secret, positional | sources | shapes},
	{positional, fill | whenGiven | set | boolMap | invert},
	{fill, whenGiven | set | byDefault | sameDefault},
	{whenGiven, set | byDefault | sameDefault},
	{set, byDefault | sameDefault},
	{file, byDefault | sameDefault | boolMap | invert | choices},
	{boolMap, invert | choices},
	{invert, choices},
	{ask, secret | marked | markedElsewhere}, // C10: the question names the argument
}

// fits says whether a setting can stand on a kind.
func fits(one setting, k kind) bool {
	text := k.is("String") || k.is("Opaque") || k.is("Zip")
	list := strings.HasPrefix(k.typ, "[")
	switch one {
	case positional:
		return !k.is("Boolean") && !k.is("JSON") && k.name != "p"
	case choices:
		return k.choices != nil || k.is("Opaque") || k.is("ID")
	case boolMap:
		return !list && (text || k.is("Level") || k.is("ID"))
	case invert:
		return k.is("Boolean")
	case file:
		return text
	case secret:
		return text || k.is("ID")
	}
	return true
}

func each(s setting, f func(one setting)) {
	for _, one := range order {
		if s.has(one) {
			f(one)
		}
	}
}

// clashes are the reasons to refuse a combination; none means that it must be
// generated and work.
func (c combo) clashes() []clash {
	var out []clash
	s := c.settings
	each(s, func(one setting) {
		if !fits(one, c.kind) {
			out = append(out, clash{settingNames[one]})
		}
	})
	for _, row := range clashing {
		if s.has(row.one) {
			each(s&row.others, func(other setting) { out = append(out, clash{settingNames[row.one], settingNames[other]}) })
		}
	}
	if s.has(ask) && s.has(secret|marked|markedElsewhere) {
		out = append(out, clash{"Confirm.Message", "secret"})
	}
	if c.place.deep() { // C21
		each(s&sources, func(one setting) { out = append(out, clash{settingNames[one]}) })
	}
	if s.has(marked | markedElsewhere) { // C22
		each(s&(set|byDefault), func(one setting) { out = append(out, clash{settingNames[one], "ecret"}) })
	}
	if c.place.switchesOn() {
		each(s&(fill|set|byDefault|sameDefault), func(one setting) {
			out = append(out, clash{settingNames[one], "switches on the schema's default of x.n"})
		})
	}
	if s.has(choices) && !s.has(sources&^(fill|whenGiven)) && c.kind.schema != "" && !slices.Contains(c.kind.choices, strings.Trim(c.kind.schema, `"`)) {
		out = append(out, clash{"Choices", "the schema's default"})
	}
	if s.all(sameDefault|choices) && !slices.Contains(c.kind.choices, strings.Trim(c.kind.schema, `"`)) {
		out = append(out, clash{"Default", "choices"})
	}
	if s.has(whenGiven) && !c.place.object() {
		out = append(out, clash{"FillWhenGiven", "object"})
	}
	if s.has(noFlag) && !c.place.object() && c.kind.required() && !s.has(positional|sources) {
		out = append(out, clash{"required", "flag"})
	}
	return out
}

// open are the combinations the design leaves to the generator: it may refuse
// them, naming both, or carry them out in full.
func (c combo) open() []clash {
	var out []clash
	s := c.settings
	// A required word with a default: a word that may be left out.
	if s.all(positional|byDefault) || s.all(positional|sameDefault) {
		if c.kind.required() {
			out = append(out, clash{"Positional", "Default"})
		}
	}
	// A setting of a flag that is not there does nothing.
	if s.has(fill|whenGiven|set) && !s.has(flagName) {
		each(s&(fill|whenGiven|set), func(one setting) {
			each(s&shapes, func(other setting) { out = append(out, clash{settingNames[one], settingNames[other]}) })
		})
	}
	if s.has(noFlag) && !s.has(positional) {
		each(s&(shapes|secret), func(one setting) { out = append(out, clash{settingNames[one]}) })
	}
	return out
}

// named says whether a message names everything of one of the clashes.
func named(message string, clashes []clash) bool {
	for _, c := range clashes {
		found := true
		for _, word := range c {
			found = found && strings.Contains(message, word)
		}
		if found {
			return true
		}
	}
	return false
}
