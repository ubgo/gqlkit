package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
)

// TestSameFilesEachTime: two generations of every app write the same bytes,
// and so does one with the hooks in the opposite order. An app whose hooks need
// what an earlier one did belongs in one hook.
func TestSameFilesEachTime(t *testing.T) {
	t.Parallel()
	for app, lists := range apps() {
		for i, l := range lists {
			name := app
			if i > 0 {
				name = fmt.Sprintf("%s-%d", app, i)
			}
			cfg := from(filepath.Join("..", app), l)
			first, err := commandgen.Build(cfg, l.Opts...)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			second, err := commandgen.Build(cfg, l.Opts...)
			if err != nil {
				t.Fatalf("%s, the second time: %v", name, err)
			}
			t.Run(name, func(t *testing.T) { harness.SameFiles(t, first.Files, second.Files) })
			turned := slices.Clone(l.Opts)
			slices.Reverse(turned)
			other, err := commandgen.Build(cfg, turned...)
			t.Run(name+"-turned-round", func(t *testing.T) {
				if err != nil {
					t.Fatal(err)
				}
				harness.SameFiles(t, first.Files, other.Files)
			})
		}
	}
}
