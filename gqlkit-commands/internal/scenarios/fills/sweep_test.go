package fills_test

// sweepAllows are flags that do nothing under the sweep, with the reason.
var sweepAllows = map[string]string{
	"make-show-req --input-json": "an empty object still needs what only --station-id gives",
}
