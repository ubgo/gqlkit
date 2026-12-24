package library_test

// sweepAllows are flags that do nothing under the sweep, with the reason.
var sweepAllows = map[string]string{
	"loan stats --status": "sent as typed, and the made-up word is no LoanStatus",
}
