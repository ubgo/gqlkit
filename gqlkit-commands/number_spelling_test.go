package commands

import (
	"encoding/json"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// floatSpellings are the ways a person writes a number that JSON does not
// know, and what each sends ("" is refused).
var floatSpellings = map[string]string{
	".5": "0.5", "5.": "5", "+1.5": "1.5", "007": "7", "00.5": "0.5", "-.5": "-0.5", "-007.50": "-7.50", "000": "0",
	"+.5e3": "0.5e3", "05.e-2": "5e-2", "1E+5": "1E+5",
	// Digits a float64 would lose are sent as typed.
	"00.12345678901234567890123": "0.12345678901234567890123",
	" 2.50 ":                     "2.50",
	// Not a decimal number: refused as a whole number's text is.
	"0x1p3": "", "0x10": "", "1_0": "", "1e999": "", "Inf": "", "nan": "", ".": "", "+": "", "1e": "", "--1": "", "": "", "1,5": "",
}

// TestNumberSpellings (blind test 5, F53): a number written as people
// write it (.5, 5., +1.5, 007) goes out as the JSON number it means, with
// every digit, by every way text comes in: a flag, a word, a field's flag,
// a string in an object's JSON, api graphql's --var and Ctx.Call. A form
// that is no decimal number (hex, an underscore) is exit 2. It was
// accepted and handed to the sender as invalid JSON, which ended as exit 8.
func TestNumberSpellings(t *testing.T) {
	t.Parallel()
	for _, typ := range []string{"Float", "[Float!]!", "[[Float!]!]"} {
		list := decodeList(t, parityList(t, "Float", typ))
		for text, want := range floatSpellings {
			s, _ := json.Marshal(text)
			value, sent := string(s), want
			call := any(text)
			num := any(json.Number(text))
			switch typ {
			case "[Float!]!":
				value, sent, call, num = "["+value+"]", "["+want+"]", []any{text}, []any{json.Number(text)}
			case "[[Float!]!]":
				value, sent, call, num = "[["+value+"]]", "[["+want+"]]", []any{[]string{text}}, []any{[]any{json.Number(text)}}
			}
			word := text
			if typ == "[[Float!]!]" {
				word = "[" + string(s) + "]"
			}
			for way, r := range map[string]jsonRun{
				"flag":         runJSONList(t, list, "", "", nil, "arg", "--v="+word),
				"word":         runJSONList(t, list, "", "", nil, "word", "--", word),
				"field flag":   runJSONList(t, list, "", "", nil, "field", "--v="+word),
				"--input-json": runJSONList(t, list, "", "", nil, "field", "--input-json", `{"v":`+value+`}`),
				"--var":        runJSONList(t, list, "", "", nil, "api", "graphql", "--query", "mutation($v: "+typ+") { arg(v: $v) { id } }", "--var", "v="+value),
				"Call text":    runJSONList(t, list, "", "arg", map[string]any{"v": call}, "probe", "call"),
				"Call number":  runJSONList(t, list, "", "arg", map[string]any{"v": num}, "probe", "call"),
			} {
				if want == "" {
					if r.code != commandspec.ExitUsage || r.sent != nil {
						t.Errorf("%s %q via %s: exit %d, sent %v; want exit 2: %s", typ, text, way, r.code, r.sent, r.stderr)
					}
					continue
				}
				got := r.sent["v"]
				if in, ok := r.sent["input"].(map[string]any); ok {
					got = in["v"]
				}
				b, _ := json.Marshal(got)
				if r.code != 0 || string(b) != sent {
					t.Errorf("%s %q via %s: exit %d, sent %s; want %s: %s", typ, text, way, r.code, b, sent, r.stderr)
				}
			}
		}
	}
}

// TestVariableThatIsNoJSONIsAnAppMistake (blind test 5, F53): a value a
// handler gives Ctx.Call that Go cannot write as JSON is the app's
// mistake: exit 1, naming the variable, before the sender sees it and in a
// dry run too. The sender's own encoder failed on it, as exit 8 (the
// server cannot be reached).
func TestVariableThatIsNoJSONIsAnAppMistake(t *testing.T) {
	t.Parallel()
	list := decodeList(t, parityList(t, "JSON", "JSON"))
	for name, v := range map[string]any{"bad raw JSON": json.RawMessage(`{bad`), "a channel": make(chan int), "a function": func() {}} {
		for _, args := range [][]string{{"probe", "call"}, {"probe", "call", "--dry-run"}} {
			r := runJSONList(t, list, "", "arg", map[string]any{"v": v}, args...)
			if r.code != commandspec.ExitAPIError || r.sent != nil || !json.Valid([]byte(r.stderr)) {
				t.Errorf("%s %v: exit %d, sent %v; want exit 1: %s", name, args, r.code, r.sent, r.stderr)
			}
		}
	}
}
