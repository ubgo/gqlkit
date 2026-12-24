package commands

import "slices"

// Blind test 9 (2026-12-23), two testers. Tester A (values, lookups,
// defaults and optional things, findings K1 to K33) built air, a radio
// network's CLI, and some 70 programs of one question each. Tester B (one
// thing said, written or described in different ways, K51 to K69) built a
// lab of random apps with one program per case, and shop, a compiled app.
// The programs' schemas are joined here by what they are about: fills
// (values and lookups, shop's too), kinds (how a value is read), asks
// (questions and defaults), pages (paging and tables), code (handlers,
// hooks and senders), tells (what the pages say of a flag) and wholes (an
// object with a default or a value, and its fields).
// Reports: docsi/reviews/2026-12-23-blind-test-9-a.md and -9-b.md (private).
//
// K31 and K63 have no line: only the time a run takes shows them. K19, K60,
// K61, K65 and K67 are what a second generation says of the first (Changes).
// REGRESSIONS.md names the test of each.
//
// Beside its golden, every finding's line says what the report expects of
// it, as in round 5. A "checked and right" line starts with "ok".
func round9Scenarios() []*scenario {
	return slices.Concat(round9AirScenarios(), round9FillsScenarios(), round9KindsScenarios(), round9AsksScenarios(), round9PagesScenarios(), round9CodeScenarios(), round9TellsScenarios(), round9WholesScenarios())
}
