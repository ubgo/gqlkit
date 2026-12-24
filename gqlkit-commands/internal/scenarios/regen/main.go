// Regen writes the generated packages of every scenario app again, or of the
// apps named: go run ./internal/scenarios/regen [app...]. It needs none of
// them to compile, as they may not after a change of the generator.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
)

const root = "internal/scenarios"

func main() {
	failed := false
	for app, lists := range apps() {
		if len(os.Args) > 1 && !slices.Contains(os.Args[1:], app) {
			continue
		}
		for _, l := range lists {
			if err := write(app, l); err != nil {
				fmt.Fprintf(os.Stderr, "%s: %v\n", app, err)
				failed = true
			}
		}
	}
	if failed {
		os.Exit(1)
	}
}

// write replaces one generated package, seen from the app's folder as its
// test sees it.
func write(app string, l harness.List) error {
	cfg := from(filepath.Join(root, app), l)
	res, err := commandgen.Build(cfg, l.Opts...)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(cfg.Output); err != nil {
		return err
	}
	if err := os.MkdirAll(cfg.Output, 0o750); err != nil {
		return err
	}
	for name, text := range res.Files {
		if err := os.WriteFile(filepath.Join(cfg.Output, name), text, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// from is the config of a list with the paths seen from another folder than
// its app's.
func from(dir string, l harness.List) commandgen.Config {
	cfg := l.Filled()
	cfg.Schema = slices.Clone(cfg.Schema)
	for i, s := range cfg.Schema {
		cfg.Schema[i] = filepath.Join(dir, s)
	}
	cfg.Output = filepath.Join(dir, cfg.Output)
	return cfg
}
