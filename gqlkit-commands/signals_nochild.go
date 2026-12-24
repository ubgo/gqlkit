//go:build !linux && !darwin

package commands

// childRuns is not known here: Ctrl-C ends the run, and the child with it.
func childRuns() bool { return false }
