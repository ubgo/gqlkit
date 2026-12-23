package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"examples/commands/shaping/cmdlist"
	"examples/commands/shaping/shape"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestGeneratedCodeIsFresh fails when cmdlist is stale (run `go run ./gen`
// in examples/commands/shaping), and checks the compiled List() is the very
// model the hooks built.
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
	if got := cmdlist.List(); !commandspec.Equal(got, res.Model.List) {
		t.Error("cmdlist.List() differs from the generated model")
	}
}

// bareSummary is what `go run ./gen -bare` prints (docs/commands/hooks.md,
// step 1).
const bareSummary = `paged: none (nothing is paged unless a hook says so)
not paged (fetched once, as the server answers):
  widget list (widgets)
hints (nothing changed; a hook can switch these on):
  archive-widgets: archiveWidgets looks destructive; ask before it runs in a hook: c.Confirm = &commandspec.Confirm{}
  reset-demo: resetDemo looks destructive; ask before it runs in a hook: c.Confirm = &commandspec.Confirm{}
  widget delete: deleteWidget looks destructive; ask before it runs in a hook: c.Confirm = &commandspec.Confirm{}
notes:
  command archive-widgets: mutation archiveWidgets has no known verb (rename it in a hook to choose)
  command help-query: query help would be "help get", which is taken; named "help-query" (rename it in a hook to choose)
  command reset-demo: mutation resetDemo has no known verb (rename it in a hook to choose)
  command sales-report get: --help (argument help) clashes with cobra's --help; named --arg-help (set its Flag in a hook to choose)
  command sales-report get: query salesReport has no known verb (rename it in a hook to choose)
  command tag-widgets: mutation tagWidgets has no known verb (rename it in a hook to choose)
  command widget-count get: query widgetCount has no known verb (rename it in a hook to choose)
`

// shapedSummary is what `go run ./gen` prints once every hook ran.
const shapedSummary = `paged: none (nothing is paged unless a hook says so)
not paged (fetched once, as the server answers):
  widget ls (widgets)
hints (nothing changed; a hook can switch these on):
  reset-demo: resetDemo looks destructive; ask before it runs in a hook: c.Confirm = &commandspec.Confirm{}
`

func TestSummaries(t *testing.T) {
	bare, err := commandgen.Build(shape.Config(".."))
	if err != nil {
		t.Fatal(err)
	}
	if got := bare.Summary.Text(); got != bareSummary {
		t.Errorf("bare summary:\n%s\nwant:\n%s", got, bareSummary)
	}
	shaped, err := commandgen.Build(shape.Config(".."), shape.Options()...)
	if err != nil {
		t.Fatal(err)
	}
	if got := shaped.Summary.Text(); got != shapedSummary {
		t.Errorf("shaped summary:\n%s\nwant:\n%s", got, shapedSummary)
	}
}

// TestGeneratedLines checks the lines of cmdlist/commands_gen.go that
// docs/commands/generator.md quotes, with their line numbers.
func TestGeneratedLines(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", shape.OutputDir, "commands_gen.go"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(src), "\n")
	for n, want := range map[int]string{
		82:  `				NoFlags: []string{"jq", "json"},`,
		91:  `				Hidden:   true,`,
		127: `				Confirm: &commandspec.Confirm{Message: "Archive every {color} widget?", When: ".olderThanDays == 0"},`,
		253: `				Confirm: &commandspec.Confirm{Message: "Delete widget {id} and the orders that name it?", If: shape.ForcedDelete, Match: "id"},`,
	} {
		if n > len(lines) || lines[n-1] != want {
			t.Errorf("commands_gen.go:%d is not %q: update the grep output in docs/commands/generator.md", n, want)
		}
	}
}

// TestMistakes checks the error of each `go run ./gen -mistake <name>`, as
// the guide quotes it.
func TestMistakes(t *testing.T) {
	want := map[shape.Mistake]string{
		shape.MistakeDropRequired: "commandgen: mutation deleteWidget: FilterArgs drops id, which is required and has no default",
		shape.MistakeNameClash:    `commandgen: command "widget ls" is given by both query widgets and query widgetCount; rename one in a hook`,
		shape.MistakeFlagClash:    "commandgen: command widget create: --width is given by both argument input.size.width and argument input.size.height; a flag name a hook sets is never renamed: give one another Flag in a hook",
		shape.MistakeNoHelp: "commandgen: RequireHelp: 1 without help (describe it in the schema, or set Doc, Summary or GroupSummaries in a hook):\n" +
			"  widget import: --file has no help",
		shape.MistakeBadNoFlag: `commandgen: command report sales: NoFlags: "dryrun" is not one of output, json, jq, select, all, limit, yes, confirm, dry-run, show-secrets, no-headers`,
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
