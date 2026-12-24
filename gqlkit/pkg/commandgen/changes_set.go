package commandgen

import (
	"fmt"
	"slices"
	"strings"
)

// changeSet collects the changes of one command. A change of one field of
// one type is one line, however many flags and JSON paths reach it: the
// first place is named, the others follow in brackets.
type changeSet struct {
	command string
	items   []*change
	byField map[fieldFact]*change // the lines of addAt
	// scalars are the types the app's own line says are read another way.
	scalars map[string]kindPair
}

// fieldFact is what of a field of the schema changed.
type fieldFact struct{ field, what string }

// change is one line of a changeSet.
type change struct {
	kind   string
	text   string
	breaks bool
	at     place
	what   string // what of the field changed; joins the places of one change
}

// place is where a change shows: the flag, word or answer field a script
// names, and the other ones that hold the same field.
type place struct {
	names []spot
	more  bool   // there are more than names
	field string // the type and field of the schema, "" for none
}

// spot is one name of a place; in is the flag whose JSON holds it.
type spot struct{ in, name string }

func (s spot) String() string {
	if s.in == "" {
		return s.name
	}
	return s.in + ": " + s.name
}

// maxAlso is how many other places of a change are named.
const maxAlso = 3

// breaks adds a change that may break a script.
func (s *changeSet) breaks(kind, format string, args ...any) {
	s.items = append(s.items, &change{kind: kind, text: fmt.Sprintf(format, args...), breaks: true})
}

// keeps adds a change every script lives with.
func (s *changeSet) keeps(kind, format string, args ...any) {
	s.items = append(s.items, &change{kind: kind, text: fmt.Sprintf(format, args...)})
}

// addAt adds a change of what is at p, or p to the line that tells of it.
func (s *changeSet) addAt(p place, d factDiff) {
	if _, told := s.scalars[d.scalar]; told || len(p.names) == 0 {
		return
	}
	key := fieldFact{p.field, d.what}
	if c := s.byField[key]; c != nil {
		for _, n := range p.names {
			if !slices.Contains(c.at.names, n) {
				c.at.names = append(c.at.names, n)
			}
		}
		c.at.more = c.at.more || p.more
		c.breaks = c.breaks || d.breaks
		return
	}
	c := &change{kind: d.kind, text: d.text, what: d.what, breaks: d.breaks, at: p}
	s.items = append(s.items, c)
	if p.field == "" {
		return
	}
	if s.byField == nil {
		s.byField = map[fieldFact]*change{}
	}
	s.byField[key] = c
}

// summary is the set as the lines of a Summary.
func (s *changeSet) summary() []SummaryChange {
	var out []SummaryChange
	for _, c := range s.items {
		text := c.text
		if len(c.at.names) > 0 {
			text = c.at.names[0].String() + " " + text + c.at.also()
		}
		if s.command != "" {
			text = s.command + ": " + text
		}
		out = append(out, SummaryChange{Kind: c.kind, Command: s.command, Text: text, Breaks: c.breaks})
	}
	return out
}

// also names the places after the first: " (also and[].label and more
// places)".
func (p place) also() string {
	names, more := p.names[1:], p.more
	if len(names) > maxAlso {
		names, more = names[:maxAlso], true
	}
	if len(names) == 0 && !more {
		return ""
	}
	in := p.names[0].in
	var out []string
	for _, n := range names {
		if n.in == in {
			out = append(out, n.name)
			continue
		}
		in = n.in
		out = append(out, n.String())
	}
	text := strings.Join(out, ", ")
	switch {
	case more && text == "":
		text = "more places"
	case more:
		text += " and more places"
	}
	return " (also " + text + ")"
}
