package commandgen

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Summary is what a generation reports, for the caller to print (Text). It
// lists facts and guesses nothing.
type Summary struct {
	// Paged are the paged commands with their style.
	Paged []string
	// Unpaged are the queries whose answer reads as a list and that fetch
	// what the server gives at once.
	Unpaged []string
	// Unasked are the changes that run without asking.
	Unasked []string
	// Notes say what the generator settled by itself: a flag or a command
	// whose name was taken, a subscription left out.
	Notes []string
}

// Text renders the summary for a terminal.
func (s Summary) Text() string {
	var b strings.Builder
	for _, part := range []struct {
		title string
		lines []string
	}{
		{"paged", s.Paged},
		{"not paged (fetched once, as the server answers)", s.Unpaged},
		{"changes that run without asking", s.Unasked},
		{"notes", s.Notes},
	} {
		if len(part.lines) == 0 {
			continue
		}
		fmt.Fprintf(&b, "%s:\n", part.title)
		for _, l := range part.lines {
			fmt.Fprintf(&b, "  %s\n", l)
		}
	}
	return b.String()
}

func (g *generator) makeSummary() Summary {
	var s Summary
	for _, c := range g.list.Commands {
		op := g.ops[c]
		if op == nil {
			continue
		}
		line := c.Name + " (" + c.Field + ")"
		switch {
		case c.Paging != nil:
			s.Paged = append(s.Paged, line+": "+c.Paging.Style)
		case c.Kind == commandspec.KindQuery && op.ListLike:
			s.Unpaged = append(s.Unpaged, line)
		case c.Kind == commandspec.KindMutation && c.Confirm == nil:
			s.Unasked = append(s.Unasked, line)
		}
	}
	for _, n := range g.notes {
		if slices.Contains(g.list.Commands, n.c) {
			s.Notes = append(s.Notes, "command "+n.c.Name+": "+n.text)
		}
	}
	for _, field := range sortedKeys(g.leftOut) {
		s.Notes = append(s.Notes, fmt.Sprintf("%s is deprecated, so the answer leaves it out (m.Select can name it): %s", field, strings.Join(g.leftOut[field], ", ")))
	}
	for _, line := range sortedKeys(g.shared) {
		s.Notes = append(s.Notes, line+": "+strings.Join(g.shared[line], ", "))
	}
	s.Notes = append(s.Notes, append(g.filledAll(), g.namesakes()...)...)
	if sub := g.schema.Subscription; sub != nil {
		for _, f := range sub.Fields {
			s.Notes = append(s.Notes, fmt.Sprintf("subscription %s: left out (subscriptions are not commands)", f.Name))
		}
	}
	slices.Sort(s.Notes)
	s.Notes = slices.Compact(s.Notes)
	return s
}
