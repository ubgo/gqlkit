package commands

import (
	"sync"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
)

// hookJoined are the texts and keys an after hook without NeedsSecrets made
// of a secret's mark and words of its own (hiddenAnswer.back). The real value
// stands in them again, and no field name says so, so they print masked
// whole wherever the run masks its secrets.
type hookJoined struct {
	mu    sync.Mutex
	texts map[string]bool
}

func (j *hookJoined) add(text string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.texts == nil {
		j.texts = map[string]bool{}
	}
	j.texts[text] = true
}

func (j *hookJoined) has(text string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.texts[text]
}

func (j *hookJoined) none() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return len(j.texts) == 0
}

// masked is v (in place, but for a text alone) with each of them masked.
func (j *hookJoined) masked(v any, mask string) any {
	if j.none() {
		return v
	}
	return j.maskIn(v, mask)
}

func (j *hookJoined) maskIn(v any, mask string) any {
	switch t := v.(type) {
	case *output.Object:
		maskKeysOf(t, mask, j.has)
		for _, k := range t.Keys {
			t.Values[k] = j.maskIn(t.Values[k], mask)
		}
	case []any:
		for i, x := range t {
			t[i] = j.maskIn(x, mask)
		}
	case string:
		if j.has(t) {
			return mask
		}
	}
	return v
}
