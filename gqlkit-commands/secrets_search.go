package commands

import (
	"context"
	"slices"
	"sort"
	"strings"
)

// effort is the work of looking for a run's secrets in what a hook or an
// error line gets. That may be a whole answer and take a moment, so it
// looks now and then whether the run was stopped, and ends (unlessStopped).
// A nil one never stops.
type effort struct {
	ctx  context.Context
	done int
}

// effortStep is how many bytes are read between two looks at the context.
const effortStep = 1 << 18

// spend counts n bytes read.
func (e *effort) spend(n int) {
	if e == nil {
		return
	}
	before := e.done / effortStep
	if e.done += n; e.done/effortStep != before && e.ctx.Err() != nil {
		panic(searchStopped{})
	}
}

// searchStopped is what spend ends a search with; it never leaves
// unlessStopped.
type searchStopped struct{}

// unlessStopped runs search and reports whether ctx ended first.
func unlessStopped(ctx context.Context, search func(*effort)) (stopped bool) {
	defer func() {
		if r := recover(); r != nil {
			if _, ours := r.(searchStopped); !ours {
				panic(r)
			}
			stopped = true
		}
	}()
	search(&effort{ctx: ctx})
	return ctx.Err() != nil
}

// between stands between texts searched as one: no secret holds it, a
// search in any form ends at it, and a word does.
const between = "\n\uE000\n"

// batchSize is how much text is searched at once: every secret is looked at
// once per batch, and a batch takes many times its size in memory.
const batchSize = 4 << 20

// batches calls fn with texts put together, a batch at a time: each stands
// between two of between in joined, from starts on.
func batches(texts []string, fn func(joined string, texts []string, starts []int)) {
	for len(texts) > 0 {
		size, n := len(between), 0
		for n < len(texts) && (n == 0 || size < batchSize) {
			size += len(texts[n]) + len(between)
			n++
		}
		var b strings.Builder
		b.Grow(size)
		b.WriteString(between)
		starts := make([]int, n)
		for i, t := range texts[:n] {
			starts[i] = b.Len()
			b.WriteString(t)
			b.WriteString(between)
		}
		fn(b.String(), texts[:n], starts)
		texts = texts[n:]
	}
}

// hideAll is hide for many texts in one search: each that holds a secret,
// with what is left of it. Text by text, every secret would be looked at
// for every one of them. Those of more are looked for too.
func (h *hider) hideAll(texts []string, more ...*hider) map[string]string {
	out := map[string]string{}
	batches(texts, func(joined string, texts []string, starts []int) {
		in := map[int][]span{}
		found := h.find(joined)
		for _, other := range more {
			found = append(found, other.find(joined)...)
		}
		for _, s := range found {
			i := sort.SearchInts(starts, s.from+1) - 1
			for i = max(i, 0); i < len(starts) && starts[i] < s.to; i++ {
				from, to := max(s.from-starts[i], 0), min(s.to-starts[i], len(texts[i]))
				if from < to {
					in[i] = append(in[i], span{from, to})
				}
			}
		}
		for i, spans := range in {
			out[texts[i]] = cutSpans(texts[i], spans)
		}
	})
	return out
}

// textSet are texts, each once: what hideAll and holding take.
type textSet map[string]bool

func (t textSet) all() []string {
	out := make([]string, 0, len(t))
	for s := range t {
		out = append(out, s)
	}
	slices.Sort(out)
	return out
}
