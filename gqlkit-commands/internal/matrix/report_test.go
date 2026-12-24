package matrix

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

// everything names a file that gets every failure, not one of each group.
const everything = "GQLKIT_MATRIX_REPORT"

// report gathers failures by what they have in common, so that one fault is
// one entry, with its shortest example.
type report struct{ groups map[string][]string }

func newReport(t *testing.T) *report {
	r := &report{groups: map[string][]string{}}
	t.Cleanup(func() { r.print(t) })
	return r
}

func (r *report) add(group, example string) { r.groups[group] = append(r.groups[group], example) }

func sorted[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }

func (r *report) print(t *testing.T) {
	const shown = 60 // groups with an example; the others are named
	names, total, more := sorted(r.groups), 0, ""
	for i, name := range names {
		examples := r.groups[name]
		total += len(examples)
		if i < shown {
			short := slices.MinFunc(examples, func(a, b string) int { return len(a) - len(b) })
			t.Errorf("%s (%d times)\n%s", name, len(examples), short)
		} else {
			more += fmt.Sprintf("\n%s (%d times)", name, len(examples))
		}
	}
	if total == 0 {
		return
	}
	t.Errorf("%d failures in %d groups%s", total, len(names), more)
	if file := os.Getenv(everything); file != "" {
		var all strings.Builder
		for _, name := range names {
			for _, example := range r.groups[name] {
				fmt.Fprintf(&all, "## %s\n%s\n", name, example)
			}
		}
		if err := os.WriteFile(file+"."+t.Name(), []byte(all.String()), 0o600); err != nil {
			t.Error(err)
		}
	}
}

// verdict holds what the generator said of a hook against the reasons it has
// to refuse it (must), or may refuse it (may).
func (r *report) verdict(hook, group string, err error, must, may []clash) {
	says := func(what, got, want string) {
		r.add(what+" | "+group, "hook      "+hook+"\ngenerator "+got+"\nexpected  "+want)
	}
	both := append(append([]clash{}, must...), may...)
	switch {
	case err == nil && len(must) > 0:
		says("must be refused", "accepted", fmt.Sprint("a refusal that names one of ", must))
	case err == nil:
	case len(both) == 0:
		says("must be generated", err.Error(), "a command")
	case !named(err.Error(), both):
		says("does not name both settings", err.Error(), fmt.Sprint("a refusal that names one of ", both))
	}
}
