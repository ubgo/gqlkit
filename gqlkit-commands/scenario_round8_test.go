package commands

import "slices"

// Blind test 8 (2026-12-23), two testers. Tester A (upgrading, and the
// pages as the only teacher, findings J1 to J48) built obs, an
// observatory's CLI moved from the last release to this one, and one
// program that made some 300 variants of small schemas. Tester B (an
// independent model and random schemas, J51 to J71) built small apps for
// inputs, paging, values, errors and questions. Both testers' small schemas
// are joined here by what they are about: ties (values and lookups), pager
// (paging), bits (inputs, questions, output) and trap (errors and
// handlers). Reports: docsi/reviews/2026-12-23-blind-test-8-a.md and
// -8-b.md (private).
//
// Beside its golden, every finding's line says what the report expects of
// it, as in round 5. A "checked and right" line starts with "ok".
func round8Scenarios() []*scenario {
	return slices.Concat(round8ObsScenarios(), round8TiesScenarios(), round8PagerScenarios(), round8BitsScenarios(), round8TrapScenarios())
}
