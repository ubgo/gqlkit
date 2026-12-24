package trap_test

// unswept are commands that no made-up line runs, with the reason.
var unswept = map[string]string{
	"quit": "ends with an error, which is the point of it",
}

// sweepAllows are flags that do nothing under the sweep, with the reason.
var sweepAllows = map[string]string{
	"ask --key-stdin": "the app's own Go does nothing with it",
}
