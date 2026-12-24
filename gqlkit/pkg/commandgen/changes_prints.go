package commandgen

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// printingChanges reports the settings of every answer a script reads in
// another form. A setting an older list does not hold says nothing.
func printingChanges(old, cur *commandspec.List, set *changeSet) {
	was, now := old.Output, cur.Output
	for _, s := range []struct {
		was, now *bool
		on, off  string
	}{
		{was.Unwrap, now.Unwrap, "JSON is the root field's value", "JSON has the root field's name around it"},
		{was.ListStream, now.ListStream, "a list in a pipe is one JSON line per item", "a list in a pipe is one JSON array"},
		{lined(was), lined(now), "JSON in a pipe is on many lines", "JSON in a pipe is on one line"},
	} {
		if s.was == nil || s.now == nil || *s.was == *s.now {
			continue
		}
		text := s.off
		if *s.now {
			text = s.on
		}
		set.breaks(ChangeFormat, "%s now", text)
	}
	if a, b := was.Table.Time, now.Table.Time; a != "" && b != "" && a != b {
		set.breaks(ChangeFormat, "a table prints times %s, was %s", timeText(b), timeText(a))
	}
	if a, b := was.Table.MaxColumns, now.Table.MaxColumns; a != 0 && b != 0 && a != b {
		add := set.keeps
		if b < a {
			add = set.breaks
		}
		add(ChangeFormat, "a table that names no columns shows %d at most, was %d", b, a)
	}
	for _, name := range sortedKeys(was.Formats) {
		if f := now.Formats[name]; f != nil && was.Formats[name] != nil {
			if diffs := formatDiffs(*was.Formats[name], *f); len(diffs) > 0 {
				set.breaks(ChangeFormat, "the format %s prints something else: %s", name, strings.Join(diffs, "; "))
			}
		}
	}
	if a, b := old.Secrets.Mask, cur.Secrets.Mask; a != "" && b != "" && a != b && commandspec.HasSecretFields(old) && commandspec.HasSecretFields(cur) {
		set.breaks(ChangeAnswer, "a secret prints as %s, was %s", b, a)
	}
}

// lined is whether JSON in a pipe is on many lines, nil where the list
// does not say. How it looks on a terminal is for a person.
func lined(o commandspec.Output) *bool {
	if o.Pretty == "" {
		return nil
	}
	return commandspec.Ptr(o.Pretty == commandspec.PrettyAlways)
}

func timeText(mode string) string {
	switch mode {
	case commandspec.TimeRelative:
		return "as an age"
	case commandspec.TimeLocal:
		return "in local time"
	}
	return "as the server sends them"
}

// formatDiffs are the settings of a format that print something else.
func formatDiffs(was, now commandspec.Format) []string {
	var out []string
	for _, s := range []struct{ what, was, now string }{
		{"kind", was.Kind, now.Kind}, {"from", was.From, now.From}, {"key", was.Key, now.Key}, {"value", was.Value, now.Value},
		{"style", was.Style, now.Style}, {"path", was.Path, now.Path}, {"function", was.Name, now.Name},
	} {
		if s.was != s.now {
			out = append(out, fmt.Sprintf("%s is %s, was %s", s.what, quotedOrNone(s.now), quotedOrNone(s.was)))
		}
	}
	if was.Text != now.Text {
		out = append(out, "its template is another")
	}
	if was.Kind == commandspec.FormatGo && now.Kind == was.Kind {
		return append(out, readDiffs(was.Columns, now.Columns)...)
	}
	return append(out, columnDiffs(was.Columns, now.Columns, nil)...)
}

// readDiffs are the fields a renderer in Go reads now and did not name before:
// an answer without one is refused. One it reads no more refuses less.
func readDiffs(was, now []commandspec.Column) []string {
	var out []string
	for _, col := range now {
		if !slices.ContainsFunc(was, func(c commandspec.Column) bool { return c.Path == col.Path }) {
			out = append(out, "it refuses an answer without "+cellText(col))
		}
	}
	return out
}

func quotedOrNone(s string) string {
	if s == "" {
		return "none"
	}
	return "`" + s + "`"
}

// columnDiffs are the columns a script finds no more or finds something
// else in (a table is read by its titles: one more column, or another
// order, is no change), but those of the answer's fields another line tells of.
func columnDiffs(was, now []commandspec.Column, told []string) []string {
	titles := func(cols []commandspec.Column) string {
		var out []string
		for _, c := range cols {
			out = append(out, c.Title)
		}
		return someNames(out)
	}
	switch {
	case len(was) == 0 && len(now) == 0:
		return nil // the answer's fields, whose own lines tell
	case len(was) == 0:
		return []string{"has the columns " + titles(now) + ", was the answer's fields"}
	case len(now) == 0:
		return []string{"has the answer's fields as columns, was " + titles(was)}
	}
	var gone, out []string
	for _, col := range was {
		path := strings.TrimPrefix(col.Path, ".")
		if slices.ContainsFunc(told, func(t string) bool { return path != "" && strings.HasSuffix("."+t, "."+path) }) {
			continue
		}
		i := slices.IndexFunc(now, func(n commandspec.Column) bool { return n.Title == col.Title })
		if i < 0 {
			gone = append(gone, col.Title)
			continue
		}
		if a, b := cellText(col), cellText(now[i]); a != b {
			out = append(out, fmt.Sprintf("the column %s holds %s, was %s", col.Title, b, a))
		}
		if a, b := col.Width, now[i].Width; b != 0 && (a == 0 || b < a) {
			out = append(out, fmt.Sprintf("the column %s is cut at %d characters", col.Title, b))
		}
	}
	if len(gone) > 0 {
		out = slices.Insert(out, 0, "no longer has the column "+someNames(gone))
	}
	return out
}

// cellText is where a column's cells come from. Which Go function computes
// them a list read back does not say.
func cellText(c commandspec.Column) string {
	if c.Func != nil {
		return "what the app's code computes"
	}
	return "`" + c.Path + "`"
}

// formatChanges reports formats -o no longer takes, formats of the
// command's own that print something else, and another format in a pipe
// when none is named.
func formatChanges(old, cur *commandspec.List, prev, c *commandspec.Command, set *changeSet) {
	names := commandspec.FormatNames(cur, c)
	var gone []string
	for _, n := range commandspec.FormatNames(old, prev) {
		if !slices.Contains(names, n) {
			gone = append(gone, n)
			continue
		}
		if !ownFormat(prev, n) && !ownFormat(c, n) {
			continue // the app's line tells
		}
		was, had := commandspec.FormatDef(old, prev, n)
		now, has := commandspec.FormatDef(cur, c, n)
		if diffs := formatDiffs(was, now); had && has && len(diffs) > 0 {
			set.breaks(ChangeFormat, "its format %s prints something else: %s", n, strings.Join(diffs, "; "))
		}
	}
	if len(gone) > 0 {
		set.breaks(ChangeFormat, "no longer prints %s", someNames(gone))
	}
	was, now := commandspec.DefaultFormat(old, prev, prev.List, false), commandspec.DefaultFormat(cur, c, c.List, false)
	if was != "" && now != "" && was != now {
		set.breaks(ChangeFormat, "prints %s in a pipe, was %s", now, was)
	}
}

// ownFormat is whether a command defines the format of a name itself.
func ownFormat(c *commandspec.Command, name string) bool {
	return c.Output != nil && c.Output.Define[name] != nil
}

// columnChanges reports the columns of a command's table that are gone or
// hold something else, and rows read from another place.
func columnChanges(prev, c *commandspec.Command, told []string, set *changeSet) {
	was, now := cmp.Or(prev.Output, &commandspec.CommandOutput{}), cmp.Or(c.Output, &commandspec.CommandOutput{})
	diffs := columnDiffs(was.Columns, now.Columns, told)
	if prev.List != c.List && (len(was.Columns) == 0 || len(now.Columns) == 0) {
		diffs = nil // a list has columns of its own: the answer's line tells
	}
	for _, d := range diffs {
		if strings.HasPrefix(d, "no ") || strings.HasPrefix(d, "has ") {
			set.breaks(ChangeFormat, "a table %s", d)
		} else {
			set.breaks(ChangeFormat, "in a table %s", d)
		}
	}
	if was.From != now.From {
		set.breaks(ChangeFormat, "a table's rows come from %s, was %s", rowsText(now.From), rowsText(was.From))
	}
}

func rowsText(from string) string {
	if from == "" {
		return "the answer"
	}
	return "`" + from + "`"
}

// maskDiffs collects what a script reads masked now, or no longer: a
// setting of one field is one line, however many commands answer it.
type maskDiffs struct {
	keys []maskDiff
	at   map[maskDiff][]maskedAt
}

// maskDiff is a field of the schema and what changed of it.
type maskDiff struct{ field, text string }

// maskedAt is where a command answers the field.
type maskedAt struct{ command, path string }

func (m *maskDiffs) add(d maskDiff, at maskedAt) {
	if m.at[d] == nil {
		m.keys = append(m.keys, d)
	}
	if m.at == nil {
		m.at = map[maskDiff][]maskedAt{}
	}
	m.at[d] = append(m.at[d], at)
}

// How a field prints: as it is, always as a mask, or as one where the
// field it names is not false.
const (
	printsPlain  = ""
	printsMasked = "always"
)

// maskText says how a field prints now where it printed another way.
func maskText(was, now string) string {
	where := func(s string) string {
		if s == printsMasked {
			return "always"
		}
		return "where `" + s + "` is not false"
	}
	switch {
	case was == now:
		return ""
	case now == printsPlain:
		return "is no longer secret and prints as it is"
	case was != printsPlain:
		return "is printed as a mask " + where(now) + ", was " + where(was)
	case now == printsMasked:
		return "is secret now and printed as a mask"
	}
	return "is secret now and printed as a mask " + where(now)
}

// maskChanges reports how the secrets of an answer a script reads print:
// all of them by the command's own setting, or one field.
func maskChanges(name string, prev, c *commandspec.Command, before, after map[string]answerField, masks *maskDiffs, set *changeSet) {
	was, now := secretsAt(prev), secretsAt(c)
	if was, now := prev.Secrets == commandspec.SecretsShow, c.Secrets == commandspec.SecretsShow; was && now {
		return
	} else if was != now {
		var both []string
		for _, p := range sortedKeys(secretsAt(c)) {
			if secretsAt(prev)[p] != printsPlain {
				both = append(both, cmp.Or(p, "the answer"))
			}
		}
		switch {
		case len(both) == 0:
		case now:
			set.breaks(ChangeAnswer, "its secrets print as they are now: %s", someNames(both))
		default:
			set.breaks(ChangeAnswer, "its secrets print as a mask now, was as they are: %s", someNames(both))
		}
		if now {
			return
		}
	}
	for _, p := range slices.Compact(slices.Sorted(slices.Values(append(sortedKeys(was), sortedKeys(now)...)))) {
		if prev.Secrets == commandspec.SecretsShow && was[p] != printsPlain {
			continue // told
		}
		text := maskText(was[p], now[p])
		_, read := before[p]
		f, still := after[p]
		switch {
		case text == "":
		case p == "":
			set.breaks(ChangeAnswer, "the answer %s", text)
		case read && still:
			masks.add(maskDiff{f.field, text}, maskedAt{name, p})
		}
	}
}

// secretsAt is how the secret fields of a command's own answer print, by
// their path ("" is the answer itself).
func secretsAt(c *commandspec.Command) map[string]string {
	out := map[string]string{}
	for _, p := range c.SecretPaths {
		out[strings.TrimLeft(strings.ReplaceAll(p, "[]", ""), ".")] = cmp.Or(c.SecretWhen[p], printsMasked)
	}
	return out
}

// report tells each change once: in its command, or for the app with the
// commands that answer the field. A field of the settings no command
// answers by itself is one that --select or api graphql may ask for.
func (m *maskDiffs) report(old, cur *commandspec.List, on func(cmd string, tell func(set *changeSet))) {
	told := map[string]bool{}
	for _, d := range m.keys {
		at := m.at[d]
		_, name, _ := strings.Cut(d.field, ".")
		told[name] = true
		if len(at) == 1 {
			on(at[0].command, func(set *changeSet) { set.breaks(ChangeAnswer, "%s in the answer %s", at[0].path, d.text) })
			continue
		}
		var names []string
		for _, a := range at {
			names = append(names, a.command)
		}
		on("", func(set *changeSet) {
			set.breaks(ChangeAnswer, "%s in the answers %s (%s)", strings.TrimPrefix(d.field, "."), d.text, someNames(slices.Compact(names)))
		})
	}
	was, now := secretFields(old), secretFields(cur)
	for _, key := range slices.Compact(slices.Sorted(slices.Values(append(sortedKeys(was), sortedKeys(now)...)))) {
		_, name, _ := strings.Cut(key, ".")
		text := maskText(was[key], now[key])
		// A list before Outputs does not say who answers the field.
		if text == "" || told[name] || old.Outputs == nil {
			continue
		}
		on("", func(set *changeSet) {
			set.breaks(ChangeAnswer, "%s %s, asked for with --select or api graphql", key, text)
		})
	}
}

// secretFields is how the fields of List.Secrets print.
func secretFields(l *commandspec.List) map[string]string {
	out := map[string]string{}
	for _, f := range l.Secrets.Fields {
		out[f] = cmp.Or(l.Secrets.When[f], printsMasked)
	}
	return out
}
