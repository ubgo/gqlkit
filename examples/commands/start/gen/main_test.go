package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"example.com/acme/cmdlist"
	"tryit"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// guide is the page that shows `go run ./gen` and its summary.
const guide = "docs/commands/getting-started.md"

// TestGeneratedCodeIsFresh fails when cmdlist is stale (run `go run ./gen`),
// checks the compiled List() is the very model the hook built, and that
// the summary is the one the guide shows.
func TestGeneratedCodeIsFresh(t *testing.T) {
	t.Chdir("..") // config's paths are relative to the example's folder
	res, err := commandgen.Build(config, options()...)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range res.Files {
		have, err := os.ReadFile(filepath.Join("cmdlist", name))
		if err != nil || !bytes.Equal(have, want) {
			t.Errorf("cmdlist/%s is stale: run `go run ./gen`", name)
		}
	}
	if got := cmdlist.List(); !commandspec.Equal(got, res.Model.List) {
		t.Error("cmdlist.List() differs from the generated model")
	}
	page, err := os.ReadFile(filepath.Join("..", "..", "..", guide))
	if err != nil {
		t.Fatal(err)
	}
	runs, err := tryit.Runs(string(page), "")
	if err != nil {
		t.Fatal(err)
	}
	seen := false
	for _, r := range runs {
		if len(r.Args) == 3 && r.Args[2] == "./gen" {
			seen = true
			if got := res.Summary.Text(); got != r.Want {
				t.Errorf("%s\n got:\n%s\nwant (the page):\n%s", r, got, r.Want)
			}
		}
	}
	if !seen {
		t.Errorf("%s shows no `go run ./gen`", guide)
	}
}

// TestSchemaIsMockapis keeps the copied schema the one mockapi serves.
func TestSchemaIsMockapis(t *testing.T) {
	ours, err := os.ReadFile("../schema.graphqls")
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := os.ReadFile("../../../../mockapi/graph/schema.graphqls")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(ours, theirs) {
		t.Error("schema.graphqls differs from mockapi/graph/schema.graphqls: copy it again and run `go run ./gen`")
	}
}
