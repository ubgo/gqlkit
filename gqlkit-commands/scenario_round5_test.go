package commands

import (
	"slices"
)

// Blind test 5 (2026-12-23), two testers. Tester A (secrets and agents,
// findings F1 to F21): orbit, an app with every source of a secret;
// orbit2, the same schema with arguments filled by values and lookups;
// clinic, the agent tasks. Tester B (input, paging, output, F51 to F73):
// probe, every input kind, paging style and answer shape in five variants;
// two, arguments named like the runner's flags; whole, Flatten x WholeFlag.
// Reports: docsi/reviews/2026-12-23-blind-test-5-a.md and -5-b.md (private).
//
// Beside its golden, every finding's line says what the report expects of
// it (exits, sends, says, never...), so a golden cannot keep a wrong
// result.
func round5Scenarios() []*scenario {
	return slices.Concat(round5ProbeScenarios(), round5TwoScenarios())
}
