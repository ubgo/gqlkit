package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"

	"examples/commands/custom/cmdlist"
)

// TestGeneratedCodeIsFresh fails when cmdlist/ is stale against the schema
// and this generator, and checks the compiled List() equals the model the
// hooks built.
func TestGeneratedCodeIsFresh(t *testing.T) {
	res, err := commandgen.Build(config(".."), options()...)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range res.Files {
		have, err := os.ReadFile(filepath.Join("..", "cmdlist", name))
		if err != nil || !bytes.Equal(have, want) {
			t.Errorf("cmdlist/%s is stale: run `go run ./gen` in examples/commands/custom", name)
		}
	}
	if got := cmdlist.List(); !commandspec.Equal(got, res.Model.List) {
		t.Error("cmdlist.List() differs from the generated model")
	}
}
