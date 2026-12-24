package orchard_test

// unswept are commands that no made-up line runs, with the reason.
var unswept = map[string]string{
	"probe": "takes a few words of its own only",
}

// sweepAllows are flags that do nothing under the sweep, with the reason.
var sweepAllows = map[string]string{
	"report --orchard-id": "the app's own Go does nothing with it",
	"report --n":          "the app's own Go does nothing with it",
	"report --mode":       "the app's own Go does nothing with it",
	"exec --orchard-id":   "the app's own Go does nothing with it",
}
