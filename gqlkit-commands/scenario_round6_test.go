package commands

import (
	"strconv"
	"strings"
)

// Blind test 6 (2026-12-23). Tester B (the daily user and scripts, H51 to
// H64): sprout, a greenhouse whose server misbehaves on demand. Report:
// docsi/reviews/2026-12-23-blind-test-6-b.md (private). H52, H56, H62 and
// H64 have no line: only a signal, a real shell or memory use can show
// them. REGRESSIONS.md names the test of each.
//
// Beside its golden, every finding's line says what the report expects of
// it, as in round 5. Where a fix changed on purpose what a "checked and
// right" line does, the comment beside it says so.
func round6Scenarios() []*scenario {
	return round6SproutScenarios()
}

// round6Raw reads a server mode "raw STATUS BODY", or "raw@N STATUS BODY"
// for the answers from the Nth request of a field on.
func round6Raw(c *scenCall) (scenRaw, bool) {
	word, rest, _ := strings.Cut(c.Mode, " ")
	name, from, _ := strings.Cut(word, "@")
	first, _ := strconv.Atoi(from)
	if name != "raw" || c.N < first {
		return scenRaw{}, false
	}
	status, body, _ := strings.Cut(rest, " ")
	code, _ := strconv.Atoi(status)
	return scenRaw{Status: code, Body: body, Type: "text/html"}, true
}
