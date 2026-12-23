package commands

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

// D23 (blind test 3): a value with a control character was half masked
// in an error line that quoted it as JSON (`{"id":"a\u001b[(not shown)"}`):
// the escaped text is not the text the run saw. A value with any control
// or non-printing character is masked whole, wherever it came from (an
// argv word, stdin, an answer), however the message quotes it (as it is,
// as JSON, as a Go string).
func TestControlCharactersMaskedWhole(t *testing.T) {
	t.Parallel()
	for _, v := range []string{"a\x1b[31mred", "tok\x00en-77", "line\nbreak-99", "tab\tbed-x", "bell\a-ring", "sep arated", "del\x7fete-1"} {
		j, _ := json.Marshal(v)
		forms := map[string]string{
			"as is": v,
			"JSON":  string(j[1 : len(j)-1]),
			"Go":    strings.Trim(strconv.Quote(v), `"`),
		}
		for from, s := range map[string]*seen{
			"argv":   {words: []string{v}},
			"stdin":  {texts: []string{v}},
			"answer": {answers: []any{json.RawMessage(`{"x":` + string(j) + `}`)}},
		} {
			for name, form := range forms {
				msg := `could not handle {"id":"` + form + `"} today`
				got := s.known(msg, nil, nil, nil).scrub(msg)
				if got != `could not handle {"id":"(not shown)"} today` {
					t.Errorf("%q from %s quoted %s: %q", v, from, name, got)
				}
			}
		}
	}
}
