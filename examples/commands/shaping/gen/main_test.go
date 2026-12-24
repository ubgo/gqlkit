package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"examples/commands/shaping/shape"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
)

// TestGeneratedCodeIsFresh fails when cmdlist is stale (run `go run ./gen`
// in examples/commands/shaping).
func TestGeneratedCodeIsFresh(t *testing.T) {
	res, err := commandgen.Build(shape.Config(".."), shape.Options()...)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range res.Files {
		have, err := os.ReadFile(filepath.Join("..", shape.OutputDir, name))
		if err != nil || !bytes.Equal(have, want) {
			t.Errorf("cmdlist/%s is stale: run `go run ./gen`", name)
		}
	}
}

// TestModel: what the hooks decided is in the model, where a test of your own
// can check a rule of your app: here, that every delete asks.
// ds:def id=shaping-testmodel-8hw3nz6c
func TestModel(t *testing.T) {
	res, err := commandgen.Build(shape.Config(".."), shape.Options()...)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range res.Model.Commands {
		if strings.HasPrefix(c.Field, "delete") && c.Confirm == nil {
			t.Errorf("%s deletes without asking", c.Name)
		}
	}
}

// TestMistakes: every mistake fails the generation, and the guide quotes the
// errors (its transcripts are run by ../transcripts_test.go).
func TestMistakes(t *testing.T) {
	want := map[shape.Mistake]string{
		shape.MistakeDropRequired: "commandgen: mutation deleteWidget: FilterArgs drops id, which is required and has no default",
		shape.MistakeNameClash:    `commandgen: command "widget ls" is given by both query widgets and query widgetCount; rename one in a hook`,
		shape.MistakeFlagClash:    "commandgen: command widget create: --name is given by both argument input.size.height and argument input.name; give one another name in a hook",
		shape.MistakeNoHelp: "commandgen: RequireHelp: 1 without help (describe it in the schema, or set Doc, Summary or GroupSummaries in a hook):\n" +
			"  widget import: --file has no help",
		shape.MistakeBadNoFlag: `commandgen: command report sales: NoFlags: "dryrun" is not one of output, json, jq, select, all, limit, yes, force, dry-run, show-secrets, no-headers`,
	}
	for _, mk := range shape.Mistakes {
		opts, err := shape.MistakeOptions(mk)
		if err != nil {
			t.Fatal(err)
		}
		_, err = commandgen.Build(shape.Config(".."), opts...)
		if err == nil || err.Error() != want[mk] {
			t.Errorf("mistake %s: got %v\nwant %s", mk, err, want[mk])
		}
	}
	if _, err := shape.MistakeOptions("typo"); err == nil {
		t.Error("an unknown mistake was accepted")
	}
}
