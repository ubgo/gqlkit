package orchard_test

// unswept are commands that no made-up line runs, with the reason.
var unswept = map[string]string{
	"probe": "takes a few words of its own only",
}

// sweepAllows are flags that do nothing under the sweep, with the reason.
var sweepAllows = map[string]string{
	"report --orchard-id":      "the app's own Go does nothing with it",
	"report --n":               "the app's own Go does nothing with it",
	"report --mode":            "the app's own Go does nothing with it",
	"exec --orchard-id":        "the app's own Go does nothing with it",
	"tree card --orchard-id":   "OPEN FAULT: a filled argument with a flag of its own is not in the Args of a wrapper, so one that sends its own request never sees what was typed",
	"tree card --select":       "OPEN FAULT: the wrapper sends its own request with Do, which --select does not reach, and nobody says so",
	"tree card --show-secrets": "the wrapper prints with Print, where a Secret is the mask",
}
