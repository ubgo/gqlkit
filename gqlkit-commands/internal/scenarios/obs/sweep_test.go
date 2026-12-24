package obs_test

// sweepAllows are flags that do nothing under the sweep, with the reason.
var sweepAllows = map[string]string{
	"stats --deep":                  "the app's own Go does nothing with it",
	"credential rotate --key-stdin": "it prints the length of the key alone",
}
