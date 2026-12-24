package commands

import (
	"encoding/json"
	"index/suffixarray"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The secrets a run knows, kept once for all that is handed to the app's
// code or printed: what c.Print masks (mask_held.go), what a hook without
// NeedsSecrets and a dry run show as [redacted] (redact.go,
// hooks_hidden.go). They come from the secret arguments, what the app
// marked (MarkSecret), and the secret parts of every answer. Each is read
// once, when it is new: a handler that calls and prints a thousand times
// does not read its first answer a thousand times.

// heldAnswer is the data of one answer and the call that got it.
type heldAnswer struct {
	call *call
	data json.RawMessage
}

// heldAnswers are the answers of a run and the secrets read from them.
type heldAnswers struct {
	// mu guards list: a handler's goroutines call and print at once.
	mu   sync.Mutex
	list []heldAnswer
	// collected are the Results a handler got of more pages than one, each
	// by the text of its items.
	collected []collectedPages
	// reading guards held, also while one compares with it.
	reading sync.Mutex
	held    heldSecrets
}

func (a *heldAnswers) add(h heldAnswer) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.list = append(a.list, h)
}

// collectedPages is a Result of collected pages; text is output.SameText of
// its items, made when a handler first prints bytes.
type collectedPages struct {
	*Result
	text string
}

func (a *heldAnswers) collect(r *Result) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.collected = append(a.collected, collectedPages{Result: r})
}

// collectedAs are the Results of collected pages whose items have a text.
func (a *heldAnswers) collectedAs(text string) []*Result {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []*Result
	for i := range a.collected {
		c := &a.collected[i]
		if c.text == "" {
			c.text = output.SameText(output.Exact(c.data))
		}
		if c.text == text {
			out = append(out, c.Result)
		}
	}
	return out
}

// after are the answers from the n-th on.
func (a *heldAnswers) after(n int) []heldAnswer {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.list[n:len(a.list):len(a.list)]
}

// heldSecrets are the run's secrets, by the keys a value is compared by
// (plainKeys).
type heldSecrets struct {
	// whole are the secret objects and lists of the answers, and those in
	// them (output.SameText); alone the plain values that are a secret
	// answer or field themselves; fields the plain values in a secret by
	// the field each was in (fieldKey); far the ones known under any name.
	whole, alone, fields, far map[string]bool
	// open are the plain values the run holds in the open, and rounded the
	// other spellings of an open number, unless a secret one has it too
	// (closed: the secret numbers by spelling). An open value the run also
	// got as a secret argument (typed) is none.
	open, rounded, typed map[string]bool
	closed               map[string][]string
	// roots are the commands and documents of the answers, by the text of
	// each, and
	// lists the names of their secret lists, with how deep each is.
	roots map[string][]heldRoot
	lists map[string]int
	mask  string
	// told are the texts a hook does not see, each once, numbers the keys
	// of the numbers among them, and hider finds the texts in an answer.
	told, numbers []string
	isTold        map[string]bool
	hider         *hider
	// lengths are the lengths of those texts and keys. odd are the texts
	// that are several tokens when they stand between the quotes of a
	// document, and common the plain words of a secret argument's JSON,
	// which are hidden in an answer only.
	lengths     map[int]bool
	odd, common []string
	// words are what the person typed, which is on the screen already.
	words map[string]bool
	// answers, secrets and marked are how many of each were read.
	answers, secrets, marked int
}

// heldRoot is what gave an answer: a command and the document it sent.
type heldRoot struct {
	c   *commandspec.Command
	doc string
}

// heldSecrets is the run's secrets with all that is new read. done gives
// them back: nothing changes until then. work may end the reading, which
// goes on where it was the next time.
func (inv *invocation) heldSecrets(work *effort) (h *heldSecrets, done func()) {
	a := &inv.answers
	a.reading.Lock()
	ok := false
	defer func() {
		if !ok {
			a.reading.Unlock()
		}
	}()
	h = &a.held
	if h.whole == nil {
		h.start(inv)
	}
	h.hider.work = work
	for _, s := range inv.seen.secretsAfter(h.secrets) {
		h.addTyped(s)
		h.secrets++
	}
	for _, s := range inv.seen.carried.credentialsAfter(h.marked) {
		h.tell(s)
		h.noted(s)
		h.marked++
	}
	for _, got := range a.after(h.answers) {
		if inv.list != nil && len(inv.list.Secrets.Fields) > 0 {
			work.spend(len(got.data))
			inv.readAnswer(h, got)
		}
		h.answers++
	}
	ok = true
	return h, a.reading.Unlock
}

func (h *heldSecrets) start(inv *invocation) {
	for _, m := range []*map[string]bool{&h.whole, &h.alone, &h.fields, &h.far, &h.open, &h.rounded, &h.typed, &h.isTold, &h.words} {
		*m = map[string]bool{}
	}
	h.closed, h.roots, h.lists = map[string][]string{}, map[string][]heldRoot{}, map[string]int{}
	h.hider, h.lengths = &hider{words: newNeedles(true), letters: newNeedles(true)}, map[int]bool{}
	if inv.list != nil {
		h.mask = inv.list.Secrets.Mask
	}
	for _, w := range inv.seen.argvValues() {
		for _, p := range append(strings.Split(w, ","), w) {
			h.showValue(p)
			for _, k := range plainKeys(p) {
				h.words[k] = true
			}
		}
	}
}

// readAnswer adds the secrets of one answer, and what is open in it.
func (inv *invocation) readAnswer(h *heldSecrets, got heldAnswer) {
	walkPlain(jsonValue(got.call.vars), "", func(v any, _ string) { h.showValue(v) }, nil)
	v, err := output.Decode(got.data)
	if err != nil {
		return
	}
	if c := got.call.asked; c != nil {
		h.addLists(c, got.call.secretPaths)
		if root, ok := v.(*output.Object); ok {
			text := output.SameText(output.Exact(root.Values[got.call.field]))
			if root := (heldRoot{c, got.call.doc}); !slices.Contains(h.roots[text], root) {
				h.roots[text] = append(h.roots[text], root)
			}
		}
	}
	// What is left of the answer without its secrets is open.
	left := inv.replaceSecrets(got.call, v, func(x any) any { h.add(x); return nil })
	walkPlain(output.Exact(left), "", func(v any, _ string) { h.showValue(v) }, nil)
}

// addLists adds the names under which an answer of c has a secret list: the
// last name of a path that ends in [].
func (h *heldSecrets) addLists(c *commandspec.Command, paths []string) {
	for name, depth := range secretLists(c, paths) {
		if was, ok := h.lists[name]; ok {
			depth = min(depth, was)
		}
		h.lists[name] = depth
	}
}

// heldLists are the secret lists of the answers the run got (secretLists).
func (inv *invocation) heldLists() map[string]int {
	h, done := inv.heldSecrets(nil)
	defer done()
	return maps.Clone(h.lists)
}

// secretLists are the secret paths of an answer of c that are lists, by name
// (output.Fold), with how many lists are in one another; 0 for a secret
// that is masked whole.
func secretLists(c *commandspec.Command, paths []string) map[string]int {
	out := map[string]int{}
	for _, p := range paths {
		short := strings.TrimRight(p, "[]")
		depth := (len(p) - len(short)) / len("[]")
		name := short[strings.LastIndex(short, ".")+1:]
		if name == "" {
			name = c.Field
		}
		name = output.Fold(name)
		if was, ok := out[name]; ok {
			depth = min(depth, was)
		}
		out[name] = depth
	}
	return out
}

// replaceSecrets replaces the secrets of a call's data object: at the paths
// its document has them at, else (a document of the app's, a field a hook
// added) by name.
func (inv *invocation) replaceSecrets(c *call, v any, fn func(any) any) any {
	root, ok := v.(*output.Object)
	if ok && c.asked != nil {
		if x, there := root.Get(c.field); there {
			root.Set(c.field, output.ReplaceWhen(x, c.secretPaths, c.secretWhen, fn))
		}
	}
	if !c.own || inv.did.hooked.Load() {
		keys, when := inv.secretKeys(inv.list.Secrets.Fields)
		output.ReplaceKeysWhen(v, keys, when, fn)
	}
	return v
}

// addTyped records a secret argument, as it was read and without the
// spaces around it, and the values of one that is JSON.
func (h *heldSecrets) addTyped(secret string) {
	for _, s := range []string{secret, trimNewline(secret), strings.TrimSpace(secret)} {
		h.tell(s)
	}
	secretTexts(secret, func(s string) {
		h.noted(s)
		switch {
		case s == secret:
		case tellsAlone(s, false):
			h.tell(s)
		default:
			h.common = append(h.common, s)
		}
	})
}

// noted records that a value is a secret wherever else the run has it.
func (h *heldSecrets) noted(secret string) {
	for _, k := range plainKeys(secret) {
		h.typed[k] = true
	}
}

// add records a secret of an answer and all that is in it.
func (h *heldSecrets) add(secret any) {
	x := output.Exact(secret)
	_, direct := plainText(x)
	walkPlain(x, "", func(v any, key string) {
		text, _ := plainText(v)
		far := false
		for i, k := range secretKeysOf(v, direct) {
			if direct {
				h.alone[k.key] = true
			} else {
				h.fields[fieldKey(key, k.key)] = true
			}
			if k.far {
				h.far[k.key], far = true, true
			}
			if key, number := output.NumberKey(text); number && i > 0 {
				h.closed[k.key] = append(h.closed[k.key], key)
			}
		}
		if far && !h.isWord(v) {
			h.tell(text)
		}
	}, func(v any) { h.whole[output.SameText(v)] = true })
}

// isWord reports whether the person typed v.
func (h *heldSecrets) isWord(v any) bool {
	for _, k := range plainKeys(v) {
		if h.words[k] {
			return true
		}
	}
	return false
}

// tell keeps a secret from every hook without NeedsSecrets and the dry
// run, a number in every spelling long enough to be told from another.
func (h *heldSecrets) tell(text string) {
	if text == "" || text == redacted || h.isTold[text] {
		return
	}
	h.keep(text)
	for _, said := range toldSpellings(text) {
		key, _ := output.NumberKey(said)
		if h.isTold[key] {
			continue
		}
		h.isTold[key], h.lengths[len(key)] = true, true
		h.numbers = append(h.numbers, key)
		h.hider.number(key)
		for _, way := range output.NumberTexts(said) {
			h.keep(way)
		}
	}
}

func (h *heldSecrets) keep(text string) {
	if h.isTold[text] {
		return
	}
	h.isTold[text], h.lengths[len(text)] = true, true
	h.told = append(h.told, text)
	if len(text) >= minSecretRun && strings.ContainsAny(text, "\" \\\n") {
		h.odd = append(h.odd, text)
	}
	if s := strings.TrimSpace(text); len(s) >= minSecretRun && (s == text || !h.isTold[s]) {
		h.hider.add(s)
	}
}

// showValue records a value the run holds in the open.
func (h *heldSecrets) showValue(v any) {
	text, plain := plainText(v)
	if !plain {
		return
	}
	for _, k := range plainKeys(v) {
		h.open[k] = true
	}
	for _, said := range output.NumberSpellings(text) {
		key, _ := output.NumberKey(said.Text)
		h.rounded[key] = true
	}
}

// isOpen reports whether the run holds a plain value in the open: that
// value, or one a Go program makes of it when no secret number gives it too.
func (h *heldSecrets) isOpen(v any) bool {
	open := false
	for _, k := range plainKeys(v) {
		if h.typed[k] {
			return false
		}
		open = open || h.open[k] || h.rounded[k] && !h.isClosed(k)
	}
	return open
}

// isClosed reports whether a number is a spelling of a secret one the run
// does not hold in the open.
func (h *heldSecrets) isClosed(key string) bool {
	for _, secret := range h.closed[key] {
		if !h.open[secret] {
			return true
		}
	}
	return false
}

// isFar reports whether a text is a secret known under any name.
func (h *heldSecrets) isFar(text string) bool {
	for _, k := range plainKeys(text) {
		if h.far[k] {
			return true
		}
	}
	return false
}

// holding are those of texts that hold a secret as it is: one of at least
// minSecretRun characters anywhere ("Bearer <token>"), a shorter one alone.
// A number is asked for by its NumberKey, and one in a text is known by it.
func (h *heldSecrets) holding(texts []string, work *effort) map[string]bool {
	out := map[string]bool{}
	if len(h.told) == 0 {
		return out
	}
	for _, text := range texts {
		if len(numberSpans(text, h.hider.numbers, work)) > 0 {
			out[text] = true
		}
	}
	batches(texts, func(joined string, texts []string, starts []int) {
		hit := func(at, n int) {
			i := sort.SearchInts(starts, at+1) - 1
			if i >= 0 && at+n <= starts[i]+len(texts[i]) && (n >= minSecretRun || texts[i] == joined[at:at+n]) {
				out[texts[i]] = true
			}
		}
		if len(joined)*len(h.lengths) < len(h.told)+len(h.numbers) {
			// A short text and many secrets: each part of the text is
			// looked up among them.
			work.spend(len(joined) * len(h.lengths))
			for n := range h.lengths {
				for at := 0; at+n <= len(joined); at++ {
					if h.isTold[joined[at:at+n]] {
						hit(at, n)
					}
				}
			}
			return
		}
		work.spend(len(joined))
		index := suffixarray.New([]byte(joined))
		for _, told := range [][]string{h.told, h.numbers} {
			for _, s := range told {
				work.spend(len(s))
				for _, at := range index.Lookup([]byte(s), -1) {
					hit(at, len(s))
				}
			}
		}
	})
	return out
}
