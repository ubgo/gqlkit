package commandspec

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The marks a sentence ends with. The wide ones (Chinese, Japanese) and
// those of scripts with no capitals end it wherever they stand; the others
// need a blank after them, and something that starts a sentence (startsNew).
const (
	sentenceMarks     = ".!?؟۔।॥"
	wideSentenceMarks = "。！？．｡"
	// afterMark may stand between the mark and the blank: `(see "todos.")`.
	afterMark = ")]}\"'”’»」』）*_`"
)

// abbreviations end with a full stop inside a sentence, whatever follows. A
// word that ends one as often ("etc.") is not here: before a capital it is
// the end. Single letters, and those joined by stops ("e.g.", "U.S."), need
// no entry.
var abbreviations = strings.Fields(`mr mrs ms dr prof st jr sr inc ltd co corp dept vs cf approx fig figs vol eg ie viz resp esp incl excl
	nr abb bzw ggf evtl vgl inkl exkl zzgl bspw sog mme mlle env sra aprox pág núm`)

// listNumber starts an item of a numbered list.
var listNumber = regexp.MustCompile(`^\d+[.)] `)

// blankLine ends a text's first paragraph.
var blankLine = regexp.MustCompile(`\r?\n[ \t]*\r?\n`)

// FirstSentence is the first sentence of a text's first paragraph, on one
// line; the whole paragraph when no sentence ends in it. In doubt it goes
// on: a summary with a sentence too many reads better than one cut off at
// "No.".
func FirstSentence(text string) string {
	text = blankLine.Split(strings.TrimSpace(text), 2)[0]
	text = LineText(text)
	list := listNumber.MatchString(text)
	for i, r := range text {
		if !strings.ContainsRune(sentenceMarks+wideSentenceMarks, r) {
			continue
		}
		end := i + utf8.RuneLen(r)
		rest := strings.TrimLeft(text[end:], afterMark)
		end = len(text) - len(rest)
		switch {
		case strings.ContainsRune(wideSentenceMarks, r):
			if first, _ := utf8.DecodeRuneInString(rest); !strings.ContainsRune(wideSentenceMarks, first) {
				return text[:end]
			}
		case !strings.HasPrefix(rest, " "):
		case list && i > strings.Index(text, " ") && listNumber.MatchString(rest[1:]):
			return text[:end]
		case startsNew(strings.TrimSpace(rest), len(lastWord(text[:i]))) && (r != '.' || !abbreviated(text[:i])):
			return text[:end]
		}
	}
	return text
}

// lastWord is the word a text ends with, without the marks around it.
func lastWord(text string) string {
	word := text[strings.LastIndex(text, " ")+1:]
	return strings.TrimFunc(word, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsMark(r) && !unicode.IsDigit(r) })
}

// shortWord is the most bytes a word before "." and a number may have to
// pass for an abbreviation ("Sec. 4", "max. 20").
const shortWord = 4

// startsNew reports whether rest, after a mark and a blank, can start a
// sentence: not with a small letter (but a name such as createdAt can), nor
// with a number after a short word.
func startsNew(rest string, before int) bool {
	first, _ := utf8.DecodeRuneInString(rest)
	switch {
	case unicode.IsLower(first):
		word, _, _ := strings.Cut(rest, " ")
		return strings.ContainsFunc(word, unicode.IsUpper)
	case unicode.IsDigit(first):
		return before > shortWord
	}
	return true
}

// abbreviated reports whether a full stop after text is one of an
// abbreviation, or of the number of a list ("1. Create it").
func abbreviated(text string) bool {
	word := lastWord(text)
	if word == "No" || word == "Nos" || slices.Contains(abbreviations, strings.ToLower(word)) {
		return true
	}
	if !strings.Contains(text, " ") && strings.Trim(word, "0123456789") == "" {
		return true
	}
	for _, part := range strings.Split(word, ".") {
		if r, n := utf8.DecodeRuneInString(part); n != len(part) || !unicode.IsLetter(r) {
			return false
		}
	}
	return true
}

// EndsSentence reports whether a text ends with a sentence's mark.
func EndsSentence(text string) bool {
	r, _ := utf8.DecodeLastRuneInString(strings.TrimRight(text, afterMark))
	return strings.ContainsRune(sentenceMarks+wideSentenceMarks, r)
}

// StartsWithSentence reports whether doc starts with the sentence s (the
// generator's summary is the doc's first sentence), its line breaks read as
// blanks: "List widgets" starts "List widgets. Newest first." but not "List
// widgets of a project.".
func StartsWithSentence(doc, s string) bool {
	doc = strings.Join(strings.Fields(doc), " ")
	s = strings.Join(strings.Fields(s), " ")
	if s == "" || !strings.HasPrefix(doc, s) {
		return false
	}
	return len(doc) == len(s) || EndsSentence(s) || doc[len(s)] == '.'
}
