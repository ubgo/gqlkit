package main

import (
	"testing"

	"tryit"
)

// The pages whose transcripts the shaping example backs. Their commands
// use go run, go build, sed and head, so each runs through sh in a copy
// of this module (tryit.Sandbox), as a reader types it: `go run ./gen`
// rewrites the copy, and a failing `go run` shows Go's own "exit status
// N" line, which the page shows too.
const (
	hooksPage     = "../../../docs/commands/hooks.md"
	generatorPage = "../../../docs/commands/generator.md"
)

// TestPageTranscripts runs every transcript of the guide and of the
// generator reference, in page order, in one sandbox, and compares the
// output with the page.
func TestPageTranscripts(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs the example through sh")
	}
	sb := tryit.NewSandbox(t, ".")
	for _, page := range []string{hooksPage, generatorPage} {
		tryit.Page{Path: page, Run: func(t *testing.T, r tryit.Run) (string, int, bool) {
			out, _ := sb.Run(t, r) // the shell printed what the page shows of the exit code
			return out, 0, false
		}}.Check(t, 2)
	}
}
