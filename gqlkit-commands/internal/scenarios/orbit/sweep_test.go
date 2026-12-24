package orbit_test

// sweepAllows are flags that do nothing under the sweep, with the reason.
var sweepAllows = map[string]string{
	"credential rotate --how": "the app's own Go does nothing with it",
}
