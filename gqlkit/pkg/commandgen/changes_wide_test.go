package commandgen

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Blind test 7 (I44), found by CI: Changes searched the whole answer for
// each of its fields, and all lines for each new one, so its time was the
// square of the answer: a schema of 80 linked types took seconds, a run
// under the race detector minutes. An answer of 160,000 fields × what
// changed in all of them compares in about a second; the square takes
// minutes.
func TestWideAnswersCompareInTime(t *testing.T) {
	const fields = 160_000
	list := func(typ string, half, secret bool) *commandspec.List {
		var doc strings.Builder
		types := make(map[string]string, fields)
		c := &commandspec.Command{Name: "find", Returns: "T"}
		doc.WriteString("query Q { find {")
		for i := range fields {
			name := fmt.Sprintf("f%d", i)
			types[name] = typ
			if !half || i%2 == 0 {
				doc.WriteString(" " + name)
			}
			if secret {
				c.SecretPaths = append(c.SecretPaths, "."+name)
			}
		}
		doc.WriteString(" } }")
		c.Document = doc.String()
		return &commandspec.List{Outputs: map[string]map[string]string{"T": types}, Commands: []*commandspec.Command{c}}
	}
	for name, tc := range map[string]struct {
		now   *commandspec.List
		lines int
	}{
		"nothing": {list("String!", false, false), 0},
		"gone":    {list("String!", true, false), 1},
		"a type":  {list("Int!", false, false), fields},
		"null":    {list("String", false, false), fields},
		"secret":  {list("String!", false, true), fields},
	} {
		done := make(chan int, 1)
		go func() { done <- len(listChanges(list("String!", false, false), tc.now, commandspec.MountInput{})) }()
		select {
		case got := <-done:
			if got != tc.lines {
				t.Errorf("%s: %d lines, want %d", name, got, tc.lines)
			}
		case <-time.After(20 * time.Second):
			t.Fatalf("%s: no answer in 20 s", name)
		}
	}
}
