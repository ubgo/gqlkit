package main

import (
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/cligen"
)

// TestGolden fails when cmdlist is not what the generator writes today: run
// go run ./gen and read the difference.
func TestGolden(t *testing.T) {
	stale, err := cligen.Stale(config(".."), options()...)
	if err != nil || len(stale) > 0 {
		t.Fatalf("stale: %v %v", stale, err)
	}
}
