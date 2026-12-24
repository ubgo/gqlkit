package commandspec

import (
	"bytes"
	"strconv"
)

// JSON writes a character above U+FFFF as two halves (a surrogate pair,
// \ud83d\ude00). A half alone is no character: UTF-8 cannot carry it, and
// Go's decoder gives U+FFFD for it without a word, so another text would be
// sent, and two such keys would be one. A program that cuts a text by its
// UTF-16 length, as JavaScript's slice does, writes one.

// halfEscape is the length of \ud83d.
const halfEscape = 6

// HalfPairFault says what is wrong with JSON that HalfPair reports.
const HalfPairFault = `escapes half of a character (\ud83d without the other half), which is not UTF-8 text; write the whole one`

// HalfPair reports whether JSON text escapes half of a surrogate pair alone.
func HalfPair(json []byte) bool { return NextHalf(json, 0) >= 0 }

// NextHalf is where the next \u escape of half a surrogate pair alone
// starts in JSON text, from an index outside any escape on; -1 when none does.
func NextHalf(json []byte, from int) int {
	if rest := json[from:]; !bytes.Contains(rest, []byte(`\ud`)) && !bytes.Contains(rest, []byte(`\uD`)) {
		return -1
	}
	for i := from; i < len(json); i++ {
		if json[i] != '\\' {
			continue
		}
		switch high, low := half(json[i:]); {
		case high && len(json) > i+halfEscape && isLow(json[i+halfEscape:]):
			i += 2*halfEscape - 1
		case high || low:
			return i
		default:
			i++ // the character after \ is part of the escape
		}
	}
	return -1
}

func isLow(t []byte) bool { _, low := half(t); return low }

// half says which half the escape at the start of t writes, if any.
func half(t []byte) (high, low bool) {
	if len(t) < halfEscape || t[0] != '\\' || t[1] != 'u' {
		return false, false
	}
	code, err := strconv.ParseUint(string(t[2:halfEscape]), 16, 16)
	return err == nil && code >= 0xD800 && code < 0xDC00, err == nil && code >= 0xDC00 && code < 0xE000
}
