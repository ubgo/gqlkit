package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"examples/commands/acme/cmdlist"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestGeneratedCodeIsFresh fails when cmdlist is stale (run `task
// examples:commands:acme:generate`), and checks the compiled List() is the very
// model the hooks built: the generated code loses nothing.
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
	if got := cmdlist.List(); !commandspec.Equal(got, res.Model.List) {
		t.Error("cmdlist.List() differs from the generated model")
	}
}
