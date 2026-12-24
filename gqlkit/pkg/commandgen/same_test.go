package commandgen

import (
	"bytes"
	"testing"
)

// TestSameFilesOfFixtures: two generations of every fixture schema write the
// same bytes; so do two with a setting on each argument, and of the library's
// sample. The sample's hooks cannot be turned round: a later one changes the
// command an earlier one makes. TestHookOrder and the library's scenario apps
// have hooks that can.
func TestSameFilesOfFixtures(t *testing.T) {
	t.Parallel()
	same := func(t *testing.T, one, two *Result) {
		t.Helper()
		for name, text := range one.Files {
			if !bytes.Equal(text, two.Files[name]) {
				t.Errorf("%s is written in two ways", name)
			}
		}
		if len(one.Files) != len(two.Files) {
			t.Errorf("%d files, then %d", len(one.Files), len(two.Files))
		}
	}
	build := func(t *testing.T, cfg Config, opts ...Option) *Result {
		t.Helper()
		res, err := Build(cfg, opts...)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	for name, files := range fixtureSchemas(t) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cfg := Config{Schema: files, Package: "list", Output: "list"}
			same(t, build(t, cfg), build(t, cfg))
			if name == "words" || name == "shapes" {
				opts, _ := everyWay(t, cfg, 0)
				same(t, build(t, cfg, opts...), build(t, cfg, opts...))
			}
		})
	}
	t.Run("sample", func(t *testing.T) {
		t.Parallel()
		same(t, build(t, sampleConfig(), sampleHooks()...), build(t, sampleConfig(), sampleHooks()...))
	})
}
