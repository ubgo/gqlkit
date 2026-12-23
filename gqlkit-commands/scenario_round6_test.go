package commands

import (
	"slices"
	"strconv"
	"strings"
)

// Blind test 6 (2026-12-23), two testers. Tester A (the app author,
// findings H1 to H29): harbor, a desk of 56 commands shaped by every
// setting, and harbor-bench, the same schema with one setting per finding,
// a handler, hooks, senders and values that do one thing per line. Tester B
// (the daily user and scripts, H51 to H64): sprout, a greenhouse whose
// server misbehaves on demand. Reports:
// docsi/reviews/2026-12-23-blind-test-6-a.md and -6-b.md (private).
//
// Where generation now refuses the tester's setting, a line here runs the
// corrected one (H13, H16 to H18, H20, H27) and the refusal has its own
// test. H11, H15, H19, H21, H23 to H26, H29, H52, H56, H62 and H64 have no
// line: only generation, a page, a signal, a real shell or memory use can
// show them. REGRESSIONS.md names the test of each (H25 is a text only).
//
// Beside its golden, every finding's line says what the report expects of
// it, as in round 5. Where a fix changed on purpose what a "checked and
// right" line does, the comment beside it says so.
func round6Scenarios() []*scenario {
	return slices.Concat(round6HarborScenarios(), round6SproutScenarios())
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
