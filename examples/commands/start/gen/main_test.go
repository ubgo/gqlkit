package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"tryit"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
)

// TestGeneratedCodeIsFresh fails when cmdlist is stale: the files there must be
// what the generator writes now. Copy it into your own app.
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
}

// TestSummary: the guide shows the summary of `go run ./gen`.
func TestSummary(t *testing.T) {
	t.Chdir("..")
	res, err := commandgen.Build(config, options()...)
	if err != nil {
		t.Fatal(err)
	}
	seen := false
	tryit.Page{
		Path: "../../../docs/commands/getting-started.md",
		Run: func(_ *testing.T, r tryit.Run) (string, int, bool) {
			if len(r.Args) != 3 || r.Args[2] != "./gen" {
				return "", 0, true
			}
			seen = true
			return res.Summary.Text(), 0, false
		},
	}.Check(t, 1)
	if !seen {
		t.Error("the guide shows no `go run ./gen`")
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
