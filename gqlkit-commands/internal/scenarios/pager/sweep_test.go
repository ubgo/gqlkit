package pager_test

// sweepAllows are flags that do nothing under the sweep, with the reason.
var sweepAllows = map[string]string{
	"picked --select": "its rows are made with jq from a field that the sweep's selection leaves out",
}
