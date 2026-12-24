package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
)

// TestGeneratedCodeIsFresh fails when cmdlist is stale (run `task
// examples:commands:acme:generate`).
func TestGeneratedCodeIsFresh(t *testing.T) {
	res, err := commandgen.Build(config(".."), options()...)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range res.Files {
		have, err := os.ReadFile(filepath.Join("..", "cmdlist", name))
		if err != nil || !bytes.Equal(have, want) {
			t.Errorf("cmdlist/%s is stale: run `task examples:commands:acme:generate`", name)
		}
	}
}
