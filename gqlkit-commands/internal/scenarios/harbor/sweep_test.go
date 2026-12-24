package harbor_test

// unswept are commands that no made-up line runs, with the reason.
var unswept = map[string]string{
	"manifest import": "reads a CSV file",
}

// benchUnswept are those of the bench list.
var benchUnswept = map[string]string{"asset get": "its function asks for the asset in its own words"}

// sweepAllows are flags that do nothing under the sweep, with the reason.
var sweepAllows = map[string]string{
	"x --pw-stdin": "the app's own Go does nothing with it for a made-up word",
}
