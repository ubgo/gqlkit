package harbor_test

// benchUnswept are commands of the bench list that no made-up line runs, with
// the reason.
var benchUnswept = map[string]string{"asset get": "its function asks for the asset in its own words"}

// sweepAllows are flags that do nothing under the sweep, with the reason.
var sweepAllows = map[string]string{
	"x --pw-stdin": "the app's own Go does nothing with it for a made-up word",
}
