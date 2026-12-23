package commands

import (
	"errors"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
)

// C2, and the error stage: an expression that fails over a value says
// what failed and the value's kind, never the value (gojq quotes it after
// a colon, in parentheses, quoted, or bare after "to"), and keeps only
// words with a command name's shape (a function name with "_" is cut).
func TestJQReasonHoldsNoValue(t *testing.T) {
	t.Parallel()
	in := map[string]any{"s": "zq-sent-s", "num": "73195731", "n": float64(73195732), "o": map[string]any{"s": "zq-sent-o"}, "l": []any{"zq-sent-l", "73195733"}, "t": true}
	for expr, want := range map[string]string{
		".s | tonumber":              "tonumber cannot be applied to: string (details not shown)",
		".s.y":                       "expected an object but got: string (details not shown)",
		".l.y":                       "expected an object but got: array (details not shown)",
		".s | keys":                  "keys cannot be applied to: string (details not shown)",
		".s + 1":                     "cannot add: string (details not shown)",
		".n / 0":                     "cannot divide number (details not shown)",
		".s | .[]":                   "cannot iterate over: string (details not shown)",
		". as $x | .s | split($x.n)": "split cannot be applied to: number (details not shown)",
		".s | fromjson":              "fromjson cannot be applied to: string (details not shown)",
		"error(.s)":                  "the expression raised an error (not shown: it may hold a value)",
		".s | halt_error":            "the expression raised an error (not shown: it may hold a value)",
		"{(.n): 1}":                  "expected a string for object key but got: number (details not shown)",
		".t | ascii_downcase":        "it failed over a value (details not shown)",
		".o | implode":               "implode cannot be applied to: object (details not shown)",
		".s * 1e12":                  "repeat string result too large: string (details not shown)",
		"[.l[] | tonumber]":          "tonumber cannot be applied to: string (details not shown)",
		".[":                         "not a jq expression: it ends before it is complete",
		". zq_sent":                  "not a jq expression: it stops at character 9",
		"$zq_sent":                   "variable not defined (details not shown)",
	} {
		_, err := jqx.Run(expr, in, nil)
		var je *jqx.Error
		if !errors.As(err, &je) {
			t.Fatalf("%s: %v", expr, err)
		}
		got := string(jqReason(je))
		if got != want {
			t.Errorf("%s: %q, want %q", expr, got, want)
		}
		if strings.Contains(got, "zq") || strings.Contains(got, "7319573") {
			t.Errorf("%s: the reason holds a value: %q", expr, got)
		}
	}
}

// A reason with no value stays whole.
func TestJQReasonKeepsPlainText(t *testing.T) {
	t.Parallel()
	for _, msg := range []string{"length mismatch", "too many variable values provided", "expected an array of 8 numbers"} {
		if kept, kind, cut := valueFree(msg); strings.Join(kept, " ") != msg || kind != "" || cut {
			t.Errorf("%q became %q %q %v", msg, kept, kind, cut)
		}
	}
}
