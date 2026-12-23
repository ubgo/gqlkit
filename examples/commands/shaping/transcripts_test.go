package main

import (
	"os"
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
		b, err := os.ReadFile(page)
		if err != nil {
			t.Fatal(err)
		}
		runs, err := tryit.Runs(string(b), "")
		if err != nil {
			t.Fatal(err)
		}
		if len(runs) < 3 {
			t.Fatalf("found %d commands in %s; the transcripts were not read", len(runs), page)
		}
		for _, r := range runs {
			if got, _ := sb.Run(t, r); !tryit.Match(r.Want, got) {
				t.Errorf("%s: %s\n got:\n%s\nwant (the page):\n%s", page, r, got, r.Want)
			}
		}
	}
}
