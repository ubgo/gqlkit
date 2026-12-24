package ties_test

// unswept are commands that no made-up line runs, with the reason.
var unswept = map[string]string{
	"team-tasks": "its fill has nothing to give without the scenario",
	"store":      "answers a handler with broken JSON, which is the point of it",
}

// sweepAllows are flags that do nothing under the sweep, with the reason.
var sweepAllows = map[string]string{
	"who --team":         "the app's own Go does nothing with it",
	"who --project":      "the app's own Go does nothing with it",
	"purge-tasks --team": "the app's own Go does nothing with it",
}
