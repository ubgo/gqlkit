package commands

import (
	"regexp"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
)

// A secret number in a text is compared by what it is worth, as a printed
// one is (mask_held.go): the server that wrote 1.25E7 and the program that
// says 12500000 mean the same.

// numberTells reports whether a spelling of a secret number tells it from
// another: with enough digits, or, where rounding left fewer of them (a
// float32 of 36733.001 is 36733), with as many as a text needs.
func numberTells(secret string, said output.Spelling, enough int) bool {
	n := output.Digits(said.Text)
	return n >= enough || said.Decoded && n >= minFarText && output.Digits(secret) >= minFarDigits
}

// toldSpellings are the spellings of a secret number that are long enough
// to be told from another; none for a text that is no number.
func toldSpellings(secret string) []string {
	enough := max(minSecretRun, min(output.Digits(secret), minFarDigits))
	var out []string
	for _, said := range output.NumberSpellings(secret) {
		if numberTells(secret, said, enough) {
			out = append(out, said.Text)
		}
	}
	return out
}

// numberInText is a number as a text holds it.
var numberInText = regexp.MustCompile(`-?[0-9]+(?:\.[0-9]+)?(?:[eE][-+]?[0-9]+)?`)

// numberSpans are the places in msg of the numbers whose NumberKey is one of
// keys, each standing as a word of its own. A sign may be a dash of the
// text (at-12500000), so a number is looked for with it and without.
func numberSpans(msg string, keys map[string]bool, work *effort) []span {
	if len(keys) == 0 {
		return nil
	}
	work.spend(len(msg))
	var out []span
	for _, at := range numberInText.FindAllStringIndex(msg, -1) {
		s := span{at[0], at[1]}
		if !standsAlone(msg, s) {
			continue
		}
		for _, from := range []int{s.from, s.from + 1} {
			if from > s.from && msg[s.from] != '-' {
				break
			}
			if key, ok := output.NumberKey(msg[from:s.to]); ok && keys[key] {
				out = append(out, span{from, s.to})
				break
			}
		}
	}
	return out
}
