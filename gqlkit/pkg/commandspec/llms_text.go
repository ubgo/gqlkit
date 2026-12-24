package commandspec

import (
	"regexp"
	"strings"
)

// How llms.txt shows a text it did not write itself: a description of the
// schema, a text of a hook. Such a text may hold any Markdown (headings, an
// unclosed code fence, a list), which would become the page's: a heading
// read as a command, a fence that swallows the rest. So a plain text stands
// as it is, and one with a line that Markdown gives a meaning to is quoted
// whole, every line behind "> ", where nothing in it ends or starts
// anything outside.

// marked is a line that may be more to Markdown than a line of a paragraph:
// a heading or its underline, a quote, a list item, a rule, a fence, a
// table, HTML, a link's address, an indented block. It may match a plain
// line, which is quoted for nothing.
var marked = regexp.MustCompile("^ {0,3}(?:[#>|<\\[:=]|[-+*_]|\\d{1,9}[.)](?:\\s|$)|```|~~~)|^ *\t|^ {4}")

// textLines are the lines of a text, as Markdown splits it, without the
// blank ones around it; plain reports that none is marked.
func textLines(text string) (lines []string, plain bool) {
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text)
	lines = strings.Split(strings.TrimRight(text, " \t\n"), "\n")
	for len(lines) > 1 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	plain = true
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t")
		plain = plain && !marked.MatchString(lines[i])
	}
	return lines, plain
}

// quoted is lines as a quote, each behind indent.
func quoted(lines []string, indent string) string {
	var b strings.Builder
	for i, l := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(strings.TrimRight(indent+"> "+l, " "))
	}
	return b.String()
}

// blockText is a text that stands on lines of its own.
func blockText(text string) string {
	lines, plain := textLines(text)
	if plain {
		return strings.Join(lines, "\n")
	}
	return quoted(lines, "")
}

// itemText is a text after what its list item says already: ": the text",
// a plain one on the item's own line, "" for none.
func itemText(text string) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
	lines, plain := textLines(text)
	if plain || len(lines) == 1 {
		return ": " + lineText(text)
	}
	return ":\n" + quoted(lines, "  ")
}

// lineText is a text on one line, inside a line of the page.
func lineText(text string) string { return strings.Join(strings.Fields(text), " ") }

// fencedText is a text in a code fence longer than any in it.
func fencedText(text string) string {
	fence := "```"
	for strings.Contains(text, fence) {
		fence += "`"
	}
	return fence + "\n" + text + "\n" + fence
}
